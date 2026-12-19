package routers

import (
	"cloudhouse/backend/auth"
	superAdmin "cloudhouse/backend/modules/SuperAdmin/controllers"

	"github.com/labstack/echo/v4"
)

// SuperAdminNotifyRoutes: WhatsApp, SMS and email in the console (usage, rates, SMS templates, per-business channels).
func SuperAdminNotifyRoutes(e *echo.Echo) {
	p := superAdminPath + "/users/:user_id"
	e.GET(p+"/notify/usage", superAdmin.NotifyUsage, auth.SuperAdmin()...)
	e.GET(p+"/notify/rates", superAdmin.GetNotifyRates, auth.SuperAdmin()...)
	e.PUT(p+"/notify/rates", superAdmin.UpdateNotifyRates, auth.SuperAdmin()...)
	e.GET(p+"/notify/sms-templates", superAdmin.GetSMSTemplates, auth.SuperAdmin()...)
	e.PUT(p+"/notify/sms-templates/:event", superAdmin.UpdateSMSTemplate, auth.SuperAdmin()...)
	e.GET(p+"/businesses/:id/notify", superAdmin.GetBusinessNotify, auth.SuperAdmin()...)
	e.PUT(p+"/businesses/:id/notify", superAdmin.UpdateBusinessNotify, auth.SuperAdmin()...)
	e.PUT(p+"/businesses/:id/notify/rates", superAdmin.UpdateBusinessNotifyRates, auth.SuperAdmin()...)
	e.GET(p+"/businesses/:id/notify/messages", superAdmin.BusinessNotifyMessages, auth.SuperAdmin()...)
}
