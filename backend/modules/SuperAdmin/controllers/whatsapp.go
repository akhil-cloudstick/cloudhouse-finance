package controllers

import (
	"cloudhouse/backend/auth"
	common "cloudhouse/backend/common/controllers"
	"cloudhouse/backend/common/wameta"
	"cloudhouse/backend/config"
	"cloudhouse/backend/modules/SuperAdmin/models"
	"context"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/labstack/echo/v4"
)

/* WhatsApp through Meta in the super admin console: the usage report (month or year, every business), one
 * business's settings, usage and message log, the product price list, and moving businesses to Meta. A super admin
 * who came from the ERP needs the ERP permission "can manage software whatsapp" (common/wameta/console.go). */

// whatsappService is the Meta sender after the access checks.
func whatsappService(c echo.Context) (*wameta.Service, error) {
	ctx := auth.RequestContext(c)
	a := actor(c)
	var u models.SuperAdminUser
	if err := config.BaseDB.WithContext(config.AllowCrossTenant(ctx)).Select("id, username").Where("id = ?", a.ID).Limit(1).Find(&u).Error; err != nil || u.ID == 0 {
		return nil, common.NewForbidden("access denied")
	}
	if strings.HasPrefix(u.Username, erpUsernamePrefix) && !wameta.ConsoleAllowed(ctx, config.BaseDB.WithContext(config.AllowCrossTenant(ctx)), u.ID) {
		return nil, common.NewForbidden("you do not have permission to manage WhatsApp")
	}
	if common.WAMeta == nil {
		return nil, common.NewNotFound("WhatsApp through Meta is not set up for this product")
	}
	return common.WAMeta, nil
}

// whatsappPeriod reads ?period=month|year&year=&month= (default: this month).
func whatsappPeriod(c echo.Context) wameta.Period {
	now := time.Now().In(wameta.ReportZone)
	p := wameta.Period{Year: now.Year(), Month: int(now.Month())}
	if y, err := strconv.Atoi(c.QueryParam("year")); err == nil && y >= 2020 && y <= 2100 {
		p.Year = y
	}
	if m, err := strconv.Atoi(c.QueryParam("month")); err == nil && m >= 1 && m <= 12 {
		p.Month = m
	}
	if c.QueryParam("period") == "year" {
		p.Month = 0
	}
	return p
}

// WhatsAppUsage: GET /whatsapp/usage — every business with messages in the period, and the total.
func WhatsAppUsage(c echo.Context) error {
	wa, err := whatsappService(c)
	if err != nil {
		return common.FailErr(c, err)
	}
	ctx := auth.RequestContext(c)
	p := whatsappPeriod(c)
	rows, total, err := wa.UsageReport(ctx, p, nil)
	if err != nil {
		log.Println("whatsapp usage:", err)
		return common.FailErr(c, common.NewBadRequest("unable to load WhatsApp usage, please try again"))
	}
	return common.Success(c, http.StatusOK, echo.Map{"year": p.Year, "month": p.Month, "items": rows, "total": total, "rates": wa.Rates(ctx)})
}

// GetWhatsAppRates: GET /whatsapp/rates
func GetWhatsAppRates(c echo.Context) error {
	wa, err := whatsappService(c)
	if err != nil {
		return common.FailErr(c, err)
	}
	return common.Success(c, http.StatusOK, wa.Rates(auth.RequestContext(c)))
}

type whatsappRatesRequest struct {
	Marketing      *float64 `json:"marketing"`
	Utility        *float64 `json:"utility"`
	Authentication *float64 `json:"authentication"`
	DefaultPrice   *float64 `json:"default_price"`
	DefaultFee     *float64 `json:"default_fee"`
	DefaultFree    *int     `json:"default_free"`
	Reason         string   `json:"reason"`
}

// UpdateWhatsAppRates: PUT /whatsapp/rates — Meta's rates and the product defaults. Only the fields sent change.
func UpdateWhatsAppRates(c echo.Context) error {
	wa, err := whatsappService(c)
	if err != nil {
		return common.FailErr(c, err)
	}
	var req whatsappRatesRequest
	if err := common.BindJSON(c, &req); err != nil {
		return c.JSON(http.StatusBadRequest, echo.Map{"success": false, "error": "invalid input"})
	}
	ctx := auth.RequestContext(c)
	r := wa.Rates(ctx)
	var changes []string
	money := func(label string, now *float64, was *float64) error {
		if now == nil || *now == *was {
			return nil
		}
		if *now < 0 || *now > 100 {
			return common.NewBadRequest(label + " must be between 0 and 100")
		}
		changes = append(changes, fmt.Sprintf("%s %.4f -> %.4f", label, *was, *now))
		*was = *now
		return nil
	}
	for _, e := range []error{
		money("Meta marketing rate", req.Marketing, &r.Marketing), money("Meta utility rate", req.Utility, &r.Utility),
		money("Meta authentication rate", req.Authentication, &r.Authentication), money("default price", req.DefaultPrice, &r.DefaultPrice),
		money("default fee", req.DefaultFee, &r.DefaultFee),
	} {
		if e != nil {
			return common.FailErr(c, e)
		}
	}
	if req.DefaultFree != nil && *req.DefaultFree != r.DefaultFree {
		if *req.DefaultFree < 0 || *req.DefaultFree > 1000000 {
			return common.FailErr(c, common.NewBadRequest("free messages must be between 0 and 1000000"))
		}
		changes = append(changes, fmt.Sprintf("default free %d -> %d", r.DefaultFree, *req.DefaultFree))
		r.DefaultFree = *req.DefaultFree
	}
	if len(changes) == 0 {
		return common.FailErr(c, common.NewBadRequest("nothing changed"))
	}
	saved, err := wa.SaveRates(ctx, r)
	if err != nil {
		log.Println("save whatsapp rates:", err)
		return common.FailErr(c, common.NewBadRequest("unable to save the WhatsApp rates, please try again"))
	}
	auditBusiness(ctx, actor(c), "whatsapp_rates", nil, "", strings.Join(changes, "; "), optionalReason(req.Reason))
	return common.Success(c, http.StatusOK, saved)
}

type whatsappMoveRequest struct {
	BusinessIDs []uint `json:"business_ids"`
	All         bool   `json:"all"`
	SendVia     string `json:"send_via"` // meta (default) | qr | auto
	Reason      string `json:"reason"`
}

// MoveWhatsAppToMeta: POST /whatsapp/move-to-meta — sets how the given (or all) businesses send WhatsApp.
func MoveWhatsAppToMeta(c echo.Context) error {
	wa, err := whatsappService(c)
	if err != nil {
		return common.FailErr(c, err)
	}
	var req whatsappMoveRequest
	if err := common.BindJSON(c, &req); err != nil {
		return c.JSON(http.StatusBadRequest, echo.Map{"success": false, "error": "invalid input"})
	}
	via, ok := map[string]string{"": "meta", "meta": "meta", "qr": "qr", "auto": ""}[req.SendVia]
	if !ok {
		return common.FailErr(c, common.NewBadRequest("choose meta, qr or auto"))
	}
	ctx := auth.RequestContext(c)
	ids := req.BusinessIDs
	if req.All {
		ids = nil
		config.BaseDB.WithContext(config.AllowCrossTenant(ctx)).Table("tenants").Where("deleted_at IS NULL").Pluck("id", &ids)
	}
	if len(ids) == 0 {
		return common.FailErr(c, common.NewBadRequest("choose at least one business"))
	}
	n, err := wa.MoveToMeta(ctx, ids, via)
	if err != nil {
		log.Println("move whatsapp to meta:", err)
		return common.FailErr(c, common.NewBadRequest("unable to move the businesses, please try again"))
	}
	label := map[string]string{"meta": "Meta", "qr": "QR", "": "auto"}[via]
	auditBusiness(ctx, actor(c), "whatsapp_send_via", nil, "", fmt.Sprintf("%d businesses -> %s", n, label), optionalReason(req.Reason))
	return common.Success(c, http.StatusOK, echo.Map{"changed": n})
}

func whatsappBusiness(ctx context.Context, wa *wameta.Service, businessID uint, p wameta.Period) echo.Map {
	o := wa.BusinessOverview(ctx, businessID, 0)
	usage, _ := wa.BusinessReport(ctx, businessID, p)
	return echo.Map{"overview": o, "usage": usage, "year": p.Year, "month": p.Month}
}

// whatsappTenant is the :id business, after the access checks.
func whatsappTenant(c echo.Context) (*wameta.Service, uint, string, error) {
	wa, err := whatsappService(c)
	if err != nil {
		return nil, 0, "", err
	}
	id, err := common.IDParam(c, "id")
	if err != nil {
		return nil, 0, "", err
	}
	t, err := common.FindTenantByID(auth.RequestContext(c), id)
	if err != nil {
		return nil, 0, "", common.NewNotFound("business not found")
	}
	return wa, t.ID, t.Name, nil
}

// GetBusinessWhatsApp: GET /businesses/:id/whatsapp — settings, number, templates, this period's usage.
func GetBusinessWhatsApp(c echo.Context) error {
	wa, id, _, err := whatsappTenant(c)
	if err != nil {
		return common.FailErr(c, err)
	}
	return common.Success(c, http.StatusOK, whatsappBusiness(auth.RequestContext(c), wa, id, whatsappPeriod(c)))
}

// BusinessWhatsAppUsage: GET /businesses/:id/whatsapp/usage — the period, by type and by month of the year.
func BusinessWhatsAppUsage(c echo.Context) error {
	wa, id, _, err := whatsappTenant(c)
	if err != nil {
		return common.FailErr(c, err)
	}
	p := whatsappPeriod(c)
	usage, err := wa.BusinessReport(auth.RequestContext(c), id, p)
	if err != nil {
		log.Println("business whatsapp usage:", err)
		return common.FailErr(c, common.NewBadRequest("unable to load WhatsApp usage, please try again"))
	}
	return common.Success(c, http.StatusOK, echo.Map{"usage": usage, "year": p.Year, "month": p.Month})
}

// BusinessWhatsAppMessages: GET /businesses/:id/whatsapp/messages — the message log, newest first.
func BusinessWhatsAppMessages(c echo.Context) error {
	wa, id, _, err := whatsappTenant(c)
	if err != nil {
		return common.FailErr(c, err)
	}
	page, _ := strconv.Atoi(c.QueryParam("page"))
	limit, _ := strconv.Atoi(c.QueryParam("limit"))
	return common.Success(c, http.StatusOK, wa.MessageLog(auth.RequestContext(c), id, wameta.LogFilter{
		Direction: c.QueryParam("direction"), Status: c.QueryParam("status"),
		Phone: strings.TrimSpace(c.QueryParam("phone")), Page: page, Limit: limit,
	}))
}

type whatsappSettingsRequest struct {
	OwnNumberAllowed *bool    `json:"own_number_allowed"`
	FreePerMonth     *int     `json:"free_per_month"` // -1 = the product default
	Price            *float64 `json:"price"`          // -1 = the product default
	Fee              *float64 `json:"fee"`            // -1 = the product default
	SendVia          *string  `json:"send_via"`       // meta | qr | auto
	Reason           string   `json:"reason"`
}

func onOffLabel(v bool) string {
	if v {
		return "on"
	}
	return "off"
}

// UpdateBusinessWhatsApp: PUT /businesses/:id/whatsapp — own number allowed, free allowance, price, fee, send via.
func UpdateBusinessWhatsApp(c echo.Context) error {
	wa, id, name, err := whatsappTenant(c)
	if err != nil {
		return common.FailErr(c, err)
	}
	var req whatsappSettingsRequest
	if err := common.BindJSON(c, &req); err != nil {
		return c.JSON(http.StatusBadRequest, echo.Map{"success": false, "error": "invalid input"})
	}
	ctx := auth.RequestContext(c)
	st := wa.Settings(ctx, id)
	var changes []string
	if req.OwnNumberAllowed != nil && *req.OwnNumberAllowed != st.OwnNumberAllowed {
		changes = append(changes, "own number "+onOffLabel(st.OwnNumberAllowed)+" -> "+onOffLabel(*req.OwnNumberAllowed))
		st.OwnNumberAllowed = *req.OwnNumberAllowed
	}
	if req.FreePerMonth != nil {
		switch {
		case *req.FreePerMonth < -1 || *req.FreePerMonth > 1000000:
			return common.FailErr(c, common.NewBadRequest("free messages must be between 0 and 1000000"))
		case *req.FreePerMonth == -1 && !st.FreeDefault:
			changes = append(changes, fmt.Sprintf("free %d -> default", st.FreePerMonth))
			st.FreeDefault = true
		case *req.FreePerMonth >= 0 && (st.FreeDefault || *req.FreePerMonth != st.FreePerMonth):
			changes = append(changes, fmt.Sprintf("free %d -> %d", st.FreePerMonth, *req.FreePerMonth))
			st.FreePerMonth, st.FreeDefault = *req.FreePerMonth, false
		}
	}
	price := func(label string, now *float64, was **float64) error {
		if now == nil {
			return nil
		}
		if *now == -1 {
			if *was != nil {
				changes = append(changes, label+" -> default")
				*was = nil
			}
			return nil
		}
		if *now < 0 || *now > 100 {
			return common.NewBadRequest(label + " must be between 0 and 100")
		}
		if *was == nil || **was != *now {
			changes = append(changes, fmt.Sprintf("%s -> %.4f", label, *now))
			v := *now
			*was = &v
		}
		return nil
	}
	if err := price("price", req.Price, &st.Price); err != nil {
		return common.FailErr(c, err)
	}
	if err := price("fee", req.Fee, &st.Fee); err != nil {
		return common.FailErr(c, err)
	}
	if req.SendVia != nil {
		via, ok := map[string]string{"meta": "meta", "qr": "qr", "auto": ""}[*req.SendVia]
		if !ok {
			return common.FailErr(c, common.NewBadRequest("choose meta, qr or auto"))
		}
		if via != st.SendVia {
			changes = append(changes, fmt.Sprintf("send via %q -> %q", st.SendVia, via))
			st.SendVia = via
		}
	}
	if len(changes) == 0 {
		return common.FailErr(c, common.NewBadRequest("nothing changed"))
	}
	if _, err := wa.SaveSettings(ctx, st); err != nil {
		log.Println("save whatsapp settings:", err)
		return common.FailErr(c, common.NewBadRequest("unable to save the WhatsApp settings, please try again"))
	}
	auditBusiness(ctx, actor(c), "whatsapp_settings", &id, name, strings.Join(changes, "; "), optionalReason(req.Reason))
	return common.Success(c, http.StatusOK, whatsappBusiness(ctx, wa, id, whatsappPeriod(c)))
}

// WhatsAppTemplates: GET /whatsapp/templates — the product's templates, their wording and approval with Meta.
func WhatsAppTemplates(c echo.Context) error {
	wa, err := whatsappService(c)
	if err != nil {
		return common.FailErr(c, err)
	}
	return common.Success(c, http.StatusOK, wa.Templates(auth.RequestContext(c), ""))
}

// SyncWhatsAppTemplates: POST /whatsapp/templates/sync — asks Meta again now, creating any template it lacks.
func SyncWhatsAppTemplates(c echo.Context) error {
	wa, err := whatsappService(c)
	if err != nil {
		return common.FailErr(c, err)
	}
	ctx := auth.RequestContext(c)
	if err := wa.SyncShared(ctx); err != nil {
		log.Println("sync whatsapp templates:", err)
		return common.FailErr(c, common.NewBadRequest("unable to reach Meta, please try again"))
	}
	auditBusiness(ctx, actor(c), "whatsapp_templates_sync", nil, "", "templates checked with Meta", optionalReason(""))
	return common.Success(c, http.StatusOK, wa.Templates(ctx, ""))
}
