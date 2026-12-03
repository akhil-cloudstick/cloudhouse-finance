package auth

import (
	commonModels "cloudhouse/backend/common/models"
	"cloudhouse/backend/config"
	"context"
	"log"
	"sync"
	"time"
)

// demoCacheTTL bounds how stale a mode/expiry change can look to AuthMiddleware. Changes made through the
// superadmin console invalidate the entry at once, so in practice the TTL only matters across instances.
const demoCacheTTL = 30 * time.Second

type demoEntry struct {
	mode     string
	expires  *time.Time
	loadedAt time.Time
}

var demoCache sync.Map // tenant id (uint) -> demoEntry

// InvalidateDemoCache forgets what is cached about a business's demo state.
func InvalidateDemoCache(tenantID uint) { demoCache.Delete(tenantID) }

// TenantDemoBlocked says whether the business is a demo whose period has ended. It reads a small cached
// (mode, expiry) pair, not the whole tenant. A lookup failure fails open: a database blip must not lock
// every business out, and the other checks still apply.
func TenantDemoBlocked(ctx context.Context, tenantID uint) bool {
	now := time.Now()
	if v, ok := demoCache.Load(tenantID); ok {
		e := v.(demoEntry)
		if now.Sub(e.loadedAt) < demoCacheTTL {
			return commonModels.DemoBlocked(e.mode, e.expires, now)
		}
	}
	var row struct {
		AccessMode    string
		DemoExpiresAt *time.Time
	}
	err := config.BaseDB.WithContext(config.AllowCrossTenant(ctx)).
		Table("tenants").Select("access_mode", "demo_expires_at").
		Where("id = ? AND deleted_at IS NULL", tenantID).Limit(1).Scan(&row).Error
	if err != nil {
		log.Printf("auth: demo status lookup for business %d failed: %v", tenantID, err)
		return false
	}
	demoCache.Store(tenantID, demoEntry{mode: row.AccessMode, expires: row.DemoExpiresAt, loadedAt: now})
	return commonModels.DemoBlocked(row.AccessMode, row.DemoExpiresAt, now)
}
