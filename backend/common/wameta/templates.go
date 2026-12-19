package wameta

import (
	"context"
	"fmt"
	"log"
	"regexp"
	"strings"
	"time"
)

// Template categories, as Meta names them.
const (
	CategoryUtility        = "UTILITY"
	CategoryMarketing      = "MARKETING"
	CategoryAuthentication = "AUTHENTICATION"
)

// Button actions carried in quick-reply payloads ("biz:<business id>:<action>").
const (
	ActionGotIt         = "got"
	ActionRead          = "read"
	ActionStopReminders = "stop_reminders"
	ActionStopOffers    = "stop_offers"
	ActionPay           = "pay"
)

// Opt-out kinds.
const (
	OptoutReminders = "reminders"
	OptoutOffers    = "offers"
)

// Events every product must define: the fallbacks that keep a message from ever being blocked.
const (
	EventGeneralUpdate = "general_update" // vars: name, text
	EventOpener        = "opener"         // vars: name
	EventOTP           = "otp"            // vars: code
)

// Button is one template button.
type Button struct {
	Text   string
	Action string // quick reply: the payload action
}

// LinkButton is a "View bill" style button: it opens <link base>/l/<token>, the token from Outgoing.Vars[Var].
type LinkButton struct {
	Text string
	Var  string
}

// TemplateDef is one template a product sends. Name on Meta is "<product>_<event>", or "<product>_<event>_v<n>"
// from version 2 (a new wording is a new template on Meta).
type TemplateDef struct {
	Event    string
	Version  int
	Category string
	// Footer is a short fixed line under the message.
	Footer string
	// Link adds a button that opens a page (the bill, the offer); left out while the product has no public link base.
	Link *LinkButton
	// Header puts the business name in a text header, so every message shows who it is from.
	Header  bool
	Body    string   // {{1}}..{{n}}
	Vars    []string // the Outgoing.Vars keys for {{1}}..{{n}}
	Example []string // example values in the same order (Meta requires them)
	Buttons []Button
	// Optout is the kind of opt-out that stops this message ("" = cannot be stopped).
	Optout   string
	Priority int
}

func (s *Service) templateName(event string) string {
	if d, ok := s.defs[event]; ok && d.Version > 1 {
		return fmt.Sprintf("%s_%s_v%d", s.cfg.Product, event, d.Version)
	}
	return s.cfg.Product + "_" + event
}

// hasLink says whether a template carries its link button (it needs the product's public link base).
func (s *Service) hasLink(d TemplateDef) bool { return d.Link != nil && s.cfg.LinkURL != "" }

// createBody is the request that creates the template on Meta.
func (s *Service) createBody(d TemplateDef) map[string]any {
	name := s.templateName(d.Event)
	if d.Category == CategoryAuthentication {
		return map[string]any{
			"name": name, "language": "en", "category": CategoryAuthentication,
			"components": []any{
				map[string]any{"type": "BODY", "add_security_recommendation": true},
				map[string]any{"type": "FOOTER", "code_expiration_minutes": 10},
				map[string]any{"type": "BUTTONS", "buttons": []any{map[string]any{"type": "OTP", "otp_type": "COPY_CODE", "text": "Copy code"}}},
			},
		}
	}
	comps := []any{}
	if d.Header {
		comps = append(comps, map[string]any{"type": "HEADER", "format": "TEXT", "text": "{{1}}",
			"example": map[string]any{"header_text": []string{"Sree Gold Loans"}}})
	}
	body := map[string]any{"type": "BODY", "text": d.Body}
	if len(d.Example) > 0 {
		body["example"] = map[string]any{"body_text": [][]string{d.Example}}
	}
	comps = append(comps, body)
	if d.Footer != "" {
		comps = append(comps, map[string]any{"type": "FOOTER", "text": d.Footer})
	}
	btns := []any{}
	if s.hasLink(d) {
		btns = append(btns, map[string]any{"type": "URL", "text": d.Link.Text, "url": s.cfg.LinkURL + "/l/{{1}}",
			"example": []string{s.cfg.LinkURL + "/l/Ab3dE5fG7h"}})
	}
	for _, b := range d.Buttons {
		btns = append(btns, map[string]any{"type": "QUICK_REPLY", "text": b.Text})
	}
	if len(btns) > 0 {
		comps = append(comps, map[string]any{"type": "BUTTONS", "buttons": btns})
	}
	return map[string]any{"name": name, "language": "en", "category": d.Category, "components": comps}
}

var paramSpace = regexp.MustCompile(`\s{4,}`)

// param makes a value safe for a template parameter: Meta refuses new lines, tabs and 4+ spaces in a row.
func param(v string, max int) string {
	v = strings.NewReplacer("\r\n", " · ", "\n", " · ", "\r", " ", "\t", " ").Replace(strings.TrimSpace(v))
	v = paramSpace.ReplaceAllString(v, "   ")
	if v == "" {
		v = "-"
	}
	return truncate(v, max)
}

// templatePayload is the "template" object of a send.
func (s *Service) templatePayload(d TemplateDef, businessID uint, businessName string, vars map[string]string) map[string]any {
	comps := []any{}
	if d.Category == CategoryAuthentication {
		code := param(vars["code"], 15)
		comps = append(comps,
			map[string]any{"type": "body", "parameters": []any{map[string]any{"type": "text", "text": code}}},
			map[string]any{"type": "button", "sub_type": "url", "index": "0", "parameters": []any{map[string]any{"type": "text", "text": code}}},
		)
	} else {
		if d.Header {
			comps = append(comps, map[string]any{"type": "header", "parameters": []any{map[string]any{"type": "text", "text": param(businessName, 60)}}})
		}
		if len(d.Vars) > 0 {
			ps := []any{}
			// Body limit is 1024 characters in all; the long free-text value gets what the fixed text leaves.
			room := 1024 - len([]rune(d.Body)) - 20
			for _, k := range d.Vars {
				max := 120
				if k == "text" {
					max = room - 120*(len(d.Vars)-1)
					if max < 100 {
						max = 100
					}
				}
				ps = append(ps, map[string]any{"type": "text", "text": param(vars[k], max)})
			}
			comps = append(comps, map[string]any{"type": "body", "parameters": ps})
		}
		first := 0
		if s.hasLink(d) {
			comps = append(comps, map[string]any{"type": "button", "sub_type": "url", "index": "0",
				"parameters": []any{map[string]any{"type": "text", "text": vars[d.Link.Var]}}})
			first = 1
		}
		for i, b := range d.Buttons {
			comps = append(comps, map[string]any{"type": "button", "sub_type": "quick_reply", "index": fmt.Sprint(first + i),
				"parameters": []any{map[string]any{"type": "payload", "payload": fmt.Sprintf("biz:%d:%s", businessID, b.Action)}}})
		}
	}
	return map[string]any{"name": s.templateName(d.Event), "language": map[string]any{"code": "en"}, "components": comps}
}

// SyncTemplates creates on Meta every template of this product the account does not have yet, and records the
// approval state of each.
func (s *Service) SyncTemplates(ctx context.Context, waba, token string) error {
	if waba == "" {
		return nil
	}
	remote, err := s.api.listTemplates(ctx, token, waba)
	if err != nil {
		return err
	}
	have := map[string]remoteTemplate{}
	for _, t := range remote {
		have[t.Name] = t
	}
	for _, d := range s.defs {
		name := s.templateName(d.Event)
		row := TemplateRow{WABAID: waba, Name: name, Language: "en", Category: d.Category, Event: d.Event, UpdatedAt: time.Now()}
		if t, ok := have[name]; ok {
			row.Status, row.Reason = t.Status, t.Reason
		} else {
			_, status, err := s.api.createTemplate(ctx, token, waba, s.createBody(d))
			if err != nil {
				log.Printf("wameta: creating template %s: %v", name, err)
				row.Status, row.Reason = "ERROR", truncate(err.Error(), 250)
			} else {
				row.Status = status
			}
		}
		s.db.WithContext(ctx).Save(&row)
	}
	s.tplMu.Lock()
	s.tplCache = map[string]tplState{}
	s.tplMu.Unlock()
	return nil
}

type tplState struct {
	status string
	at     time.Time
}

// approved reports whether the event's template may be sent from the account.
func (s *Service) approved(waba, event string) bool {
	key := waba + "|" + event
	s.tplMu.Lock()
	st, ok := s.tplCache[key]
	s.tplMu.Unlock()
	if !ok || time.Since(st.at) > time.Minute {
		var row TemplateRow
		s.db.Where("waba_id = ? AND name = ? AND language = ?", waba, s.templateName(event), "en").Limit(1).Find(&row)
		st = tplState{status: row.Status, at: time.Now()}
		s.tplMu.Lock()
		s.tplCache[key] = st
		s.tplMu.Unlock()
	}
	return st.status == "APPROVED"
}
