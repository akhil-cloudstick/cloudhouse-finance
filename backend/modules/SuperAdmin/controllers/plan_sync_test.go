package controllers

import (
	commonModels "cloudhouse/backend/common/models"
	"cloudhouse/backend/config"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func int64p(v int64) *int64 { return &v }

func TestTierPayloadMapping(t *testing.T) {
	updated := time.Date(2026, 12, 3, 10, 30, 0, 0, time.FixedZone("IST", 5*3600+1800))
	tier := commonModels.Tier{
		ID: 3, Name: "Standard", BranchQuota: 5, IsActive: true,
		PriceInPaise: 99900, RazorpayPlanID: "plan_x", // the Razorpay price: never on the wire
		LicensePricePaise: 2000000, AMCPaise: 400000, ERPPlanID: int64p(12), UpdatedAt: updated,
	}
	raw, err := json.Marshal(tierPayload(tier, planSyncUpsert))
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"event": "upsert", "erp_plan_id": 12.0, "product_plan_id": 3.0, "name": "Standard", "description": "",
		"status": "active", "price": 20000.0, "amc_amount": 4000.0, "seat_fee": 0.0, "package_id": nil,
		"branch_quota": 5.0, "product_options": nil, "updated_at": "2026-12-03T05:00:00Z",
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %#v, want %#v", k, got[k], v)
		}
	}
	if len(got) != len(want) {
		t.Errorf("payload has %d keys, want exactly the contract's %d: %s", len(got), len(want), raw)
	}
	if strings.Contains(string(raw), "99900") || strings.Contains(string(raw), "plan_x") {
		t.Errorf("the Razorpay price or plan id leaked into the payload: %s", raw)
	}
	if _, err := time.Parse(time.RFC3339, got["updated_at"].(string)); err != nil {
		t.Errorf("updated_at is not RFC3339: %v", err)
	}

	// Unlimited branches (0) is null on the wire; inactive is "inactive"; an unlinked plan has erp_plan_id null.
	tier.BranchQuota, tier.IsActive, tier.ERPPlanID, tier.LicensePricePaise, tier.AMCPaise = 0, false, nil, 199999, 5
	raw, _ = json.Marshal(tierPayload(tier, planSyncDelete))
	got = nil
	_ = json.Unmarshal(raw, &got)
	if v, ok := got["branch_quota"]; !ok || v != nil {
		t.Errorf("unlimited branch_quota = %#v (present %t), want null", v, ok)
	}
	if got["status"] != "inactive" || got["event"] != "delete" {
		t.Errorf("status/event = %v/%v, want inactive/delete", got["status"], got["event"])
	}
	if v, ok := got["erp_plan_id"]; !ok || v != nil {
		t.Errorf("unlinked erp_plan_id = %#v, want null", v)
	}
	if got["price"] != 1999.99 || got["amc_amount"] != 0.05 {
		t.Errorf("price/amc = %v/%v, want 1999.99/0.05 (paise / 100)", got["price"], got["amc_amount"])
	}
}

func TestBranchQuotaWire(t *testing.T) {
	for _, tc := range []struct {
		in   *int64
		want uint
	}{{nil, 0}, {int64p(0), 0}, {int64p(1), 1}, {int64p(25), 25}} {
		got, err := branchQuotaFromWire(tc.in)
		if err != nil || got != tc.want {
			t.Errorf("branchQuotaFromWire(%v) = %d, %v; want %d", tc.in, got, err, tc.want)
		}
	}
	for _, bad := range []int64{-1, tierBranchQuotaMax + 1} {
		if _, err := branchQuotaFromWire(int64p(bad)); err == nil {
			t.Errorf("branchQuotaFromWire(%d) accepted, want an error", bad)
		}
	}
	if branchQuotaToWire(0) != nil {
		t.Error("branchQuotaToWire(0) is not null")
	}
	if v := branchQuotaToWire(7); v == nil || *v != 7 {
		t.Errorf("branchQuotaToWire(7) = %v", v)
	}
	// Round trip: every limit survives ERP -> tier -> ERP.
	for _, q := range []uint{0, 1, 5, 100} {
		back, err := branchQuotaFromWire(branchQuotaToWire(q))
		if err != nil || back != q {
			t.Errorf("round trip of %d gave %d, %v", q, back, err)
		}
	}
}

func TestTierPlanRequestBranchQuota(t *testing.T) {
	decode := func(body string) tierPlanRequest {
		t.Helper()
		var r tierPlanRequest
		if err := json.Unmarshal([]byte(body), &r); err != nil {
			t.Fatalf("decoding %s: %v", body, err)
		}
		return r
	}
	cases := []struct {
		body  string
		set   bool
		quota uint
	}{
		{`{"name":"A","branch_quota":null}`, true, 0},
		{`{"name":"A","branch_quota":0}`, true, 0},
		{`{"name":"A","branch_quota":7}`, true, 7},
	}
	for _, tc := range cases {
		in, err := decode(tc.body).input(true)
		if err != nil || in.BranchQuota == nil || *in.BranchQuota != tc.quota {
			t.Errorf("%s: quota %v, err %v; want %d", tc.body, in.BranchQuota, err, tc.quota)
		}
	}
	// Absent: required on create, "unchanged" on update.
	if _, err := decode(`{"name":"A"}`).input(true); err == nil {
		t.Error("create without branch_quota accepted")
	}
	in, err := decode(`{"name":"A"}`).input(false)
	if err != nil || in.BranchQuota != nil {
		t.Errorf("update without branch_quota: %v, %v; want unchanged", in.BranchQuota, err)
	}
	if _, err := decode(`{"branch_quota":-3}`).input(false); err == nil {
		t.Error("negative branch_quota accepted")
	}
	var r tierPlanRequest
	if err := json.Unmarshal([]byte(`{"branch_quota":"five"}`), &r); err == nil {
		t.Error("a non-number branch_quota decoded")
	}
}

func TestValidateTierPlanInput(t *testing.T) {
	name := func(s string) *string { return &s }
	if _, err := validateTierPlanInput(TierPlanInput{Name: name("  ")}, true); err == nil {
		t.Error("blank name accepted")
	}
	if _, err := validateTierPlanInput(TierPlanInput{}, true); err == nil {
		t.Error("create without a name accepted")
	}
	if _, err := validateTierPlanInput(TierPlanInput{}, false); err != nil {
		t.Errorf("an empty update refused: %v", err)
	}
	if _, err := validateTierPlanInput(TierPlanInput{Name: name(strings.Repeat("é", tierNameMax+1))}, true); err == nil {
		t.Error("over-long name accepted")
	}
	one := uint(1)
	if in, err := validateTierPlanInput(TierPlanInput{Name: name(" Gold "), BranchQuota: &one}, true); err != nil || *in.Name != "Gold" {
		t.Errorf("name not trimmed: %v %v", in.Name, err)
	}
	if _, err := validateTierPlanInput(TierPlanInput{Name: name("Gold")}, true); err == nil {
		t.Error("create without a branch limit accepted")
	}
	for _, bad := range []TierPlanInput{
		{LicensePricePaise: int64p(-1)},
		{AMCPaise: int64p(-1)},
		{ERPPlanID: int64p(0)},
	} {
		if _, err := validateTierPlanInput(bad, false); err == nil {
			t.Errorf("%+v accepted", bad)
		}
	}
}

func TestSignPlanSync(t *testing.T) {
	body := []byte(`{"event":"upsert","product_plan_id":3}`)
	// Independent vector: python3 hmac.new(b"test-secret", b"1700000000." + body, sha256).hexdigest()
	const want = "3e9cec48f4b07b6334243f1c27cff5c55af28b316de84b13928ed5a7eb0faeea"
	if got := signPlanSync("test-secret", 1700000000, body); got != want {
		t.Fatalf("signature = %s, want %s", got, want)
	}
	if signPlanSync("test-secret", 1700000001, body) == want {
		t.Error("the timestamp is not part of the signature")
	}
	if signPlanSync("other-secret", 1700000000, body) == want {
		t.Error("the secret is not part of the signature")
	}
	if signPlanSync("test-secret", 1700000000, append(body, ' ')) == want {
		t.Error("the raw body is not part of the signature")
	}
}

// No echo: only the ERP's own sync (an "erp:" session AND the header) skips the push back to the ERP.
func TestIsERPPlanSync(t *testing.T) {
	cases := []struct {
		header, username string
		want             bool
	}{
		{"1", "erp:42", true},
		{" 1 ", "erp:system", true},
		{"", "erp:42", false},     // an ERP employee editing in the console: a local change, sent to the ERP
		{"0", "erp:42", false},    // only "1" counts
		{"1", "admin", false},     // a password super admin cannot suppress the push with the header
		{"1", "erpadmin", false},  // the prefix includes the colon
		{"true", "erp:42", false}, // the contract's value is exactly 1
	}
	for _, tc := range cases {
		if got := isERPPlanSync(tc.header, tc.username); got != tc.want {
			t.Errorf("isERPPlanSync(%q, %q) = %t, want %t", tc.header, tc.username, got, tc.want)
		}
	}
	if planReason(planWriteOrigin{FromERP: true}, "") != erpSyncReason {
		t.Error("an ERP sync without a reason is not audited as synced from the ERP")
	}
	if planReason(planWriteOrigin{}, "") != "" {
		t.Error("a console save without a reason got one made up")
	}
}

func TestPlanSyncBackoff(t *testing.T) {
	for attempts, want := range map[int]time.Duration{
		0: time.Minute, 1: 2 * time.Minute, 2: 4 * time.Minute, 5: 32 * time.Minute,
		6: 60 * time.Minute, 7: 60 * time.Minute, 50: 60 * time.Minute,
	} {
		if got := planSyncBackoff(attempts); got != want {
			t.Errorf("planSyncBackoff(%d) = %s, want %s", attempts, got, want)
		}
	}
}

func TestPlanSyncConfig(t *testing.T) {
	saved := config.Env
	t.Cleanup(func() { config.Env = saved })

	config.Env.ERPSyncURL, config.Env.ERPSyncSecret, config.Env.ERPSyncKind = "", "secret", ""
	if _, on := planSyncConfig(); on {
		t.Error("sync on without ERP_SYNC_URL")
	}
	config.Env.ERPSyncURL, config.Env.ERPSyncSecret = "https://api.example.com/api/v1", ""
	if _, on := planSyncConfig(); on {
		t.Error("sync on without ERP_SYNC_SECRET")
	}
	config.Env.ERPSyncURL, config.Env.ERPSyncSecret = "https://api.example.com/api/v1/", "secret"
	s, on := planSyncConfig()
	if !on {
		t.Fatal("sync off with URL and secret set")
	}
	if got := s.endpoint(); got != "https://api.example.com/api/v1/product-sync/gold-finance/plans" {
		t.Errorf("endpoint = %s", got)
	}
}

func TestPostPlanToERP(t *testing.T) {
	const secret = "test-secret"
	now := time.Unix(1764750000, 0)
	var gotPath, gotBody string
	var sigOK bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		gotPath, gotBody = r.Method+" "+r.URL.Path, string(raw)
		ts := r.Header.Get("X-Product-Sync-Timestamp")
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write([]byte(ts + "." + string(raw)))
		sigOK = ts == strconv.FormatInt(now.Unix(), 10) &&
			hmac.Equal([]byte(hex.EncodeToString(mac.Sum(nil))), []byte(r.Header.Get("X-Product-Sync-Signature"))) &&
			r.Header.Get("Content-Type") == "application/json"
		if strings.Contains(string(raw), `"name":"Refused"`) {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"success":false,"error":"bad signature"}`))
			return
		}
		if strings.Contains(string(raw), `"name":"Odd"`) {
			_, _ = w.Write([]byte(`{"success":false,"error":"unknown kind"}`))
			return
		}
		_, _ = w.Write([]byte(`{"success":true,"data":{"erp_plan_id":42}}`))
	}))
	defer srv.Close()
	s := planSyncSettings{URL: srv.URL + "/api/v1", Secret: secret, Kind: "gold-finance"}

	body, _ := json.Marshal(tierPayload(commonModels.Tier{ID: 3, Name: "Standard", BranchQuota: 5, IsActive: true}, planSyncUpsert))
	id, err := postPlanToERP(context.Background(), s, body, now)
	if err != nil || id != 42 {
		t.Fatalf("postPlanToERP = %d, %v; want 42", id, err)
	}
	if gotPath != "POST /api/v1/product-sync/gold-finance/plans" {
		t.Errorf("request = %s", gotPath)
	}
	if gotBody != string(body) {
		t.Errorf("body changed on the way: %s", gotBody)
	}
	if !sigOK {
		t.Error("timestamp/signature/content type did not verify the way the contract says")
	}

	body, _ = json.Marshal(tierPayload(commonModels.Tier{ID: 4, Name: "Refused"}, planSyncUpsert))
	if _, err := postPlanToERP(context.Background(), s, body, now); err == nil || !strings.Contains(err.Error(), "401") || !strings.Contains(err.Error(), "bad signature") {
		t.Errorf("a 401 gave %v, want an error naming the status and the ERP's message", err)
	}
	body, _ = json.Marshal(tierPayload(commonModels.Tier{ID: 5, Name: "Odd"}, planSyncUpsert))
	if _, err := postPlanToERP(context.Background(), s, body, now); err == nil {
		t.Error(`a 200 with "success":false counted as delivered`)
	}
	srv.Close()
	if _, err := postPlanToERP(context.Background(), s, body, now); err == nil {
		t.Error("an unreachable ERP counted as delivered")
	}
}

func TestClipText(t *testing.T) {
	s := strings.Repeat("₹", 10) // 3 bytes each
	got := clipText(s, 10)
	if !utf8.ValidString(got) || len(got) > 10 || got != strings.Repeat("₹", 3) {
		t.Errorf("clipText = %q", got)
	}
	if clipText("a\x00b", 10) != "ab" {
		t.Error("NUL bytes kept (postgres text refuses them)")
	}
}
