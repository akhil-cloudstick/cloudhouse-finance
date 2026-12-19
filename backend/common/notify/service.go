package notify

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

// Business is what the product tells the core about a business. Customers only ever see these values.
type Business struct {
	Name    string
	Code    string // the subdomain label, and the local part of the email address
	Phone   string
	Email   string // reply-to
	Address string
	Color   string // brand colour (#rrggbb) for the email header
	Country string // IN or AE, for local phone numbers
	// OwnSMTP: the business's own mail account (POS shops that saved one); nil = MSG91.
	OwnSMTP *SMTP
}

// EventDef is one message a product sends.
type EventDef struct {
	Event string
	Group string
	// Label is how super admin sees it in the SMS template list.
	Label string
	// SMSText is the DLT text with MSG91 variables (##name##); super admin can change it with the template id.
	SMSText string
	// TemplateID is the MSG91 template used until super admin saves another one.
	TemplateID string
}

// Row is one line of the email's details table.
type Row struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

// Link is the page a message points to. A customer link is a secure token page; a staff link (AppURL) is the
// app's own address, which asks for sign-in.
type Link struct {
	Kind     string        // product's page kind, e.g. "receipt", "statement", "bill"
	RecordID uint          // what it opens
	ShopID   uint          // POS shop / Gold branch, kept with the token
	TTL      time.Duration // 0 = the kind's default
	Text     string        // button text ("View receipt")
	AppURL   string        // staff alerts: the app page; no token is made
}

// Notice is one message the product wants delivered.
type Notice struct {
	BusinessID uint
	ShopID     uint
	Event      string
	// Group overrides the event's group (rarely needed).
	Group string
	Name  string
	Phone string
	Email string
	// Text is the whole message, as WhatsApp sends it.
	Text string
	// Vars fill the SMS template (the EventDef's SMSVars); "biz" is filled in by the core.
	Vars map[string]string
	// Email content: subject, heading, an intro line, a details table. Empty fields fall back to Text.
	Subject string
	Heading string
	Intro   string
	Rows    []Row
	Link    *Link
	// Staff alerts are not invoiced as customer messages but still counted.
	Audience    string // "customer" (default) or "staff"
	RelatedType string
	RelatedID   uint
	ChargeTo    string // "business" (default) or "platform"
	// Only, when set, limits the send to these channels (a staff member pressing "Send by SMS").
	Only []string
	// NowOnly skips a channel that cannot deliver right now instead of queueing it (sign-in codes: a code that
	// arrives an hour later is useless; the product then falls back to another way).
	NowOnly bool
}

// Usable says whether a channel can deliver an event right now (set up, switched on, template approved).
func (s *Service) Usable(ctx context.Context, channel, event string, businessID uint) bool {
	switch channel {
	case WhatsApp:
		return s.hooks.WhatsApp != nil
	case SMS:
		return s.cfg.SendOn && s.cfg.SMSReady() && s.smsTemplate(ctx, event).TemplateID != ""
	case Email:
		if !s.cfg.SendOn {
			return false
		}
		b := s.BusinessInfo(ctx, businessID)
		return (b.OwnSMTP != nil && b.OwnSMTP.Host != "") || s.cfg.EmailReady()
	}
	return false
}

// Hooks are the product's side of the core.
type Hooks struct {
	Business func(ctx context.Context, businessID uint) (Business, error)
	// WhatsApp sends one notice through the product's existing WhatsApp sender (Meta queue or QR session).
	WhatsApp func(ctx context.Context, n Notice, linkURL string) error
	// Page renders a secure link's page: the title and the HTML body (no scripts).
	Page func(ctx context.Context, businessID uint, kind string, shopID, recordID uint) (title, body string, err error)
}

// Service is one product's notification sender.
type Service struct {
	cfg    Config
	db     *gorm.DB
	hooks  Hooks
	events map[string]EventDef
	groups []Group
	kick   chan struct{}
	limit  *rateLimiter

	bizMu    sync.Mutex
	bizCache map[uint]cachedBusiness
}

type cachedBusiness struct {
	b  Business
	at time.Time
}

// New builds the service.
func New(cfg Config, db *gorm.DB, hooks Hooks, groups []Group, events []EventDef) *Service {
	m := map[string]EventDef{}
	for _, e := range events {
		m[e.Event] = e
	}
	return &Service{cfg: cfg, db: db, hooks: hooks, events: m, groups: groups, kick: make(chan struct{}, 1),
		limit: newRateLimiter(30, time.Minute), bizCache: map[uint]cachedBusiness{}}
}

// Config is the product's MSG91 set-up.
func (s *Service) Config() Config { return s.cfg }

// Groups are the product's message groups.
func (s *Service) Groups() []Group { return s.groups }

// Message statuses.
const (
	StatusQueued  = "queued"
	StatusSending = "sending"
	StatusSent    = "sent"
	StatusFailed  = "failed"
	StatusSkipped = "skipped"
)

// Message is one SMS or email (WhatsApp keeps its own log in wa_messages, or the product's communication log).
type Message struct {
	ID            uint       `json:"id" gorm:"primaryKey"`
	BusinessID    uint       `json:"business_id"`
	ShopID        uint       `json:"shop_id"`
	Channel       string     `json:"channel"`
	Event         string     `json:"event"`
	Grp           string     `json:"group" gorm:"column:grp"`
	Audience      string     `json:"audience"`
	Recipient     string     `json:"recipient"`
	RecipientName string     `json:"recipient_name"`
	Subject       string     `json:"subject"`
	Body          string     `json:"body"`
	HTML          string     `json:"-" gorm:"column:html"`
	Vars          string     `json:"-"`
	Template      string     `json:"template"`
	Parts         int        `json:"parts"`
	Status        string     `json:"status"`
	Attempts      int        `json:"attempts"`
	NextAttemptAt time.Time  `json:"-"`
	Error         string     `json:"error"`
	ProviderID    string     `json:"provider_id"`
	Cost          float64    `json:"cost"`
	ChargeTo      string     `json:"charge_to"`
	RelatedType   string     `json:"related_type"`
	RelatedID     uint       `json:"related_id"`
	CreatedAt     time.Time  `json:"created_at"`
	SentAt        *time.Time `json:"sent_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
}

func (Message) TableName() string { return "notify_messages" }

// Result says what happened per channel.
type Result struct {
	Channel string `json:"channel"`
	Status  string `json:"status"`
	Detail  string `json:"detail,omitempty"`
}

// BusinessInfo is the cached business (5 minutes).
func (s *Service) BusinessInfo(ctx context.Context, id uint) Business {
	s.bizMu.Lock()
	c, ok := s.bizCache[id]
	s.bizMu.Unlock()
	if ok && time.Since(c.at) < 5*time.Minute {
		return c.b
	}
	b := Business{Country: "IN"}
	if s.hooks.Business != nil && id != 0 {
		if got, err := s.hooks.Business(ctx, id); err == nil {
			b = got
		}
	}
	if b.Country == "" {
		b.Country = "IN"
	}
	s.bizMu.Lock()
	s.bizCache[id] = cachedBusiness{b: b, at: time.Now()}
	s.bizMu.Unlock()
	return b
}

// Send delivers a notice on the business's channels for its group. SMS and email are queued (never sent inline);
// WhatsApp goes to the product's own sender. A channel that cannot be used (no phone, no email) is skipped and the
// others still go. It never returns an error for one channel failing.
func (s *Service) Send(ctx context.Context, n Notice) []Result {
	// Often called after the request has answered: keep its values, drop its cancel.
	ctx = context.WithoutCancel(ctx)
	def := s.events[n.Event]
	group := n.Group
	if group == "" {
		group = def.Group
	}
	if group == "" {
		group = GroupUpdate
	}
	if n.Audience == "" {
		n.Audience = "customer"
	}
	if n.ChargeTo == "" {
		n.ChargeTo = "business"
	}
	channels := s.ChannelsFor(ctx, n.BusinessID, group)
	if len(n.Only) > 0 {
		keep := []string{}
		for _, c := range channels {
			if contains(n.Only, c) {
				keep = append(keep, c)
			}
		}
		channels = keep
	}
	biz := s.BusinessInfo(ctx, n.BusinessID)
	linkURL := ""
	if n.Link != nil {
		if n.Link.AppURL != "" {
			linkURL = n.Link.AppURL
		} else if n.Link.RecordID != 0 {
			if u, err := s.NewLink(ctx, n.BusinessID, n.Link.ShopID, n.Link.Kind, n.Link.RecordID, n.Link.TTL); err == nil {
				linkURL = u
			} else {
				log.Printf("notify: link for %s %d: %v", n.Link.Kind, n.Link.RecordID, err)
			}
		}
	}
	var out []Result
	for _, ch := range channels {
		if n.NowOnly && !s.Usable(ctx, ch, n.Event, n.BusinessID) {
			out = append(out, Result{ch, StatusSkipped, "Not set up yet"})
			continue
		}
		switch ch {
		case WhatsApp:
			if s.hooks.WhatsApp == nil || strings.TrimSpace(n.Phone) == "" {
				out = append(out, Result{WhatsApp, StatusSkipped, "No phone number"})
				continue
			}
			if err := s.hooks.WhatsApp(ctx, n, linkURL); err != nil {
				out = append(out, Result{WhatsApp, StatusFailed, err.Error()})
			} else {
				out = append(out, Result{WhatsApp, StatusQueued, ""})
			}
		case SMS:
			out = append(out, s.queueSMS(ctx, n, group, biz, linkURL))
		case Email:
			out = append(out, s.queueEmail(ctx, n, group, biz, linkURL))
		}
	}
	return out
}

var nonDigits = regexp.MustCompile(`\D`)

// NormalizePhone gives the digits-only international number (IN 91 for a 10-digit mobile, AE 971 for 9).
func NormalizePhone(raw, country string) (string, error) {
	d := strings.TrimLeft(nonDigits.ReplaceAllString(raw, ""), "0")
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
		return "", errors.New("Phone number is not valid")
	}
	return d, nil
}

// cut trims a DLT variable to 30 characters at a word boundary.
func cut(v string, max int) string {
	v = strings.Join(strings.Fields(v), " ")
	r := []rune(v)
	if len(r) <= max {
		return v
	}
	s := string(r[:max])
	if i := strings.LastIndex(s, " "); i > max/2 {
		s = s[:i]
	}
	return strings.TrimRight(s, " ,.-")
}

func (s *Service) queueSMS(ctx context.Context, n Notice, group string, biz Business, linkURL string) Result {
	if strings.TrimSpace(n.Phone) == "" {
		return Result{SMS, StatusSkipped, "No phone number"}
	}
	phone, err := NormalizePhone(n.Phone, biz.Country)
	if err != nil {
		return Result{SMS, StatusSkipped, err.Error()}
	}
	vars := map[string]string{}
	for k, v := range n.Vars {
		vars[k] = v
	}
	vars["biz"] = biz.Name
	if vars["product"] == "" {
		vars["product"] = biz.Name // the existing DLT templates name the business ##product##
	}
	if vars["name"] == "" {
		vars["name"] = firstWord(n.Name, "Customer")
	}
	if linkURL != "" && vars["link"] == "" {
		vars["link"] = linkURL
	}
	for k, v := range vars {
		if k != "link" {
			vars[k] = cut(v, 30)
		}
	}
	tpl := s.smsTemplate(ctx, n.Event)
	body := renderSMS(tpl.Text, vars)
	if body == "" {
		body = n.Text
	}
	m := &Message{
		BusinessID: n.BusinessID, ShopID: n.ShopID, Channel: SMS, Event: n.Event, Grp: group, Audience: n.Audience,
		Recipient: phone, RecipientName: n.Name, Body: body, Template: tpl.TemplateID, Parts: SMSParts(body),
		Status: StatusQueued, NextAttemptAt: time.Now(), ChargeTo: n.ChargeTo, RelatedType: n.RelatedType, RelatedID: n.RelatedID,
	}
	if tpl.TemplateID == "" {
		m.Status, m.Error = StatusSkipped, "No approved SMS template for this message yet"
	}
	b, _ := json.Marshal(vars)
	m.Vars = string(b)
	if err := s.db.WithContext(context.WithoutCancel(ctx)).Create(m).Error; err != nil {
		return Result{SMS, StatusFailed, err.Error()}
	}
	s.wake()
	return Result{SMS, m.Status, m.Error}
}

func firstWord(name, fallback string) string {
	f := strings.Fields(name)
	if len(f) == 0 {
		return fallback
	}
	return f[0]
}

func (s *Service) queueEmail(ctx context.Context, n Notice, group string, biz Business, linkURL string) Result {
	to := strings.TrimSpace(n.Email)
	if to == "" || !strings.Contains(to, "@") {
		return Result{Email, StatusSkipped, "No email address"}
	}
	subject := n.Subject
	if subject == "" {
		subject = n.Heading
	}
	if subject == "" {
		subject = "A message from " + biz.Name
	}
	html, text := RenderEmail(biz, EmailContent{
		Heading: n.Heading, Greeting: greeting(n.Name), Intro: n.Intro, Text: n.Text, Rows: n.Rows,
		ButtonText: linkText(n.Link), ButtonURL: linkURL,
	})
	m := &Message{
		BusinessID: n.BusinessID, ShopID: n.ShopID, Channel: Email, Event: n.Event, Grp: group, Audience: n.Audience,
		Recipient: to, RecipientName: n.Name, Subject: subject, Body: text, HTML: html, Parts: 1,
		Status: StatusQueued, NextAttemptAt: time.Now(), ChargeTo: n.ChargeTo, RelatedType: n.RelatedType, RelatedID: n.RelatedID,
	}
	if err := s.db.WithContext(context.WithoutCancel(ctx)).Create(m).Error; err != nil {
		return Result{Email, StatusFailed, err.Error()}
	}
	s.wake()
	return Result{Email, StatusQueued, ""}
}

func greeting(name string) string {
	if strings.TrimSpace(name) == "" {
		return "Dear Customer,"
	}
	return "Dear " + strings.TrimSpace(name) + ","
}

func linkText(l *Link) string {
	if l == nil {
		return ""
	}
	if l.Text != "" {
		return l.Text
	}
	return "View details"
}

func (s *Service) wake() {
	select {
	case s.kick <- struct{}{}:
	default:
	}
}

// Start runs the sender until ctx ends.
func (s *Service) Start(ctx context.Context) {
	go func() {
		t := time.NewTicker(5 * time.Second)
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

func (s *Service) runBatch(ctx context.Context) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("notify: sender panicked: %v", r)
		}
	}()
	if !s.cfg.SendOn {
		return
	}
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

func (s *Service) claim(ctx context.Context) (*Message, bool) {
	var m Message
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).
			Where("status = ? AND next_attempt_at <= ?", StatusQueued, time.Now()).
			Order("id").Limit(1).Find(&m).Error; err != nil {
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

func (s *Service) process(ctx context.Context, m *Message) {
	var providerID string
	var err error
	switch m.Channel {
	case SMS:
		if !s.cfg.SMSReady() {
			s.requeue(ctx, m, 15*time.Minute, "SMS is not set up yet (MSG91 key missing)")
			return
		}
		vars := map[string]string{}
		_ = json.Unmarshal([]byte(m.Vars), &vars)
		if m.Template == "" {
			tpl := s.smsTemplate(ctx, m.Event)
			if tpl.TemplateID == "" {
				s.fail(ctx, m, "No approved SMS template for this message yet")
				return
			}
			m.Template, m.Body = tpl.TemplateID, renderSMS(tpl.Text, vars)
			m.Parts = SMSParts(m.Body)
			s.db.WithContext(ctx).Model(&Message{}).Where("id = ?", m.ID).Updates(map[string]any{"template": m.Template, "body": m.Body, "parts": m.Parts})
		}
		providerID, err = s.sendSMS(ctx, m.Template, m.Recipient, vars)
	case Email:
		biz := s.BusinessInfo(ctx, m.BusinessID)
		acct := s.mailAccount(biz)
		if acct.Host == "" || acct.FromEmail == "" {
			s.requeue(ctx, m, 15*time.Minute, "Email is not set up yet")
			return
		}
		err = acct.Send(MailMessage{To: m.Recipient, ToName: m.RecipientName, Subject: m.Subject, Text: m.Body, HTML: m.HTML, ReplyTo: biz.Email})
	default:
		s.fail(ctx, m, "Unknown channel")
		return
	}
	if err != nil {
		if transient(err) && m.Attempts < 6 {
			backoff := time.Duration(1<<m.Attempts) * time.Minute
			if backoff > time.Hour {
				backoff = time.Hour
			}
			s.requeue(ctx, m, backoff, err.Error())
			return
		}
		s.fail(ctx, m, err.Error())
		return
	}
	now := time.Now()
	cost := s.unitCost(ctx, m.Channel) * float64(max(m.Parts, 1))
	s.db.WithContext(ctx).Model(&Message{}).Where("id = ?", m.ID).Updates(map[string]any{
		"status": StatusSent, "sent_at": now, "updated_at": now, "error": "", "provider_id": providerID, "cost": cost,
	})
}

// mailAccount is the business's own mail account when it has one, else MSG91 under the business's name.
func (s *Service) mailAccount(b Business) SMTP {
	if b.OwnSMTP != nil && b.OwnSMTP.Host != "" {
		return *b.OwnSMTP
	}
	if !s.cfg.EmailReady() {
		return SMTP{}
	}
	local := strings.ToLower(nonAlnum.ReplaceAllString(b.Code, ""))
	if local == "" {
		local = "noreply"
	}
	return SMTP{Host: s.cfg.SMTPHost, Port: s.cfg.SMTPPort, User: s.cfg.SMTPUser, Password: s.cfg.SMTPPass,
		FromName: b.Name, FromEmail: local + "@" + s.cfg.MailDomain}
}

var nonAlnum = regexp.MustCompile(`[^A-Za-z0-9._-]`)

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

func truncate(v string, n int) string {
	r := []rune(v)
	if len(r) <= n {
		return v
	}
	return string(r[:n])
}

// permanentError is a refusal that retrying will not change (bad number, bad address, rejected template).
type permanentError struct{ msg string }

func (e permanentError) Error() string { return e.msg }

func transient(err error) bool {
	var p permanentError
	return !errors.As(err, &p)
}

// Retry puts a failed message back in the queue (super admin or the business, from the log).
func (s *Service) Retry(ctx context.Context, businessID, id uint) error {
	res := s.db.WithContext(ctx).Model(&Message{}).Where("id = ? AND business_id = ? AND status IN ?", id, businessID, []string{StatusFailed, StatusSkipped}).
		Updates(map[string]any{"status": StatusQueued, "next_attempt_at": time.Now(), "attempts": 0, "error": "", "updated_at": time.Now()})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return fmt.Errorf("Only a failed or skipped message can be sent again")
	}
	s.wake()
	return nil
}
