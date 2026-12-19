package controllers

import (
	commonModels "cloudhouse/backend/common/models"
	"cloudhouse/backend/common/notify"
	"cloudhouse/backend/config"
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"
)

/* Customer and staff messages by WhatsApp, SMS and email (common/notify) for Gold Finance.
 *
 * notifyCustomer (Loan) and the sign-in codes call here. Each business gets its messages on the channels super admin
 * allowed and the business admin turned on, per group. WhatsApp still goes through config.WhatsApp (Meta or QR), so
 * a business on WhatsApp only sees no change. Businesses that already sent WhatsApp keep WhatsApp only; every other
 * business starts on SMS only. */

// Notify is Gold's sender (set up with the WhatsApp sender).
var Notify *notify.Service

// GoldGroups are the message groups the screens show, in order.
var GoldGroups = []notify.Group{
	{Key: notify.GroupReceipt, Label: "Payment receipts"},
	{Key: notify.GroupReminder, Label: "Due and overdue reminders"},
	{Key: notify.GroupUpdate, Label: "Loan updates"},
	{Key: notify.GroupDocument, Label: "Documents"},
	{Key: notify.GroupOTP, Label: "Sign-in codes"},
	{Key: notify.GroupAdminAlert, Label: "Admin alerts"},
}

// GoldEventOrder is the SMS template list's order.
var GoldEventOrder = []string{"payment_received", "due_reminder", "overdue_reminder", "loan_update", "document_ready", "otp", "admin_alert"}

var goldEvents = []notify.EventDef{
	{Event: "payment_received", Group: notify.GroupReceipt, Label: "Payment received",
		SMSText: "Payment of Rs ##amount## received for loan ##loan## on ##date##. Thank you. - ##biz##"},
	{Event: "due_reminder", Group: notify.GroupReminder, Label: "Due reminder",
		SMSText: "Dear ##name##, interest of Rs ##amount## for loan ##loan## is due on ##date##. Please pay on time. - ##biz##"},
	{Event: "overdue_reminder", Group: notify.GroupReminder, Label: "Overdue",
		SMSText: "Dear ##name##, loan ##loan## is overdue since ##date##. Please visit the branch or pay at the earliest. - ##biz##"},
	{Event: "loan_update", Group: notify.GroupUpdate, Label: "Loan update",
		SMSText: "Dear ##name##, there is an update on your loan ##loan##: ##status##. - ##biz##"},
	{Event: "document_ready", Group: notify.GroupDocument, Label: "Document ready",
		SMSText: "Dear ##name##, your ##doc## for loan ##loan## is ready. View: ##link## - ##biz##"},
	{Event: "otp", Group: notify.GroupOTP, Label: "Sign-in code",
		// MSG91 "Service-Login", already approved on DLT; ##product## is the business name.
		SMSText:    "Hi ##name##, use OTP ##otp## to access your ##product## account. Don’t share it. - CLOUD HOUSE",
		TemplateID: "68777d4fd6fc0532a9310ef2"},
	{Event: "admin_alert", Group: notify.GroupAdminAlert, Label: "Admin alert",
		SMSText: "Alert: ##event## - ##detail##. Open the app to view. - ##biz##"},
}

// NotifyPages renders a secure link's page by kind ("statement" → the loan statement); set by the Loan module.
var NotifyPages = map[string]func(ctx context.Context, recordID uint) (title, body string, err error){}

func setupNotify() {
	cfg := notify.ConfigFromEnv("gold", config.Env.BaseDomain)
	Notify = notify.New(cfg, config.BaseDB, notify.Hooks{
		Business: goldNotifyBusiness,
		WhatsApp: goldNotifyWhatsApp,
		Page:     goldNotifyPage,
	}, GoldGroups, goldEvents)
	Notify.Start(context.Background())
	go goldWhatsAppSwitchover()
	log.Printf("notify: SMS ready %v, email ready %v, sending %v", cfg.SMSReady(), cfg.EmailReady(), cfg.SendOn)
}

func goldNotifyBusiness(ctx context.Context, id uint) (notify.Business, error) {
	var t commonModels.Tenant
	if err := config.BaseDB.WithContext(config.AllowCrossTenant(context.WithoutCancel(ctx))).
		Select("id, name, short_name, code, contact_phone, support_email, address_line, brand_color").
		Where("id = ?", id).Limit(1).Find(&t).Error; err != nil {
		return notify.Business{Country: "IN"}, err
	}
	name := strings.TrimSpace(t.Name)
	if name == "" {
		name = strings.TrimSpace(t.ShortName)
	}
	return notify.Business{
		Name: name, Code: t.Code, Phone: strings.TrimSpace(strings.Split(t.ContactPhone, ",")[0]),
		Email: strings.TrimSpace(t.SupportEmail), Address: strings.TrimSpace(t.AddressLine), Color: strings.TrimSpace(t.BrandColor),
		Country: "IN",
	}, nil
}

// goldNotifyWhatsApp sends through the existing WhatsApp sender; the call site's context already says which
// template and loan (WithNotifyEvent / WithOTPEvent), so Meta and QR routing are exactly as before.
func goldNotifyWhatsApp(ctx context.Context, n notify.Notice, link string) error {
	if config.WhatsApp == nil {
		return errors.New("WhatsApp is not set up")
	}
	text := n.Text
	if link != "" && n.Audience != "staff" && !strings.Contains(text, link) {
		label := "View"
		if n.Link != nil && n.Link.Text != "" {
			label = n.Link.Text
		}
		text = strings.TrimRight(text, "\n") + "\n\n" + label + ": " + link
	}
	return config.WhatsApp.Send(ctx, n.Phone, text)
}

func goldNotifyPage(ctx context.Context, businessID uint, kind string, _ uint, recordID uint) (string, string, error) {
	render, ok := NotifyPages[kind]
	if !ok {
		return "", "", errors.New("unknown page")
	}
	tctx := config.WithTenant(context.WithoutCancel(ctx), businessID)
	pinned, release, err := config.PinConn(tctx, config.BaseDB, businessID)
	if err != nil {
		return "", "", err
	}
	defer release()
	return render(pinned, recordID)
}

// goldWhatsAppSwitchover runs once: every business that already sends WhatsApp keeps WhatsApp only (no SMS added);
// the others stay on the SMS-only default.
func goldWhatsAppSwitchover() {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("notify: switch-over panicked: %v", r)
		}
	}()
	ctx := context.Background()
	err := Notify.Once(ctx, "gold_whatsapp_switchover", func(ctx context.Context) error {
		n := 0
		ForEachActive(ctx, "notify switch-over", func(tctx context.Context) error {
			id, _ := config.TenantFromContext(tctx)
			if id == 0 || Notify.HasSettings(ctx, id) || !tenantUsesWhatsApp(tctx, id) {
				return nil
			}
			n++
			return Notify.SetBusinessDefault(ctx, id, []string{notify.WhatsApp})
		})
		log.Printf("notify: %d businesses already on WhatsApp kept on WhatsApp only", n)
		return nil
	})
	if err != nil {
		log.Printf("notify: switch-over: %v", err)
	}
}

// tenantUsesWhatsApp: the business sent a WhatsApp message in the last 180 days, or has its own WhatsApp linked.
func tenantUsesWhatsApp(ctx context.Context, tenantID uint) bool {
	if tenantSessionID(tenantID) != "" {
		return true
	}
	var n int64
	config.NewConnPinner(config.BaseDB).WithContext(ctx).Table("communication_logs").
		Where("channel = ? AND status = ? AND created_at > ?", commonModels.ChannelWhatsApp, commonModels.StatusSent, time.Now().AddDate(0, 0, -180)).
		Limit(1).Count(&n)
	if n > 0 {
		return true
	}
	config.BaseDB.WithContext(config.AllowCrossTenant(ctx)).Table("wa_messages").
		Where("business_id = ? AND direction = 'out' AND status IN ('sent','delivered','read')", tenantID).Limit(1).Count(&n)
	return n > 0
}

// NoticeData is what a call site knows beyond the message text: SMS variables and email detail rows.
type NoticeData struct {
	Vars map[string]string
	Rows []notify.Row
}

type noticeDataKey struct{}

// WithNoticeData attaches SMS variables and email rows to the next notifyCustomer call.
func WithNoticeData(ctx context.Context, d NoticeData) context.Context {
	return context.WithValue(ctx, noticeDataKey{}, d)
}

// CustomerNotice is one customer message from the Loan module.
type CustomerNotice struct {
	TenantID    uint
	CustomerID  uint
	Name        string
	Phone       string
	Email       string
	Title       string
	Message     string
	LoanNumber  string
	RelatedType string
	RelatedID   uint
}

// SendCustomerNotice sends one customer notification on the business's channels. ctx carries the WhatsApp event
// (WithNotifyEvent) and optional NoticeData.
func SendCustomerNotice(ctx context.Context, c CustomerNotice) []notify.Result {
	event := goldEventForTitle(c.Title)
	d, _ := ctx.Value(noticeDataKey{}).(NoticeData)
	vars := map[string]string{"name": firstName(c.Name), "loan": c.LoanNumber, "status": c.Title, "date": time.Now().In(notify.ReportZone).Format("02-01-2006")}
	for k, v := range d.Vars {
		vars[k] = v
	}
	rows := []notify.Row{}
	if c.LoanNumber != "" {
		rows = append(rows, notify.Row{Label: "Loan number", Value: c.LoanNumber})
	}
	rows = append(rows, d.Rows...)
	n := notify.Notice{
		BusinessID: c.TenantID, Event: event, Name: c.Name, Phone: c.Phone, Email: c.Email, Text: c.Message, Vars: vars,
		Subject: fmt.Sprintf("%s · %s", c.Title, c.LoanNumber), Heading: c.Title, Rows: rows,
		RelatedType: c.RelatedType, RelatedID: c.RelatedID,
	}
	if c.LoanNumber == "" {
		n.Subject = c.Title
	}
	if len(d.Rows) > 0 {
		n.Intro = firstLine(c.Message)
	}
	if c.RelatedType == "loan" && c.RelatedID != 0 {
		n.Link = &notify.Link{Kind: "statement", RecordID: c.RelatedID, TTL: 30 * 24 * time.Hour, Text: "View loan statement"}
	}
	return Notify.Send(ctx, n)
}

func firstName(name string) string {
	f := strings.Fields(name)
	if len(f) == 0 {
		return "Customer"
	}
	return f[0]
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.Index(s, "\n"); i > 0 {
		return s[:i]
	}
	return s
}

// LogNoticeResults writes one communication-log row per channel the notice went to.
func LogNoticeResults(tenantID uint, phone, email, message, triggerType, relatedType string, relatedID uint, results []notify.Result) {
	for _, r := range results {
		rec := &commonModels.CommunicationLog{
			RecipientPhone: phone, ChatID: NormalizeChatID(phone), Channel: commonModels.ChannelFor(r.Channel),
			TriggerType: triggerType, MessageBody: message, RelatedEntityType: relatedType, RelatedEntityID: relatedID,
		}
		switch r.Status {
		case notify.StatusFailed:
			rec.Status, rec.ErrorMessage = commonModels.StatusFailed, r.Detail
		case notify.StatusSkipped:
			rec.Status, rec.ErrorMessage = commonModels.StatusSkipped, r.Detail
		default:
			rec.Status = commonModels.StatusSent
		}
		if r.Channel == notify.Email {
			rec.RecipientName, rec.RecipientPhone, rec.ChatID = email, "", ""
		}
		if err := CreateBackground(tenantID, rec); err != nil {
			log.Printf("communication log write failed (%s): %v", r.Channel, err)
		}
	}
}

// SendSignInCode sends a sign-in or reset code on the business's sign-in channels that work right now; when none
// does (SMS not approved yet), it goes by WhatsApp as before, so nobody is ever locked out.
func SendSignInCode(ctx context.Context, tenantID uint, name, phone, email, code, message, relatedType string, relatedID uint) ([]notify.Result, error) {
	var results []notify.Result
	if Notify != nil && tenantID != 0 {
		results = Notify.Send(ctx, notify.Notice{
			BusinessID: tenantID, Event: "otp", Name: name, Phone: phone, Email: email, Text: message,
			Vars: map[string]string{"otp": code}, Subject: "Your sign-in code", Heading: "Your sign-in code",
			Intro: message, Rows: []notify.Row{{Label: "Code", Value: code}}, NowOnly: true,
			RelatedType: relatedType, RelatedID: relatedID,
		})
		for _, r := range results {
			if r.Status == notify.StatusQueued {
				return results, nil
			}
		}
	}
	if config.WhatsApp == nil {
		return results, errors.New("no way to send the code is set up")
	}
	err := config.WhatsApp.Send(ctx, phone, message)
	r := notify.Result{Channel: notify.WhatsApp, Status: notify.StatusQueued}
	if err != nil {
		r.Status, r.Detail = notify.StatusFailed, err.Error()
	}
	return append(results, r), err
}

// adminAlertTitles are the customer events business admins also hear about.
var adminAlertTitles = map[string]bool{
	"loan application submitted": true, "payment received": true, "release approved": true, "loan settled": true,
	"auction scheduled": true, "auction settled": true, "auction eligible": true,
}

var adminCache sync.Map // tenantID -> cachedAdmins

type cachedAdmins struct {
	list []commonModels.Employee
	at   time.Time
}

// SendAdminAlert tells the business's administrators about a customer event, with a sign-in link to the loan.
func SendAdminAlert(ctx context.Context, tenantID uint, title, detail, loanNumber string, relatedID uint) {
	if Notify == nil || tenantID == 0 || !adminAlertTitles[strings.ToLower(strings.TrimSpace(title))] {
		return
	}
	admins := businessAdmins(ctx, tenantID)
	if len(admins) == 0 {
		return
	}
	appURL := ""
	if loanNumber != "" {
		appURL = Notify.LinkBase(ctx, tenantID) + "/loan/" + loanNumber
	}
	for _, a := range admins {
		n := notify.Notice{
			BusinessID: tenantID, Event: "admin_alert", Audience: "staff", Name: a.Name, Phone: a.Phone, Email: a.Email,
			Text: title + ": " + detail, Vars: map[string]string{"event": title, "detail": detail},
			Subject: title + " · " + loanNumber, Heading: title, Intro: detail, RelatedType: "loan", RelatedID: relatedID,
		}
		if appURL != "" {
			n.Link = &notify.Link{AppURL: appURL, Text: "Open in the app"}
		}
		Notify.Send(ctx, n)
	}
}

func businessAdmins(ctx context.Context, tenantID uint) []commonModels.Employee {
	if c, ok := adminCache.Load(tenantID); ok && time.Since(c.(cachedAdmins).at) < 10*time.Minute {
		return c.(cachedAdmins).list
	}
	tctx := config.WithTenant(context.WithoutCancel(ctx), tenantID)
	pinned, release, err := config.PinConn(tctx, config.BaseDB, tenantID)
	if err != nil {
		return nil
	}
	defer release()
	var list []commonModels.Employee
	config.NewConnPinner(config.BaseDB).WithContext(pinned).Select("id, name, phone, email, role").
		Where("role = ?", "Administrator").Limit(5).Find(&list)
	adminCache.Store(tenantID, cachedAdmins{list: list, at: time.Now()})
	return list
}

// HTMLFragment keeps a full HTML document's styles and body content, for the secure link page's card.
func HTMLFragment(doc string) string {
	lower := strings.ToLower(doc)
	var b strings.Builder
	for i := 0; ; {
		s := strings.Index(lower[i:], "<style")
		if s < 0 {
			break
		}
		e := strings.Index(lower[i+s:], "</style>")
		if e < 0 {
			break
		}
		b.WriteString(doc[i+s : i+s+e+len("</style>")])
		i += s + e + len("</style>")
	}
	body := doc
	if s := strings.Index(lower, "<body"); s >= 0 {
		if gt := strings.Index(lower[s:], ">"); gt >= 0 {
			body = doc[s+gt+1:]
			if e := strings.LastIndex(strings.ToLower(body), "</body>"); e >= 0 {
				body = body[:e]
			}
		}
	}
	// No scripts on the page: the link page's policy would block them anyway.
	for {
		l := strings.ToLower(body)
		s := strings.Index(l, "<script")
		if s < 0 {
			break
		}
		e := strings.Index(l[s:], "</script>")
		if e < 0 {
			body = body[:s]
			break
		}
		body = body[:s] + body[s+e+len("</script>"):]
	}
	b.WriteString(body)
	return b.String()
}
