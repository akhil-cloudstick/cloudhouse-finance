package wameta

import (
	"context"
	"sort"
	"time"
)

/* Usage and what to invoice, read from wa_messages. A message counts once it has gone out (sent, delivered or read)
 * on the business's behalf; our own messages to a business (charge_to platform) are never invoiced. Meta bills only
 * the messages it reports billable, so the free allowance and the invoice use those. Shared number: we paid Meta and
 * invoice the business's price per message. Own number: Meta bills the business, we invoice only our fee. The free
 * allowance is per month, used up on shared-number messages first. Months are Indian calendar months. */

// ReportZone is where a month starts and ends.
var ReportZone = mustZone("Asia/Kolkata")

func mustZone(name string) *time.Location {
	if loc, err := time.LoadLocation(name); err == nil {
		return loc
	}
	return time.FixedZone("IST", 5*3600+1800)
}

// Usage is one business's (or the product's) figures for a period.
type Usage struct {
	BusinessID uint    `json:"business_id"`
	Name       string  `json:"name"`
	Mode       string  `json:"mode"` // shared | own | mixed
	Sent       int     `json:"sent"`
	Billable   int     `json:"billable"`
	Free       int     `json:"free"`
	ToInvoice  int     `json:"to_invoice"`
	MetaCost   float64 `json:"meta_cost"`
	Amount     float64 `json:"amount"`
	Platform   int     `json:"platform"` // our own messages to the business, never invoiced
	Failed     int     `json:"failed"`
}

// TypeCount is messages of one kind (event) in a period.
type TypeCount struct {
	Event    string `json:"event"`
	Sent     int    `json:"sent"`
	Billable int    `json:"billable"`
}

// MonthUsage is one month of a business's year.
type MonthUsage struct {
	Month int `json:"month"` // 1..12
	Usage
}

// BusinessUsage is the detail for one business: totals, by type and by month of the year.
type BusinessUsage struct {
	Usage
	FreePerMonth int          `json:"free_per_month"`
	Price        float64      `json:"price"`
	Fee          float64      `json:"fee"`
	ByType       []TypeCount  `json:"by_type"`
	ByMonth      []MonthUsage `json:"by_month"`
}

// Period is a month (Month 1..12) or a whole year (Month 0).
type Period struct {
	Year  int
	Month int
}

// Bounds are the period's start and end.
func (p Period) Bounds() (time.Time, time.Time) {
	if p.Month < 1 || p.Month > 12 {
		from := time.Date(p.Year, 1, 1, 0, 0, 0, 0, ReportZone)
		return from, from.AddDate(1, 0, 0)
	}
	from := time.Date(p.Year, time.Month(p.Month), 1, 0, 0, 0, 0, ReportZone)
	return from, from.AddDate(0, 1, 0)
}

type usageRow struct {
	BusinessID uint
	Month      int
	Mode       string
	Sent       int
	Billable   int
	Cost       float64
	Platform   int
	Failed     int
}

// rows are the period's counts per business, month and number mode.
func (s *Service) usageRows(ctx context.Context, p Period, businessIDs []uint) ([]usageRow, error) {
	from, to := p.Bounds()
	q := s.db.WithContext(ctx).Table("wa_messages").
		Select(`business_id,
			CAST(EXTRACT(MONTH FROM created_at AT TIME ZONE ?) AS INT) AS month,
			number_mode AS mode,
			COUNT(*) FILTER (WHERE charge_to <> 'platform' AND status IN ('sent','delivered','read')) AS sent,
			COUNT(*) FILTER (WHERE charge_to <> 'platform' AND status IN ('sent','delivered','read') AND billable) AS billable,
			COALESCE(SUM(meta_cost) FILTER (WHERE charge_to <> 'platform' AND billable), 0) AS cost,
			COUNT(*) FILTER (WHERE charge_to = 'platform' AND status IN ('sent','delivered','read')) AS platform,
			COUNT(*) FILTER (WHERE status = 'failed') AS failed`, ReportZone.String()).
		Where("direction = 'out' AND created_at >= ? AND created_at < ?", from, to)
	if businessIDs != nil {
		if len(businessIDs) == 0 {
			return nil, nil
		}
		q = q.Where("business_id IN ?", businessIDs)
	}
	var rows []usageRow
	err := q.Group("business_id, month, number_mode").Scan(&rows).Error
	return rows, err
}

type pricing struct {
	free       int
	price, fee float64
}

func (s *Service) pricingFor(ctx context.Context, ids []uint) map[uint]pricing {
	r := s.Rates(ctx)
	out := map[uint]pricing{}
	for _, id := range ids {
		out[id] = pricing{free: r.DefaultFree, price: r.DefaultPrice, fee: r.DefaultFee}
	}
	if len(ids) == 0 {
		return out
	}
	var sets []BusinessSettings
	s.db.WithContext(ctx).Where("business_id IN ?", ids).Find(&sets)
	for _, st := range sets {
		p := out[st.BusinessID]
		if st.FreePerMonth >= 0 {
			p.free = st.FreePerMonth
		}
		if st.Price != nil {
			p.price = *st.Price
		}
		if st.Fee != nil {
			p.fee = *st.Fee
		}
		out[st.BusinessID] = p
	}
	return out
}

// month is one business's month: the free allowance applied, shared-number messages first.
func month(rows []usageRow, pr pricing) Usage {
	var u Usage
	var shared, own int
	modes := map[string]bool{}
	for _, r := range rows {
		u.Sent += r.Sent
		u.Billable += r.Billable
		u.Platform += r.Platform
		u.Failed += r.Failed
		if r.Sent > 0 {
			modes[r.Mode] = true
		}
		if r.Mode == ModeOwn {
			own += r.Billable
		} else {
			shared += r.Billable
			u.MetaCost += r.Cost
		}
	}
	free := pr.free
	sharedFree := min(shared, free)
	ownFree := min(own, free-sharedFree)
	u.Free = sharedFree + ownFree
	u.ToInvoice = u.Billable - u.Free
	u.Amount = float64(shared-sharedFree)*pr.price + float64(own-ownFree)*pr.fee
	u.Mode = modeOf(modes)
	return u
}

func modeOf(modes map[string]bool) string {
	switch {
	case modes[ModeOwn] && modes[ModeShared]:
		return "mixed"
	case modes[ModeOwn]:
		return ModeOwn
	}
	return ModeShared
}

func addUsage(a, b Usage) Usage {
	a.Sent += b.Sent
	a.Billable += b.Billable
	a.Free += b.Free
	a.ToInvoice += b.ToInvoice
	a.MetaCost += b.MetaCost
	a.Amount += b.Amount
	a.Platform += b.Platform
	a.Failed += b.Failed
	switch {
	case a.Mode == "":
		a.Mode = b.Mode
	case b.Mode != "" && b.Mode != a.Mode:
		a.Mode = "mixed"
	}
	return a
}

// UsageReport is every business with messages in the period (or only those in businessIDs, when not nil), each
// with its figures, plus the total. Rows are sorted by amount, then messages sent.
func (s *Service) UsageReport(ctx context.Context, p Period, businessIDs []uint) ([]Usage, Usage, error) {
	rows, err := s.usageRows(ctx, p, businessIDs)
	if err != nil {
		return nil, Usage{}, err
	}
	byBiz := map[uint]map[int][]usageRow{}
	var ids []uint
	for _, r := range rows {
		if byBiz[r.BusinessID] == nil {
			byBiz[r.BusinessID] = map[int][]usageRow{}
			ids = append(ids, r.BusinessID)
		}
		byBiz[r.BusinessID][r.Month] = append(byBiz[r.BusinessID][r.Month], r)
	}
	prices := s.pricingFor(ctx, ids)
	out := make([]Usage, 0, len(ids))
	var total Usage
	for _, id := range ids {
		u := Usage{BusinessID: id}
		for _, mrows := range byBiz[id] {
			u = addUsage(u, month(mrows, prices[id]))
		}
		u.BusinessID = id
		u.Name = s.businessName(ctx, id)
		out = append(out, u)
		total = addUsage(total, u)
	}
	total.BusinessID, total.Name = 0, ""
	sort.Slice(out, func(i, j int) bool {
		if out[i].Amount != out[j].Amount {
			return out[i].Amount > out[j].Amount
		}
		return out[i].Sent > out[j].Sent
	})
	return out, total, nil
}

// BusinessReport is one business's period figures, its messages by type, and its 12 months of the period's year.
func (s *Service) BusinessReport(ctx context.Context, businessID uint, p Period) (BusinessUsage, error) {
	pr := s.pricingFor(ctx, []uint{businessID})[businessID]
	out := BusinessUsage{FreePerMonth: pr.free, Price: pr.price, Fee: pr.fee}
	yearRows, err := s.usageRows(ctx, Period{Year: p.Year}, []uint{businessID})
	if err != nil {
		return out, err
	}
	byMonth := map[int][]usageRow{}
	for _, r := range yearRows {
		byMonth[r.Month] = append(byMonth[r.Month], r)
	}
	out.ByMonth = make([]MonthUsage, 12)
	for m := 1; m <= 12; m++ {
		u := month(byMonth[m], pr)
		u.BusinessID = businessID
		out.ByMonth[m-1] = MonthUsage{Month: m, Usage: u}
		if p.Month == 0 || p.Month == m {
			out.Usage = addUsage(out.Usage, u)
		}
	}
	out.BusinessID, out.Name = businessID, s.businessName(ctx, businessID)
	from, to := p.Bounds()
	s.db.WithContext(ctx).Table("wa_messages").
		Select(`event, COUNT(*) AS sent, COUNT(*) FILTER (WHERE billable) AS billable`).
		Where("business_id = ? AND direction = 'out' AND charge_to <> 'platform' AND status IN ('sent','delivered','read') AND created_at >= ? AND created_at < ?", businessID, from, to).
		Group("event").Order("sent DESC").Scan(&out.ByType)
	return out, nil
}

// FreeLeft is how many free messages the business has left this month.
func (s *Service) FreeLeft(ctx context.Context, businessID uint) (used, allowance int) {
	now := time.Now().In(ReportZone)
	r, _ := s.BusinessReport(ctx, businessID, Period{Year: now.Year(), Month: int(now.Month())})
	return r.Free, r.FreePerMonth
}

func (s *Service) businessName(ctx context.Context, id uint) string {
	if s.hooks.Business == nil || id == 0 {
		return ""
	}
	info, err := s.hooks.Business(ctx, id)
	if err != nil {
		return ""
	}
	return info.Name
}

// NumberView is a number as a business or super admin sees it (never its token).
type NumberView struct {
	Mode          string `json:"mode"`
	DisplayPhone  string `json:"display_phone"`
	DisplayName   string `json:"display_name"`
	NameStatus    string `json:"name_status"`
	Quality       string `json:"quality"`
	Tier          string `json:"tier"`
	DailyLimit    int    `json:"daily_limit"` // 0 = unlimited
	UsedToday     int    `json:"used_today"`  // unique customers in the last 24 hours
	Status        string `json:"status"`
	TemplatesDone bool   `json:"templates_ready"`
	WABAID        string `json:"-"`
}

// Overview is a business's WhatsApp at a glance.
type Overview struct {
	Ready     bool             `json:"ready"`    // Meta set up for this product
	SendOn    bool             `json:"send_on"`  // the product sends through Meta
	SendVia   string           `json:"send_via"` // meta | qr | "" (auto)
	Settings  BusinessSettings `json:"settings"`
	Number    NumberView       `json:"number"`
	Shared    NumberView       `json:"shared"`
	Templates []TemplateRow    `json:"templates"`
	Usage     BusinessUsage    `json:"usage"`
	Queued    int              `json:"queued"`
	Held      int              `json:"held"`
}

func (s *Service) numberView(ctx context.Context, n Number) NumberView {
	v := NumberView{Mode: n.Mode, DisplayPhone: n.DisplayPhone, DisplayName: n.DisplayName, NameStatus: n.NameStatus, Quality: n.Quality, Tier: n.Tier, Status: n.Status, TemplatesDone: n.TemplatesReady, WABAID: n.WABAID}
	v.DailyLimit = limitFor(n.Tier)
	if v.DailyLimit < 0 {
		v.DailyLimit = 0
	}
	if n.PhoneNumberID != "" {
		var used int64
		s.db.WithContext(ctx).Model(&Message{}).Where("phone_number_id = ? AND direction = 'out' AND kind = 'template' AND sent_at > ?", n.PhoneNumberID, time.Now().Add(-24*time.Hour)).
			Distinct("phone").Count(&used)
		v.UsedToday = int(used)
	}
	return v
}

// BusinessOverview is one business's status, number, templates, this month's usage and its queue.
func (s *Service) BusinessOverview(ctx context.Context, businessID, shopID uint) Overview {
	now := time.Now().In(ReportZone)
	o := Overview{Ready: s.cfg.Ready(), SendOn: s.SendOn(), Settings: s.Settings(ctx, businessID)}
	o.SendVia = o.Settings.SendVia
	num := s.numberFor(ctx, businessID, shopID)
	shared, _ := s.numberByPhoneID(ctx, s.cfg.SharedPhoneID)
	o.Shared = s.numberView(ctx, shared)
	if num.Mode == ModeOwn {
		o.Number = s.numberView(ctx, num)
	} else {
		o.Number = o.Shared
	}
	waba := num.WABAID
	if waba == "" {
		waba = s.cfg.WABAID
	}
	s.db.WithContext(ctx).Where("waba_id = ? AND name LIKE ?", waba, s.cfg.Product+"\\_%").Order("name").Find(&o.Templates)
	o.Usage, _ = s.BusinessReport(ctx, businessID, Period{Year: now.Year(), Month: int(now.Month())})
	var counts []struct {
		Status string
		N      int
	}
	s.db.WithContext(ctx).Model(&Message{}).Select("status, COUNT(*) AS n").Where("business_id = ? AND status IN ?", businessID, []string{StatusQueued, StatusHeld}).Group("status").Scan(&counts)
	for _, c := range counts {
		if c.Status == StatusQueued {
			o.Queued = c.N
		} else {
			o.Held = c.N
		}
	}
	return o
}

// LogPage is a page of a business's messages, newest first.
type LogPage struct {
	Items []Message `json:"items"`
	Total int64     `json:"total"`
	Page  int       `json:"page"`
	Limit int       `json:"limit"`
}

// LogFilter narrows the message log.
type LogFilter struct {
	ShopID    uint
	Direction string // out | in
	Status    string
	Phone     string
	Page      int
	Limit     int
}

// MessageLog is a business's messages in and out.
func (s *Service) MessageLog(ctx context.Context, businessID uint, f LogFilter) LogPage {
	if f.Limit < 1 || f.Limit > 100 {
		f.Limit = 25
	}
	if f.Page < 1 {
		f.Page = 1
	}
	q := s.db.WithContext(ctx).Model(&Message{}).Where("business_id = ?", businessID)
	if f.ShopID != 0 {
		q = q.Where("shop_id = ?", f.ShopID)
	}
	if f.Direction == "in" || f.Direction == "out" {
		q = q.Where("direction = ?", f.Direction)
	}
	if f.Status != "" {
		q = q.Where("status = ?", f.Status)
	}
	if f.Phone != "" {
		q = q.Where("phone LIKE ?", "%"+f.Phone+"%")
	}
	page := LogPage{Page: f.Page, Limit: f.Limit, Items: []Message{}}
	q.Count(&page.Total)
	q.Order("id DESC").Offset((f.Page - 1) * f.Limit).Limit(f.Limit).Find(&page.Items)
	return page
}

// MoveToMeta sets the given businesses to send through Meta (send_via meta); returns how many changed.
func (s *Service) MoveToMeta(ctx context.Context, businessIDs []uint, via string) (int, error) {
	if via != "meta" && via != "qr" && via != "" {
		via = "meta"
	}
	n := 0
	for _, id := range businessIDs {
		if id == 0 {
			continue
		}
		res := s.db.WithContext(ctx).Exec(`INSERT INTO wa_business_settings (business_id, free_per_month, send_via, updated_at) VALUES (?, -1, ?, now())
			ON CONFLICT (business_id) DO UPDATE SET send_via = EXCLUDED.send_via, updated_at = now()
			WHERE wa_business_settings.send_via <> EXCLUDED.send_via`, id, via)
		if res.Error != nil {
			return n, res.Error
		}
		n += int(res.RowsAffected)
	}
	return n, nil
}
