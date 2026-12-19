package controllers

import (
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"

	"cloudhouse/backend/auth"
	common "cloudhouse/backend/common/controllers"
	"cloudhouse/backend/common/wameta"
	"cloudhouse/backend/config"

	"github.com/labstack/echo/v4"
)

/* The business admin's WhatsApp through Meta: how its messages go out (shared number or its own), the message
 * templates and their approval, this month's usage and free messages, the message log, and connecting its own number
 * through Meta's popup (only when super admin allowed it). */

func metaTenant(c echo.Context) (uint, error) {
	if common.WAMeta == nil {
		return 0, common.NewNotFound("WhatsApp through Meta is not set up")
	}
	tenantID, ok := config.TenantFromContext(auth.RequestContext(c))
	if !ok || tenantID == 0 {
		return 0, common.NewForbidden("access denied")
	}
	return tenantID, nil
}

func metaStatus(c echo.Context, tenantID uint) error {
	ctx := auth.RequestContext(c)
	wa := common.WAMeta
	o := wa.BusinessOverview(ctx, tenantID, 0)
	own := wa.OwnNumber(ctx, tenantID, 0)
	waba := ""
	if own.Status == "connected" {
		waba = own.WABAID
	}
	return common.Success(c, http.StatusOK, echo.Map{
		"overview":     o,
		"own":          own,
		"own_allowed":  o.Settings.OwnNumberAllowed,
		"signup_ready": wa.SignupReady(),
		"templates":    wa.Templates(ctx, waba),
	})
}

// GetMetaWhatsApp: GET /integrations/whatsapp/meta
func GetMetaWhatsApp(c echo.Context) error {
	tenantID, err := metaTenant(c)
	if err != nil {
		return common.FailErr(c, err)
	}
	return metaStatus(c, tenantID)
}

// ListMetaWhatsAppMessages: GET /integrations/whatsapp/meta/messages
func ListMetaWhatsAppMessages(c echo.Context) error {
	tenantID, err := metaTenant(c)
	if err != nil {
		return common.FailErr(c, err)
	}
	page, _ := strconv.Atoi(c.QueryParam("page"))
	limit, _ := strconv.Atoi(c.QueryParam("limit"))
	return common.Success(c, http.StatusOK, common.WAMeta.MessageLog(auth.RequestContext(c), tenantID, wameta.LogFilter{
		Direction: c.QueryParam("direction"), Status: c.QueryParam("status"),
		Phone: strings.TrimSpace(c.QueryParam("phone")), Page: page, Limit: limit,
	}))
}

// ConnectMetaWhatsApp: POST /integrations/whatsapp/meta/connect — a one-time link to Meta's signup page.
func ConnectMetaWhatsApp(c echo.Context) error {
	tenantID, err := metaTenant(c)
	if err != nil {
		return common.FailErr(c, err)
	}
	var userID uint
	if v, ok := c.Get("employeeId").(uint); ok {
		userID = v
	}
	code, err := common.WAMeta.ConnectLink(auth.RequestContext(c), tenantID, 0, userID)
	switch {
	case errors.Is(err, wameta.ErrOwnNumberNotAllowed):
		return common.FailErr(c, common.NewForbidden("your own WhatsApp number is not enabled for this business, please contact support"))
	case errors.Is(err, wameta.ErrSignupNotSetUp):
		return common.FailErr(c, common.NewBadRequest("connecting your own number is not available yet, please contact support"))
	case err != nil:
		log.Println("meta connect link:", err)
		return common.FailErr(c, common.NewBadRequest("unable to start, please try again"))
	}
	base := c.Scheme() + "://" + c.Request().Host
	return common.Success(c, http.StatusOK, echo.Map{"url": common.WAMeta.ConnectPageURL(code, base)})
}

// DisconnectMetaWhatsApp: POST /integrations/whatsapp/meta/disconnect — back to the shared number.
func DisconnectMetaWhatsApp(c echo.Context) error {
	tenantID, err := metaTenant(c)
	if err != nil {
		return common.FailErr(c, err)
	}
	if err := common.WAMeta.Disconnect(auth.RequestContext(c), tenantID, 0); err != nil {
		log.Println("meta disconnect:", err)
		return common.FailErr(c, common.NewBadRequest("unable to disconnect, please try again"))
	}
	return metaStatus(c, tenantID)
}

// MetaConnectPage: GET|POST /wa/connect — Meta's signup page and its answer (public; the one-time code is the key).
func MetaConnectPage(c echo.Context) error {
	if common.WAMeta == nil {
		return c.NoContent(http.StatusNotFound)
	}
	common.WAMeta.ConnectHandler("connect").ServeHTTP(c.Response(), c.Request())
	return nil
}
