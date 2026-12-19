package wameta

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func testService() *Service {
	return New(Config{Product: "gold", AppSecret: "secret", VerifyToken: "verify", Token: "t", SharedPhoneID: "1"}, nil, Hooks{}, []TemplateDef{
		{Event: "due_reminder", Category: CategoryUtility, Header: true, Body: "Dear {{1}}, loan {{2}}.\n\n{{3}}\n\nThanks.", Vars: []string{"name", "loan", "text"},
			Buttons: []Button{{Text: "Got it", Action: ActionGotIt}, {Text: "Stop reminders", Action: ActionStopReminders}}},
		{Event: EventOTP, Category: CategoryAuthentication, Vars: []string{"code"}},
	})
}

func TestSignature(t *testing.T) {
	s := testService()
	body := []byte(`{"entry":[]}`)
	mac := hmac.New(sha256.New, []byte("secret"))
	mac.Write(body)
	good := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	if !s.validSignature(good, body) {
		t.Fatal("a correct signature was refused")
	}
	if s.validSignature("sha256=00", body) || s.validSignature("", body) || s.validSignature(good, []byte(`{"entry":[1]}`)) {
		t.Fatal("a wrong signature was accepted")
	}
}

func TestWebhookVerifyAndRefuse(t *testing.T) {
	s := testService()
	rec := httptest.NewRecorder()
	s.Webhook().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/?hub.mode=subscribe&hub.verify_token=verify&hub.challenge=42", nil))
	if rec.Code != 200 || rec.Body.String() != "42" {
		t.Fatalf("verify: got %d %q", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	s.Webhook().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/?hub.mode=subscribe&hub.verify_token=nope&hub.challenge=42", nil))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("wrong verify token: got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	s.Webhook().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{}`)))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unsigned post: got %d", rec.Code)
	}
}

func TestParsePayload(t *testing.T) {
	cases := []struct {
		in     string
		biz    uint
		action string
	}{
		{"biz:12:stop_reminders", 12, ActionStopReminders},
		{"biz:7:got", 7, ActionGotIt},
		{"pick:9", 9, ""},
		{"hello", 0, ""},
		{"", 0, ""},
	}
	for _, c := range cases {
		biz, _, action := parsePayload(c.in)
		if biz != c.biz || action != c.action {
			t.Errorf("%q: got %d %q", c.in, biz, action)
		}
	}
}

func TestParamIsSafeForMeta(t *testing.T) {
	got := param("line one\nline two\t\tand      spaces", 200)
	if strings.ContainsAny(got, "\n\t") || strings.Contains(got, "    ") {
		t.Fatalf("unsafe parameter: %q", got)
	}
	if param("   ", 10) != "-" {
		t.Fatal("an empty value must become a dash")
	}
	if len([]rune(param(strings.Repeat("a", 50), 10))) != 10 {
		t.Fatal("not truncated")
	}
}

func TestLimitFor(t *testing.T) {
	if limitFor("") != 250 || limitFor("TIER_1K") != 1000 || limitFor("tier_100k") != 100000 {
		t.Fatal("wrong tier limits")
	}
}

func TestTemplatePayload(t *testing.T) {
	s := testService()
	p := s.templatePayload(s.defs["due_reminder"], 12, "Sree Gold", map[string]string{"name": "Ravi", "loan": "SG-1", "text": "due\nsoon"})
	if p["name"] != "gold_due_reminder" {
		t.Fatalf("name %v", p["name"])
	}
	comps := p["components"].([]any)
	if len(comps) != 4 { // header, body, two buttons
		t.Fatalf("components: %d", len(comps))
	}
	btn := comps[3].(map[string]any)["parameters"].([]any)[0].(map[string]any)["payload"]
	if btn != "biz:12:stop_reminders" {
		t.Fatalf("button payload %v", btn)
	}
	otp := s.templatePayload(s.defs[EventOTP], 12, "Sree Gold", map[string]string{"code": "123456"})
	if len(otp["components"].([]any)) != 2 {
		t.Fatal("an OTP template needs body and button")
	}
}

func TestNormalizePhoneLocalNumbers(t *testing.T) {
	cases := []struct{ raw, country, want string }{
		{"9048300196", "AE", "919048300196"},
		{"0501234567", "AE", "971501234567"},
		{"501234567", "IN", "971501234567"},
		{"+91 90483 00196", "IN", "919048300196"},
		{"971501234567", "AE", "971501234567"},
	}
	for _, c := range cases {
		if got, err := NormalizePhone(c.raw, c.country); err != nil || got != c.want {
			t.Errorf("%s/%s: got %q %v, want %q", c.raw, c.country, got, err, c.want)
		}
	}
}
