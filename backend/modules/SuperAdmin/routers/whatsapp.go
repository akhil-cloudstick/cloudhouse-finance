package routers

import (
	"cloudhouse/backend/auth"
	superAdmin "cloudhouse/backend/modules/SuperAdmin/controllers"

	"github.com/labstack/echo/v4"
)

// SuperAdminWhatsAppRoutes: WhatsApp through Meta in the console (usage, rates, per-business settings and log).
func SuperAdminWhatsAppRoutes(e *echo.Echo) {
	p := superAdminPath + "/users/:user_id"
	e.GET(p+"/whatsapp/usage", superAdmin.WhatsAppUsage, auth.SuperAdmin()...)
	e.GET(p+"/whatsapp/rates", superAdmin.GetWhatsAppRates, auth.SuperAdmin()...)
	e.PUT(p+"/whatsapp/rates", superAdmin.UpdateWhatsAppRates, auth.SuperAdmin()...)
	e.POST(p+"/whatsapp/move-to-meta", superAdmin.MoveWhatsAppToMeta, auth.SuperAdmin()...)
	e.GET(p+"/whatsapp/templates", superAdmin.WhatsAppTemplates, auth.SuperAdmin()...)
	e.POST(p+"/whatsapp/templates/sync", superAdmin.SyncWhatsAppTemplates, auth.SuperAdmin()...)
	e.GET(p+"/businesses/:id/whatsapp", superAdmin.GetBusinessWhatsApp, auth.SuperAdmin()...)
	e.PUT(p+"/businesses/:id/whatsapp", superAdmin.UpdateBusinessWhatsApp, auth.SuperAdmin()...)
	e.GET(p+"/businesses/:id/whatsapp/usage", superAdmin.BusinessWhatsAppUsage, auth.SuperAdmin()...)
	e.GET(p+"/businesses/:id/whatsapp/messages", superAdmin.BusinessWhatsAppMessages, auth.SuperAdmin()...)
}
