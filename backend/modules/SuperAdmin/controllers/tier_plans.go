package controllers

import (
	"bytes"
	"cloudhouse/backend/auth"
	common "cloudhouse/backend/common/controllers"
	commonModels "cloudhouse/backend/common/models"
	"cloudhouse/backend/config"
	"cloudhouse/backend/modules/SuperAdmin/models"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/labstack/echo/v4"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

/* Plans (tiers) created, edited and deleted from the super admin console — and by the CloudHouse ERP, which keeps
 * the same plans (plan sync contract v1, section 5).
 *
 * A change made here is saved together with an outbox row and sent to the ERP (see plan_sync.go). A change the ERP
 * itself sends — an ERP session (an "erp:" super admin account) with the header X-Erp-Plan-Sync: 1 — is saved as it
 * is, may set the tier's erp_plan_id, and is never sent back. price_in_paise and razorpay_plan_id (the Razorpay
 * subscription price, "Set price") are never touched by these routes. */

const (
	tierNameMax        = 60
	tierBranchQuotaMax = 100000
	erpSyncReason      = "Synced from the ERP"
)

// optionalQuota is branch_quota in a request body: absent (Set false), null or 0 (unlimited), or a number of branches.
type optionalQuota struct {
	Set   bool
	Value *int64
}

func (o *optionalQuota) UnmarshalJSON(b []byte) error {
	o.Set = true
	if string(bytes.TrimSpace(b)) == "null" {
		o.Value = nil
		return nil
	}
	var n int64
	if err := json.Unmarshal(b, &n); err != nil {
		return err
	}
	o.Value = &n
	return nil
}

type tierPlanRequest struct {
	Name              *string       `json:"name"`
	BranchQuota       optionalQuota `json:"branch_quota"`
	IsActive          *bool         `json:"is_active"`
	LicensePricePaise *int64        `json:"license_price_paise"`
	AMCPaise          *int64        `json:"amc_paise"`
	ERPPlanID         *int64        `json:"erp_plan_id"`
	Reason            string        `json:"reason"`
}

// TierPlanInput is one create or update. A nil field is left as it is (on create: the default).
type TierPlanInput struct {
	Name              *string
	BranchQuota       *uint // 0 = unlimited
	IsActive          *bool
	LicensePricePaise *int64
	AMCPaise          *int64
	ERPPlanID         *int64 // stored only for a write from the ERP's own sync
}

// planWriteOrigin says where a plan write came from. FromERP writes are the ERP's sync: stored, never queued back.
type planWriteOrigin struct {
	FromERP bool
}

// TierDeleteResult is DELETE's answer: the tier was deleted, or (still used by a business) made inactive instead.
type TierDeleteResult struct {
	Deleted     bool               `json:"deleted"`
	Deactivated bool               `json:"deactivated"`
	Tier        *commonModels.Tier `json:"tier,omitempty"`
}

func (r tierPlanRequest) input(create bool) (TierPlanInput, error) {
	in := TierPlanInput{Name: r.Name, IsActive: r.IsActive, LicensePricePaise: r.LicensePricePaise, AMCPaise: r.AMCPaise, ERPPlanID: r.ERPPlanID}
	if r.BranchQuota.Set {
		q, err := branchQuotaFromWire(r.BranchQuota.Value)
		if err != nil {
			return in, err
		}
		in.BranchQuota = &q
	} else if create {
		return in, common.NewBadRequest("branch_quota is required (0 or null = unlimited branches)")
	}
	return in, nil
}

// branchQuotaFromWire maps a branch limit from a request or the wire to tiers.branch_quota: null or 0 is unlimited (0).
func branchQuotaFromWire(v *int64) (uint, error) {
	if v == nil || *v == 0 {
		return commonModels.UnlimitedBranches, nil
	}
	if *v < 0 || *v > tierBranchQuotaMax {
		return 0, common.NewBadRequest(fmt.Sprintf("branch_quota must be between 0 (unlimited) and %d", tierBranchQuotaMax))
	}
	return uint(*v), nil
}

// isERPPlanSync reports whether a request is the ERP's own plan sync: the X-Erp-Plan-Sync: 1 header sent from an ERP
// session. The header alone, from a password super admin, is ignored (that write is still sent to the ERP).
func isERPPlanSync(header, username string) bool {
	return strings.TrimSpace(header) == "1" && strings.HasPrefix(username, erpUsernamePrefix)
}

func planOrigin(c echo.Context, ctx context.Context, a *models.SuperAdminUser) planWriteOrigin {
	header := c.Request().Header.Get(erpPlanSyncHeader)
	if strings.TrimSpace(header) == "" {
		return planWriteOrigin{}
	}
	u, err := findSuperAdminUserByID(ctx, a.ID)
	if err != nil {
		return planWriteOrigin{}
	}
	return planWriteOrigin{FromERP: isERPPlanSync(header, u.Username)}
}

func findSuperAdminUserByID(ctx context.Context, id uint) (*models.SuperAdminUser, error) {
	var u models.SuperAdminUser
	if err := config.BaseDB.WithContext(config.AllowCrossTenant(ctx)).First(&u, id).Error; err != nil {
		return nil, err
	}
	return &u, nil
}

func validateTierPlanInput(in TierPlanInput, create bool) (TierPlanInput, error) {
	if in.Name != nil {
		name := strings.TrimSpace(*in.Name)
		if name == "" {
			return in, common.NewBadRequest("plan name is required")
		}
		if utf8.RuneCountInString(name) > tierNameMax {
			return in, common.NewBadRequest(fmt.Sprintf("plan name must be %d characters or fewer", tierNameMax))
		}
		in.Name = &name
	} else if create {
		return in, common.NewBadRequest("plan name is required")
	}
	if create && in.BranchQuota == nil {
		return in, common.NewBadRequest("branch_quota is required (0 or null = unlimited branches)")
	}
	if in.BranchQuota != nil && *in.BranchQuota > tierBranchQuotaMax {
		return in, common.NewBadRequest(fmt.Sprintf("branch_quota must be between 0 (unlimited) and %d", tierBranchQuotaMax))
	}
	if in.LicensePricePaise != nil && *in.LicensePricePaise < 0 {
		return in, common.NewBadRequest("licence price cannot be negative")
	}
	if in.AMCPaise != nil && *in.AMCPaise < 0 {
		return in, common.NewBadRequest("AMC cannot be negative")
	}
	if in.ERPPlanID != nil && *in.ERPPlanID <= 0 {
		return in, common.NewBadRequest("erp_plan_id must be a positive id")
	}
	return in, nil
}

func tierWriteError(err error) error {
	if !isUniqueViolation(err) {
		return err
	}
	if strings.Contains(err.Error(), "erp_plan_id") {
		return common.NewConflict("this ERP plan is already linked to another plan")
	}
	return common.NewConflict("a plan with this name already exists")
}

func quotaLabel(q uint) string {
	if q == commonModels.UnlimitedBranches {
		return "unlimited"
	}
	return fmt.Sprint(q)
}

func syncNote(origin planWriteOrigin) string {
	if origin.FromERP {
		return " (from the ERP)"
	}
	return ""
}

func planReason(origin planWriteOrigin, reason string) string {
	if origin.FromERP && strings.TrimSpace(reason) == "" {
		return erpSyncReason
	}
	return reason
}

func createTierPlan(ctx context.Context, actor *models.SuperAdminUser, in TierPlanInput, origin planWriteOrigin, reason string) (*commonModels.Tier, error) {
	reason = planReason(origin, reason)
	if err := validateReason(reason); err != nil {
		return nil, err
	}
	in, err := validateTierPlanInput(in, true)
	if err != nil {
		return nil, err
	}
	if origin.FromERP {
		if existing := tierForERPCreate(ctx, in); existing != nil {
			return updateTierPlan(ctx, actor, existing.ID, in, origin, reason)
		}
	}
	cfg, push := planSyncConfig()
	push = push && !origin.FromERP
	quota := *in.BranchQuota // required on create (validateTierPlanInput)
	active := true
	if in.IsActive != nil {
		active = *in.IsActive
	}
	var license, amc int64
	if in.LicensePricePaise != nil {
		license = *in.LicensePricePaise
	}
	if in.AMCPaise != nil {
		amc = *in.AMCPaise
	}
	var erpPlanID *int64
	if origin.FromERP {
		erpPlanID = in.ERPPlanID
	}
	state := commonModels.PlanSyncSynced
	if push {
		state = commonModels.PlanSyncPending
	}
	var id uint
	err = config.BaseDB.WithContext(config.AllowCrossTenant(ctx)).Transaction(func(tx *gorm.DB) error {
		// Raw insert: GORM would replace a zero branch_quota (unlimited) and is_active=false with the column defaults.
		if err := tx.Raw(`INSERT INTO tiers (name, branch_quota, price_in_paise, is_active, license_price_paise, amc_paise,
			erp_plan_id, sync_state, sync_error, created_at, updated_at)
			VALUES (?, ?, 0, ?, ?, ?, ?, ?, '', now(), now()) RETURNING id`,
			*in.Name, quota, active, license, amc, erpPlanID, state).Scan(&id).Error; err != nil {
			return tierWriteError(err)
		}
		if !push {
			return nil
		}
		var t commonModels.Tier
		if err := tx.First(&t, id).Error; err != nil {
			return err
		}
		return queuePlanSync(tx, t, planSyncUpsert)
	})
	if err != nil {
		return nil, err
	}
	tier, err := common.FindTierByID(config.AllowCrossTenant(ctx), id)
	if err != nil {
		return nil, err
	}
	auditBusiness(ctx, actor, "create_tier", nil, tier.Name,
		fmt.Sprintf("plan created%s: branches=%s licence=%d paise amc=%d paise active=%t",
			syncNote(origin), quotaLabel(tier.BranchQuota), tier.LicensePricePaise, tier.AMCPaise, tier.IsActive), reason)
	if push {
		kickPlanSync(cfg, tier.ID)
	}
	return tier, nil
}

// tierForERPCreate finds the tier an ERP create really means: the one already linked to that ERP plan (the ERP
// retrying a create whose answer was lost), or an unlinked tier of the same name (a plan both sides already had).
func tierForERPCreate(ctx context.Context, in TierPlanInput) *commonModels.Tier {
	db := config.BaseDB.WithContext(config.AllowCrossTenant(ctx))
	var t commonModels.Tier
	if in.ERPPlanID != nil {
		if err := db.Where("erp_plan_id = ?", *in.ERPPlanID).First(&t).Error; err == nil {
			return &t
		}
	}
	if in.Name != nil {
		if err := db.Where("name = ? AND erp_plan_id IS NULL", *in.Name).First(&t).Error; err == nil {
			return &t
		}
	}
	return nil
}

func updateTierPlan(ctx context.Context, actor *models.SuperAdminUser, id uint, in TierPlanInput, origin planWriteOrigin, reason string) (*commonModels.Tier, error) {
	reason = planReason(origin, reason)
	if err := validateReason(reason); err != nil {
		return nil, err
	}
	in, err := validateTierPlanInput(in, false)
	if err != nil {
		return nil, err
	}
	cfg, push := planSyncConfig()
	push = push && !origin.FromERP
	var changes []string
	err = config.BaseDB.WithContext(config.AllowCrossTenant(ctx)).Transaction(func(tx *gorm.DB) error {
		var t commonModels.Tier
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&t, id).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return common.NewNotFound("plan not found")
			}
			return err
		}
		updates := map[string]any{}
		if in.Name != nil && *in.Name != t.Name {
			updates["name"] = *in.Name
			changes = append(changes, fmt.Sprintf("name: %s -> %s", t.Name, *in.Name))
		}
		if in.BranchQuota != nil && *in.BranchQuota != t.BranchQuota {
			updates["branch_quota"] = *in.BranchQuota
			changes = append(changes, fmt.Sprintf("branches: %s -> %s", quotaLabel(t.BranchQuota), quotaLabel(*in.BranchQuota)))
		}
		if in.IsActive != nil && *in.IsActive != t.IsActive {
			updates["is_active"] = *in.IsActive
			changes = append(changes, fmt.Sprintf("active: %t -> %t", t.IsActive, *in.IsActive))
		}
		if in.LicensePricePaise != nil && *in.LicensePricePaise != t.LicensePricePaise {
			updates["license_price_paise"] = *in.LicensePricePaise
			changes = append(changes, fmt.Sprintf("licence: %d -> %d paise", t.LicensePricePaise, *in.LicensePricePaise))
		}
		if in.AMCPaise != nil && *in.AMCPaise != t.AMCPaise {
			updates["amc_paise"] = *in.AMCPaise
			changes = append(changes, fmt.Sprintf("amc: %d -> %d paise", t.AMCPaise, *in.AMCPaise))
		}
		if origin.FromERP && in.ERPPlanID != nil && (t.ERPPlanID == nil || *t.ERPPlanID != *in.ERPPlanID) {
			updates["erp_plan_id"] = *in.ERPPlanID
			changes = append(changes, fmt.Sprintf("erp_plan_id: %s -> %d", erpIDLabel(t.ERPPlanID), *in.ERPPlanID))
		}
		if len(updates) > 0 {
			updates["updated_at"] = time.Now()
			if err := tx.Model(&commonModels.Tier{}).Where("id = ?", id).Updates(updates).Error; err != nil {
				return tierWriteError(err)
			}
		}
		// A save from this console is sent even when nothing changed, so a plan the ERP has never seen can be linked.
		if !push {
			return nil
		}
		if err := tx.First(&t, id).Error; err != nil {
			return err
		}
		return queuePlanSync(tx, t, planSyncUpsert)
	})
	if err != nil {
		return nil, err
	}
	tier, err := common.FindTierByID(config.AllowCrossTenant(ctx), id)
	if err != nil {
		return nil, err
	}
	if len(changes) > 0 || push {
		detail := "no change"
		if len(changes) > 0 {
			detail = strings.Join(changes, "; ")
		}
		auditBusiness(ctx, actor, "update_tier", nil, tier.Name, "plan updated"+syncNote(origin)+": "+detail, reason)
	}
	if push {
		kickPlanSync(cfg, tier.ID)
	}
	return tier, nil
}

func deleteTierPlan(ctx context.Context, actor *models.SuperAdminUser, id uint, origin planWriteOrigin, reason string) (*TierDeleteResult, error) {
	reason = planReason(origin, reason)
	if err := validateReason(reason); err != nil {
		return nil, err
	}
	cfg, push := planSyncConfig()
	push = push && !origin.FromERP
	var result TierDeleteResult
	var name string
	err := config.BaseDB.WithContext(config.AllowCrossTenant(ctx)).Transaction(func(tx *gorm.DB) error {
		var t commonModels.Tier
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&t, id).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return common.NewNotFound("plan not found")
			}
			return err
		}
		name = t.Name
		// Deleted businesses count too: their rows still point at the tier.
		var users int64
		if err := tx.Unscoped().Model(&commonModels.Tenant{}).Where("tier_id = ?", id).Count(&users).Error; err != nil {
			return err
		}
		if users > 0 {
			result.Deactivated = true
			if t.IsActive {
				if err := tx.Model(&commonModels.Tier{}).Where("id = ?", id).
					Updates(map[string]any{"is_active": false, "updated_at": time.Now()}).Error; err != nil {
					return err
				}
			}
			if !push {
				return nil
			}
			if err := tx.First(&t, id).Error; err != nil {
				return err
			}
			return queuePlanSync(tx, t, planSyncUpsert)
		}
		if err := tx.Delete(&commonModels.Tier{}, id).Error; err != nil {
			return err
		}
		result.Deleted = true
		// Changes still waiting for this plan are moot now; only the delete is sent.
		if err := tx.Exec(`DELETE FROM plan_sync_outbox WHERE plan_id = ? AND event = ?`, id, planSyncUpsert).Error; err != nil {
			return err
		}
		if !push {
			return nil
		}
		return queuePlanSync(tx, t, planSyncDelete)
	})
	if err != nil {
		return nil, err
	}
	if result.Deleted {
		auditBusiness(ctx, actor, "delete_tier", nil, name, "plan deleted"+syncNote(origin), reason)
	} else {
		auditBusiness(ctx, actor, "deactivate_tier", nil, name,
			"plan made inactive instead of deleted"+syncNote(origin)+": businesses are on it", reason)
		tier, err := common.FindTierByID(config.AllowCrossTenant(ctx), id)
		if err != nil {
			return nil, err
		}
		result.Tier = tier
	}
	if push {
		kickPlanSync(cfg, id)
	}
	return &result, nil
}

func erpIDLabel(id *int64) string {
	if id == nil {
		return "none"
	}
	return fmt.Sprint(*id)
}

func bindTierPlan(c echo.Context, create bool) (TierPlanInput, string, error) {
	var req tierPlanRequest
	if err := common.BindJSON(c, &req); err != nil {
		return TierPlanInput{}, "", common.NewBadRequest("invalid input")
	}
	in, err := req.input(create)
	return in, req.Reason, err
}

func CreateTierPlan(c echo.Context) error {
	in, reason, err := bindTierPlan(c, true)
	if err != nil {
		return common.FailErr(c, err)
	}
	ctx := auth.RequestContext(c)
	a := actor(c)
	rec, err := createTierPlan(ctx, a, in, planOrigin(c, ctx, a), reason)
	if err != nil {
		return common.FailErr(c, err)
	}
	return common.Success(c, http.StatusOK, rec)
}

func UpdateTierPlan(c echo.Context) error {
	id, err := common.IDParam(c, "id")
	if err != nil {
		return common.FailErr(c, err)
	}
	in, reason, err := bindTierPlan(c, false)
	if err != nil {
		return common.FailErr(c, err)
	}
	ctx := auth.RequestContext(c)
	a := actor(c)
	rec, err := updateTierPlan(ctx, a, id, in, planOrigin(c, ctx, a), reason)
	if err != nil {
		return common.FailErr(c, err)
	}
	return common.Success(c, http.StatusOK, rec)
}

func DeleteTierPlan(c echo.Context) error {
	id, err := common.IDParam(c, "id")
	if err != nil {
		return common.FailErr(c, err)
	}
	// The reason comes in the JSON body (like the business delete) or, for a body-less DELETE, as ?reason=.
	var req reasonRequest
	if err := common.BindJSON(c, &req); err != nil && !errors.Is(err, io.EOF) {
		return c.JSON(http.StatusBadRequest, echo.Map{"success": false, "error": "invalid input"})
	}
	if strings.TrimSpace(req.Reason) == "" {
		req.Reason = c.QueryParam("reason")
	}
	ctx := auth.RequestContext(c)
	a := actor(c)
	rec, err := deleteTierPlan(ctx, a, id, planOrigin(c, ctx, a), req.Reason)
	if err != nil {
		return common.FailErr(c, err)
	}
	return common.Success(c, http.StatusOK, rec)
}
