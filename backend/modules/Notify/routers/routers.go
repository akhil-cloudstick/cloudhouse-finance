package routers

import (
	"cloudhouse/backend/auth"
	notifyCtl "cloudhouse/backend/modules/Notify/controllers"

	"github.com/labstack/echo/v4"
)

var notifyPath = "/api/v1/users/:user_id/notifications"

// NotifyModuleRoutes: Settings > Notifications, and the public secure-link page.
func NotifyModuleRoutes(e *echo.Echo) *echo.Echo {
	view := auth.RequirePermission("can view notification settings")
	update := auth.RequirePermission("can update notification settings")
	e.GET(notifyPath, notifyCtl.GetNotifications, auth.Staff(view)...)
	e.PUT(notifyPath, notifyCtl.UpdateNotifications, auth.Staff(update)...)
	e.GET(notifyPath+"/log", notifyCtl.ListNotificationLog, auth.Staff(view)...)
	e.POST(notifyPath+"/log/:id/retry", notifyCtl.RetryNotification, auth.Staff(update)...)
	e.GET("/l/:token", notifyCtl.ServeLink)
	return e
}
