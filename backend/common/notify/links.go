package notify

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"html/template"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

/* Secure links: https://<business code>.<link domain>/l/<token>. The token is 24 random bytes; only its SHA-256 is
 * stored, with the business, the page kind, the record, an expiry and a cancel mark. It carries no ids, so it cannot
 * be guessed or edited into another record. The page it opens is one read-only HTML document: no scripts but print,
 * no API, nothing else on the server. Unknown, expired, cancelled and other-business tokens all get the same page. */

// LinkRow is one link.
type LinkRow struct {
	ID         uint       `json:"id" gorm:"primaryKey"`
	TokenHash  string     `json:"-"`
	BusinessID uint       `json:"business_id"`
	ShopID     uint       `json:"shop_id"`
	Kind       string     `json:"kind"`
	RecordID   uint       `json:"record_id"`
	ExpiresAt  time.Time  `json:"expires_at"`
	RevokedAt  *time.Time `json:"revoked_at"`
	Views      int        `json:"views"`
	LastViewAt *time.Time `json:"last_view_at"`
	CreatedAt  time.Time  `json:"created_at"`
}

func (LinkRow) TableName() string { return "notify_links" }

// DefaultLinkTTL is how long a link of a kind lasts when the call site does not say.
var DefaultLinkTTL = 90 * 24 * time.Hour

func hashToken(t string) string {
	h := sha256.Sum256([]byte("notify-link:" + t))
	return hex.EncodeToString(h[:])
}

// NewLink makes a link to one record and returns its full address (on the business's own subdomain).
func (s *Service) NewLink(ctx context.Context, businessID, shopID uint, kind string, recordID uint, ttl time.Duration) (string, error) {
	if ttl <= 0 {
		ttl = DefaultLinkTTL
	}
	raw := make([]byte, 24)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	row := LinkRow{TokenHash: hashToken(token), BusinessID: businessID, ShopID: shopID, Kind: kind, RecordID: recordID,
		ExpiresAt: time.Now().Add(ttl), CreatedAt: time.Now()}
	if err := s.db.WithContext(context.WithoutCancel(ctx)).Create(&row).Error; err != nil {
		return "", err
	}
	return s.LinkBase(ctx, businessID) + "/l/" + token, nil
}

// LinkBase is https://<code>.<link domain> for the business (or the fixed NOTIFY_LINK_BASE).
func (s *Service) LinkBase(ctx context.Context, businessID uint) string {
	if s.cfg.LinkBase != "" {
		return s.cfg.LinkBase
	}
	code := strings.ToLower(nonAlnum.ReplaceAllString(s.BusinessInfo(ctx, businessID).Code, ""))
	if code == "" || s.cfg.LinkDomain == "" {
		return "https://" + s.cfg.LinkDomain
	}
	return "https://" + code + "." + s.cfg.LinkDomain
}

// RevokeLinks cancels every live link to a record (a bill cancelled, a document replaced).
func (s *Service) RevokeLinks(ctx context.Context, businessID uint, kind string, recordID uint) error {
	now := time.Now()
	return s.db.WithContext(ctx).Model(&LinkRow{}).
		Where("business_id = ? AND kind = ? AND record_id = ? AND revoked_at IS NULL", businessID, kind, recordID).
		Update("revoked_at", &now).Error
}

// errLinkGone is every reason a link does not open; the visitor never learns which.
var errLinkGone = errors.New("link not available")

// resolve finds a live link for a token. hostBusiness (0 = not checked) must match the link's business.
func (s *Service) resolve(ctx context.Context, token string, hostBusiness uint) (LinkRow, error) {
	var row LinkRow
	if len(token) < 20 || len(token) > 64 {
		return row, errLinkGone
	}
	s.db.WithContext(ctx).Where("token_hash = ?", hashToken(token)).Limit(1).Find(&row)
	if row.ID == 0 || row.RevokedAt != nil || time.Now().After(row.ExpiresAt) {
		return row, errLinkGone
	}
	if hostBusiness != 0 && hostBusiness != row.BusinessID {
		return row, errLinkGone
	}
	now := time.Now()
	s.db.WithContext(ctx).Model(&LinkRow{}).Where("id = ?", row.ID).
		Updates(map[string]any{"views": row.Views + 1, "last_view_at": &now})
	return row, nil
}

// rateLimiter allows n requests per window per IP, and blocks an IP for an hour after 10 bad tokens in the window.
type rateLimiter struct {
	mu     sync.Mutex
	n      int
	window time.Duration
	hits   map[string][]time.Time
	bad    map[string][]time.Time
	block  map[string]time.Time
}

func newRateLimiter(n int, window time.Duration) *rateLimiter {
	return &rateLimiter{n: n, window: window, hits: map[string][]time.Time{}, bad: map[string][]time.Time{}, block: map[string]time.Time{}}
}

func recent(ts []time.Time, since time.Time) []time.Time {
	out := ts[:0]
	for _, t := range ts {
		if t.After(since) {
			out = append(out, t)
		}
	}
	return out
}

func (r *rateLimiter) allow(ip string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now()
	if until, ok := r.block[ip]; ok {
		if now.Before(until) {
			return false
		}
		delete(r.block, ip)
	}
	r.hits[ip] = append(recent(r.hits[ip], now.Add(-r.window)), now)
	if len(r.hits) > 50000 {
		r.hits = map[string][]time.Time{}
		r.bad = map[string][]time.Time{}
	}
	return len(r.hits[ip]) <= r.n
}

func (r *rateLimiter) failed(ip string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now()
	r.bad[ip] = append(recent(r.bad[ip], now.Add(-r.window)), now)
	if len(r.bad[ip]) >= 10 {
		r.block[ip] = now.Add(time.Hour)
	}
}

func clientIP(r *http.Request) string {
	// The proxy's own X-Real-IP, else the last X-Forwarded-For hop (the one our proxy added; earlier ones are the
	// client's own claim and could be anything).
	if ip := strings.TrimSpace(r.Header.Get("X-Real-IP")); ip != "" {
		return ip
	}
	if f := r.Header.Get("X-Forwarded-For"); f != "" {
		parts := strings.Split(f, ",")
		return strings.TrimSpace(parts[len(parts)-1])
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

var linkPage = template.Must(template.New("page").Parse(`<!DOCTYPE html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<meta name="robots" content="noindex,nofollow"><title>{{.Title}}</title>
<style>
*{box-sizing:border-box}body{margin:0;background:#f4f5f7;font:15px/1.55 -apple-system,"Segoe UI",Roboto,Helvetica,Arial,sans-serif;color:#1f2430}
.top{background:{{.Color}};color:#fff;padding:20px 18px 44px;text-align:center}.top h1{margin:0;font-size:18px;letter-spacing:.6px;text-transform:uppercase}
.top p{margin:4px 0 0;opacity:.85;font-size:13px}
.card{max-width:820px;margin:-28px auto 20px;background:#fff;border-radius:14px;border:1px solid #e6e8ec;padding:22px 18px;overflow-x:auto}
.acts{display:flex;gap:10px;max-width:820px;margin:0 auto 30px;padding:0 18px}
.acts button{flex:1;min-height:46px;border-radius:10px;font:600 15px/1 inherit;cursor:pointer;border:1.5px solid {{.Color}}}
.p{background:{{.Color}};color:#fff}.s{background:#fff;color:{{.Color}}}
.gone{max-width:460px;margin:60px auto;text-align:center;padding:0 18px}.gone h2{margin:0 0 8px;font-size:20px}.gone p{color:#6b7280;margin:0}
@media print{body{background:#fff}.top{background:none;color:#000;padding:0 0 8px}.card{border:0;margin:0;max-width:none;padding:0}.acts{display:none}}
</style></head><body>
{{if .Gone}}<div class="gone"><h2>This link has expired</h2><p>Please ask the business to send it again.</p></div>
{{else}}<div class="top"><h1>{{.Biz}}</h1>{{if .Sub}}<p>{{.Sub}}</p>{{end}}</div>
<div class="card">{{.Body}}</div>
<div class="acts"><button class="p" id="pdf">Download PDF</button><button class="s" id="prn">Print</button></div>
<script nonce="{{.Nonce}}">document.getElementById("pdf").onclick=document.getElementById("prn").onclick=function(){window.print()}</script>
{{end}}</body></html>`))

type pageView struct {
	Gone  bool
	Title string
	Biz   string
	Sub   string
	Color string
	Body  template.HTML
	Nonce string
}

func secureHeaders(w http.ResponseWriter, nonce string) {
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store, max-age=0")
	h.Set("Pragma", "no-cache")
	h.Set("X-Robots-Tag", "noindex, nofollow")
	h.Set("X-Frame-Options", "DENY")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; img-src 'self' data:; script-src 'nonce-"+nonce+"'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
}

// ServeLink is GET /l/:token. hostBusiness is the business the request's subdomain names (0 when the host has none).
func (s *Service) ServeLink(w http.ResponseWriter, r *http.Request, token string, hostBusiness uint) {
	nonce := randomHex(12)
	secureHeaders(w, nonce)
	ip := clientIP(r)
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if !s.limit.allow(ip) {
		w.WriteHeader(http.StatusTooManyRequests)
		_ = linkPage.Execute(w, pageView{Gone: true, Title: "Link", Color: "#1f2a44", Nonce: nonce})
		return
	}
	ctx := r.Context()
	gone := func() {
		s.limit.failed(ip)
		w.WriteHeader(http.StatusNotFound)
		_ = linkPage.Execute(w, pageView{Gone: true, Title: "Link expired", Color: "#1f2a44", Nonce: nonce})
	}
	row, err := s.resolve(ctx, token, hostBusiness)
	if err != nil || s.hooks.Page == nil {
		gone()
		return
	}
	title, body, err := s.hooks.Page(ctx, row.BusinessID, row.Kind, row.ShopID, row.RecordID)
	if err != nil {
		gone()
		return
	}
	biz := s.BusinessInfo(ctx, row.BusinessID)
	color := biz.Color
	if !hexColor.MatchString(color) {
		color = "#1f2a44"
	}
	_ = linkPage.Execute(w, pageView{Title: title + " · " + biz.Name, Biz: biz.Name, Sub: title, Color: color,
		Body: template.HTML(body), Nonce: nonce})
}
