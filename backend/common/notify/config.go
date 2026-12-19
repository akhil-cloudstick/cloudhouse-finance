// Package notify sends a product's customer and staff messages by WhatsApp, SMS (MSG91) and email (MSG91 SMTP or the
// shop's own mail account), on the channels super admin allowed for the business and the business admin turned on.
// It owns the notify_* tables: the channel settings, the SMS/email send queue, secure links and the usage report.
//
// The same files are in Gold Finance (backend/common/notify) and POS (common/notify): keep them byte-identical. Each
// product passes its own events and hooks; nothing here imports product code.
package notify

import (
	"os"
	"strconv"
	"strings"
)

// Config is one product's MSG91 account and link domain, read from its .env.
type Config struct {
	// Product is "gold" or "pos".
	Product string
	// AuthKey is the MSG91 AuthKey (MSG91_AUTHKEY): SMS sends need it.
	AuthKey string
	// SMSSender is the DLT header SMS go out under (MSG91_SMS_SENDER, e.g. CLODHS).
	SMSSender string
	// SMTP is MSG91's mail server (MSG91_SMTP_*).
	SMTPHost string
	SMTPPort int
	SMTPUser string
	SMTPPass string
	// MailDomain is the verified sending domain (MAIL_FROM_DOMAIN, e.g. notify.cloudhousefinance.com): a business
	// sends from <its code>@MailDomain under its own name.
	MailDomain string
	// LinkDomain is the domain every business has a subdomain of (NOTIFY_LINK_DOMAIN, e.g. cloudhousefinance.com):
	// links are https://<code>.<LinkDomain>/l/<token>. LinkBase (NOTIFY_LINK_BASE) overrides it with one fixed
	// address, for local testing.
	LinkDomain string
	LinkBase   string
	// SendOn (NOTIFY_SEND=on) lets SMS and email go out. Off: they are queued and kept, never sent.
	SendOn bool
}

// ConfigFromEnv reads the product's notify settings.
func ConfigFromEnv(product, defaultLinkDomain string) Config {
	g := func(k string) string { return strings.TrimSpace(os.Getenv(k)) }
	port, _ := strconv.Atoi(g("MSG91_SMTP_PORT"))
	if port == 0 {
		port = 587
	}
	host := g("MSG91_SMTP_HOST")
	if host == "" {
		host = "smtp.mailer91.com"
	}
	sender := g("MSG91_SMS_SENDER")
	if sender == "" {
		sender = "CLODHS"
	}
	linkDomain := strings.Trim(strings.ToLower(g("NOTIFY_LINK_DOMAIN")), "./")
	if linkDomain == "" {
		linkDomain = defaultLinkDomain
	}
	return Config{
		Product:    product,
		AuthKey:    g("MSG91_AUTHKEY"),
		SMSSender:  sender,
		SMTPHost:   host,
		SMTPPort:   port,
		SMTPUser:   g("MSG91_SMTP_USER"),
		SMTPPass:   g("MSG91_SMTP_PASS"),
		MailDomain: strings.Trim(strings.ToLower(g("MAIL_FROM_DOMAIN")), "./"),
		LinkDomain: linkDomain,
		LinkBase:   strings.TrimRight(g("NOTIFY_LINK_BASE"), "/"),
		SendOn:     strings.EqualFold(g("NOTIFY_SEND"), "on"),
	}
}

// SMSReady: SMS can be sent.
func (c Config) SMSReady() bool { return c.AuthKey != "" && c.SMSSender != "" }

// EmailReady: MSG91 mail can be sent.
func (c Config) EmailReady() bool {
	return c.SMTPHost != "" && c.SMTPUser != "" && c.SMTPPass != "" && c.MailDomain != ""
}
