package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"gorm.io/gorm/clause"
)

// SMSTemplate is one event's SMS as registered on DLT and added in MSG91. Super admin keeps the MSG91 template id
// (and the text, when the approved wording differs from the product's).
type SMSTemplate struct {
	Event      string    `json:"event" gorm:"primaryKey"`
	TemplateID string    `json:"template_id"`
	DLTID      string    `json:"dlt_id" gorm:"column:dlt_id"`
	Text       string    `json:"text"`
	UpdatedAt  time.Time `json:"updated_at"`
}

func (SMSTemplate) TableName() string { return "notify_sms_templates" }

// SMSTemplateView is a template as super admin sees it, with the product's label and wording.
type SMSTemplateView struct {
	SMSTemplate
	Label       string `json:"label"`
	Group       string `json:"group"`
	DefaultText string `json:"default_text"`
}

func (s *Service) smsTemplate(ctx context.Context, event string) SMSTemplate {
	var t SMSTemplate
	s.db.WithContext(ctx).Where("event = ?", event).Limit(1).Find(&t)
	if t.Text == "" {
		t.Text = s.events[event].SMSText
	}
	if t.TemplateID == "" {
		t.TemplateID = s.events[event].TemplateID
	}
	t.Event = event
	return t
}

// SMSTemplates lists every event that has an SMS, in the product's order.
func (s *Service) SMSTemplates(ctx context.Context, order []string) []SMSTemplateView {
	var rows []SMSTemplate
	s.db.WithContext(ctx).Find(&rows)
	saved := map[string]SMSTemplate{}
	for _, r := range rows {
		saved[r.Event] = r
	}
	out := []SMSTemplateView{}
	for _, ev := range order {
		d, ok := s.events[ev]
		if !ok || d.SMSText == "" {
			continue
		}
		t := saved[ev]
		t.Event = ev
		if t.Text == "" {
			t.Text = d.SMSText
		}
		if t.TemplateID == "" {
			t.TemplateID = d.TemplateID
		}
		out = append(out, SMSTemplateView{SMSTemplate: t, Label: d.Label, Group: d.Group, DefaultText: d.SMSText})
	}
	return out
}

// SaveSMSTemplate stores an event's MSG91 template id, DLT id and approved text.
func (s *Service) SaveSMSTemplate(ctx context.Context, t SMSTemplate) error {
	if _, ok := s.events[t.Event]; !ok {
		return fmt.Errorf("Unknown message")
	}
	t.TemplateID = strings.TrimSpace(t.TemplateID)
	t.DLTID = strings.TrimSpace(t.DLTID)
	t.Text = strings.TrimSpace(t.Text)
	if t.Text == s.events[t.Event].SMSText {
		t.Text = ""
	}
	t.UpdatedAt = time.Now()
	return s.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "event"}},
		DoUpdates: clause.AssignmentColumns([]string{"template_id", "dlt_id", "text", "updated_at"}),
	}).Create(&t).Error
}

var smsVar = regexp.MustCompile(`##([A-Za-z0-9_]+)##`)

// renderSMS fills ##var## from vars (what the customer will read; MSG91 does the same with the template).
func renderSMS(text string, vars map[string]string) string {
	return smsVar.ReplaceAllStringFunc(text, func(m string) string {
		return vars[strings.Trim(m, "#")]
	})
}

// SMSParts is how many credits one SMS takes: 160/153 GSM characters a part, 70/67 for Unicode (Malayalam, Tamil…).
func SMSParts(body string) int {
	n := utf8.RuneCountInString(body)
	if n == 0 {
		return 1
	}
	single, multi := 160, 153
	for _, r := range body {
		if r > 0x7E || (r < 0x20 && r != '\n' && r != '\r') {
			single, multi = 70, 67
			break
		}
	}
	if n <= single {
		return 1
	}
	return (n + multi - 1) / multi
}

var smsHTTP = &http.Client{Timeout: 20 * time.Second}

// sendSMS sends one templated SMS through MSG91's Flow API and returns MSG91's request id.
func (s *Service) sendSMS(ctx context.Context, templateID, phone string, vars map[string]string) (string, error) {
	rcpt := map[string]string{"mobiles": phone}
	for k, v := range vars {
		rcpt[k] = v
	}
	body, _ := json.Marshal(map[string]any{
		"template_id": templateID,
		"short_url":   "0",
		"recipients":  []map[string]string{rcpt},
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://control.msg91.com/api/v5/flow", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("authkey", s.cfg.AuthKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, err := smsHTTP.Do(req)
	if err != nil {
		return "", fmt.Errorf("Could not reach MSG91: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	var out struct {
		Type    string `json:"type"`
		Message string `json:"message"`
	}
	_ = json.Unmarshal(raw, &out)
	if resp.StatusCode >= 500 {
		return "", fmt.Errorf("MSG91 is busy (%d)", resp.StatusCode)
	}
	if resp.StatusCode >= 400 || !strings.EqualFold(out.Type, "success") {
		msg := out.Message
		if msg == "" {
			msg = strings.TrimSpace(string(raw))
		}
		if resp.StatusCode == 401 || strings.Contains(strings.ToLower(msg), "authkey") {
			return "", fmt.Errorf("MSG91 refused the key: %s", truncate(msg, 200))
		}
		return "", permanentError{"MSG91: " + truncate(msg, 300)}
	}
	return out.Message, nil
}
