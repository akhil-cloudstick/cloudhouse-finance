package controllers

import (
	"cloudhouse/backend/auth"
	common "cloudhouse/backend/common/controllers"
	"cloudhouse/backend/common/notify"
	"cloudhouse/backend/config"
	"context"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/labstack/echo/v4"
)

/* Settings > Notifications for the business: which channels its messages go by (within what super admin allowed),
 * this month's usage per channel and its SMS / email log. Also the public secure-link page /l/:token. */

func tenantOf(c echo.Context) (context.Context, uint, error) {
	ctx := auth.RequestContext(c)
	id, ok := config.TenantFromContext(ctx)
	if !ok || id == 0 || common.Notify == nil {
		return ctx, 0, common.NewNotFound("messaging is not set up")
	}
	return ctx, id, nil
}

func overview(ctx context.Context, id uint) echo.Map {
	n := common.Notify
	now := time.Now().In(notify.ReportZone)
	p := notify.Period{Year: now.Year(), Month: int(now.Month())}
	usage := echo.Map{}
	for _, ch := range []string{notify.SMS, notify.Email} {
		u, _ := n.BusinessReport(ctx, id, ch, p)
		usage[ch] = echo.Map{"sent": u.Sent, "units": u.Units, "free": u.Free, "free_per_month": u.FreePerMonth,
			"free_left": int(math.Max(0, float64(u.FreePerMonth-u.Units))), "to_invoice": u.ToInvoice, "amount": u.Amount, "failed": u.Failed}
	}
	if common.WAMeta != nil {
		if u, err := common.WAMeta.BusinessReport(ctx, id, waPeriod(p)); err == nil {
			usage[notify.WhatsApp] = echo.Map{"sent": u.Sent, "units": u.Billable, "free": u.Free, "free_per_month": u.FreePerMonth,
				"free_left": int(math.Max(0, float64(u.FreePerMonth-u.Billable))), "to_invoice": u.ToInvoice, "amount": u.Amount, "failed": u.Failed}
		}
	}
	return echo.Map{"groups": n.Settings(ctx, id), "usage": usage, "year": p.Year, "month": p.Month}
}

// GetNotifications: GET /notifications — channels per message type and this month's usage.
func GetNotifications(c echo.Context) error {
	ctx, id, err := tenantOf(c)
	if err != nil {
		return common.FailErr(c, err)
	}
	return common.Success(c, http.StatusOK, overview(ctx, id))
}

type updateRequest struct {
	Enabled map[string][]string `json:"enabled"`
}

// UpdateNotifications: PUT /notifications — turn allowed channels on or off per message type.
func UpdateNotifications(c echo.Context) error {
	ctx, id, err := tenantOf(c)
	if err != nil {
		return common.FailErr(c, err)
	}
	var req updateRequest
	if err := common.BindJSON(c, &req); err != nil || len(req.Enabled) == 0 {
		return c.JSON(http.StatusBadRequest, echo.Map{"success": false, "error": "invalid input"})
	}
	if err := common.Notify.SetEnabled(ctx, id, req.Enabled); err != nil {
		return common.FailErr(c, common.NewBadRequest(err.Error()))
	}
	return common.Success(c, http.StatusOK, overview(ctx, id))
}

// ListNotificationLog: GET /notifications/log — the business's SMS and email, newest first.
func ListNotificationLog(c echo.Context) error {
	ctx, id, err := tenantOf(c)
	if err != nil {
		return common.FailErr(c, err)
	}
	page, _ := strconv.Atoi(c.QueryParam("page"))
	size, _ := strconv.Atoi(c.QueryParam("size"))
	return common.Success(c, http.StatusOK, common.Notify.MessageLog(ctx, id, notify.LogFilter{
		Channel: c.QueryParam("channel"), Status: c.QueryParam("status"), Search: c.QueryParam("search"), Page: page, Size: size,
	}))
}

// RetryNotification: POST /notifications/log/:id/retry — send a failed or skipped message again.
func RetryNotification(c echo.Context) error {
	ctx, id, err := tenantOf(c)
	if err != nil {
		return common.FailErr(c, err)
	}
	msgID, err := common.IDParam(c, "id")
	if err != nil {
		return common.FailErr(c, err)
	}
	if err := common.Notify.Retry(ctx, id, msgID); err != nil {
		return common.FailErr(c, common.NewBadRequest(err.Error()))
	}
	return common.SuccessMessage(c, http.StatusOK, "Queued again")
}

// ServeLink: GET /l/:token — the one read-only page a message's secure link opens. Public: the token is the key.
func ServeLink(c echo.Context) error {
	if common.Notify == nil {
		return c.NoContent(http.StatusNotFound)
	}
	host := c.Request().Host
	var hostBusiness uint
	if id, matched := common.TenantIDForHostLabel(c.Request().Context(), host); matched {
		hostBusiness = id
		if id == 0 {
			hostBusiness = math.MaxUint32 // a subdomain naming no business opens nothing
		}
	}
	common.Notify.ServeLink(c.Response(), c.Request(), c.Param("token"), hostBusiness)
	return nil
}
