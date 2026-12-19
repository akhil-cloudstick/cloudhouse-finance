package models

import (
	"time"

	"gorm.io/gorm"
)

const (
	StatusActive    = "active"
	StatusSuspended = "suspended"

	AccessModeProduction = "production"
	AccessModeDemo       = "demo"
)

const UnlimitedBranches uint = 0

// Plan sync states (migration 0090): "pending" while a local change waits in plan_sync_outbox to reach the ERP.
const (
	PlanSyncSynced  = "synced"
	PlanSyncPending = "pending"
)

type Tier struct {
	ID             uint   `json:"id" gorm:"primaryKey"`
	Name           string `json:"name" gorm:"uniqueIndex;not null;size:60"`
	BranchQuota    uint   `json:"branch_quota" gorm:"not null;default:1"`
	PriceInPaise   int64  `json:"price_in_paise" gorm:"not null;default:0"`
	RazorpayPlanID string `json:"-" gorm:"size:64"`
	IsActive       bool   `json:"is_active" gorm:"not null;default:true"`
	// The plan as the CloudHouse ERP sells it (migration 0090): licence price and AMC, both in paise. These are not
	// the Razorpay subscription price above, which plan sync never reads or writes.
	LicensePricePaise int64 `json:"license_price_paise" gorm:"column:license_price_paise;not null;default:0"`
	AMCPaise          int64 `json:"amc_paise" gorm:"column:amc_paise;not null;default:0"`
	// The ERP's id for this plan (software_product_variants.id); nil until the ERP has seen it.
	ERPPlanID *int64 `json:"erp_plan_id" gorm:"column:erp_plan_id"`
	// PlanSyncSynced or PlanSyncPending, and the last delivery error while pending. Written only by the plan sync code.
	SyncState string    `json:"sync_state" gorm:"column:sync_state;size:10;not null;default:'synced'"`
	SyncError string    `json:"sync_error" gorm:"column:sync_error;type:text;not null;default:''"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// TierSyncColumns are the tier columns owned by the plan edit routes and the plan sync. SaveTier leaves them alone, so a
// price change saved from a copy read earlier can never undo a plan edit or a sync result made in between.
var TierSyncColumns = []string{"license_price_paise", "amc_paise", "erp_plan_id", "sync_state", "sync_error"}

type Tenant struct {
	ID                     uint           `json:"id" gorm:"primaryKey"`
	Name                   string         `json:"name" gorm:"not null;size:160"`
	Code                   string         `json:"code" gorm:"uniqueIndex;not null;size:32"`
	TierID                 uint           `json:"tier_id" gorm:"not null;index"`
	Tier                   Tier           `json:"tier,omitempty" gorm:"foreignKey:TierID"`
	Status                 string         `json:"status" gorm:"not null;size:20;default:'active';index"`
	SubscriptionExpiresAt  *time.Time     `json:"subscription_expires_at,omitempty"`
	AccessMode             string         `json:"access_mode" gorm:"not null;size:12;default:'production'"`
	DemoExpiresAt          *time.Time     `json:"demo_expires_at"`
	GracePeriodEndsAt      *time.Time     `json:"grace_period_ends_at,omitempty"`
	RazorpaySubscriptionID string         `json:"-" gorm:"size:64;index"`
	SubscriptionNotifiedAt *time.Time     `json:"-"`
	LegalName              string         `json:"legal_name" gorm:"size:200"`
	ShortName              string         `json:"short_name" gorm:"size:40"`
	LockupTagline          string         `json:"lockup_tagline" gorm:"size:120"`
	AddressLine            string         `json:"address_line" gorm:"size:300"`
	KMLRegNo               string         `json:"kml_reg_no" gorm:"size:60"`
	ContactPhone           string         `json:"contact_phone" gorm:"size:120"`
	SupportEmail           string         `json:"support_email" gorm:"size:160"`
	LenderAge              string         `json:"lender_age" gorm:"size:3"`
	LenderPAN              string         `json:"lender_pan" gorm:"size:10"`
	LenderAadhaar          string         `json:"lender_aadhaar" gorm:"size:12"`
	Policy                 string         `json:"policy" gorm:"size:20"`
	AppURL                 string         `json:"app_url" gorm:"size:200"`
	BrandColor             string         `json:"brand_color" gorm:"size:9"`
	SecondaryColor         string         `json:"secondary_color" gorm:"size:9"`
	AccentColor            string         `json:"accent_color" gorm:"size:9"`
	SidebarColor           string         `json:"sidebar_color" gorm:"size:9"`
	FontFamily             string         `json:"font_family" gorm:"size:40"`
	FontScale              string         `json:"font_scale" gorm:"size:20"`
	FontWeight             string         `json:"font_weight" gorm:"size:20"`
	LogoScale              string         `json:"logo_scale" gorm:"size:20"`
	LogoDisplay            string         `json:"logo_display" gorm:"size:20"`
	// With no logo: the name's letters as a badge (true) or no badge (false). Migration 0089.
	LogoAvatar             bool           `json:"logo_avatar" gorm:"not null;default:true"`
	NavTextColor           string         `json:"nav_text_color" gorm:"size:9"`
	OnBrandTextColor       string         `json:"on_brand_text_color" gorm:"size:9"`
	HeaderLayout           string         `json:"header_layout" gorm:"type:text"`
	LogoStorageKey         string         `json:"-" gorm:"size:120"`
	SignatureStorageKey    string         `json:"-" gorm:"size:120"`
	HasSignature           bool           `json:"has_signature" gorm:"-"`
	EnabledModules         string         `json:"-" gorm:"size:200"`
	SingleBranch           bool           `json:"single_branch" gorm:"not null;default:false"`
	DocumentLanguages      string         `json:"-" gorm:"size:60"`
	// KML only: print the long Terms & Conditions on the pledge agreement, in the language it is printed in. Migration 0093.
	LongTerms              bool           `json:"long_terms" gorm:"not null;default:false"`
	Modules                []string       `json:"modules" gorm:"-"`
	LogoURL                string         `json:"logo_url" gorm:"-"`
	Languages              []string       `json:"languages" gorm:"-"`
	CreatedAt              time.Time      `json:"created_at"`
	UpdatedAt              time.Time      `json:"updated_at"`
	DeletedAt              gorm.DeletedAt `json:"-" gorm:"index"`
}
