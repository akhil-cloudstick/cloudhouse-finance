package models

import (
	"crypto/rand"
	"io"
	"math/big"
	"time"
)

// DemoEndedMessage is what a business user sees once their demo has run out.
const DemoEndedMessage = "Demo period ended. Please contact Cloudhouse to continue."

const (
	DemoMinDays     = 1
	DemoMaxDays     = 365
	DemoDefaultDays = 7

	SettingDemoDefaultDays = "demo_default_days"
)

// PlatformSetting is one row of the platform-wide key/value settings table.
type PlatformSetting struct {
	Key       string    `gorm:"primaryKey;column:key"`
	Value     string    `gorm:"column:value;not null"`
	UpdatedAt time.Time `gorm:"column:updated_at"`
}

func (PlatformSetting) TableName() string { return "platform_settings" }

// DemoBlocked reports whether business users of a tenant with this mode and expiry must be refused at now.
func DemoBlocked(mode string, demoExpiresAt *time.Time, now time.Time) bool {
	return mode == AccessModeDemo && demoExpiresAt != nil && demoExpiresAt.Before(now)
}

func ValidDemoDays(days int) bool { return days >= DemoMinDays && days <= DemoMaxDays }

// ExtendDemoExpiry returns max(now, current) + days.
func ExtendDemoExpiry(current *time.Time, now time.Time, days int) time.Time {
	base := now
	if current != nil && current.After(now) {
		base = *current
	}
	return base.AddDate(0, 0, days)
}

// EndOfDay is 23:59:59 of t's calendar day in t's own location.
func EndOfDay(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 23, 59, 59, 0, t.Location())
}

const demoCodeAlphabet = "abcdefghijklmnopqrstuvwxyz0123456789"

// GenerateDemoCode returns "demo-" plus six random lowercase letters/digits. r nil means crypto/rand.
func GenerateDemoCode(r io.Reader) (string, error) {
	if r == nil {
		r = rand.Reader
	}
	out := make([]byte, 0, 11)
	out = append(out, "demo-"...)
	max := big.NewInt(int64(len(demoCodeAlphabet)))
	for i := 0; i < 6; i++ {
		n, err := rand.Int(r, max)
		if err != nil {
			return "", err
		}
		out = append(out, demoCodeAlphabet[n.Int64()])
	}
	return string(out), nil
}
