package wameta

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Webhook is the endpoint Meta calls: GET to verify the URL, POST with message statuses, customer messages and
// template and quality changes. Every POST is checked against the app secret.
func (s *Service) Webhook() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			q := r.URL.Query()
			if q.Get("hub.mode") == "subscribe" && s.cfg.VerifyToken != "" && hmac.Equal([]byte(q.Get("hub.verify_token")), []byte(s.cfg.VerifyToken)) {
				w.Header().Set("Content-Type", "text/plain")
				_, _ = w.Write([]byte(q.Get("hub.challenge")))
				return
			}
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		raw, err := io.ReadAll(io.LimitReader(r.Body, 2<<20))
		if err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		if !s.validSignature(r.Header.Get("X-Hub-Signature-256"), raw) {
			http.Error(w, "bad signature", http.StatusUnauthorized)
			return
		}
		var p webhookPayload
		if err := json.Unmarshal(raw, &p); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusOK)
		go func() {
			defer func() {
				if rec := recover(); rec != nil {
					log.Printf("wameta: webhook panicked: %v", rec)
				}
			}()
			s.handlePayload(context.Background(), p)
		}()
	})
}

func (s *Service) validSignature(header string, body []byte) bool {
	if s.cfg.AppSecret == "" || !strings.HasPrefix(header, "sha256=") {
		return false
	}
	got, err := hex.DecodeString(strings.TrimPrefix(header, "sha256="))
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, []byte(s.cfg.AppSecret))
	mac.Write(body)
	return hmac.Equal(got, mac.Sum(nil))
}

type webhookPayload struct {
	Entry []struct {
		ID      string `json:"id"`
		Changes []struct {
			Field string          `json:"field"`
			Value json.RawMessage `json:"value"`
		} `json:"changes"`
	} `json:"entry"`
}

type messagesValue struct {
	Metadata struct {
		PhoneNumberID string `json:"phone_number_id"`
	} `json:"metadata"`
	Contacts []struct {
		WaID    string `json:"wa_id"`
		Profile struct {
			Name string `json:"name"`
		} `json:"profile"`
	} `json:"contacts"`
	Messages []inboundMsg `json:"messages"`
	Statuses []struct {
		ID      string `json:"id"`
		Status  string `json:"status"`
		Pricing *struct {
			Billable bool   `json:"billable"`
			Category string `json:"category"`
		} `json:"pricing"`
		Errors []struct {
			Code    int    `json:"code"`
			Title   string `json:"title"`
			Message string `json:"message"`
		} `json:"errors"`
	} `json:"statuses"`
}

type inboundMsg struct {
	From    string `json:"from"`
	ID      string `json:"id"`
	Type    string `json:"type"`
	Context *struct {
		ID string `json:"id"`
	} `json:"context"`
	Text *struct {
		Body string `json:"body"`
	} `json:"text"`
	Button *struct {
		Payload string `json:"payload"`
		Text    string `json:"text"`
	} `json:"button"`
	Interactive *struct {
		ButtonReply *struct {
			ID    string `json:"id"`
			Title string `json:"title"`
		} `json:"button_reply"`
		ListReply *struct {
			ID    string `json:"id"`
			Title string `json:"title"`
		} `json:"list_reply"`
	} `json:"interactive"`
}

func (s *Service) handlePayload(ctx context.Context, p webhookPayload) {
	for _, e := range p.Entry {
		for _, c := range e.Changes {
			switch c.Field {
			case "messages":
				var v messagesValue
				if json.Unmarshal(c.Value, &v) == nil {
					s.handleMessages(ctx, v)
				}
			case "message_template_status_update":
				var v struct {
					Event    string `json:"event"`
					Name     string `json:"message_template_name"`
					Language string `json:"message_template_language"`
					Reason   string `json:"reason"`
				}
				if json.Unmarshal(c.Value, &v) == nil && strings.HasPrefix(v.Name, s.cfg.Product+"_") {
					s.db.WithContext(ctx).Model(&TemplateRow{}).Where("waba_id = ? AND name = ? AND language = ?", e.ID, v.Name, v.Language).
						Updates(map[string]any{"status": v.Event, "reason": truncate(v.Reason, 250), "updated_at": time.Now()})
					s.tplMu.Lock()
					s.tplCache = map[string]tplState{}
					s.tplMu.Unlock()
					s.refreshOwnTemplatesReady(ctx, e.ID)
					s.wake()
				}
			case "phone_number_quality_update":
				var v struct {
					Phone        string `json:"display_phone_number"`
					CurrentLimit string `json:"current_limit"`
					Event        string `json:"event"`
				}
				if json.Unmarshal(c.Value, &v) == nil && v.CurrentLimit != "" {
					s.db.WithContext(ctx).Model(&Number{}).Where("waba_id = ? OR display_phone LIKE ?", e.ID, "%"+lastDigits(v.Phone, 8)).
						Updates(map[string]any{"tier": v.CurrentLimit, "updated_at": time.Now()})
				}
			}
		}
	}
}

func lastDigits(s string, n int) string {
	d := nonDigits.ReplaceAllString(s, "")
	if len(d) > n {
		return d[len(d)-n:]
	}
	return d
}

// statusRank keeps statuses from going backwards when Meta's callbacks arrive out of order.
var statusRank = map[string]int{StatusSent: 1, StatusDelivered: 2, StatusRead: 3}

func (s *Service) handleMessages(ctx context.Context, v messagesValue) {
	for _, st := range v.Statuses {
		var m Message
		s.db.WithContext(ctx).Where("wamid = ?", st.ID).Limit(1).Find(&m)
		if m.ID == 0 {
			continue // another product's message on a shared test number
		}
		up := map[string]any{"updated_at": time.Now()}
		switch st.Status {
		case "failed":
			up["status"] = StatusFailed
			if len(st.Errors) > 0 {
				up["error"] = truncate(fmt.Sprintf("%d: %s %s", st.Errors[0].Code, st.Errors[0].Title, st.Errors[0].Message), 500)
			}
		default:
			if statusRank[st.Status] > statusRank[m.Status] {
				up["status"] = st.Status
			}
		}
		if st.Pricing != nil {
			cat := strings.ToLower(st.Pricing.Category)
			up["category"], up["billable"] = cat, st.Pricing.Billable
			cost := 0.0
			if st.Pricing.Billable {
				cost = s.Rates(ctx).metaRate(cat)
			}
			up["meta_cost"] = cost
		}
		s.db.WithContext(ctx).Model(&Message{}).Where("id = ?", m.ID).Updates(up)
	}
	for _, in := range v.Messages {
		name := ""
		for _, c := range v.Contacts {
			if c.WaID == in.From {
				name = c.Profile.Name
			}
		}
		s.handleInbound(ctx, v.Metadata.PhoneNumberID, in, name)
	}
}

// handleInbound records a customer message, opens their session, works out which business it is for, and answers.
func (s *Service) handleInbound(ctx context.Context, phoneID string, in inboundMsg, name string) {
	num, token := s.numberByPhoneID(ctx, phoneID)
	if num.PhoneNumberID != s.cfg.SharedPhoneID && num.ID == 0 {
		return // not one of this product's numbers
	}
	now := time.Now()
	var seen int64
	s.db.WithContext(ctx).Model(&Message{}).Where("wamid = ?", in.ID).Count(&seen)
	if seen > 0 {
		return // Meta retried
	}
	text, payload := "", ""
	kind := in.Type
	switch {
	case in.Text != nil:
		text = in.Text.Body
	case in.Button != nil:
		text, payload, kind = in.Button.Text, in.Button.Payload, "button"
	case in.Interactive != nil && in.Interactive.ButtonReply != nil:
		text, payload, kind = in.Interactive.ButtonReply.Title, in.Interactive.ButtonReply.ID, "button"
	case in.Interactive != nil && in.Interactive.ListReply != nil:
		text, payload, kind = in.Interactive.ListReply.Title, in.Interactive.ListReply.ID, "button"
	default:
		text = "[" + in.Type + "]"
	}

	contact := Contact{PhoneNumberID: num.PhoneNumberID, Phone: in.From}
	s.db.WithContext(ctx).Where("phone_number_id = ? AND phone = ?", num.PhoneNumberID, in.From).Limit(1).Find(&contact)
	contact.LastInboundAt, contact.UpdatedAt = &now, now
	if name != "" {
		contact.Name = name
	}

	businessID, shopID, action := s.route(ctx, num, in, payload)
	var replyTo *uint
	if in.Context != nil {
		var q Message
		s.db.WithContext(ctx).Select("id").Where("wamid = ?", in.Context.ID).Limit(1).Find(&q)
		if q.ID != 0 {
			replyTo = &q.ID
		}
	}

	// "Which business?" answered: the customer's earlier unrouted message goes to the business they picked.
	if strings.HasPrefix(payload, "pick:") && businessID != 0 {
		s.db.WithContext(ctx).Model(&Message{}).
			Where("phone_number_id = ? AND phone = ? AND direction = 'in' AND business_id = 0 AND created_at > ?", num.PhoneNumberID, in.From, now.Add(-24*time.Hour)).
			Updates(map[string]any{"business_id": businessID, "shop_id": shopID})
		contact.PendingPick = false
	}

	wamid := in.ID
	rec := &Message{
		BusinessID: businessID, ShopID: shopID, PhoneNumberID: num.PhoneNumberID, NumberMode: num.Mode, Phone: in.From,
		Direction: "in", Kind: kind, Body: text, Wamid: &wamid, Status: StatusReceived, NextAttemptAt: now,
		ChargeTo: ChargeBusiness, ReplyToID: replyTo, Event: action,
	}
	if rec.NumberMode == "" {
		rec.NumberMode = ModeShared
	}
	s.db.WithContext(ctx).Create(rec)

	// The session is open now: every message held behind an opener for this customer goes out.
	s.db.WithContext(ctx).Model(&Message{}).
		Where("phone_number_id = ? AND phone = ? AND status = ?", num.PhoneNumberID, in.From, StatusHeld).
		Updates(map[string]any{"status": StatusQueued, "next_attempt_at": now, "error": "", "updated_at": now})

	info := BusinessInfo{}
	if businessID != 0 && s.hooks.Business != nil {
		info, _ = s.hooks.Business(ctx, businessID)
	}

	switch {
	case action == ActionStopReminders || action == ActionStopOffers:
		kindOpt := OptoutReminders
		if action == ActionStopOffers {
			kindOpt = OptoutOffers
		}
		s.db.WithContext(ctx).Save(&Optout{BusinessID: businessID, Phone: in.From, Kind: kindOpt, CreatedAt: now})
		what := "reminders"
		if kindOpt == OptoutOffers {
			what = "offers"
		}
		s.sendSessionText(ctx, num, token, businessID, shopID, in.From, fmt.Sprintf("Done. You will not get %s from %s any more.", what, orName(info.Name)), "optout")
	case businessID == 0 && num.Mode == ModeShared:
		s.askWhichBusiness(ctx, num, token, in.From, &contact)
	case businessID != 0 && kind != "button" && (contact.LastAutoReplyAt == nil || now.Sub(*contact.LastAutoReplyAt) > 6*time.Hour):
		msg := fmt.Sprintf("Thank you. %s has received your message and will get back to you.", orName(info.Name))
		if strings.TrimSpace(info.Phone) != "" {
			msg += " For anything urgent, call " + strings.TrimSpace(info.Phone) + "."
		}
		s.sendSessionText(ctx, num, token, businessID, shopID, in.From, msg, "auto_reply")
		contact.LastAutoReplyAt = &now
	}
	s.db.WithContext(ctx).Save(&contact)
	s.wake()

	if businessID != 0 && s.hooks.OnInbound != nil && kind != "button" {
		s.hooks.OnInbound(ctx, Inbound{BusinessID: businessID, ShopID: shopID, Phone: in.From, Name: contact.Name, Text: text})
	}
}

func orName(n string) string {
	if n == "" {
		return "The business"
	}
	return n
}

// route finds the business a customer message is for: the message it quotes, the button it taps, the only business
// that messaged them in 30 days, or (0) none yet. An own number belongs to one business.
func (s *Service) route(ctx context.Context, num Number, in inboundMsg, payload string) (uint, uint, string) {
	if num.Mode == ModeOwn && num.BusinessID != 0 {
		_, _, action := parsePayload(payload)
		return num.BusinessID, num.ShopID, action
	}
	if biz, shop, action := parsePayload(payload); biz != 0 {
		if shop == 0 {
			shop = s.lastShop(ctx, num.PhoneNumberID, in.From, biz)
		}
		return biz, shop, action
	}
	if in.Context != nil {
		var q Message
		s.db.WithContext(ctx).Where("wamid = ?", in.Context.ID).Limit(1).Find(&q)
		if q.BusinessID != 0 {
			return q.BusinessID, q.ShopID, ""
		}
	}
	type hit struct {
		BusinessID uint
		ShopID     uint
	}
	var hits []hit
	s.db.WithContext(ctx).Model(&Message{}).Select("business_id, max(shop_id) AS shop_id").
		Where("phone_number_id = ? AND phone = ? AND direction = 'out' AND business_id <> 0 AND created_at > ?", num.PhoneNumberID, in.From, time.Now().Add(-30*24*time.Hour)).
		Group("business_id").Scan(&hits)
	if len(hits) == 1 {
		return hits[0].BusinessID, hits[0].ShopID, ""
	}
	return 0, 0, ""
}

// parsePayload reads "biz:<id>:<action>" (template buttons) or "pick:<id>" (the "which business?" answer).
func parsePayload(p string) (uint, uint, string) {
	parts := strings.Split(p, ":")
	switch {
	case len(parts) >= 2 && parts[0] == "biz":
		id, _ := strconv.Atoi(parts[1])
		action := ""
		if len(parts) >= 3 {
			action = parts[2]
		}
		return uint(id), 0, action
	case len(parts) == 2 && parts[0] == "pick":
		id, _ := strconv.Atoi(parts[1])
		return uint(id), 0, ""
	}
	return 0, 0, ""
}

func (s *Service) lastShop(ctx context.Context, phoneID, phone string, biz uint) uint {
	var shop uint
	s.db.WithContext(ctx).Model(&Message{}).Select("shop_id").
		Where("phone_number_id = ? AND phone = ? AND business_id = ? AND direction = 'out'", phoneID, phone, biz).
		Order("id DESC").Limit(1).Scan(&shop)
	return shop
}

// askWhichBusiness asks, free inside the session, which business an unquoted reply is about.
func (s *Service) askWhichBusiness(ctx context.Context, num Number, token, phone string, c *Contact) {
	var ids []uint
	s.db.WithContext(ctx).Model(&Message{}).Distinct("business_id").
		Where("phone_number_id = ? AND phone = ? AND direction = 'out' AND business_id <> 0 AND created_at > ?", num.PhoneNumberID, phone, time.Now().Add(-30*24*time.Hour)).
		Limit(10).Pluck("business_id", &ids)
	if len(ids) < 2 || c.PendingPick {
		return // no business has written to them (nothing to ask), or the question is already open
	}
	rows := []any{}
	for _, id := range ids {
		title := fmt.Sprintf("Business %d", id)
		if s.hooks.Business != nil {
			if bi, err := s.hooks.Business(ctx, id); err == nil && bi.Name != "" {
				title = bi.Name
			}
		}
		rows = append(rows, map[string]any{"id": fmt.Sprintf("pick:%d", id), "title": truncate(title, 24)})
	}
	payload := map[string]any{
		"recipient_type": "individual", "to": phone, "type": "interactive",
		"interactive": map[string]any{
			"type":   "list",
			"body":   map[string]any{"text": "Which business is your message for?"},
			"action": map[string]any{"button": "Choose", "sections": []any{map[string]any{"title": "Businesses", "rows": rows}}},
		},
	}
	s.sendSession(ctx, num, token, 0, 0, phone, "which_business", "Which business is your message for?", payload, "interactive")
	c.PendingPick = true
}

// refreshOwnTemplatesReady marks an own number ready once its account has the general update approved.
func (s *Service) refreshOwnTemplatesReady(ctx context.Context, waba string) {
	if waba == "" || waba == s.cfg.WABAID {
		return
	}
	ready := s.approved(waba, EventGeneralUpdate)
	s.db.WithContext(ctx).Model(&Number{}).Where("waba_id = ? AND mode = ?", waba, ModeOwn).
		Updates(map[string]any{"templates_ready": ready, "updated_at": time.Now()})
}
