package models

import (
	"cloudhouse/backend/config"
	"time"

	"gorm.io/gorm"
)

const (
	ServiceChargeTypeNone    = "None"
	ServiceChargeTypeFlat    = "Flat"
	ServiceChargeTypePercent = "Percent"
)

const (
	ServiceChargeModeWithheldFromPayout = "WithheldFromPayout"
	ServiceChargeModeAddedToPrincipal   = "AddedToPrincipal"
)

const InterestMethodMultiple = "Multiple interest"

// How a scheme decides the most a loan may be. "ltv" (the default, and every row before this existed) is the share of the
// gold value; "fixed_amount" is a fixed rupee value per gram of net weight, whatever the gold rate or purity.
const (
	EligibilityMethodLTV         = "ltv"
	EligibilityMethodFixedAmount = "fixed_amount"
)

// SchemeCharge is one named extra charge on a scheme, typed freely by the admin.
type SchemeCharge struct {
	Label string  `json:"label"`
	Type  string  `json:"type"` // ServiceChargeTypeFlat | ServiceChargeTypePercent
	Value float64 `json:"value"`
	Mode  string  `json:"mode"` // ServiceChargeModeWithheldFromPayout | ServiceChargeModeAddedToPrincipal
}

// AppliedCharge is a SchemeCharge as worked out on one loan, frozen at creation.
type AppliedCharge struct {
	Label  string  `json:"label"`
	Type   string  `json:"type"`
	Value  float64 `json:"value"`
	Mode   string  `json:"mode"`
	Amount float64 `json:"amount"`
}

const (
	AccrualBasisDaily   = "daily"
	AccrualBasisMonthly = "monthly"
)

// RateTier is one step of a Multiple-interest ladder: the rate applies while
// interest has been unpaid for up to Days days (the last step has Days 0 = thereafter).
type RateTier struct {
	Days int     `json:"days"`
	Rate float64 `json:"rate"`
}

type Scheme struct {
	config.TenantScoped
	ID             uint    `json:"id" gorm:"primaryKey"`
	UUID           string  `json:"uuid" gorm:"type:uuid;default:gen_random_uuid()"`
	BranchID       uint    `json:"branch_id" gorm:"not null"`
	Branch         Branch  `json:"branch" gorm:"foreignKey:BranchID"`
	Code           string  `json:"code" gorm:"index;size:20"`
	Name           string  `json:"name" gorm:"not null;size:120"`
	InterestRate   float64 `json:"interest_rate" gorm:"not null"`
	DurationMonths int     `json:"duration_months" gorm:"not null"`
	// false: the loan is not limited by gold value, so LTVPercent is 0 and loans on this scheme have no eligible cap.
	LTVBased           bool           `json:"ltv_based" gorm:"not null;default:true"`
	LTVPercent         float64        `json:"ltv_percent" gorm:"not null"`
	InterestMethod     string         `json:"interest_method" gorm:"size:80"`
	PenalRate          float64        `json:"penal_rate"`
	AccrualBasis       string         `json:"accrual_basis" gorm:"size:10;not null;default:'daily'"`
	RateTiers          []RateTier     `json:"rate_tiers" gorm:"serializer:json;type:text"`
	MinimumDays        int            `json:"minimum_days" gorm:"not null;default:0"`
	Conditions         string         `json:"conditions"`
	IsActive           bool           `json:"is_active" gorm:"default:false"`
	ServiceChargeType  string         `json:"service_charge_type" gorm:"size:10;not null;default:'None'"`
	ServiceChargeValue float64        `json:"service_charge_value" gorm:"type:numeric(16,2);default:0"`
	ServiceChargeMode  string         `json:"service_charge_mode" gorm:"size:20"`
	EligibilityMethod  string         `json:"eligibility_method" gorm:"size:20;not null;default:'ltv'"`
	FixedRatePerGram   float64        `json:"fixed_rate_per_gram" gorm:"type:numeric(12,2);not null;default:0"`
	AdditionalCharges  []SchemeCharge `json:"additional_charges" gorm:"serializer:json;type:text"`
	CreatedAt          time.Time      `json:"created_at"`
	UpdatedAt          time.Time      `json:"updated_at"`
	DeletedAt          gorm.DeletedAt `json:"-" gorm:"index"`
}
