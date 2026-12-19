package notify

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestClamp(t *testing.T) {
	if got := Clamp([]string{SMS, Email}, []string{WhatsApp, Email}); strings.Join(got, ",") != "email" {
		t.Fatalf("enabled outside allowed must drop: %v", got)
	}
	if got := Clamp([]string{SMS}, nil); strings.Join(got, ",") != "sms" {
		t.Fatalf("a single allowed channel is always on: %v", got)
	}
	if got := Clamp(nil, []string{SMS}); len(got) != 0 {
		t.Fatalf("nothing allowed sends nothing: %v", got)
	}
	if got := Clamp([]string{WhatsApp, SMS, Email}, []string{Email, WhatsApp}); strings.Join(got, ",") != "whatsapp,email" {
		t.Fatalf("order: %v", got)
	}
}

func TestSplitChannels(t *testing.T) {
	if got := splitChannels(" SMS,email,bogus,sms "); strings.Join(got, ",") != "sms,email" {
		t.Fatalf("got %v", got)
	}
}

func TestSMSParts(t *testing.T) {
	if SMSParts(strings.Repeat("a", 160)) != 1 || SMSParts(strings.Repeat("a", 161)) != 2 {
		t.Fatal("GSM parts")
	}
	if SMSParts(strings.Repeat("മ", 70)) != 1 || SMSParts(strings.Repeat("മ", 71)) != 2 {
		t.Fatal("unicode parts")
	}
}

func TestRenderSMSAndCut(t *testing.T) {
	body := renderSMS("Payment of Rs ##amount## received. - ##biz##", map[string]string{"amount": "4,250", "biz": "Sree Gold Loans"})
	if body != "Payment of Rs 4,250 received. - Sree Gold Loans" {
		t.Fatalf("got %q", body)
	}
	if got := cut("Sree Lakshmi Gold Loans and Finance Private Limited", 30); len([]rune(got)) > 30 || strings.HasSuffix(got, " ") {
		t.Fatalf("cut %q", got)
	}
}

func TestEmailNeverSaysCloudHouse(t *testing.T) {
	html, text := RenderEmail(Business{Name: "Sree Gold Loans", Color: "#8a6d1d", Address: "MG Road, Kochi", Phone: "+91 98470 12345"},
		EmailContent{Heading: "Payment received", Greeting: "Dear Ravi,", Rows: []Row{{"Amount", "Rs 4,250"}}, ButtonText: "View receipt", ButtonURL: "https://sree.cloudhousefinance.com/l/abc"})
	for _, s := range []string{html, text} {
		if strings.Contains(strings.ToLower(s), "cloudhouse") && !strings.Contains(s, "sree.cloudhousefinance.com") {
			t.Fatal("email mentions CloudHouse")
		}
		if !strings.Contains(s, "Sree Gold Loans") || !strings.Contains(s, "Rs 4,250") {
			t.Fatal("email misses the business or the details")
		}
	}
	if strings.Contains(html, "<img") {
		t.Fatal("email must not use images")
	}
}

func TestLinkTokenHashAndHeaders(t *testing.T) {
	if hashToken("a") == hashToken("b") || len(hashToken("a")) != 64 {
		t.Fatal("hash")
	}
	w := httptest.NewRecorder()
	secureHeaders(w, "n1")
	for _, h := range []string{"Content-Security-Policy", "X-Frame-Options", "Cache-Control", "X-Robots-Tag", "Referrer-Policy"} {
		if w.Header().Get(h) == "" {
			t.Fatalf("missing %s", h)
		}
	}
}

func TestRateLimiter(t *testing.T) {
	r := newRateLimiter(30, 60e9)
	ok := 0
	for i := 0; i < 40; i++ {
		if r.allow("1.2.3.4") {
			ok++
		}
	}
	if ok != 30 {
		t.Fatalf("allowed %d", ok)
	}
	r2 := newRateLimiter(30, 60e9)
	for i := 0; i < 10; i++ {
		r2.failed("5.6.7.8")
	}
	if r2.allow("5.6.7.8") {
		t.Fatal("ten bad tokens must block")
	}
}

func TestNormalizePhone(t *testing.T) {
	if p, _ := NormalizePhone("9048300196", "IN"); p != "919048300196" {
		t.Fatalf("got %s", p)
	}
	if _, err := NormalizePhone("12", "IN"); err == nil {
		t.Fatal("short number")
	}
}
