package controllers

import (
	commonModels "cloudhouse/backend/common/models"
	"cloudhouse/backend/common/wameta"
	"cloudhouse/backend/config"
	"context"
	"log"
	"strings"
	"sync"
	"time"
)

/* WhatsApp through Meta (common/wameta) for Gold Finance.
 *
 * Every existing send still calls config.WhatsApp.Send(ctx, phone, text). With WHATSAPP_META_SEND=on a business's
 * messages go to Meta's queue instead of OpenWA, unless super admin keeps it on QR (send_via "qr") or, in auto, the
 * business has its own QR session linked. With the switch off nothing changes. A call site may say more about its
 * message with wameta.WithEvent (the template to use outside the 24-hour session, the loan, the customer). */

// WAMeta is Gold's Meta sender; nil when the .env has no Meta app.
var WAMeta *wameta.Service

// goldTemplates are Gold's WhatsApp templates (created on Meta as "gold_<event>").
var goldTemplates = []wameta.TemplateDef{
	{Event: "payment_received", Category: wameta.CategoryUtility, Header: true, Priority: 1,
		Body:    "Dear {{1}}, we have received your payment for gold loan {{2}}.\n\n{{3}}\n\nThank you. Please keep this message for your records.",
		Vars:    []string{"name", "loan", "text"},
		Example: []string{"Ravi", "SG-1042", "Amount Rs 4,250 received on 15 Dec 2026."},
		Buttons: []wameta.Button{{Text: "Got it", Action: wameta.ActionGotIt}}},
	{Event: "due_reminder", Category: wameta.CategoryUtility, Header: true, Priority: 3, Optout: wameta.OptoutReminders,
		Body:    "Dear {{1}}, this is a reminder about your gold loan {{2}}.\n\n{{3}}\n\nPlease pay on time to avoid extra interest.",
		Vars:    []string{"name", "loan", "text"},
		Example: []string{"Ravi", "SG-1042", "Interest of Rs 4,250 is due on 20 Dec 2026."},
		Buttons: []wameta.Button{{Text: "Got it", Action: wameta.ActionGotIt}, {Text: "Stop reminders", Action: wameta.ActionStopReminders}}},
	{Event: "overdue_reminder", Category: wameta.CategoryUtility, Header: true, Priority: 3, Optout: wameta.OptoutReminders,
		Body:    "Dear {{1}}, your gold loan {{2}} is overdue.\n\n{{3}}\n\nPlease visit the branch or pay at the earliest.",
		Vars:    []string{"name", "loan", "text"},
		Example: []string{"Ravi", "SG-1042", "Rs 4,250 was due on 1 Dec 2026."},
		Buttons: []wameta.Button{{Text: "Got it", Action: wameta.ActionGotIt}, {Text: "Stop reminders", Action: wameta.ActionStopReminders}}},
	{Event: "loan_update", Category: wameta.CategoryUtility, Header: true, Priority: 2,
		Body:    "Dear {{1}}, there is an update on your gold loan {{2}}.\n\n{{3}}\n\nReply to this message if you have any questions.",
		Vars:    []string{"name", "loan", "text"},
		Example: []string{"Ravi", "SG-1042", "Your loan has been approved."},
		Buttons: []wameta.Button{{Text: "Got it", Action: wameta.ActionGotIt}}},
	{Event: "esign_link", Category: wameta.CategoryUtility, Header: true, Priority: 1,
		Body:    "Dear {{1}}, a document for your gold loan {{2}} is ready to sign.\n\n{{3}}\n\nPlease open the link above to review and sign it.",
		Vars:    []string{"name", "loan", "text"},
		Example: []string{"Ravi", "SG-1042", "https://example.com/sign/abc123"}},
	{Event: wameta.EventGeneralUpdate, Category: wameta.CategoryUtility, Header: true, Priority: 2,
		Body:    "Dear {{1}}, you have a new message:\n\n{{2}}\n\nReply to this message if you have any questions.",
		Vars:    []string{"name", "text"},
		Example: []string{"Ravi", "Please bring your Aadhaar copy when you visit."},
		Buttons: []wameta.Button{{Text: "Got it", Action: wameta.ActionGotIt}}},
	{Event: wameta.EventOpener, Category: wameta.CategoryUtility, Header: true, Priority: 2,
		Body:    "Dear {{1}}, you have a new message from us. Tap the button below to read it.",
		Vars:    []string{"name"},
		Example: []string{"Ravi"},
		Buttons: []wameta.Button{{Text: "Read message", Action: wameta.ActionRead}}},
	{Event: wameta.EventOTP, Category: wameta.CategoryAuthentication, Priority: 1, Vars: []string{"code"}},
}

// goldEventForTitle maps notifyCustomer's titles to templates.
func goldEventForTitle(title string) string {
	t := strings.ToLower(title)
	switch {
	case strings.HasPrefix(t, "payment received"):
		return "payment_received"
	case t == "loan due soon" || t == "interest payment reminder":
		return "due_reminder"
	case t == "loan overdue":
		return "overdue_reminder"
	}
	return "loan_update"
}

// WithNotifyEvent: a customer notification (notifyCustomer); the title picks the template.
func WithNotifyEvent(ctx context.Context, title string, customerID uint, relatedType string, relatedID uint) context.Context {
	return wameta.WithEvent(ctx, wameta.Event{Key: goldEventForTitle(title), CustomerID: customerID, RelatedType: relatedType, RelatedID: relatedID})
}

// WithOTPEvent: a sign-in or reset code, sent with Meta's code template outside the session.
func WithOTPEvent(ctx context.Context, code string, relatedType string, relatedID uint) context.Context {
	return wameta.WithEvent(ctx, wameta.Event{Key: wameta.EventOTP, Vars: map[string]string{"code": code}, RelatedType: relatedType, RelatedID: relatedID, Priority: 1})
}

// WithESignEvent: a document-signing link for a loan.
func WithESignEvent(ctx context.Context, loanID uint) context.Context {
	return wameta.WithEvent(ctx, wameta.Event{Key: "esign_link", RelatedType: "loan", RelatedID: loanID})
}

// WithPlatformEvent: our own message to a business (subscription reminder): sent, never invoiced to it.
func WithPlatformEvent(ctx context.Context, relatedType string, relatedID uint) context.Context {
	return wameta.WithEvent(ctx, wameta.Event{Key: wameta.EventGeneralUpdate, ChargeTo: wameta.ChargePlatform, RelatedType: relatedType, RelatedID: relatedID})
}

// WithReminderEvent: a staff reminder to a customer.
func WithReminderEvent(ctx context.Context, customerID, reminderID uint) context.Context {
	return wameta.WithEvent(ctx, wameta.Event{Key: wameta.EventGeneralUpdate, CustomerID: customerID, RelatedType: "reminder", RelatedID: reminderID})
}

func setupWAMeta() {
	cfg := wameta.ConfigFromEnv("gold")
	if !cfg.Ready() {
		return
	}
	WAMeta = wameta.New(cfg, config.BaseDB, wameta.Hooks{
		Business:  goldBusinessInfo,
		OnInbound: goldInbound,
		Encrypt:   func(p string) (string, error) { return config.SettingsCipher.Encrypt(p) },
		Decrypt:   func(s string) (string, error) { return config.SettingsCipher.Decrypt(s) },
	}, goldTemplates)
	WAMeta.Start(context.Background())
	log.Printf("whatsapp: Meta Cloud API ready (sending through Meta: %v)", WAMeta.SendOn())
}

type cachedBiz struct {
	info wameta.BusinessInfo
	at   time.Time
}

var (
	bizCacheMu sync.Mutex
	bizCache   = map[uint]cachedBiz{}
)

// goldBusinessInfo: the name customers see on every message, and the phone auto-replies give.
func goldBusinessInfo(ctx context.Context, id uint) (wameta.BusinessInfo, error) {
	bizCacheMu.Lock()
	c, ok := bizCache[id]
	bizCacheMu.Unlock()
	if ok && time.Since(c.at) < 5*time.Minute {
		return c.info, nil
	}
	var t commonModels.Tenant
	if err := config.BaseDB.WithContext(context.WithoutCancel(ctx)).Select("id, name, short_name, contact_phone").Where("id = ?", id).Limit(1).Find(&t).Error; err != nil {
		return wameta.BusinessInfo{Country: "IN"}, err
	}
	name := strings.TrimSpace(t.Name)
	if name == "" {
		name = strings.TrimSpace(t.ShortName)
	}
	phone := strings.TrimSpace(strings.Split(t.ContactPhone, ",")[0])
	info := wameta.BusinessInfo{Name: name, Phone: phone, Country: "IN"}
	bizCacheMu.Lock()
	bizCache[id] = cachedBiz{info: info, at: time.Now()}
	bizCacheMu.Unlock()
	return info, nil
}

// goldInbound puts a customer's WhatsApp message in the business's communication log, where staff see it.
func goldInbound(_ context.Context, in wameta.Inbound) {
	name := in.Name
	_ = CreateBackground(in.BusinessID, &commonModels.CommunicationLog{
		RecipientName:  name,
		RecipientPhone: in.Phone,
		ChatID:         NormalizeChatID(in.Phone),
		Channel:        commonModels.ChannelWhatsApp,
		TriggerType:    "customer_reply",
		MessageBody:    in.Text,
		Status:         "received",
	})
}

// goldSender sends each business's messages through Meta or OpenWA.
type goldSender struct {
	openwa config.SMSSender
}

// newGoldSender keeps OpenWA as it is when Meta is not set up.
func newGoldSender(openwa config.SMSSender) config.SMSSender {
	setupWAMeta()
	if WAMeta == nil {
		return openwa
	}
	return &goldSender{openwa: openwa}
}

func (g *goldSender) Send(ctx context.Context, phone, message string) error {
	tenantID, ok := config.TenantFromContext(ctx)
	if !ok || config.IsDemoRun(ctx) || !WAMeta.SendOn() || !useMeta(ctx, tenantID) {
		return g.openwa.Send(ctx, phone, message)
	}
	bg := context.WithoutCancel(ctx)
	ev, _ := wameta.EventFrom(ctx)
	vars := map[string]string{}
	for k, v := range ev.Vars {
		vars[k] = v
	}
	if vars["name"] == "" || (vars["loan"] == "" && ev.RelatedType == "loan") {
		name, loan := lookupNameAndLoan(tenantID, ev.CustomerID, phone, ev.RelatedType, ev.RelatedID)
		if vars["name"] == "" {
			vars["name"] = name
		}
		if vars["loan"] == "" {
			vars["loan"] = loan
		}
	}
	if vars["loan"] == "" {
		vars["loan"] = "account"
	}
	vars["text"] = message
	_, err := WAMeta.Enqueue(bg, wameta.Outgoing{
		BusinessID: tenantID, Phone: phone, Event: ev.Key, Text: message, Vars: vars, Priority: ev.Priority,
		RelatedType: ev.RelatedType, RelatedID: ev.RelatedID, ChargeTo: ev.ChargeTo,
	})
	return err
}

// useMeta: super admin's choice for the business, else Meta unless the business has its own QR session linked.
func useMeta(ctx context.Context, tenantID uint) bool {
	switch WAMeta.SendVia(context.WithoutCancel(ctx), tenantID) {
	case "meta":
		return true
	case "qr":
		return false
	}
	return tenantSessionID(tenantID) == ""
}

// lookupNameAndLoan reads the customer's name and the loan number on the business's own pinned connection.
func lookupNameAndLoan(tenantID, customerID uint, phone, relatedType string, relatedID uint) (string, string) {
	ctx := config.WithTenant(context.Background(), tenantID)
	ctx, release, err := config.PinConn(ctx, config.BaseDB, tenantID)
	if err != nil {
		return "", ""
	}
	defer release()
	db := config.NewConnPinner(config.BaseDB).WithContext(ctx)
	var name, loan string
	if customerID != 0 {
		db.Table("customers").Select("name").Where("id = ?", customerID).Limit(1).Scan(&name)
	} else if phone != "" {
		db.Table("customers").Select("name").Where("phone = ?", phone).Order("id DESC").Limit(1).Scan(&name)
	}
	if relatedType == "loan" && relatedID != 0 {
		db.Table("loans").Select("loan_number").Where("id = ?", relatedID).Limit(1).Scan(&loan)
	}
	return strings.TrimSpace(name), strings.TrimSpace(loan)
}
