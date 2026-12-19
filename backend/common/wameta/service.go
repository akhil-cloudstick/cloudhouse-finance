package wameta

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"regexp"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// BusinessInfo is what the product tells the core about a business.
type BusinessInfo struct {
	Name    string
	Phone   string // the business's contact number, quoted in auto-replies
	Country string // IN or AE, for local numbers without a country code
}

// Inbound is a customer message routed to a business, for the product's staff alert.
type Inbound struct {
	BusinessID uint
	ShopID     uint
	Phone      string
	Name       string
	Text       string
}

// Hooks are the product's side of the core.
type Hooks struct {
	Business  func(ctx context.Context, businessID uint) (BusinessInfo, error)
	OnInbound func(ctx context.Context, in Inbound)
	Encrypt   func(plain string) (string, error)
	Decrypt   func(sealed string) (string, error)
}

// Service is one product's WhatsApp sender.
type Service struct {
	cfg   Config
	db    *gorm.DB
	api   *client
	hooks Hooks
	defs  map[string]TemplateDef
	kick  chan struct{}

	tplMu    sync.Mutex
	tplCache map[string]tplState
	ratesMu  sync.Mutex
	rates    *Rates
	ratesAt  time.Time
}

// New builds the service. defs are the product's templates; they must include general_update, opener and otp.
func New(cfg Config, db *gorm.DB, hooks Hooks, defs []TemplateDef) *Service {
	m := map[string]TemplateDef{}
	for _, d := range defs {
		m[d.Event] = d
	}
	return &Service{cfg: cfg, db: db, api: newClient(cfg.Version), hooks: hooks, defs: m, kick: make(chan struct{}, 1), tplCache: map[string]tplState{}}
}

// Config is the product's Meta app.
func (s *Service) Config() Config { return s.cfg }

// SendOn is true when the product sends through Meta.
func (s *Service) SendOn() bool { return s.cfg.SendOn && s.cfg.Ready() }

// Outgoing is one message a product wants to send.
type Outgoing struct {
	BusinessID uint
	ShopID     uint
	Phone      string
	// Event picks the template used outside the 24-hour session ("" = the general update).
	Event string
	// Text is the whole message, sent as it is while the customer's session is open.
	Text string
	// Vars fill the template ("name", "text", "loan", "code"…).
	Vars        map[string]string
	Priority    int // 1 OTP/receipt … 4 marketing; 0 = the template's own
	RelatedType string
	RelatedID   uint
	ChargeTo    string // ChargePlatform for our own messages to a business
}

// Event is what a call site knows about the message it sends, carried on the context to a product sender that
// only takes (phone, text).
type Event struct {
	Key         string
	Vars        map[string]string
	RelatedType string
	RelatedID   uint
	CustomerID  uint
	ChargeTo    string
	Priority    int
}

type eventKey struct{}

// WithEvent attaches the event to a send.
func WithEvent(ctx context.Context, e Event) context.Context {
	return context.WithValue(ctx, eventKey{}, e)
}

// EventFrom reads it back.
func EventFrom(ctx context.Context) (Event, bool) {
	e, ok := ctx.Value(eventKey{}).(Event)
	return e, ok
}

var nonDigits = regexp.MustCompile(`\D`)

// NormalizePhone gives WhatsApp's digits-only number: a local number gets the country code (IN 91 for 10 digits,
// AE 971 for 9).
func NormalizePhone(raw, country string) (string, error) {
	d := strings.TrimLeft(nonDigits.ReplaceAllString(raw, ""), "0")
	// A local number has no country code: an Indian mobile is 10 digits from 6-9, a UAE mobile 9 digits from 5 (after
	// its leading 0). Shops in either country serve customers from both, so the number's own shape decides first.
	switch {
	case len(d) == 10 && d[0] >= '6' && d[0] <= '9':
		d = "91" + d
	case len(d) == 9 && d[0] == '5':
		d = "971" + d
	case strings.EqualFold(country, "AE") && len(d) == 9:
		d = "971" + d
	case !strings.EqualFold(country, "AE") && len(d) == 10:
		d = "91" + d
	}
	if len(d) < 8 || len(d) > 15 {
		return "", errors.New("Enter the WhatsApp number with its country code")
	}
	return d, nil
}

// ErrNotReady: the product has no Meta app configured.
var ErrNotReady = errors.New("WhatsApp is not set up for this product")

// Enqueue saves the message and wakes the sender. It never sends inline, so a slow Meta never slows a request.
func (s *Service) Enqueue(ctx context.Context, o Outgoing) (*Message, error) {
	if !s.cfg.Ready() {
		return nil, ErrNotReady
	}
	info := BusinessInfo{Country: "IN"}
	if s.hooks.Business != nil && o.BusinessID != 0 {
		if bi, err := s.hooks.Business(ctx, o.BusinessID); err == nil {
			info = bi
		}
	}
	phone, err := NormalizePhone(o.Phone, info.Country)
	if err != nil {
		return nil, err
	}
	d, ok := s.defs[o.Event]
	if !ok {
		o.Event = EventGeneralUpdate
		d = s.defs[EventGeneralUpdate]
	}
	if o.Priority == 0 {
		o.Priority = d.Priority
	}
	if o.Priority == 0 {
		o.Priority = 2
	}
	if o.ChargeTo == "" {
		o.ChargeTo = ChargeBusiness
	}
	if o.Vars == nil {
		o.Vars = map[string]string{}
	}
	if _, ok := o.Vars["text"]; !ok {
		o.Vars["text"] = o.Text
	}
	// Inside the customer's free 24 hours the message goes as plain text: the page link goes in it too.
	if d.Link != nil {
		if url := s.LinkURLFor(o.Vars[d.Link.Var]); url != "" && o.Vars[d.Link.Var] != "" && !strings.Contains(o.Text, url) {
			o.Text = strings.TrimRight(o.Text, "\n") + "\n\n" + d.Link.Text + ": " + url
		}
	}
	num := s.numberFor(ctx, o.BusinessID, o.ShopID)
	vars, _ := json.Marshal(o.Vars)
	m := &Message{
		BusinessID: o.BusinessID, ShopID: o.ShopID, PhoneNumberID: num.PhoneNumberID, NumberMode: num.Mode,
		Phone: phone, Direction: "out", Event: o.Event, Body: o.Text, Vars: string(vars),
		RelatedType: o.RelatedType, RelatedID: o.RelatedID, Status: StatusQueued, Priority: o.Priority,
		NextAttemptAt: time.Now(), ChargeTo: o.ChargeTo,
	}
	if d.Optout != "" && o.BusinessID != 0 {
		var n int64
		s.db.WithContext(ctx).Model(&Optout{}).Where("business_id = ? AND phone = ? AND kind = ?", o.BusinessID, phone, d.Optout).Count(&n)
		if n > 0 {
			m.Status, m.Error = StatusSkipped, "The customer stopped these messages"
		}
	}
	if err := s.db.WithContext(ctx).Create(m).Error; err != nil {
		return nil, err
	}
	if m.Status == StatusQueued {
		s.wake()
	}
	return m, nil
}

func (s *Service) wake() {
	select {
	case s.kick <- struct{}{}:
	default:
	}
}

// numberFor is the business's own connected number with its templates approved, else the shared number.
func (s *Service) numberFor(ctx context.Context, businessID, shopID uint) Number {
	if businessID != 0 {
		var own []Number
		s.db.WithContext(ctx).Where("business_id = ? AND mode = ? AND status = ? AND templates_ready", businessID, ModeOwn, "connected").
			Order("shop_id DESC").Find(&own)
		for _, n := range own {
			if n.ShopID == shopID || n.ShopID == 0 {
				return n
			}
		}
	}
	return Number{PhoneNumberID: s.cfg.SharedPhoneID, Mode: ModeShared, WABAID: s.cfg.WABAID}
}

// numberByPhoneID loads a number and the token that sends from it.
func (s *Service) numberByPhoneID(ctx context.Context, phoneID string) (Number, string) {
	var n Number
	s.db.WithContext(ctx).Where("phone_number_id = ?", phoneID).Limit(1).Find(&n)
	if n.Mode == ModeOwn && n.TokenEnc != "" && s.hooks.Decrypt != nil {
		if tok, err := s.hooks.Decrypt(n.TokenEnc); err == nil {
			return n, tok
		}
	}
	if n.PhoneNumberID == "" {
		n = Number{PhoneNumberID: phoneID, Mode: ModeShared, WABAID: s.cfg.WABAID}
	}
	if n.WABAID == "" {
		n.WABAID = s.cfg.WABAID
	}
	return n, s.cfg.Token
}

// Start runs the sender and the daily upkeep until ctx ends.
func (s *Service) Start(ctx context.Context) {
	if !s.cfg.Ready() {
		return
	}
	go func() {
		s.upkeep(ctx)
		t := time.NewTicker(6 * time.Hour)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				s.upkeep(ctx)
			}
		}
	}()
	go func() {
		t := time.NewTicker(3 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			case <-s.kick:
			}
			s.runBatch(ctx)
		}
	}()
}

// upkeep refreshes the shared number's limit and quality, and the template approvals.
func (s *Service) upkeep(ctx context.Context) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("wameta: upkeep panicked: %v", r)
		}
	}()
	if info, err := s.api.phoneInfo(ctx, s.cfg.Token, s.cfg.SharedPhoneID); err != nil {
		log.Printf("wameta: reading the shared number: %v", err)
	} else {
		s.saveNumberInfo(ctx, Number{PhoneNumberID: s.cfg.SharedPhoneID, Mode: ModeShared, WABAID: s.cfg.WABAID}, info)
	}
	if err := s.SyncTemplates(ctx, s.cfg.WABAID, s.cfg.Token); err != nil {
		log.Printf("wameta: syncing templates: %v", err)
	}
	// A sender that died mid-send leaves rows in "sending"; put them back.
	s.db.WithContext(ctx).Model(&Message{}).Where("status = ? AND updated_at < ?", StatusSending, time.Now().Add(-5*time.Minute)).
		Updates(map[string]any{"status": StatusQueued, "updated_at": time.Now()})
}

func (s *Service) saveNumberInfo(ctx context.Context, n Number, info phoneInfo) {
	n.DisplayPhone, n.DisplayName, n.Quality, n.Tier, n.NameStatus = info.DisplayPhone, info.VerifiedName, info.Quality, info.Tier, info.NameStatus
	n.UpdatedAt = time.Now()
	if n.Status == "" {
		n.Status = "connected"
	}
	s.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "phone_number_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"display_phone", "display_name", "quality", "tier", "name_status", "updated_at"}),
	}).Create(&n)
}

// runBatch sends what is due, best first.
func (s *Service) runBatch(ctx context.Context) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("wameta: sender panicked: %v", r)
		}
	}()
	s.db.WithContext(ctx).Model(&Message{}).Where("status = ? AND updated_at < ?", StatusSending, time.Now().Add(-5*time.Minute)).
		Updates(map[string]any{"status": StatusQueued, "updated_at": time.Now()})
	for i := 0; i < 100; i++ {
		m, ok := s.claim(ctx)
		if !ok {
			return
		}
		s.process(ctx, m)
	}
}

// claim takes the next due message, so two servers never send the same one.
func (s *Service) claim(ctx context.Context) (*Message, bool) {
	var m Message
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).
			Where("status = ? AND direction = ? AND next_attempt_at <= ?", StatusQueued, "out", time.Now()).
			Order("priority, id").Limit(1).Find(&m).Error; err != nil {
			return err
		}
		if m.ID == 0 {
			return nil
		}
		m.Attempts++
		return tx.Model(&Message{}).Where("id = ?", m.ID).
			Updates(map[string]any{"status": StatusSending, "attempts": m.Attempts, "updated_at": time.Now()}).Error
	})
	return &m, err == nil && m.ID != 0
}

// limitFor is how many customers a number may start conversations with in 24 hours.
func limitFor(tier string) int {
	switch strings.ToUpper(tier) {
	case "TIER_1K":
		return 1000
	case "TIER_2K":
		return 2000
	case "TIER_10K":
		return 10000
	case "TIER_100K":
		return 100000
	case "TIER_UNLIMITED":
		return 1 << 30
	}
	return 250
}

func (s *Service) requeue(ctx context.Context, m *Message, after time.Duration, why string) {
	s.db.WithContext(ctx).Model(&Message{}).Where("id = ?", m.ID).Updates(map[string]any{
		"status": StatusQueued, "next_attempt_at": time.Now().Add(after), "error": truncate(why, 500), "updated_at": time.Now(),
	})
}

func (s *Service) fail(ctx context.Context, m *Message, why string) {
	s.db.WithContext(ctx).Model(&Message{}).Where("id = ?", m.ID).Updates(map[string]any{
		"status": StatusFailed, "error": truncate(why, 500), "updated_at": time.Now(),
	})
}

func (s *Service) markSent(ctx context.Context, m *Message, wamid, kind, template, body string) {
	now := time.Now()
	up := map[string]any{"status": StatusSent, "wamid": wamid, "kind": kind, "template": template, "sent_at": now, "updated_at": now, "error": ""}
	if body != "" {
		up["body"] = body
	}
	s.db.WithContext(ctx).Model(&Message{}).Where("id = ?", m.ID).Updates(up)
}

// sessionOpen: the customer wrote to this number in the last 24 hours, so free text may go.
func (s *Service) sessionOpen(ctx context.Context, phoneID, phone string) bool {
	var c Contact
	s.db.WithContext(ctx).Where("phone_number_id = ? AND phone = ?", phoneID, phone).Limit(1).Find(&c)
	return c.LastInboundAt != nil && time.Since(*c.LastInboundAt) < 24*time.Hour-2*time.Minute
}

// SessionOpenUntil is when the customer's free session with the business's number ends (nil = closed).
func (s *Service) SessionOpenUntil(ctx context.Context, businessID, shopID uint, rawPhone string) (*time.Time, error) {
	info := BusinessInfo{Country: "IN"}
	if s.hooks.Business != nil {
		if bi, err := s.hooks.Business(ctx, businessID); err == nil {
			info = bi
		}
	}
	phone, err := NormalizePhone(rawPhone, info.Country)
	if err != nil {
		return nil, err
	}
	num := s.numberFor(ctx, businessID, shopID)
	var c Contact
	s.db.WithContext(ctx).Where("phone_number_id = ? AND phone = ?", num.PhoneNumberID, phone).Limit(1).Find(&c)
	if c.LastInboundAt == nil || time.Since(*c.LastInboundAt) >= 24*time.Hour {
		return nil, nil
	}
	until := c.LastInboundAt.Add(24 * time.Hour)
	return &until, nil
}

// process sends one claimed message the right way: free text in the session, else its template, else the general
// update, else an opener that holds the message until the customer replies. Nothing is dropped.
func (s *Service) process(ctx context.Context, m *Message) {
	num, token := s.numberByPhoneID(ctx, m.PhoneNumberID)
	vars := map[string]string{}
	_ = json.Unmarshal([]byte(m.Vars), &vars)
	info := BusinessInfo{}
	if s.hooks.Business != nil && m.BusinessID != 0 {
		info, _ = s.hooks.Business(ctx, m.BusinessID)
	}
	if from := strings.TrimSpace(vars["from"]); from != "" {
		info.Name = from // the shop or brand the customer knows, when it differs from the business name
	}
	if info.Name == "" {
		info.Name = "CloudHouse"
	}

	if m.Body != "" && s.sessionOpen(ctx, num.PhoneNumberID, m.Phone) {
		body := m.Body
		if m.NumberMode == ModeShared && info.Name != "" && !strings.Contains(body, info.Name) {
			body = "*" + info.Name + "*\n" + body
		}
		wamid, err := s.api.sendMessage(ctx, token, num.PhoneNumberID, map[string]any{
			"recipient_type": "individual", "to": m.Phone, "type": "text",
			"text": map[string]any{"preview_url": true, "body": truncate(body, 4000)},
		})
		if err == nil {
			s.markSent(ctx, m, wamid, "text", "", "")
			return
		}
		var ae *APIError
		if errors.As(err, &ae) && ae.Code == codeReEngagement {
			// Our record said open, Meta says closed: forget the session and send a template now.
			s.db.WithContext(ctx).Model(&Contact{}).Where("phone_number_id = ? AND phone = ?", num.PhoneNumberID, m.Phone).Update("last_inbound_at", nil)
		} else {
			s.handleError(ctx, m, err)
			return
		}
	}

	// Outside the session: a template. Pick the event's, else the general update, else the opener (and hold).
	d, ok := s.defs[m.Event]
	hold := false
	if !ok || !s.approved(num.WABAID, d.Event) {
		d, ok = s.defs[EventGeneralUpdate]
		if !ok || !s.approved(num.WABAID, EventGeneralUpdate) || m.Body == "" {
			d, ok = s.defs[EventOpener]
			hold = true
			if !ok || !s.approved(num.WABAID, EventOpener) {
				s.requeue(ctx, m, 15*time.Minute, "Waiting for Meta to approve the message templates")
				return
			}
		}
	}
	if vars["name"] == "" {
		vars["name"] = "Customer"
	}

	if wait, why := s.overLimit(ctx, num, m); wait {
		s.requeue(ctx, m, 10*time.Minute, why)
		return
	}

	wamid, err := s.api.sendMessage(ctx, token, num.PhoneNumberID, map[string]any{
		"recipient_type": "individual", "to": m.Phone, "type": "template",
		"template": s.templatePayload(d, m.BusinessID, info.Name, vars),
	})
	if err != nil {
		s.handleError(ctx, m, err)
		return
	}
	if !hold {
		s.markSent(ctx, m, wamid, "template", s.templateName(d.Event), "")
		return
	}
	// The opener went out under its own row; the real message waits for the reply.
	opener := &Message{
		BusinessID: m.BusinessID, ShopID: m.ShopID, PhoneNumberID: num.PhoneNumberID, NumberMode: num.Mode, Phone: m.Phone,
		Direction: "out", Kind: "template", Event: EventOpener, Template: s.templateName(EventOpener), Wamid: &wamid,
		Status: StatusSent, Priority: m.Priority, NextAttemptAt: time.Now(), ChargeTo: m.ChargeTo, ReplyToID: &m.ID,
		RelatedType: m.RelatedType, RelatedID: m.RelatedID,
	}
	now := time.Now()
	opener.SentAt = &now
	s.db.WithContext(ctx).Create(opener)
	s.db.WithContext(ctx).Model(&Message{}).Where("id = ?", m.ID).Updates(map[string]any{
		"status": StatusHeld, "error": "Waiting for the customer to reply to the opener", "updated_at": now,
	})
}

// overLimit keeps a new conversation queued when the number has reached its daily limit, or when one business has
// used more than its fair share of the shared number (receipts and codes are never held back by the share).
func (s *Service) overLimit(ctx context.Context, num Number, m *Message) (bool, string) {
	since := time.Now().Add(-24 * time.Hour)
	var already int64
	s.db.WithContext(ctx).Model(&Message{}).
		Where("phone_number_id = ? AND phone = ? AND direction = 'out' AND kind = 'template' AND sent_at > ?", num.PhoneNumberID, m.Phone, since).
		Count(&already)
	if already > 0 {
		return false, "" // this customer is already counted today
	}
	var tier string
	s.db.WithContext(ctx).Model(&Number{}).Where("phone_number_id = ?", num.PhoneNumberID).Select("tier").Limit(1).Scan(&tier)
	limit := limitFor(tier)
	var used int64
	s.db.WithContext(ctx).Model(&Message{}).
		Where("phone_number_id = ? AND direction = 'out' AND kind = 'template' AND sent_at > ?", num.PhoneNumberID, since).
		Distinct("phone").Count(&used)
	if int(used) >= limit {
		return true, fmt.Sprintf("Daily limit of %d customers reached; queued for when it frees up", limit)
	}
	if num.Mode != ModeShared || m.Priority <= 1 || int(used) < limit*8/10 {
		return false, ""
	}
	var active int64
	s.db.WithContext(ctx).Model(&Message{}).
		Where("phone_number_id = ? AND direction = 'out' AND kind = 'template' AND sent_at > ?", num.PhoneNumberID, since).
		Distinct("business_id").Count(&active)
	if active < 1 {
		active = 1
	}
	share := limit / int(active)
	if share < 20 {
		share = 20
	}
	var mine int64
	s.db.WithContext(ctx).Model(&Message{}).
		Where("phone_number_id = ? AND business_id = ? AND direction = 'out' AND kind = 'template' AND sent_at > ?", num.PhoneNumberID, m.BusinessID, since).
		Distinct("phone").Count(&mine)
	if int(mine) >= share {
		return true, "Fair daily share of the shared number used; queued"
	}
	return false, ""
}

func (s *Service) handleError(ctx context.Context, m *Message, err error) {
	var ae *APIError
	if errors.As(err, &ae) && ae.Code == codeUndeliverable {
		s.fail(ctx, m, "This number is not on WhatsApp")
		return
	}
	if transient(err) && m.Attempts < 8 {
		backoff := time.Duration(1<<m.Attempts) * time.Minute
		if backoff > time.Hour {
			backoff = time.Hour
		}
		s.requeue(ctx, m, backoff, err.Error())
		return
	}
	s.fail(ctx, m, err.Error())
}

// sendSessionText sends free text inside an open session at once (replies to the customer) and records it.
func (s *Service) sendSessionText(ctx context.Context, num Number, token string, businessID, shopID uint, phone, text, event string) {
	s.sendSession(ctx, num, token, businessID, shopID, phone, event, text, map[string]any{
		"recipient_type": "individual", "to": phone, "type": "text", "text": map[string]any{"body": truncate(text, 4000)},
	}, "text")
}

func (s *Service) sendSession(ctx context.Context, num Number, token string, businessID, shopID uint, phone, event, body string, payload map[string]any, kind string) {
	m := &Message{
		BusinessID: businessID, ShopID: shopID, PhoneNumberID: num.PhoneNumberID, NumberMode: num.Mode, Phone: phone,
		Direction: "out", Kind: kind, Event: event, Body: body, Status: StatusSending, Priority: 1, NextAttemptAt: time.Now(),
		ChargeTo: ChargeBusiness, Attempts: 1,
	}
	if num.Mode == "" {
		m.NumberMode = ModeShared
	}
	s.db.WithContext(ctx).Create(m)
	wamid, err := s.api.sendMessage(ctx, token, num.PhoneNumberID, payload)
	if err != nil {
		s.fail(ctx, m, err.Error())
		return
	}
	s.markSent(ctx, m, wamid, kind, "", "")
}
