package wameta

import (
	"time"
)

/* The wa_* tables (same columns in both products; created by each product's migration). business_id is Gold's
 * tenant id or POS's client id; shop_id is POS's shop (client purchase) and 0 in Gold. The tables are read across
 * businesses by the webhook and the queue, so they carry business_id as a plain column and every business-facing
 * query filters on it explicitly. */

// Message statuses.
const (
	StatusQueued    = "queued"
	StatusHeld      = "held" // waits for the customer's reply to an opener
	StatusSending   = "sending"
	StatusSent      = "sent"
	StatusDelivered = "delivered"
	StatusRead      = "read"
	StatusFailed    = "failed"
	StatusSkipped   = "skipped" // the customer stopped this kind of message
	StatusReceived  = "received"
)

// Number modes.
const (
	ModeShared = "shared"
	ModeOwn    = "own"
)

// Charge targets.
const (
	ChargeBusiness = "business"
	ChargePlatform = "platform" // our own message to a business (subscription reminder): never invoiced
)

// Message is one WhatsApp message, out or in.
type Message struct {
	ID            uint       `json:"id" gorm:"primaryKey"`
	BusinessID    uint       `json:"business_id"`
	ShopID        uint       `json:"shop_id"`
	PhoneNumberID string     `json:"phone_number_id"`
	NumberMode    string     `json:"number_mode"`
	Phone         string     `json:"phone"`
	Direction     string     `json:"direction"` // out | in
	Kind          string     `json:"kind"`      // text | template | interactive | button
	Event         string     `json:"event"`
	Template      string     `json:"template"`
	Body          string     `json:"body"`
	Vars          string     `json:"-"` // JSON of the template values
	RelatedType   string     `json:"related_type"`
	RelatedID     uint       `json:"related_id"`
	Wamid         *string    `json:"-"`
	Status        string     `json:"status"`
	Priority      int        `json:"priority"`
	Attempts      int        `json:"attempts"`
	NextAttemptAt time.Time  `json:"-"`
	Error         string     `json:"error"`
	Category      string     `json:"category"`
	Billable      bool       `json:"billable"`
	MetaCost      float64    `json:"meta_cost"`
	ChargeTo      string     `json:"charge_to"`
	ReplyToID     *uint      `json:"reply_to_id"`
	CreatedAt     time.Time  `json:"created_at"`
	SentAt        *time.Time `json:"sent_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
}

func (Message) TableName() string { return "wa_messages" }

// Number is a WhatsApp number this product sends from: the shared one (business 0) or a business's own.
type Number struct {
	ID             uint      `json:"id" gorm:"primaryKey"`
	BusinessID     uint      `json:"business_id"`
	ShopID         uint      `json:"shop_id"`
	Mode           string    `json:"mode"`
	WABAID         string    `json:"waba_id" gorm:"column:waba_id"`
	PhoneNumberID  string    `json:"phone_number_id"`
	DisplayPhone   string    `json:"display_phone"`
	DisplayName    string    `json:"display_name"`
	NameStatus     string    `json:"name_status"`
	Quality        string    `json:"quality"`
	Tier           string    `json:"tier"`
	TokenEnc       string    `json:"-"`
	Status         string    `json:"status"`
	TemplatesReady bool      `json:"templates_ready"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

func (Number) TableName() string { return "wa_numbers" }

// Contact is a customer as seen from one of our numbers: when they last wrote (their free 24-hour session).
type Contact struct {
	PhoneNumberID   string `gorm:"primaryKey"`
	Phone           string `gorm:"primaryKey"`
	Name            string
	LastInboundAt   *time.Time
	LastAutoReplyAt *time.Time
	PendingPick     bool
	UpdatedAt       time.Time
}

func (Contact) TableName() string { return "wa_contacts" }

// Optout: the customer asked one business to stop one kind of message.
type Optout struct {
	BusinessID uint   `gorm:"primaryKey"`
	Phone      string `gorm:"primaryKey"`
	Kind       string `gorm:"primaryKey"`
	CreatedAt  time.Time
}

func (Optout) TableName() string { return "wa_optouts" }

// TemplateRow is one template's approval in one WhatsApp account.
type TemplateRow struct {
	WABAID    string    `json:"waba_id" gorm:"column:waba_id;primaryKey"`
	Name      string    `json:"name" gorm:"primaryKey"`
	Language  string    `json:"language" gorm:"primaryKey"`
	Category  string    `json:"category"`
	Status    string    `json:"status"`
	Event     string    `json:"event"`
	Reason    string    `json:"reason"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (TemplateRow) TableName() string { return "wa_templates" }

// BusinessSettings is what super admin sets for one business.
type BusinessSettings struct {
	BusinessID       uint      `json:"business_id" gorm:"primaryKey"`
	OwnNumberAllowed bool      `json:"own_number_allowed"`
	FreePerMonth     int       `json:"free_per_month"` // -1 in the table = the product default
	FreeDefault      bool      `json:"free_default" gorm:"-"`
	Price            *float64  `json:"price"` // nil = the product default
	Fee              *float64  `json:"fee"`   // nil = the product default
	SendVia          string    `json:"send_via"`
	UpdatedAt        time.Time `json:"updated_at"`
}

func (BusinessSettings) TableName() string { return "wa_business_settings" }

// Rates is the product-wide price list: what Meta charges us per category, and our default price, fee and free
// allowance.
type Rates struct {
	ID             int       `json:"-" gorm:"primaryKey"`
	Marketing      float64   `json:"marketing"`
	Utility        float64   `json:"utility"`
	Authentication float64   `json:"authentication"`
	DefaultPrice   float64   `json:"default_price"`
	DefaultFee     float64   `json:"default_fee"`
	DefaultFree    int       `json:"default_free"`
	UpdatedAt      time.Time `json:"updated_at"`
}

func (Rates) TableName() string { return "wa_rates" }

func (r Rates) metaRate(category string) float64 {
	switch category {
	case "marketing", "marketing_lite":
		return r.Marketing
	case "utility":
		return r.Utility
	case "authentication", "authentication_international":
		return r.Authentication
	}
	return 0
}

// ConnectCode is a one-time link for the own-number signup page.
type ConnectCode struct {
	Code       string `gorm:"primaryKey"`
	BusinessID uint
	ShopID     uint
	UserID     uint
	ExpiresAt  time.Time
	UsedAt     *time.Time
}

func (ConnectCode) TableName() string { return "wa_connect_codes" }
