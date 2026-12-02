package controllers

import (
	"cloudhouse/backend/auth"
	common "cloudhouse/backend/common/controllers"
	commonModels "cloudhouse/backend/common/models"
	"cloudhouse/backend/config"
	"cloudhouse/backend/modules/SuperAdmin/models"
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/labstack/echo/v4"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type demoActionRequest struct {
	Action    string `json:"action"`
	Days      int    `json:"days"`
	ExpiresAt string `json:"expires_at"`
	Reason    string `json:"reason"`
	Code      string `json:"code"`
	Name      string `json:"name"`
}

type demoSettingsRequest struct {
	DefaultDays int    `json:"default_days"`
	Reason      string `json:"reason"`
}

func demoDefaultDays(ctx context.Context) int {
	var row commonModels.PlatformSetting
	err := config.BaseDB.WithContext(config.AllowCrossTenant(ctx)).
		Where("key = ?", commonModels.SettingDemoDefaultDays).First(&row).Error
	if err != nil {
		return commonModels.DemoDefaultDays
	}
	n, err := strconv.Atoi(strings.TrimSpace(row.Value))
	if err != nil || !commonModels.ValidDemoDays(n) {
		return commonModels.DemoDefaultDays
	}
	return n
}

func setDemoDefaultDays(ctx context.Context, days int) error {
	row := commonModels.PlatformSetting{Key: commonModels.SettingDemoDefaultDays, Value: strconv.Itoa(days), UpdatedAt: time.Now()}
	return config.BaseDB.WithContext(config.AllowCrossTenant(ctx)).
		Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "key"}},
			DoUpdates: clause.AssignmentColumns([]string{"value", "updated_at"}),
		}).Create(&row).Error
}

// uniqueDemoCode generates a demo-xxxxxx code not used by any business (deleted ones included, since the
// unique index covers them too).
func uniqueDemoCode(ctx context.Context) (string, error) {
	for i := 0; i < 20; i++ {
		code, err := commonModels.GenerateDemoCode(nil)
		if err != nil {
			return "", err
		}
		if common.ReservedHostLabels[code] {
			continue
		}
		var n int64
		if err := config.BaseDB.WithContext(config.AllowCrossTenant(ctx)).Unscoped().
			Table("tenants").Where("LOWER(code) = ?", code).Count(&n).Error; err != nil {
			return "", err
		}
		if n == 0 {
			return code, nil
		}
	}
	return "", errors.New("could not generate a unique demo code")
}

func checkBusinessCode(ctx context.Context, code string, selfID uint) error {
	if !businessCodePattern.MatchString(code) || len(code) > 32 {
		return common.NewBadRequest("code: lowercase letters, numbers, dashes")
	}
	if common.ReservedHostLabels[code] {
		return common.NewBadRequest("this business code is reserved, please choose another")
	}
	var n int64
	q := config.BaseDB.WithContext(config.AllowCrossTenant(ctx)).Unscoped().
		Table("tenants").Where("LOWER(code) = ?", code)
	if selfID != 0 {
		q = q.Where("id <> ?", selfID)
	}
	if err := q.Count(&n).Error; err != nil {
		return err
	}
	if n > 0 {
		return common.NewConflict("a business with this code already exists")
	}
	return nil
}

func parseDemoExpiry(v string) (time.Time, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return time.Time{}, common.NewBadRequest("expires_at is required")
	}
	var t time.Time
	if d, err := time.ParseInLocation("2006-01-02", v, time.FixedZone("IST", 5*3600+1800)); err == nil {
		t = d
	} else if r, err := time.Parse(time.RFC3339, v); err == nil {
		t = r
	} else {
		return time.Time{}, common.NewBadRequest("expires_at must be a date (YYYY-MM-DD) or RFC3339 time")
	}
	return commonModels.EndOfDay(t), nil
}

func demoAction(ctx context.Context, actor *models.SuperAdminUser, id uint, req demoActionRequest) (*commonModels.Tenant, error) {
	if err := validateReason(req.Reason); err != nil {
		return nil, err
	}
	action := strings.TrimSpace(req.Action)
	if action != "extend" && action != "set_expiry" && action != "convert" {
		return nil, common.NewBadRequest("action must be extend, set_expiry or convert")
	}
	t, err := common.FindTenantByID(ctx, id)
	if err != nil {
		return nil, common.NewNotFound("business not found")
	}
	if t.AccessMode != commonModels.AccessModeDemo {
		return nil, common.NewBadRequest("this business is not a demo business")
	}
	before := "none"
	if t.DemoExpiresAt != nil {
		before = t.DemoExpiresAt.Format(time.RFC3339)
	}
	now := time.Now()
	var detail, auditAction string
	switch action {
	case "extend":
		if !commonModels.ValidDemoDays(req.Days) {
			return nil, common.NewBadRequest("days must be between 1 and 365")
		}
		exp := commonModels.ExtendDemoExpiry(t.DemoExpiresAt, now, req.Days)
		t.DemoExpiresAt = &exp
		auditAction = "demo_extend"
		detail = fmt.Sprintf("demo expiry: %s -> %s (+%d days)", before, exp.Format(time.RFC3339), req.Days)
	case "set_expiry":
		exp, err := parseDemoExpiry(req.ExpiresAt)
		if err != nil {
			return nil, err
		}
		t.DemoExpiresAt = &exp
		auditAction = "demo_set_expiry"
		detail = fmt.Sprintf("demo expiry: %s -> %s", before, exp.Format(time.RFC3339))
	case "convert":
		detail = fmt.Sprintf("demo -> production (was expiring %s)", before)
		if code := strings.ToLower(strings.TrimSpace(req.Code)); code != "" && code != strings.ToLower(t.Code) {
			if err := checkBusinessCode(ctx, code, t.ID); err != nil {
				return nil, err
			}
			detail += fmt.Sprintf("; code: %s -> %s", t.Code, code)
			t.Code = code
		}
		if name := strings.TrimSpace(req.Name); name != "" && name != t.Name {
			if len(name) > 160 {
				return nil, common.NewBadRequest("business name is too long")
			}
			detail += fmt.Sprintf("; name: %s -> %s", t.Name, name)
			t.Name = name
		}
		t.AccessMode = commonModels.AccessModeProduction
		t.DemoExpiresAt = nil
		auditAction = "demo_convert"
	}
	if err := common.PersistTenant(ctx, t); err != nil {
		if isUniqueViolation(err) {
			return nil, common.NewConflict("a business with this code already exists")
		}
		return nil, err
	}
	auth.InvalidateDemoCache(t.ID)
	auditBusiness(ctx, actor, auditAction, &t.ID, t.Name, detail, req.Reason)
	return t, nil
}

func DemoAction(c echo.Context) error {
	id, err := common.IDParam(c, "id")
	if err != nil {
		return common.FailErr(c, err)
	}
	var req demoActionRequest
	if err := common.BindJSON(c, &req); err != nil {
		return c.JSON(http.StatusBadRequest, echo.Map{"success": false, "error": "invalid input"})
	}
	rec, err := demoAction(auth.RequestContext(c), actor(c), id, req)
	if err != nil {
		return common.FailErr(c, err)
	}
	return common.Success(c, http.StatusOK, rec)
}

func GetDemoSettings(c echo.Context) error {
	return common.Success(c, http.StatusOK, echo.Map{"default_days": demoDefaultDays(auth.RequestContext(c))})
}

func SetDemoSettings(c echo.Context) error {
	var req demoSettingsRequest
	if err := common.BindJSON(c, &req); err != nil {
		return c.JSON(http.StatusBadRequest, echo.Map{"success": false, "error": "invalid input"})
	}
	if !commonModels.ValidDemoDays(req.DefaultDays) {
		return common.FailErr(c, common.NewBadRequest("default_days must be between 1 and 365"))
	}
	ctx := auth.RequestContext(c)
	before := demoDefaultDays(ctx)
	if err := setDemoDefaultDays(ctx, req.DefaultDays); err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return common.FailErr(c, err)
	}
	auditBusiness(ctx, actor(c), "set_demo_default_days", nil, "",
		fmt.Sprintf("demo default days: %d -> %d", before, req.DefaultDays), optionalReason(req.Reason))
	return common.Success(c, http.StatusOK, echo.Map{"default_days": req.DefaultDays})
}
