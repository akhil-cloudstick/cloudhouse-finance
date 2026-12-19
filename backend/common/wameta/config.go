// Package wameta sends WhatsApp messages for many businesses through one Meta app (the WhatsApp Cloud API): the
// product's shared number for every business, or a business's own number when super admin allows it. It owns the
// wa_* tables, a queue that never drops a message, the webhook, and the usage numbers super admin invoices from.
//
// The same files are in Gold Finance (backend/common/wameta) and POS (common/wameta): keep them byte-identical. Each
// product passes its own templates and hooks; nothing here imports product code.
package wameta

import (
	"os"
	"strings"
)

// Config is one product's Meta app, read from its .env.
type Config struct {
	// Product is "gold" or "pos"; it prefixes every template name so two products can share a test account.
	Product       string
	AppID         string
	AppSecret     string
	Token         string
	WABAID        string
	SharedPhoneID string
	PIN           string
	VerifyToken   string
	ConfigID      string
	// ConnectURL is the public https address the own-number page is reached at, without /wa/connect
	// (WHATSAPP_META_CONNECT_URL); empty = the product's own API address.
	ConnectURL string
	// LinkURL is the public https address customers open bills and offers at (WHATSAPP_META_LINK_URL), without
	// /l/…; empty = ConnectURL. Template link buttons are fixed to it when Meta approves them.
	LinkURL string
	Version string
	// SendOn (WHATSAPP_META_SEND=on) lets the product send through Meta. Off leaves today's sending untouched.
	SendOn bool
}

// ConfigFromEnv reads WHATSAPP_META_* for one product.
func ConfigFromEnv(product string) Config {
	g := func(k string) string { return strings.TrimSpace(os.Getenv(k)) }
	version := g("WHATSAPP_META_VERSION")
	if version == "" {
		version = "v21.0"
	}
	return Config{
		Product:       product,
		AppID:         g("WHATSAPP_META_APP_ID"),
		AppSecret:     g("WHATSAPP_META_APP_SECRET"),
		Token:         g("WHATSAPP_META_TOKEN"),
		WABAID:        g("WHATSAPP_META_WABA_ID"),
		SharedPhoneID: g("WHATSAPP_META_SHARED_PHONE_ID"),
		PIN:           g("WHATSAPP_META_PIN"),
		VerifyToken:   g("WHATSAPP_META_VERIFY_TOKEN"),
		ConfigID:      g("WHATSAPP_META_CONFIG_ID"),
		ConnectURL:    strings.TrimRight(g("WHATSAPP_META_CONNECT_URL"), "/"),
		LinkURL:       strings.TrimRight(firstSet(g("WHATSAPP_META_LINK_URL"), g("WHATSAPP_META_CONNECT_URL")), "/"),
		Version:       version,
		SendOn:        strings.EqualFold(g("WHATSAPP_META_SEND"), "on"),
	}
}

// Ready is true when the shared number can send.
func (c Config) Ready() bool { return c.Token != "" && c.SharedPhoneID != "" }

func firstSet(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}
