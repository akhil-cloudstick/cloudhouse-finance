package notify

import (
	"bytes"
	"html/template"
	"regexp"
	"strings"
)

// EmailContent is what one email says. The business's name, colour, address and phone come from Business.
type EmailContent struct {
	Heading    string
	Greeting   string
	Intro      string
	Text       string
	Rows       []Row
	ButtonText string
	ButtonURL  string
}

var hexColor = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)

type emailView struct {
	Biz        string
	Color      string
	Heading    string
	Greeting   string
	Paras      []string
	Rows       []Row
	ButtonText string
	ButtonURL  string
	FootLine1  string
	FootLine2  string
	Preheader  string
}

// Email layout: tables and inline styles only (what every mail app renders), no images, light and dark friendly.
var emailTpl = template.Must(template.New("email").Parse(`<!DOCTYPE html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<meta name="color-scheme" content="light dark"><meta name="supported-color-schemes" content="light dark">
<title>{{.Heading}}</title></head>
<body style="margin:0;padding:0;background:#f4f5f7;-webkit-text-size-adjust:100%;">
<div style="display:none;max-height:0;overflow:hidden;opacity:0;">{{.Preheader}}</div>
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="background:#f4f5f7;">
<tr><td align="center" style="padding:28px 12px;">
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="max-width:560px;background:#ffffff;border-radius:14px;overflow:hidden;border:1px solid #e6e8ec;">
<tr><td style="background:{{.Color}};padding:22px 28px;">
<div style="font:700 19px/1.3 -apple-system,'Segoe UI',Roboto,Helvetica,Arial,sans-serif;color:#ffffff;letter-spacing:.6px;text-transform:uppercase;">{{.Biz}}</div>
</td></tr>
<tr><td style="padding:28px 28px 6px;font:15px/1.6 -apple-system,'Segoe UI',Roboto,Helvetica,Arial,sans-serif;color:#1f2430;">
{{if .Heading}}<div style="font-size:21px;font-weight:700;color:#111418;margin:0 0 12px;">{{.Heading}}</div>{{end}}
{{if .Greeting}}<p style="margin:0 0 10px;">{{.Greeting}}</p>{{end}}
{{range .Paras}}<p style="margin:0 0 12px;">{{.}}</p>{{end}}
</td></tr>
{{if .Rows}}<tr><td style="padding:6px 28px 4px;">
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="border-collapse:collapse;font:14px/1.5 -apple-system,'Segoe UI',Roboto,Helvetica,Arial,sans-serif;">
{{range .Rows}}<tr>
<td style="padding:10px 0;border-bottom:1px solid #eef0f3;color:#6b7280;width:45%;">{{.Label}}</td>
<td style="padding:10px 0;border-bottom:1px solid #eef0f3;color:#111418;font-weight:600;text-align:right;">{{.Value}}</td>
</tr>{{end}}
</table></td></tr>{{end}}
{{if .ButtonURL}}<tr><td align="center" style="padding:24px 28px 8px;">
<a href="{{.ButtonURL}}" style="display:inline-block;background:{{.Color}};color:#ffffff;text-decoration:none;font:600 15px/1 -apple-system,'Segoe UI',Roboto,Helvetica,Arial,sans-serif;padding:14px 28px;border-radius:10px;">{{.ButtonText}}</a>
</td></tr>{{end}}
<tr><td style="padding:26px 28px 24px;">
<div style="border-top:1px solid #eef0f3;padding-top:16px;font:12px/1.6 -apple-system,'Segoe UI',Roboto,Helvetica,Arial,sans-serif;color:#8a909c;text-align:center;">
<div style="font-weight:600;color:#5b616d;">{{.Biz}}</div>
{{if .FootLine1}}<div>{{.FootLine1}}</div>{{end}}
{{if .FootLine2}}<div>{{.FootLine2}}</div>{{end}}
</div></td></tr>
</table></td></tr></table></body></html>`))

// RenderEmail gives the HTML and the plain-text version of one email.
func RenderEmail(b Business, c EmailContent) (string, string) {
	color := strings.TrimSpace(b.Color)
	if !hexColor.MatchString(color) {
		color = "#1f2a44"
	}
	paras := []string{}
	if c.Intro != "" {
		paras = append(paras, c.Intro)
	}
	if c.Text != "" && len(c.Rows) == 0 {
		for _, p := range strings.Split(c.Text, "\n") {
			if p = strings.TrimSpace(p); p != "" {
				paras = append(paras, p)
			}
		}
	}
	contact := []string{}
	if b.Phone != "" {
		contact = append(contact, b.Phone)
	}
	if b.Email != "" {
		contact = append(contact, b.Email)
	}
	v := emailView{
		Biz: b.Name, Color: color, Heading: c.Heading, Greeting: c.Greeting, Paras: paras, Rows: c.Rows,
		ButtonText: c.ButtonText, ButtonURL: c.ButtonURL, FootLine1: b.Address, FootLine2: strings.Join(contact, " · "),
	}
	if len(paras) > 0 {
		v.Preheader = paras[0]
	}
	var html bytes.Buffer
	if err := emailTpl.Execute(&html, v); err != nil {
		html.Reset()
	}
	var t strings.Builder
	t.WriteString(b.Name + "\n\n")
	if c.Heading != "" {
		t.WriteString(c.Heading + "\n\n")
	}
	if c.Greeting != "" {
		t.WriteString(c.Greeting + "\n\n")
	}
	for _, p := range paras {
		t.WriteString(p + "\n\n")
	}
	for _, r := range c.Rows {
		t.WriteString(r.Label + ": " + r.Value + "\n")
	}
	if c.ButtonURL != "" {
		t.WriteString("\n" + c.ButtonText + ": " + c.ButtonURL + "\n")
	}
	t.WriteString("\n--\n" + b.Name + "\n")
	if b.Address != "" {
		t.WriteString(b.Address + "\n")
	}
	if len(contact) > 0 {
		t.WriteString(strings.Join(contact, " · ") + "\n")
	}
	return html.String(), t.String()
}
