package notify

import (
	"context"
	"errors"
	"sort"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Channels.
const (
	WhatsApp = "whatsapp"
	SMS      = "sms"
	Email    = "email"
)

// AllChannels in display order.
var AllChannels = []string{WhatsApp, SMS, Email}

// Message groups: what super admin and the business admin switch channels for.
const (
	GroupReceipt    = "receipt"
	GroupReminder   = "reminder"
	GroupUpdate     = "update"
	GroupDocument   = "document"
	GroupOffer      = "offer"
	GroupOTP        = "otp"
	GroupAdminAlert = "admin_alert"
)

// Group is one message group as a product shows it.
type Group struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}

// ChannelSetting is one business's channels for one group. Allowed is set by super admin; Enabled by the business
// admin, always a subset of Allowed.
type ChannelSetting struct {
	BusinessID uint      `json:"-" gorm:"column:business_id;primaryKey"`
	Grp        string    `json:"group" gorm:"column:grp;primaryKey"`
	Allowed    string    `json:"-" gorm:"column:allowed"`
	Enabled    string    `json:"-" gorm:"column:enabled"`
	UpdatedAt  time.Time `json:"updated_at" gorm:"column:updated_at"`
}

func (ChannelSetting) TableName() string { return "notify_channel_settings" }

// GroupChannels is one group's channels as the screens show them.
type GroupChannels struct {
	Key     string   `json:"key"`
	Label   string   `json:"label"`
	Allowed []string `json:"allowed"`
	Enabled []string `json:"enabled"`
}

// DefaultChannels is what a business with no saved setting uses: SMS only.
var DefaultChannels = []string{SMS}

func splitChannels(s string) []string {
	out := []string{}
	for _, c := range strings.Split(s, ",") {
		c = strings.TrimSpace(strings.ToLower(c))
		if c != "" && validChannel(c) && !contains(out, c) {
			out = append(out, c)
		}
	}
	return ordered(out)
}

func joinChannels(cs []string) string { return strings.Join(ordered(cs), ",") }

func validChannel(c string) bool { return c == WhatsApp || c == SMS || c == Email }

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

func ordered(cs []string) []string {
	rank := map[string]int{WhatsApp: 0, SMS: 1, Email: 2}
	out := append([]string(nil), cs...)
	sort.SliceStable(out, func(i, j int) bool { return rank[out[i]] < rank[out[j]] })
	return out
}

// Clamp keeps only the enabled channels that are allowed. With exactly one channel allowed it is always on.
func Clamp(allowed, enabled []string) []string {
	out := []string{}
	for _, c := range enabled {
		if contains(allowed, c) && !contains(out, c) {
			out = append(out, c)
		}
	}
	if len(allowed) == 1 {
		return []string{allowed[0]}
	}
	return ordered(out)
}

// Settings is a business's channels for every group of the product.
func (s *Service) Settings(ctx context.Context, businessID uint) []GroupChannels {
	var rows []ChannelSetting
	s.db.WithContext(ctx).Where("business_id = ?", businessID).Find(&rows)
	byGroup := map[string]ChannelSetting{}
	for _, r := range rows {
		byGroup[r.Grp] = r
	}
	out := make([]GroupChannels, 0, len(s.groups))
	for _, g := range s.groups {
		allowed, enabled := DefaultChannels, DefaultChannels
		if r, ok := byGroup[g.Key]; ok {
			allowed = splitChannels(r.Allowed)
			enabled = splitChannels(r.Enabled)
		}
		out = append(out, GroupChannels{Key: g.Key, Label: g.Label, Allowed: allowed, Enabled: Clamp(allowed, enabled)})
	}
	return out
}

// ChannelsFor is where a group's messages go for the business: enabled ∩ allowed.
func (s *Service) ChannelsFor(ctx context.Context, businessID uint, group string) []string {
	for _, g := range s.Settings(ctx, businessID) {
		if g.Key == group {
			return g.Enabled
		}
	}
	return DefaultChannels
}

// ErrUnknownGroup: the group is not one of the product's.
var ErrUnknownGroup = errors.New("Unknown message type")

func (s *Service) hasGroup(key string) bool {
	for _, g := range s.groups {
		if g.Key == key {
			return true
		}
	}
	return false
}

// SetAllowed is super admin's change: the allowed channels per group. A channel taken away is switched off for the
// business too; a newly allowed one is switched on, so the business gets it without another step.
func (s *Service) SetAllowed(ctx context.Context, businessID uint, allowed map[string][]string) error {
	current := map[string]GroupChannels{}
	for _, g := range s.Settings(ctx, businessID) {
		current[g.Key] = g
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for key, list := range allowed {
			if !s.hasGroup(key) {
				return ErrUnknownGroup
			}
			now := splitChannels(strings.Join(list, ","))
			was := current[key]
			enabled := []string{}
			for _, c := range now {
				if contains(was.Enabled, c) || !contains(was.Allowed, c) {
					enabled = append(enabled, c)
				}
			}
			row := ChannelSetting{BusinessID: businessID, Grp: key, Allowed: joinChannels(now), Enabled: joinChannels(Clamp(now, enabled)), UpdatedAt: time.Now()}
			if err := tx.Clauses(clause.OnConflict{
				Columns:   []clause.Column{{Name: "business_id"}, {Name: "grp"}},
				DoUpdates: clause.AssignmentColumns([]string{"allowed", "enabled", "updated_at"}),
			}).Create(&row).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

// SetEnabled is the business admin's change: which allowed channels are on per group.
func (s *Service) SetEnabled(ctx context.Context, businessID uint, enabled map[string][]string) error {
	current := map[string]GroupChannels{}
	for _, g := range s.Settings(ctx, businessID) {
		current[g.Key] = g
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for key, list := range enabled {
			if !s.hasGroup(key) {
				return ErrUnknownGroup
			}
			cur := current[key]
			row := ChannelSetting{BusinessID: businessID, Grp: key, Allowed: joinChannels(cur.Allowed),
				Enabled: joinChannels(Clamp(cur.Allowed, splitChannels(strings.Join(list, ",")))), UpdatedAt: time.Now()}
			if err := tx.Clauses(clause.OnConflict{
				Columns:   []clause.Column{{Name: "business_id"}, {Name: "grp"}},
				DoUpdates: clause.AssignmentColumns([]string{"allowed", "enabled", "updated_at"}),
			}).Create(&row).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

// SetBusinessDefault saves one channel list for every group of a business (used once, at the switch-over, for a
// business that already sends WhatsApp).
func (s *Service) SetBusinessDefault(ctx context.Context, businessID uint, channels []string) error {
	m := map[string][]string{}
	for _, g := range s.groups {
		m[g.Key] = channels
	}
	return s.SetAllowed(ctx, businessID, m)
}

// HasSettings: the business has any saved channel setting.
func (s *Service) HasSettings(ctx context.Context, businessID uint) bool {
	var n int64
	s.db.WithContext(ctx).Model(&ChannelSetting{}).Where("business_id = ?", businessID).Count(&n)
	return n > 0
}
