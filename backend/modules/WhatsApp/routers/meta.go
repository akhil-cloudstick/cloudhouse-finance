package routers

import (
	"net/http"

	common "cloudhouse/backend/common/controllers"
	whatsapp "cloudhouse/backend/modules/WhatsApp/controllers"

	"github.com/labstack/echo/v4"
)

// WhatsAppMetaWebhookRoutes is Meta's callback (Meta > WhatsApp > Configuration > Webhook). Public: Meta's own
// server, gated by the verify token (GET) and the app-secret signature (POST), not a JWT.
func WhatsAppMetaWebhookRoutes(e *echo.Echo) *echo.Echo {
	h := func(c echo.Context) error {
		if common.WAMeta == nil {
			return c.NoContent(http.StatusNotFound)
		}
		common.WAMeta.Webhook().ServeHTTP(c.Response(), c.Request())
		return nil
	}
	e.GET("/api/v1/webhooks/whatsapp", h)
	e.POST("/api/v1/webhooks/whatsapp", h)
	// The own-number signup page (public: the one-time code in the link is the key).
	e.GET("/wa/connect", whatsapp.MetaConnectPage)
	e.POST("/wa/connect", whatsapp.MetaConnectPage)
	return e
}
