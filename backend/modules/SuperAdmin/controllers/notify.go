package controllers

import (
	"cloudhouse/backend/auth"
	common "cloudhouse/backend/common/controllers"
	"cloudhouse/backend/common/notify"
	"cloudhouse/backend/common/wameta"
	"cloudhouse/backend/config"
	"cloudhouse/backend/modules/SuperAdmin/models"
	"fmt"
	"log"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/labstack/echo/v4"
)

/* WhatsApp, SMS and email in the super admin console (common/notify): the usage report per channel and all channels
 * together, the SMS/email rates, the SMS template ids, and per business the allowed channels per message type, its
 * own rates, usage and message log. ERP console users need "can manage software whatsapp", as for WhatsApp. */

func notifyService(c echo.Context) (*notify.Service, error) {
	ctx := auth.RequestContext(c)
	a := actor(c)
	var u models.SuperAdminUser
	if err := config.BaseDB.WithContext(config.AllowCrossTenant(ctx)).Select("id, username").Where("id = ?", a.ID).Limit(1).Find(&u).Error; err != nil || u.ID == 0 {
		return nil, common.NewForbidden("access denied")
	}
	if strings.HasPrefix(u.Username, erpUsernamePrefix) && !wameta.ConsoleAllowed(ctx, config.BaseDB.WithContext(config.AllowCrossTenant(ctx)), u.ID) {
		return nil, common.NewForbidden("you do not have permission to manage messaging")
	}
	if common.Notify == nil {
		return nil, common.NewNotFound("messaging is not set up")
	}
	return common.Notify, nil
}

func notifyPeriod(c echo.Context) notify.Period {
	now := time.Now().In(notify.ReportZone)
	p := notify.Period{Year: now.Year(), Month: int(now.Month())}
	if y, err := strconv.Atoi(c.QueryParam("year")); err == nil && y >= 2020 && y <= 2100 {
		p.Year = y
	}
	if m, err := strconv.Atoi(c.QueryParam("month")); err == nil && m >= 1 && m <= 12 {
		p.Month = m
	}
	if c.QueryParam("period") == "year" {
		p.Month = 0
	}
	return p
}

// allRow is one business across every channel, for one invoice figure.
type allRow struct {
	BusinessID uint                    `json:"business_id"`
	Name       string                  `json:"name"`
	Channels   map[string]notify.Usage `json:"channels"`
	Sent       int                     `json:"sent"`
	Cost       float64                 `json:"cost"`
	Amount     float64                 `json:"amount"`
}

// NotifyUsage: GET /notify/usage?channel=sms|email|all — every business with messages in the period, and the total.
func NotifyUsage(c echo.Context) error {
	n, err := notifyService(c)
	if err != nil {
		return common.FailErr(c, err)
	}
	ctx := auth.RequestContext(c)
	p := notifyPeriod(c)
	channel := c.QueryParam("channel")
	if channel == notify.SMS || channel == notify.Email {
		rows, total, err := n.UsageReport(ctx, channel, p, nil)
		if err != nil {
			log.Println("notify usage:", err)
			return common.FailErr(c, common.NewBadRequest("unable to load usage, please try again"))
		}
		return common.Success(c, http.StatusOK, echo.Map{"year": p.Year, "month": p.Month, "channel": channel, "items": rows, "total": total, "rates": n.Rates(ctx)})
	}
	// All channels: WhatsApp (Meta) + SMS + email per business.
	byBiz := map[uint]*allRow{}
	get := func(id uint, name string) *allRow {
		r, ok := byBiz[id]
		if !ok {
			r = &allRow{BusinessID: id, Name: name, Channels: map[string]notify.Usage{}}
			byBiz[id] = r
		}
		return r
	}
	total := allRow{Name: "Total", Channels: map[string]notify.Usage{}}
	for _, ch := range []string{notify.SMS, notify.Email} {
		rows, t, err := n.UsageReport(ctx, ch, p, nil)
		if err != nil {
			return common.FailErr(c, common.NewBadRequest("unable to load usage, please try again"))
		}
		for _, u := range rows {
			r := get(u.BusinessID, u.Name)
			r.Channels[ch] = u
			r.Sent += u.Sent
			r.Cost += u.Cost
			r.Amount += u.Amount
		}
		total.Channels[ch] = t
		total.Sent += t.Sent
		total.Cost += t.Cost
		total.Amount += t.Amount
	}
	if common.WAMeta != nil {
		rows, t, err := common.WAMeta.UsageReport(ctx, wameta.Period{Year: p.Year, Month: p.Month}, nil)
		if err == nil {
			for _, u := range rows {
				r := get(u.BusinessID, u.Name)
				r.Channels[notify.WhatsApp] = notify.Usage{BusinessID: u.BusinessID, Name: u.Name, Channel: notify.WhatsApp,
					Sent: u.Sent, Units: u.Billable, Free: u.Free, ToInvoice: u.ToInvoice, Cost: u.MetaCost, Amount: u.Amount, Platform: u.Platform, Failed: u.Failed}
				r.Sent += u.Sent
				r.Cost += u.MetaCost
				r.Amount += u.Amount
			}
			total.Channels[notify.WhatsApp] = notify.Usage{Channel: notify.WhatsApp, Name: "Total", Sent: t.Sent, Units: t.Billable, Free: t.Free,
				ToInvoice: t.ToInvoice, Cost: t.MetaCost, Amount: t.Amount, Platform: t.Platform, Failed: t.Failed}
			total.Sent += t.Sent
			total.Cost += t.MetaCost
			total.Amount += t.Amount
		}
	}
	items := make([]allRow, 0, len(byBiz))
	for _, r := range byBiz {
		items = append(items, *r)
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].Amount != items[j].Amount {
			return items[i].Amount > items[j].Amount
		}
		return items[i].Sent > items[j].Sent
	})
	return common.Success(c, http.StatusOK, echo.Map{"year": p.Year, "month": p.Month, "channel": "all", "items": items, "total": total})
}

// GetNotifyRates: GET /notify/rates
func GetNotifyRates(c echo.Context) error {
	n, err := notifyService(c)
	if err != nil {
		return common.FailErr(c, err)
	}
	cfg := n.Config()
	return common.Success(c, http.StatusOK, echo.Map{
		"rates":  n.Rates(auth.RequestContext(c)),
		"status": echo.Map{"sms_ready": cfg.SMSReady(), "email_ready": cfg.EmailReady(), "sending": cfg.SendOn, "sms_sender": cfg.SMSSender, "mail_domain": cfg.MailDomain},
	})
}

type notifyRateRequest struct {
	Channel      string   `json:"channel"`
	FreePerMonth *int     `json:"free_per_month"`
	Price        *float64 `json:"price"`
	Cost         *float64 `json:"cost"`
	Reason       string   `json:"reason"`
}

func validRate(req notifyRateRequest) error {
	if req.Channel != notify.SMS && req.Channel != notify.Email {
		return common.NewBadRequest("choose sms or email")
	}
	if req.FreePerMonth != nil && (*req.FreePerMonth < 0 || *req.FreePerMonth > 10000000) {
		return common.NewBadRequest("free messages must be between 0 and 10000000")
	}
	for _, v := range []*float64{req.Price, req.Cost} {
		if v != nil && (*v < 0 || *v > 100) {
			return common.NewBadRequest("amounts must be between 0 and 100")
		}
	}
	return nil
}

// UpdateNotifyRates: PUT /notify/rates — a channel's free allowance, price and MSG91 cost. Only the fields sent change.
func UpdateNotifyRates(c echo.Context) error {
	n, err := notifyService(c)
	if err != nil {
		return common.FailErr(c, err)
	}
	var req notifyRateRequest
	if err := common.BindJSON(c, &req); err != nil {
		return c.JSON(http.StatusBadRequest, echo.Map{"success": false, "error": "invalid input"})
	}
	if err := validRate(req); err != nil {
		return common.FailErr(c, err)
	}
	ctx := auth.RequestContext(c)
	r := n.Rates(ctx)[req.Channel]
	r.Channel = req.Channel
	was := r
	if req.FreePerMonth != nil {
		r.FreePerMonth = *req.FreePerMonth
	}
	if req.Price != nil {
		r.Price = *req.Price
	}
	if req.Cost != nil {
		r.Cost = *req.Cost
	}
	if err := n.SaveRate(ctx, r); err != nil {
		log.Println("save notify rates:", err)
		return common.FailErr(c, common.NewBadRequest("unable to save the rates, please try again"))
	}
	auditBusiness(ctx, actor(c), "notify_rates", nil, "", fmt.Sprintf("%s free %d -> %d, price %.4f -> %.4f, cost %.4f -> %.4f",
		req.Channel, was.FreePerMonth, r.FreePerMonth, was.Price, r.Price, was.Cost, r.Cost), optionalReason(req.Reason))
	return common.Success(c, http.StatusOK, n.Rates(ctx))
}

// GetSMSTemplates: GET /notify/sms-templates — every message's MSG91 template id and DLT text.
func GetSMSTemplates(c echo.Context) error {
	n, err := notifyService(c)
	if err != nil {
		return common.FailErr(c, err)
	}
	return common.Success(c, http.StatusOK, n.SMSTemplates(auth.RequestContext(c), common.GoldEventOrder))
}

type smsTemplateRequest struct {
	TemplateID string `json:"template_id"`
	DLTID      string `json:"dlt_id"`
	Text       string `json:"text"`
}

// UpdateSMSTemplate: PUT /notify/sms-templates/:event
func UpdateSMSTemplate(c echo.Context) error {
	n, err := notifyService(c)
	if err != nil {
		return common.FailErr(c, err)
	}
	var req smsTemplateRequest
	if err := common.BindJSON(c, &req); err != nil {
		return c.JSON(http.StatusBadRequest, echo.Map{"success": false, "error": "invalid input"})
	}
	if len(req.TemplateID) > 60 || len(req.DLTID) > 40 || len(req.Text) > 1000 {
		return common.FailErr(c, common.NewBadRequest("too long"))
	}
	ctx := auth.RequestContext(c)
	event := c.Param("event")
	if err := n.SaveSMSTemplate(ctx, notify.SMSTemplate{Event: event, TemplateID: req.TemplateID, DLTID: req.DLTID, Text: req.Text}); err != nil {
		return common.FailErr(c, common.NewBadRequest(err.Error()))
	}
	auditBusiness(ctx, actor(c), "notify_sms_template", nil, "", event+" -> "+req.TemplateID, "")
	return common.Success(c, http.StatusOK, n.SMSTemplates(ctx, common.GoldEventOrder))
}

func notifyTenant(c echo.Context) (*notify.Service, uint, error) {
	n, err := notifyService(c)
	if err != nil {
		return nil, 0, err
	}
	id, err := common.IDParam(c, "id")
	if err != nil {
		return nil, 0, err
	}
	if _, err := common.FindTenantByID(auth.RequestContext(c), id); err != nil {
		return nil, 0, common.NewNotFound("business not found")
	}
	return n, id, nil
}

func notifyBusinessView(c echo.Context, n *notify.Service, id uint) echo.Map {
	ctx := auth.RequestContext(c)
	p := notifyPeriod(c)
	usage := echo.Map{}
	for _, ch := range []string{notify.SMS, notify.Email} {
		u, _ := n.BusinessReport(ctx, id, ch, p)
		usage[ch] = u
	}
	if common.WAMeta != nil {
		if u, err := common.WAMeta.BusinessReport(ctx, id, wameta.Period{Year: p.Year, Month: p.Month}); err == nil {
			usage[notify.WhatsApp] = u
		}
	}
	return echo.Map{
		"groups": n.Settings(ctx, id), "rates": n.BusinessRates(ctx, id), "default_rates": n.Rates(ctx),
		"usage": usage, "year": p.Year, "month": p.Month,
	}
}

// GetBusinessNotify: GET /businesses/:id/notify — channels per message type, rates and usage.
func GetBusinessNotify(c echo.Context) error {
	n, id, err := notifyTenant(c)
	if err != nil {
		return common.FailErr(c, err)
	}
	return common.Success(c, http.StatusOK, notifyBusinessView(c, n, id))
}

type businessNotifyRequest struct {
	Allowed map[string][]string `json:"allowed"`
	Reason  string              `json:"reason"`
}

// UpdateBusinessNotify: PUT /businesses/:id/notify — the channels the business may use per message type.
func UpdateBusinessNotify(c echo.Context) error {
	n, id, err := notifyTenant(c)
	if err != nil {
		return common.FailErr(c, err)
	}
	var req businessNotifyRequest
	if err := common.BindJSON(c, &req); err != nil || len(req.Allowed) == 0 {
		return c.JSON(http.StatusBadRequest, echo.Map{"success": false, "error": "invalid input"})
	}
	ctx := auth.RequestContext(c)
	if err := n.SetAllowed(ctx, id, req.Allowed); err != nil {
		return common.FailErr(c, common.NewBadRequest(err.Error()))
	}
	parts := []string{}
	for k, v := range req.Allowed {
		parts = append(parts, k+"="+strings.Join(v, "+"))
	}
	sort.Strings(parts)
	auditBusiness(ctx, actor(c), "notify_channels", &id, "", strings.Join(parts, "; "), optionalReason(req.Reason))
	return common.Success(c, http.StatusOK, notifyBusinessView(c, n, id))
}

// UpdateBusinessNotifyRates: PUT /businesses/:id/notify/rates — the business's own free allowance and price for a
// channel (null = the default).
func UpdateBusinessNotifyRates(c echo.Context) error {
	n, id, err := notifyTenant(c)
	if err != nil {
		return common.FailErr(c, err)
	}
	var req notifyRateRequest
	if err := common.BindJSON(c, &req); err != nil {
		return c.JSON(http.StatusBadRequest, echo.Map{"success": false, "error": "invalid input"})
	}
	if err := validRate(req); err != nil {
		return common.FailErr(c, err)
	}
	ctx := auth.RequestContext(c)
	if err := n.SaveBusinessRate(ctx, notify.BusinessRate{BusinessID: id, Channel: req.Channel, FreePerMonth: req.FreePerMonth, Price: req.Price}); err != nil {
		return common.FailErr(c, common.NewBadRequest("unable to save, please try again"))
	}
	auditBusiness(ctx, actor(c), "notify_business_rates", &id, "", req.Channel, optionalReason(req.Reason))
	return common.Success(c, http.StatusOK, notifyBusinessView(c, n, id))
}

// BusinessNotifyMessages: GET /businesses/:id/notify/messages — the business's SMS and email log.
func BusinessNotifyMessages(c echo.Context) error {
	n, id, err := notifyTenant(c)
	if err != nil {
		return common.FailErr(c, err)
	}
	page, _ := strconv.Atoi(c.QueryParam("page"))
	size, _ := strconv.Atoi(c.QueryParam("size"))
	return common.Success(c, http.StatusOK, n.MessageLog(auth.RequestContext(c), id, notify.LogFilter{
		Channel: c.QueryParam("channel"), Status: c.QueryParam("status"), Search: c.QueryParam("search"), Page: page, Size: size,
	}))
}
