package controllers

import (
	"bytes"
	commonModels "cloudhouse/backend/common/models"
	"cloudhouse/backend/config"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"
)

/* Plan sync, product -> ERP (plan sync contract v1, sections 3, 4 and 6).
 *
 * "Save here, sync later": a tier change made in this console commits the tier and one plan_sync_outbox row in the
 * same transaction (tiers.sync_state becomes 'pending'), then a goroutine tries to deliver it at once. Whatever could
 * not be delivered is retried by RunPlanSyncOutbox (every minute, from the scheduler), oldest first per plan, with
 * backoff min(2^attempts, 60) minutes. The user's save never waits for, or fails because of, the ERP.
 *
 * Delivery is a signed POST to {ERP_SYNC_URL}/product-sync/{ERP_SYNC_KIND}/plans with
 *   X-Product-Sync-Timestamp: <unix seconds>
 *   X-Product-Sync-Signature: hex(HMAC_SHA256(ERP_SYNC_SECRET, timestamp + "." + raw_body))
 * An upsert is rebuilt from the tier as it is at delivery time (the latest state wins); a delete is sent from the
 * snapshot stored with it. On success the row is deleted, the ERP's plan id is stored in tiers.erp_plan_id and, with
 * nothing left queued for the plan, sync_state goes back to 'synced'.
 *
 * With ERP_SYNC_URL or ERP_SYNC_SECRET empty the sync is off: nothing is queued, and that is logged once. */

const (
	planSyncUpsert      = "upsert"
	planSyncDelete      = "delete"
	erpPlanSyncHeader   = "X-Erp-Plan-Sync"
	planSyncTimestampHd = "X-Product-Sync-Timestamp"
	planSyncSignatureHd = "X-Product-Sync-Signature"
	planSyncTimeout     = 10 * time.Second
	planSyncMaxWait     = 60 * time.Minute
	planSyncBatch       = 100
)

// planSyncPayload is the wire body (contract section 3); the same JSON both directions, snake_case.
type planSyncPayload struct {
	Event          string          `json:"event"`
	ERPPlanID      *int64          `json:"erp_plan_id"`
	ProductPlanID  *int64          `json:"product_plan_id"`
	Name           string          `json:"name"`
	Description    string          `json:"description"`
	Status         string          `json:"status"`
	Price          float64         `json:"price"`
	AMCAmount      float64         `json:"amc_amount"`
	SeatFee        float64         `json:"seat_fee"`
	PackageID      *int64          `json:"package_id"`
	BranchQuota    *int64          `json:"branch_quota"`
	ProductOptions map[string]bool `json:"product_options"`
	UpdatedAt      string          `json:"updated_at"`
}

type planSyncSettings struct {
	URL    string
	Secret string
	Kind   string
}

var planSyncOffOnce sync.Once

// planSyncConfig returns the delivery settings and whether the sync is on.
func planSyncConfig() (planSyncSettings, bool) {
	s := planSyncSettings{
		URL:    strings.TrimRight(strings.TrimSpace(config.Env.ERPSyncURL), "/"),
		Secret: strings.TrimSpace(config.Env.ERPSyncSecret),
		Kind:   strings.TrimSpace(config.Env.ERPSyncKind),
	}
	if s.Kind == "" {
		s.Kind = "gold-finance"
	}
	if s.URL == "" || s.Secret == "" {
		planSyncOffOnce.Do(func() {
			log.Println("plan sync: ERP_SYNC_URL or ERP_SYNC_SECRET is not set — plan changes are not sent to the ERP")
		})
		return s, false
	}
	return s, true
}

// endpoint is the ERP's inbound plan route for this product.
func (s planSyncSettings) endpoint() string {
	return s.URL + "/product-sync/" + url.PathEscape(s.Kind) + "/plans"
}

// paiseToRupees turns paise into the rupee amount the ERP stores (exact to the paisa).
func paiseToRupees(p int64) float64 {
	return float64(p) / 100
}

// branchQuotaToWire is tiers.branch_quota on the wire: 0 (unlimited) is null, the ERP's "no maximum".
func branchQuotaToWire(q uint) *int64 {
	if q == commonModels.UnlimitedBranches {
		return nil
	}
	v := int64(q)
	return &v
}

func tierStatus(active bool) string {
	if active {
		return "active"
	}
	return "inactive"
}

// tierPayload maps a tier to the wire body. Gold plans have no description, seat fee, package or POS options.
func tierPayload(t commonModels.Tier, event string) planSyncPayload {
	id := int64(t.ID)
	return planSyncPayload{
		Event:         event,
		ERPPlanID:     t.ERPPlanID,
		ProductPlanID: &id,
		Name:          t.Name,
		Description:   "",
		Status:        tierStatus(t.IsActive),
		Price:         paiseToRupees(t.LicensePricePaise),
		AMCAmount:     paiseToRupees(t.AMCPaise),
		SeatFee:       0,
		BranchQuota:   branchQuotaToWire(t.BranchQuota),
		UpdatedAt:     t.UpdatedAt.UTC().Format(time.RFC3339Nano),
	}
}

// signPlanSync is the X-Product-Sync-Signature value: hex(HMAC_SHA256(secret, timestamp + "." + raw_body)).
func signPlanSync(secret string, timestamp int64, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(strconv.FormatInt(timestamp, 10)))
	mac.Write([]byte("."))
	mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}

// planSyncBackoff is how long a row waits after its attempts-th failed delivery: min(2^attempts, 60) minutes.
func planSyncBackoff(attempts int) time.Duration {
	if attempts < 0 {
		attempts = 0
	}
	if attempts >= 6 { // 2^6 = 64 minutes, past the cap
		return planSyncMaxWait
	}
	return time.Duration(1<<attempts) * time.Minute
}

// clipText shortens s to at most n bytes without splitting a character (postgres refuses broken UTF-8).
func clipText(s string, n int) string {
	s = strings.ReplaceAll(s, "\x00", "")
	if len(s) <= n {
		return s
	}
	s = s[:n]
	for len(s) > 0 && !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s
}

// queuePlanSync records one change for the ERP inside the caller's transaction. An upsert marks the tier pending.
func queuePlanSync(tx *gorm.DB, t commonModels.Tier, event string) error {
	body, err := json.Marshal(tierPayload(t, event))
	if err != nil {
		return err
	}
	if err := tx.Exec(`INSERT INTO plan_sync_outbox (plan_id, event, payload) VALUES (?, ?, ?::jsonb)`,
		t.ID, event, string(body)).Error; err != nil {
		return fmt.Errorf("queueing the plan for the ERP: %w", err)
	}
	if event != planSyncUpsert {
		return nil
	}
	return tx.Exec(`UPDATE tiers SET sync_state = ? WHERE id = ?`, commonModels.PlanSyncPending, t.ID).Error
}

// kickPlanSync tries to deliver a plan's queued changes right after the save, without making the save wait.
func kickPlanSync(s planSyncSettings, planID uint) {
	go func() {
		defer func() {
			if r := recover(); r != nil {
				log.Printf("plan sync: delivering plan %d panicked: %v", planID, r)
			}
		}()
		deliverPlanSync(context.Background(), s, int64(planID), true)
	}()
}

// RunPlanSyncOutbox delivers every plan whose oldest queued change is due. The scheduler calls it every minute.
func RunPlanSyncOutbox(ctx context.Context) {
	s, on := planSyncConfig()
	if !on || config.BaseDB == nil {
		return
	}
	var planIDs []int64
	err := config.BaseDB.WithContext(config.AllowCrossTenant(ctx)).Raw(`
		SELECT o.plan_id FROM plan_sync_outbox o
		WHERE o.id = (SELECT min(i.id) FROM plan_sync_outbox i WHERE i.plan_id = o.plan_id)
		  AND o.next_attempt_at <= now()
		ORDER BY o.id
		LIMIT ?`, planSyncBatch).Scan(&planIDs).Error
	if err != nil {
		log.Printf("plan sync: reading the outbox: %v", err)
		return
	}
	for _, id := range planIDs {
		deliverPlanSync(ctx, s, id, false)
	}
}

type planSyncRow struct {
	ID            int64
	PlanID        int64
	Event         string
	Payload       string
	Attempts      int
	NextAttemptAt time.Time
}

// planSyncMu keeps one delivery at a time in this process, so the immediate attempt and the worker never send the
// same row twice.
var planSyncMu sync.Mutex

// deliverPlanSync sends a plan's queued changes oldest first and stops at the first failure, so the ERP never sees
// them out of order. force ignores the backoff (a fresh save from the console retries at once).
func deliverPlanSync(ctx context.Context, s planSyncSettings, planID int64, force bool) {
	planSyncMu.Lock()
	defer planSyncMu.Unlock()
	db := config.BaseDB.WithContext(config.AllowCrossTenant(ctx))
	var rows []planSyncRow
	if err := db.Raw(`SELECT id, plan_id, event, payload::text AS payload, attempts, next_attempt_at
		FROM plan_sync_outbox WHERE plan_id = ? ORDER BY id`, planID).Scan(&rows).Error; err != nil {
		log.Printf("plan sync: reading plan %d's queue: %v", planID, err)
		return
	}
	if len(rows) == 0 || (!force && rows[0].NextAttemptAt.After(time.Now())) {
		return
	}
	for _, r := range rows {
		if err := deliverPlanSyncRow(ctx, db, s, r); err != nil {
			recordPlanSyncFailure(db, r, err)
			return
		}
	}
	if err := db.Exec(`UPDATE tiers SET sync_state = ?, sync_error = ''
		WHERE id = ? AND NOT EXISTS (SELECT 1 FROM plan_sync_outbox WHERE plan_id = ?)`,
		commonModels.PlanSyncSynced, planID, planID).Error; err != nil {
		log.Printf("plan sync: marking plan %d synced: %v", planID, err)
	}
}

func deliverPlanSyncRow(ctx context.Context, db *gorm.DB, s planSyncSettings, r planSyncRow) error {
	body := []byte(r.Payload)
	var tier *commonModels.Tier
	if r.Event == planSyncUpsert {
		var t commonModels.Tier
		err := db.First(&t, r.PlanID).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			// Deleted since it was queued; its delete row (if any) follows.
			return db.Exec(`DELETE FROM plan_sync_outbox WHERE id = ?`, r.ID).Error
		}
		if err != nil {
			return err
		}
		if body, err = json.Marshal(tierPayload(t, planSyncUpsert)); err != nil {
			return err
		}
		tier = &t
	}
	reqCtx, cancel := context.WithTimeout(ctx, planSyncTimeout)
	defer cancel()
	erpPlanID, err := postPlanToERP(reqCtx, s, body, time.Now())
	if err != nil {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`DELETE FROM plan_sync_outbox WHERE id = ?`, r.ID).Error; err != nil {
			return err
		}
		if tier == nil || erpPlanID <= 0 || (tier.ERPPlanID != nil && *tier.ERPPlanID == erpPlanID) {
			return nil
		}
		// The link only: updated_at stays, so storing it never looks like a new change.
		if err := tx.Exec(`UPDATE tiers SET erp_plan_id = ? WHERE id = ?`, erpPlanID, tier.ID).Error; err != nil {
			return fmt.Errorf("storing the ERP plan id %d: %w", erpPlanID, err)
		}
		return nil
	})
}

func recordPlanSyncFailure(db *gorm.DB, r planSyncRow, cause error) {
	msg := clipText(strings.ToValidUTF8(cause.Error(), "?"), 500)
	attempts := r.Attempts + 1
	wait := planSyncBackoff(attempts)
	if err := db.Exec(`UPDATE plan_sync_outbox SET attempts = ?, last_error = ?, next_attempt_at = ? WHERE id = ?`,
		attempts, msg, time.Now().Add(wait), r.ID).Error; err != nil {
		log.Printf("plan sync: recording a failed delivery for plan %d: %v", r.PlanID, err)
	}
	if err := db.Exec(`UPDATE tiers SET sync_state = ?, sync_error = ? WHERE id = ?`,
		commonModels.PlanSyncPending, msg, r.PlanID).Error; err != nil {
		log.Printf("plan sync: recording the error on plan %d: %v", r.PlanID, err)
	}
	log.Printf("plan sync: plan %d %s not delivered (attempt %d, next in %s): %s", r.PlanID, r.Event, attempts, wait, msg)
}

var planSyncHTTP = &http.Client{Timeout: planSyncTimeout}

// postPlanToERP sends one signed payload and returns the ERP's plan id (0 when the answer carries none).
func postPlanToERP(ctx context.Context, s planSyncSettings, body []byte, now time.Time) (int64, error) {
	ts := now.Unix()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.endpoint(), bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(planSyncTimestampHd, strconv.FormatInt(ts, 10))
	req.Header.Set(planSyncSignatureHd, signPlanSync(s.Secret, ts, body))
	res, err := planSyncHTTP.Do(req)
	if err != nil {
		return 0, fmt.Errorf("the ERP could not be reached: %w", err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	var out struct {
		Success bool   `json:"success"`
		Error   string `json:"error"`
		Data    struct {
			ERPPlanID *int64 `json:"erp_plan_id"`
		} `json:"data"`
	}
	decodeErr := json.Unmarshal(raw, &out)
	if res.StatusCode < 200 || res.StatusCode > 299 || decodeErr != nil || !out.Success {
		msg := strings.TrimSpace(out.Error)
		if msg == "" {
			msg = strings.TrimSpace(string(raw))
		}
		return 0, fmt.Errorf("the ERP answered %d: %s", res.StatusCode, clipText(strings.ToValidUTF8(msg, "?"), 300))
	}
	if out.Data.ERPPlanID == nil {
		return 0, nil
	}
	return *out.Data.ERPPlanID, nil
}
