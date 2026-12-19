package notify

import (
	"context"
	"sort"
	"time"

	"gorm.io/gorm/clause"
)

/* SMS and email usage per business, the way super admin invoices WhatsApp: per month, a free allowance, a price per
 * unit (an SMS part, an email), what MSG91 cost us, and the amount to invoice. Units are counted from sent messages
 * charged to the business; platform messages (ours to the business) are counted but never invoiced. */

// ReportZone is where a month starts and ends.
var ReportZone = func() *time.Location {
	if z, err := time.LoadLocation("Asia/Kolkata"); err == nil {
		return z
	}
	return time.FixedZone("IST", 19800)
}()

// Period is a month (Month 1..12) or a whole year (Month 0).
type Period struct {
	Year  int `json:"year"`
	Month int `json:"month"`
}

// Bounds are the period's start and end.
func (p Period) Bounds() (time.Time, time.Time) {
	if p.Month == 0 {
		from := time.Date(p.Year, 1, 1, 0, 0, 0, 0, ReportZone)
		return from, from.AddDate(1, 0, 0)
	}
	from := time.Date(p.Year, time.Month(p.Month), 1, 0, 0, 0, 0, ReportZone)
	return from, from.AddDate(0, 1, 0)
}

// Rate is a channel's product default: free units a month, our price per unit, MSG91's cost per unit.
type Rate struct {
	Channel      string    `json:"channel" gorm:"primaryKey"`
	FreePerMonth int       `json:"free_per_month"`
	Price        float64   `json:"price"`
	Cost         float64   `json:"cost"`
	UpdatedAt    time.Time `json:"updated_at"`
}

func (Rate) TableName() string { return "notify_rates" }

// BusinessRate overrides a channel's free allowance and price for one business (nil = the default).
type BusinessRate struct {
	BusinessID   uint      `json:"business_id" gorm:"primaryKey"`
	Channel      string    `json:"channel" gorm:"primaryKey"`
	FreePerMonth *int      `json:"free_per_month"`
	Price        *float64  `json:"price"`
	UpdatedAt    time.Time `json:"updated_at"`
}

func (BusinessRate) TableName() string { return "notify_business_rates" }

// Rates are the product defaults for SMS and email.
func (s *Service) Rates(ctx context.Context) map[string]Rate {
	out := map[string]Rate{SMS: {Channel: SMS, Price: 0.30, Cost: 0.20}, Email: {Channel: Email, Price: 0.10, Cost: 0.05}}
	var rows []Rate
	s.db.WithContext(ctx).Find(&rows)
	for _, r := range rows {
		out[r.Channel] = r
	}
	return out
}

// SaveRate stores a channel's defaults.
func (s *Service) SaveRate(ctx context.Context, r Rate) error {
	r.UpdatedAt = time.Now()
	return s.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "channel"}},
		DoUpdates: clause.AssignmentColumns([]string{"free_per_month", "price", "cost", "updated_at"}),
	}).Create(&r).Error
}

// BusinessRates are a business's overrides per channel.
func (s *Service) BusinessRates(ctx context.Context, businessID uint) map[string]BusinessRate {
	out := map[string]BusinessRate{}
	var rows []BusinessRate
	s.db.WithContext(ctx).Where("business_id = ?", businessID).Find(&rows)
	for _, r := range rows {
		out[r.Channel] = r
	}
	return out
}

// SaveBusinessRate stores a business's override for a channel (nil fields go back to the default).
func (s *Service) SaveBusinessRate(ctx context.Context, r BusinessRate) error {
	r.UpdatedAt = time.Now()
	return s.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "business_id"}, {Name: "channel"}},
		DoUpdates: clause.AssignmentColumns([]string{"free_per_month", "price", "updated_at"}),
	}).Create(&r).Error
}

// Usage is one business's (or the total's) figures for one channel in a period.
type Usage struct {
	BusinessID uint    `json:"business_id"`
	Name       string  `json:"name"`
	Channel    string  `json:"channel"`
	Sent       int     `json:"sent"`
	Units      int     `json:"units"`
	Free       int     `json:"free"`
	ToInvoice  int     `json:"to_invoice"`
	Cost       float64 `json:"cost"`
	Amount     float64 `json:"amount"`
	Platform   int     `json:"platform"`
	Failed     int     `json:"failed"`
	Queued     int     `json:"queued"`
}

// TypeCount is one event's messages in a period.
type TypeCount struct {
	Event string `json:"event"`
	Sent  int    `json:"sent"`
	Units int    `json:"units"`
}

// MonthUsage is one month of a business's year.
type MonthUsage struct {
	Month int `json:"month"`
	Usage
}

// BusinessUsage is one business's detail for a channel.
type BusinessUsage struct {
	Usage
	FreePerMonth int          `json:"free_per_month"`
	Price        float64      `json:"price"`
	ByType       []TypeCount  `json:"by_type"`
	ByMonth      []MonthUsage `json:"by_month"`
}

type usageRow struct {
	BusinessID uint
	Month      int
	Sent       int
	Units      int
	Platform   int
	Failed     int
	Queued     int
	Cost       float64
}

func (s *Service) usageRows(ctx context.Context, channel string, p Period, ids []uint) ([]usageRow, error) {
	from, to := p.Bounds()
	q := s.db.WithContext(ctx).Table("notify_messages").
		Select(`business_id,
			EXTRACT(MONTH FROM (created_at AT TIME ZONE 'Asia/Kolkata'))::int AS month,
			COUNT(*) FILTER (WHERE status = 'sent') AS sent,
			COALESCE(SUM(GREATEST(parts,1)) FILTER (WHERE status = 'sent' AND charge_to = 'business'),0) AS units,
			COUNT(*) FILTER (WHERE status = 'sent' AND charge_to = 'platform') AS platform,
			COUNT(*) FILTER (WHERE status = 'failed') AS failed,
			COUNT(*) FILTER (WHERE status IN ('queued','sending')) AS queued,
			COALESCE(SUM(cost) FILTER (WHERE status = 'sent'),0) AS cost`).
		Where("channel = ? AND created_at >= ? AND created_at < ?", channel, from, to)
	if ids != nil {
		q = q.Where("business_id IN ?", ids)
	}
	var rows []usageRow
	err := q.Group("business_id, month").Scan(&rows).Error
	return rows, err
}

type pricing struct {
	free  int
	price float64
}

func (s *Service) pricingFor(ctx context.Context, channel string, ids []uint) map[uint]pricing {
	def := s.Rates(ctx)[channel]
	out := map[uint]pricing{}
	for _, id := range ids {
		out[id] = pricing{free: def.FreePerMonth, price: def.Price}
	}
	if len(ids) == 0 {
		return out
	}
	var rows []BusinessRate
	s.db.WithContext(ctx).Where("channel = ? AND business_id IN ?", channel, ids).Find(&rows)
	for _, r := range rows {
		p := out[r.BusinessID]
		if r.FreePerMonth != nil {
			p.free = *r.FreePerMonth
		}
		if r.Price != nil {
			p.price = *r.Price
		}
		out[r.BusinessID] = p
	}
	return out
}

// monthOf is one business's month with its free allowance applied.
func monthOf(rows []usageRow, pr pricing) Usage {
	var u Usage
	for _, r := range rows {
		u.Sent += r.Sent
		u.Units += r.Units
		u.Platform += r.Platform
		u.Failed += r.Failed
		u.Queued += r.Queued
		u.Cost += r.Cost
	}
	u.Free = min(u.Units, pr.free)
	u.ToInvoice = u.Units - u.Free
	u.Amount = float64(u.ToInvoice) * pr.price
	return u
}

func addUsage(a, b Usage) Usage {
	a.Sent += b.Sent
	a.Units += b.Units
	a.Free += b.Free
	a.ToInvoice += b.ToInvoice
	a.Cost += b.Cost
	a.Amount += b.Amount
	a.Platform += b.Platform
	a.Failed += b.Failed
	a.Queued += b.Queued
	return a
}

// UsageReport is every business with messages on the channel in the period (or those in ids), and the total.
func (s *Service) UsageReport(ctx context.Context, channel string, p Period, ids []uint) ([]Usage, Usage, error) {
	rows, err := s.usageRows(ctx, channel, p, ids)
	if err != nil {
		return nil, Usage{}, err
	}
	byBiz := map[uint]map[int][]usageRow{}
	var bizIDs []uint
	for _, r := range rows {
		if byBiz[r.BusinessID] == nil {
			byBiz[r.BusinessID] = map[int][]usageRow{}
			bizIDs = append(bizIDs, r.BusinessID)
		}
		byBiz[r.BusinessID][r.Month] = append(byBiz[r.BusinessID][r.Month], r)
	}
	prices := s.pricingFor(ctx, channel, bizIDs)
	out := []Usage{}
	total := Usage{Channel: channel, Name: "Total"}
	for _, id := range bizIDs {
		u := Usage{BusinessID: id, Channel: channel, Name: s.BusinessInfo(ctx, id).Name}
		for _, mrows := range byBiz[id] {
			m := monthOf(mrows, prices[id])
			u = addUsage(u, m)
		}
		u.BusinessID, u.Channel = id, channel
		out = append(out, u)
		total = addUsage(total, u)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Amount != out[j].Amount {
			return out[i].Amount > out[j].Amount
		}
		return out[i].Sent > out[j].Sent
	})
	return out, total, nil
}

// BusinessReport is one business's channel figures for the period, by type and by month of the year.
func (s *Service) BusinessReport(ctx context.Context, businessID uint, channel string, p Period) (BusinessUsage, error) {
	year := Period{Year: p.Year}
	rows, err := s.usageRows(ctx, channel, year, []uint{businessID})
	if err != nil {
		return BusinessUsage{}, err
	}
	pr := s.pricingFor(ctx, channel, []uint{businessID})[businessID]
	out := BusinessUsage{FreePerMonth: pr.free, Price: pr.price}
	byMonth := map[int][]usageRow{}
	for _, r := range rows {
		byMonth[r.Month] = append(byMonth[r.Month], r)
	}
	for m := 1; m <= 12; m++ {
		mu := monthOf(byMonth[m], pr)
		mu.BusinessID, mu.Channel = businessID, channel
		out.ByMonth = append(out.ByMonth, MonthUsage{Month: m, Usage: mu})
		if p.Month == 0 || p.Month == m {
			out.Usage = addUsage(out.Usage, mu)
		}
	}
	out.BusinessID, out.Channel, out.Name = businessID, channel, s.BusinessInfo(ctx, businessID).Name
	from, to := p.Bounds()
	s.db.WithContext(ctx).Table("notify_messages").
		Select("event, COUNT(*) AS sent, COALESCE(SUM(GREATEST(parts,1)),0) AS units").
		Where("business_id = ? AND channel = ? AND status = 'sent' AND created_at >= ? AND created_at < ?", businessID, channel, from, to).
		Group("event").Order("sent DESC").Scan(&out.ByType)
	return out, nil
}

// FreeLeft is how many free units of a channel the business has left this month.
func (s *Service) FreeLeft(ctx context.Context, businessID uint, channel string) (used, allowance int) {
	now := time.Now().In(ReportZone)
	u, err := s.BusinessReport(ctx, businessID, channel, Period{Year: now.Year(), Month: int(now.Month())})
	if err != nil {
		return 0, 0
	}
	return u.Units, u.FreePerMonth
}

// LogPage is a page of a business's SMS and email, newest first.
type LogPage struct {
	Items []Message `json:"items"`
	Total int64     `json:"total"`
	Page  int       `json:"page"`
	Size  int       `json:"size"`
}

// LogFilter narrows the log.
type LogFilter struct {
	Channel string
	Status  string
	Search  string
	Page    int
	Size    int
}

// MessageLog is a business's SMS and email (businessID 0 = every business, for super admin).
func (s *Service) MessageLog(ctx context.Context, businessID uint, f LogFilter) LogPage {
	if f.Size <= 0 || f.Size > 100 {
		f.Size = 25
	}
	if f.Page <= 0 {
		f.Page = 1
	}
	q := s.db.WithContext(ctx).Model(&Message{})
	if businessID != 0 {
		q = q.Where("business_id = ?", businessID)
	}
	if f.Channel != "" {
		q = q.Where("channel = ?", f.Channel)
	}
	if f.Status != "" {
		q = q.Where("status = ?", f.Status)
	}
	if f.Search != "" {
		like := "%" + f.Search + "%"
		q = q.Where("recipient ILIKE ? OR recipient_name ILIKE ? OR subject ILIKE ?", like, like, like)
	}
	var page LogPage
	q.Count(&page.Total)
	q.Select("id, business_id, shop_id, channel, event, grp, audience, recipient, recipient_name, subject, body, template, parts, status, attempts, error, provider_id, cost, charge_to, related_type, related_id, created_at, sent_at, updated_at").
		Order("id DESC").Offset((f.Page - 1) * f.Size).Limit(f.Size).Find(&page.Items)
	page.Page, page.Size = f.Page, f.Size
	return page
}

// unitCost is MSG91's cost per unit of a channel, saved on each sent message.
func (s *Service) unitCost(ctx context.Context, channel string) float64 {
	return s.Rates(ctx)[channel].Cost
}
