package wameta

import (
	"context"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

/* Who may manage WhatsApp in the super admin console. A product's own super admins always may. A super admin who
 * came from the ERP console may only when their ERP role holds "can manage software whatsapp": the ERP puts
 * "whatsapp" in the console token's perms, and the product's ERP sign-in records it here on every sign-in. The
 * ERP's automatic account (the vendor gatekeeper) is let through by the product; the ERP checks vendors itself. */

// ConsolePerm is the console token perm that allows WhatsApp.
const ConsolePerm = "whatsapp"

// ConsoleAccess is one ERP-mapped super admin's WhatsApp access, set at each ERP sign-in.
type ConsoleAccess struct {
	SuperAdminID uint `gorm:"primaryKey"`
	Allowed      bool
	UpdatedAt    time.Time
}

func (ConsoleAccess) TableName() string { return "wa_console_access" }

// HasPerm says whether perms holds p.
func HasPerm(perms []string, p string) bool {
	for _, v := range perms {
		if v == p {
			return true
		}
	}
	return false
}

// SetConsoleAccess records an ERP-mapped super admin's WhatsApp access.
func SetConsoleAccess(ctx context.Context, db *gorm.DB, superAdminID uint, allowed bool) error {
	row := ConsoleAccess{SuperAdminID: superAdminID, Allowed: allowed, UpdatedAt: time.Now()}
	return db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "super_admin_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"allowed", "updated_at"}),
	}).Create(&row).Error
}

// ConsoleAllowed says whether an ERP-mapped super admin may manage WhatsApp (false when never recorded).
func ConsoleAllowed(ctx context.Context, db *gorm.DB, superAdminID uint) bool {
	var allowed bool
	db.WithContext(ctx).Model(&ConsoleAccess{}).Where("super_admin_id = ?", superAdminID).Select("allowed").Limit(1).Scan(&allowed)
	return allowed
}
