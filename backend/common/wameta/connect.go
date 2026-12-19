package wameta

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"log"
	"math/big"
	"net/http"
	"strings"
	"time"
)

/* A business connects its own WhatsApp number through Meta's Embedded Signup popup. The product's admin screen asks
 * for a one-time link (ConnectLink); the link opens the hosted page below in a browser window (web popup, the desktop
 * app's browser, the phone's in-app browser). The page runs Meta's popup, then posts the code back; FinishConnect
 * exchanges it for the business's token, subscribes our app to its WhatsApp account, registers the number, creates
 * our templates there and records the number. Until those templates are approved its messages keep going out on the
 * shared number. */

// ErrOwnNumberNotAllowed: super admin has not allowed this business its own number.
var ErrOwnNumberNotAllowed = errors.New("own number is not allowed for this business")

// ErrSignupNotSetUp: the product's Meta app has no Embedded Signup configuration yet.
var ErrSignupNotSetUp = errors.New("own-number signup is not set up yet")

const connectCodeTTL = 20 * time.Minute

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// ConnectLink makes a one-time code for the signup page; the product turns it into its own URL
// (<api>/wa/connect?c=<code>).
func (s *Service) ConnectLink(ctx context.Context, businessID, shopID, userID uint) (string, error) {
	if !s.Settings(ctx, businessID).OwnNumberAllowed {
		return "", ErrOwnNumberNotAllowed
	}
	if s.cfg.ConfigID == "" || s.cfg.AppID == "" || s.cfg.AppSecret == "" {
		return "", ErrSignupNotSetUp
	}
	code := randomHex(24)
	row := ConnectCode{Code: code, BusinessID: businessID, ShopID: shopID, UserID: userID, ExpiresAt: time.Now().Add(connectCodeTTL)}
	if err := s.db.WithContext(ctx).Create(&row).Error; err != nil {
		return "", err
	}
	return code, nil
}

// ConnectPageURL is the address of the signup page for a code; fallback is the product's public address.
func (s *Service) ConnectPageURL(code, fallback string) string {
	base := s.cfg.ConnectURL
	if base == "" {
		base = strings.TrimRight(fallback, "/")
	}
	return base + "/wa/connect?c=" + code
}

// SignupReady says whether a business can be offered its own number (the Meta app has a signup configuration).
func (s *Service) SignupReady() bool {
	return s.cfg.ConfigID != "" && s.cfg.AppID != "" && s.cfg.AppSecret != ""
}

// connectCode is a valid, unused code.
func (s *Service) connectCode(ctx context.Context, code string) (ConnectCode, bool) {
	var row ConnectCode
	if code == "" {
		return row, false
	}
	s.db.WithContext(ctx).Where("code = ? AND used_at IS NULL AND expires_at > ?", code, time.Now()).Limit(1).Find(&row)
	return row, row.Code != ""
}

func randomPIN() string {
	n, err := rand.Int(rand.Reader, big.NewInt(900000))
	if err != nil {
		return "482913"
	}
	return fmt.Sprintf("%06d", n.Int64()+100000)
}

// FinishConnect completes the signup: token, subscription, registration, number, templates.
func (s *Service) FinishConnect(ctx context.Context, code, authCode, wabaID, phoneID string) (Number, error) {
	cc, ok := s.connectCode(ctx, code)
	if !ok {
		return Number{}, errors.New("this link has expired, open it again from the app")
	}
	if authCode == "" || wabaID == "" || phoneID == "" {
		return Number{}, errors.New("Meta did not finish the signup, please try again")
	}
	token, err := s.api.exchangeCode(ctx, s.cfg.AppID, s.cfg.AppSecret, authCode)
	if err != nil {
		return Number{}, fmt.Errorf("Meta refused the signup: %w", err)
	}
	if err := s.api.subscribeApp(ctx, token, wabaID); err != nil {
		return Number{}, fmt.Errorf("could not link the WhatsApp account: %w", err)
	}
	pin := s.cfg.PIN
	if pin == "" {
		pin = randomPIN()
	}
	if err := s.api.registerPhone(ctx, token, phoneID, pin); err != nil {
		// A number already on the Cloud API answers with an error here and still works.
		log.Printf("wameta: register %s: %v", phoneID, err)
	}
	enc := token
	if s.hooks.Encrypt != nil {
		if enc, err = s.hooks.Encrypt(token); err != nil {
			return Number{}, err
		}
	}
	n := Number{BusinessID: cc.BusinessID, ShopID: cc.ShopID, Mode: ModeOwn, WABAID: wabaID, PhoneNumberID: phoneID, TokenEnc: enc, Status: "connected"}
	if info, err := s.api.phoneInfo(ctx, token, phoneID); err == nil {
		n.DisplayPhone, n.DisplayName, n.NameStatus, n.Quality, n.Tier = info.DisplayPhone, info.VerifiedName, info.NameStatus, info.Quality, info.Tier
	}
	var existing Number
	s.db.WithContext(ctx).Where("phone_number_id = ?", phoneID).Limit(1).Find(&existing)
	if existing.ID != 0 {
		if existing.BusinessID != cc.BusinessID {
			return Number{}, errors.New("this number is already connected to another business")
		}
		n.ID, n.CreatedAt = existing.ID, existing.CreatedAt
	}
	n.UpdatedAt = time.Now()
	if err := s.db.WithContext(ctx).Save(&n).Error; err != nil {
		return Number{}, err
	}
	now := time.Now()
	s.db.WithContext(ctx).Model(&ConnectCode{}).Where("code = ?", code).Update("used_at", now)
	// Our templates in the business's own account; its messages move there once they are approved.
	go func() {
		bg := context.WithoutCancel(ctx)
		if err := s.SyncTemplates(bg, wabaID, token); err != nil {
			log.Printf("wameta: templates for %s: %v", wabaID, err)
		}
		s.refreshOwnTemplatesReady(bg, wabaID)
	}()
	return n, nil
}

// Disconnect stops sending from a business's own number; its messages go on the shared number again.
func (s *Service) Disconnect(ctx context.Context, businessID, shopID uint) error {
	return s.db.WithContext(ctx).Model(&Number{}).
		Where("business_id = ? AND shop_id = ? AND mode = ?", businessID, shopID, ModeOwn).
		Updates(map[string]any{"status": "disconnected", "templates_ready": false, "updated_at": time.Now()}).Error
}

// OwnNumber is the business's own number record, connected or not (zero when it never connected one).
func (s *Service) OwnNumber(ctx context.Context, businessID, shopID uint) NumberView {
	var n Number
	s.db.WithContext(ctx).Where("business_id = ? AND mode = ? AND (shop_id = ? OR shop_id = 0)", businessID, ModeOwn, shopID).
		Order("shop_id DESC, updated_at DESC").Limit(1).Find(&n)
	if n.ID == 0 {
		return NumberView{}
	}
	return s.numberView(ctx, n)
}

// ── The hosted signup page ──────────────────────────────────────────────────

var connectPage = template.Must(template.New("connect").Parse(`<!DOCTYPE html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>Connect WhatsApp</title>
<style>
:root{color-scheme:light dark}
body{margin:0;min-height:100vh;display:grid;place-items:center;font:16px/1.5 system-ui,sans-serif;background:light-dark(#f4f6f8,#101418);color:light-dark(#111,#eee)}
main{width:min(420px,92vw);background:light-dark(#fff,#1a2027);border:1px solid light-dark(#dde3e8,#2b333c);border-radius:14px;padding:28px;text-align:center}
h1{font-size:20px;margin:0 0 6px}
p{margin:0 0 18px;color:light-dark(#555,#aab)}
button{font:inherit;font-weight:600;min-height:46px;padding:0 22px;border:0;border-radius:10px;background:#1877f2;color:#fff;cursor:pointer}
button:disabled{opacity:.6;cursor:default}
.ok{color:#1a8f4a}.err{color:#d33}
</style></head><body><main>
<h1>Connect your WhatsApp number</h1>
<p id="msg">{{.Business}}</p>
<button id="go" type="button">Continue with Facebook</button>
</main>
<script>
(function(){
  var C={code:{{.Code}},app:{{.AppID}},cfg:{{.ConfigID}},ver:{{.Version}},finish:{{.Finish}}};
  var msg=document.getElementById('msg'), go=document.getElementById('go'), session={};
  function say(t,cls){msg.textContent=t;msg.className=cls||'';}
  window.addEventListener('message',function(e){
    if(!/facebook\.com$/.test(new URL(e.origin).hostname))return;
    try{var d=typeof e.data==='string'?JSON.parse(e.data):e.data;
      if(d&&d.type==='WA_EMBEDDED_SIGNUP'){
        if(d.event==='FINISH'||d.event==='FINISH_ONLY_WABA'){session=d.data||{};}
        else if(d.event==='CANCEL'){say('Cancelled. You can try again.','err');go.disabled=false;}
      }}catch(_){}
  });
  function finish(authCode){
    say('Connecting…');
    fetch(C.finish,{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({c:C.code,code:authCode,waba_id:session.waba_id||'',phone_number_id:session.phone_number_id||''})})
      .then(function(r){return r.json();}).then(function(j){
        if(j&&j.success){say('Connected. You can close this window.','ok');go.style.display='none';
          try{window.opener&&window.opener.postMessage({type:'wa-connected'},'*');}catch(_){}
          setTimeout(function(){try{window.close();}catch(_){}},1500);}
        else{say((j&&j.error)||'Could not connect, please try again.','err');go.disabled=false;}
      }).catch(function(){say('Could not reach the server, please try again.','err');go.disabled=false;});
  }
  window.fbAsyncInit=function(){FB.init({appId:C.app,autoLogAppEvents:true,xfbml:false,version:C.ver});};
  go.onclick=function(){
    if(!window.FB){say('Facebook is still loading, try again in a moment.','err');return;}
    go.disabled=true;say('Finish the steps in the Facebook window.');
    FB.login(function(r){
      if(r&&r.authResponse&&r.authResponse.code){
        // The number arrives by message a moment before or after the code.
        var tries=0;(function wait(){if(session.phone_number_id||tries++>20)finish(r.authResponse.code);else setTimeout(wait,250);})();
      }else{say('Cancelled. You can try again.','err');go.disabled=false;}
    },{config_id:C.cfg,response_type:'code',override_default_response_type:true,extras:{setup:{},sessionInfoVersion:'3'}});
  };
})();
</script>
<script async defer crossorigin="anonymous" src="https://connect.facebook.net/en_US/sdk.js"></script>
</body></html>`))

// ConnectHandler serves GET <prefix>?c=<code> (the page) and POST <prefix>/finish (its answer). finishURL is the
// path the page posts to.
func (s *Service) ConnectHandler(finishURL string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if r.Method == http.MethodPost {
			s.serveFinish(w, r)
			return
		}
		code := strings.TrimSpace(r.URL.Query().Get("c"))
		cc, ok := s.connectCode(r.Context(), code)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`<!DOCTYPE html><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>Link expired</title><p style="font:16px system-ui;padding:24px">This link has expired. Open it again from the app.</p>`))
			return
		}
		version := s.cfg.Version
		_ = connectPage.Execute(w, map[string]string{
			"Code": code, "AppID": s.cfg.AppID, "ConfigID": s.cfg.ConfigID, "Version": version, "Finish": finishURL,
			"Business": s.businessName(r.Context(), cc.BusinessID),
		})
	})
}

func (s *Service) serveFinish(w http.ResponseWriter, r *http.Request) {
	var in struct {
		C             string `json:"c"`
		Code          string `json:"code"`
		WABAID        string `json:"waba_id"`
		PhoneNumberID string `json:"phone_number_id"`
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&in); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"success":false,"error":"Invalid request"}`))
		return
	}
	if _, err := s.FinishConnect(r.Context(), in.C, in.Code, in.WABAID, in.PhoneNumberID); err != nil {
		log.Printf("wameta: connect: %v", err)
		w.WriteHeader(http.StatusBadRequest)
		b, _ := json.Marshal(map[string]any{"success": false, "error": err.Error()})
		_, _ = w.Write(b)
		return
	}
	_, _ = w.Write([]byte(`{"success":true}`))
}

// ── Templates as the product defines them ───────────────────────────────────

// TemplateInfo is one of the product's templates: its wording and its approval in the shared account.
type TemplateInfo struct {
	Event    string   `json:"event"`
	Name     string   `json:"name"`
	Category string   `json:"category"`
	Header   string   `json:"header"`
	Body     string   `json:"body"`
	Buttons  []string `json:"buttons"`
	Status   string   `json:"status"`
	Reason   string   `json:"reason"`
}

// Templates is every template of the product with its approval state in waba ("" = the shared account).
func (s *Service) Templates(ctx context.Context, waba string) []TemplateInfo {
	if waba == "" {
		waba = s.cfg.WABAID
	}
	var rows []TemplateRow
	s.db.WithContext(ctx).Where("waba_id = ?", waba).Find(&rows)
	byName := map[string]TemplateRow{}
	for _, r := range rows {
		byName[r.Name] = r
	}
	out := make([]TemplateInfo, 0, len(s.defs))
	for _, d := range s.defs {
		name := s.templateName(d.Event)
		t := TemplateInfo{Event: d.Event, Name: name, Category: d.Category, Header: headerOf(d), Body: d.Body, Buttons: []string{}}
		for _, b := range d.Buttons {
			t.Buttons = append(t.Buttons, b.Text)
		}
		if r, ok := byName[name]; ok {
			t.Status, t.Reason = r.Status, r.Reason
			if r.Category != "" {
				t.Category = r.Category
			}
		}
		out = append(out, t)
	}
	sortTemplates(out)
	return out
}

func sortTemplates(t []TemplateInfo) {
	for i := 1; i < len(t); i++ {
		for j := i; j > 0 && t[j].Event < t[j-1].Event; j-- {
			t[j], t[j-1] = t[j-1], t[j]
		}
	}
}

// SyncShared re-checks the shared account's templates with Meta now (creating any missing).
func (s *Service) SyncShared(ctx context.Context) error {
	if !s.cfg.Ready() {
		return errors.New("Meta is not set up for this product")
	}
	return s.SyncTemplates(ctx, s.cfg.WABAID, s.cfg.Token)
}

func headerOf(d TemplateDef) string {
	if d.Header {
		return "{{business name}}"
	}
	return ""
}
