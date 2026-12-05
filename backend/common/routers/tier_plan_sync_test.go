package routers

import (
	"cloudhouse/backend/config"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// TestTierPlanSync drives the plan routes end to end against a scratch database (MT_TEST_DB) with the ERP down:
// a console change is saved and queued (never blocked), the ERP's own sync is stored and never queued back, the
// Razorpay price is never touched, and a delete falls back to inactive while a business is on the plan.
func TestTierPlanSync(t *testing.T) {
	const secret = "plan-sync-test-secret"
	var signed, unsigned atomic.Int32
	erp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write([]byte(r.Header.Get("X-Product-Sync-Timestamp") + "." + string(raw)))
		if r.URL.Path == "/api/v1/product-sync/gold-finance/plans" &&
			hmac.Equal([]byte(hex.EncodeToString(mac.Sum(nil))), []byte(r.Header.Get("X-Product-Sync-Signature"))) {
			signed.Add(1)
		} else {
			unsigned.Add(1)
		}
		// The ERP is down: every change must stay queued.
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"success":false,"error":"maintenance"}`))
	}))
	defer erp.Close()
	t.Setenv("ERP_SYNC_URL", erp.URL+"/api/v1")
	t.Setenv("ERP_SYNC_SECRET", secret)
	h := newHarness(t)
	stamp := time.Now().UnixNano()
	_, saTok := h.newSuperAdminUser(t, fmt.Sprintf("tierplanprobe-%d", stamp))
	_, erpTok := h.newSuperAdminUser(t, fmt.Sprintf("erp:tierplanprobe-%d", stamp))
	ctx := config.AllowCrossTenant(t.Context())

	send := func(tok, method, path, body string, erpSync bool) (int, string) {
		t.Helper()
		req := httptest.NewRequest(method, h.selfPath(t, path, tok), strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+tok)
		if erpSync {
			req.Header.Set("X-Erp-Plan-Sync", "1")
		}
		rec := httptest.NewRecorder()
		h.router.ServeHTTP(rec, req)
		raw, _ := io.ReadAll(rec.Body)
		return rec.Code, string(raw)
	}
	type tierRow struct {
		ID                uint   `json:"id"`
		Name              string `json:"name"`
		BranchQuota       uint   `json:"branch_quota"`
		PriceInPaise      int64  `json:"price_in_paise"`
		IsActive          bool   `json:"is_active"`
		LicensePricePaise int64  `json:"license_price_paise"`
		AMCPaise          int64  `json:"amc_paise"`
		ERPPlanID         *int64 `json:"erp_plan_id"`
		SyncState         string `json:"sync_state"`
	}
	readTier := func(body string) tierRow {
		t.Helper()
		var out struct {
			Data tierRow `json:"data"`
		}
		if err := jsonUnmarshal(body, &out); err != nil || out.Data.ID == 0 {
			t.Fatalf("reading tier: %v: %s", err, truncate(body))
		}
		return out.Data
	}
	queued := func(id uint) (n int64) {
		t.Helper()
		if err := h.db.WithContext(ctx).Raw(`SELECT count(*) FROM plan_sync_outbox WHERE plan_id = ?`, id).Scan(&n).Error; err != nil {
			t.Fatalf("counting outbox rows: %v", err)
		}
		return n
	}

	// 1. A console create is saved at once (the ERP being down does not fail it) and queued.
	code, body := send(saTok, http.MethodPost, "/api/v1/superadmin/users/:user_id/tiers",
		fmt.Sprintf(`{"name":"Probe Local %d","branch_quota":null,"is_active":true,"license_price_paise":2000000,"amc_paise":400000,"reason":"probe"}`, stamp), false)
	if code != http.StatusOK {
		t.Fatalf("console create: %d: %s", code, truncate(body))
	}
	local := readTier(body)
	if local.BranchQuota != 0 || local.LicensePricePaise != 2000000 || local.AMCPaise != 400000 || local.SyncState != "pending" || local.ERPPlanID != nil {
		t.Errorf("console create stored %+v, want unlimited, 2000000/400000 paise, pending, unlinked", local)
	}
	if n := queued(local.ID); n != 1 {
		t.Errorf("console create queued %d outbox rows, want 1", n)
	}

	// 2. The Razorpay price set with "Set price" survives a plan edit.
	if code, body := send(saTok, http.MethodPatch, fmt.Sprintf("/api/v1/superadmin/users/:user_id/tiers/%d/price", local.ID),
		`{"price_in_paise":99900,"reason":"probe"}`, false); code != http.StatusOK {
		t.Fatalf("set price: %d: %s", code, truncate(body))
	}
	code, body = send(saTok, http.MethodPatch, fmt.Sprintf("/api/v1/superadmin/users/:user_id/tiers/%d", local.ID),
		`{"branch_quota":3,"amc_paise":500000,"reason":"probe"}`, false)
	if code != http.StatusOK {
		t.Fatalf("console update: %d: %s", code, truncate(body))
	}
	edited := readTier(body)
	if edited.PriceInPaise != 99900 || edited.BranchQuota != 3 || edited.AMCPaise != 500000 || edited.LicensePricePaise != 2000000 {
		t.Errorf("after the edit: %+v, want price 99900 kept, quota 3, amc 500000, licence unchanged", edited)
	}
	if n := queued(local.ID); n != 2 {
		t.Errorf("after the console edit %d outbox rows, want 2", n)
	}

	// 3. The header from a password super admin is ignored: still queued.
	if code, body := send(saTok, http.MethodPatch, fmt.Sprintf("/api/v1/superadmin/users/:user_id/tiers/%d", local.ID),
		`{"erp_plan_id":987654,"reason":"probe"}`, true); code != http.StatusOK {
		t.Fatalf("header from a password session: %d: %s", code, truncate(body))
	} else if readTier(body).ERPPlanID != nil {
		t.Errorf("a password super admin set erp_plan_id: %s", truncate(body))
	}
	if n := queued(local.ID); n != 3 {
		t.Errorf("a password session's write with the header queued %d rows in all, want 3", n)
	}

	// 4. The ERP's own sync is stored with its plan id and never queued back.
	erpPlanID := stamp % 1000000000
	code, body = send(erpTok, http.MethodPost, "/api/v1/superadmin/users/:user_id/tiers",
		fmt.Sprintf(`{"name":"Probe ERP %d","branch_quota":5,"is_active":false,"license_price_paise":100,"amc_paise":0,"erp_plan_id":%d}`, stamp, erpPlanID), true)
	if code != http.StatusOK {
		t.Fatalf("ERP create: %d: %s", code, truncate(body))
	}
	fromERP := readTier(body)
	if fromERP.ERPPlanID == nil || *fromERP.ERPPlanID != erpPlanID || fromERP.SyncState != "synced" || fromERP.IsActive || fromERP.BranchQuota != 5 {
		t.Errorf("ERP create stored %+v, want linked to %d, synced, inactive, 5 branches", fromERP, erpPlanID)
	}
	// The ERP retrying the same create updates that plan instead of failing or duplicating it.
	code, body = send(erpTok, http.MethodPost, "/api/v1/superadmin/users/:user_id/tiers",
		fmt.Sprintf(`{"name":"Probe ERP %d","branch_quota":0,"is_active":true,"license_price_paise":100,"amc_paise":0,"erp_plan_id":%d}`, stamp, erpPlanID), true)
	if code != http.StatusOK || readTier(body).ID != fromERP.ID {
		t.Fatalf("ERP create retried: %d: %s, want the same plan %d", code, truncate(body), fromERP.ID)
	}
	if code, body := send(erpTok, http.MethodPatch, fmt.Sprintf("/api/v1/superadmin/users/:user_id/tiers/%d", fromERP.ID),
		`{"name":"Probe ERP renamed `+fmt.Sprint(stamp)+`","reason":"Synced from the ERP"}`, true); code != http.StatusOK {
		t.Fatalf("ERP update: %d: %s", code, truncate(body))
	}
	if n := queued(fromERP.ID); n != 0 {
		t.Errorf("NO-ECHO BROKEN: the ERP's own writes queued %d rows back to the ERP", n)
	}
	// An ERP employee editing in the console (no header) is a local change: queued.
	if code, body := send(erpTok, http.MethodPatch, fmt.Sprintf("/api/v1/superadmin/users/:user_id/tiers/%d", fromERP.ID),
		`{"amc_paise":100,"reason":"probe"}`, false); code != http.StatusOK {
		t.Fatalf("ERP employee console edit: %d: %s", code, truncate(body))
	}
	if n := queued(fromERP.ID); n != 1 {
		t.Errorf("an ERP employee's console edit queued %d rows, want 1", n)
	}

	// 5. Delete: a plan a business is on becomes inactive; an unused one is deleted and only its delete stays queued.
	planProbeBusiness(t, h, saTok, local.ID)
	code, body = send(saTok, http.MethodDelete, fmt.Sprintf("/api/v1/superadmin/users/:user_id/tiers/%d", local.ID), `{"reason":"probe"}`, false)
	if code != http.StatusOK || !strings.Contains(body, `"deactivated":true`) || !strings.Contains(body, `"deleted":false`) {
		t.Errorf("deleting a plan in use: %d: %s, want made inactive", code, truncate(body))
	}
	code, body = send(saTok, http.MethodDelete, fmt.Sprintf("/api/v1/superadmin/users/:user_id/tiers/%d", fromERP.ID), `{"reason":"probe"}`, false)
	if code != http.StatusOK || !strings.Contains(body, `"deleted":true`) {
		t.Errorf("deleting an unused plan: %d: %s", code, truncate(body))
	}
	var events []string
	h.db.WithContext(ctx).Raw(`SELECT event FROM plan_sync_outbox WHERE plan_id = ? ORDER BY id`, fromERP.ID).Scan(&events)
	if len(events) != 1 || events[0] != "delete" {
		t.Errorf("after deleting, the plan's queue is %v, want just [delete]", events)
	}

	// 6. The immediate attempts reached the (down) ERP signed per the contract, and nothing went out unsigned.
	deadline := time.Now().Add(5 * time.Second)
	for signed.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if signed.Load() == 0 || unsigned.Load() != 0 {
		t.Errorf("ERP saw %d signed and %d unsigned/misrouted deliveries, want >0 and 0", signed.Load(), unsigned.Load())
	}

	h.db.WithContext(ctx).Exec(`DELETE FROM plan_sync_outbox WHERE plan_id IN (?, ?)`, local.ID, fromERP.ID)
}
