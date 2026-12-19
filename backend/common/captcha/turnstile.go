package captcha

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/labstack/echo/v4"
)

// Cloudflare Turnstile (captcha) check for the super admin sign-in: the same check, site key and secret as the
// CloudHouse ERP login. Enforced only when TURNSTILE_SECRET_KEY is set, so a server without the key keeps working.

var verifyURL = "https://challenges.cloudflare.com/turnstile/v0/siteverify"

// Verify returns (ok, enforced). enforced=false means no secret is configured and the check was skipped.
func Verify(token, remoteIP string) (ok bool, enforced bool) {
	secret := strings.TrimSpace(os.Getenv("TURNSTILE_SECRET_KEY"))
	if secret == "" {
		return true, false
	}
	token = strings.TrimSpace(token)
	if token == "" || len(token) > 4096 {
		return false, true
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	form := url.Values{"secret": {secret}, "response": {token}}
	if remoteIP != "" {
		form.Set("remoteip", remoteIP)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, verifyURL, strings.NewReader(form.Encode()))
	if err != nil {
		return false, true
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		log.Printf("turnstile: verify request failed: %v", err)
		return false, true
	}
	defer resp.Body.Close()
	var out struct {
		Success    bool     `json:"success"`
		ErrorCodes []string `json:"error-codes"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		log.Printf("turnstile: bad verify response: %v", err)
		return false, true
	}
	if !out.Success {
		log.Printf("turnstile: rejected %v", out.ErrorCodes)
	}
	return out.Success, true
}

// ClientIP is the address the proxy saw: X-Real-IP (set by the proxy, not forgeable by the client) else the socket.
func ClientIP(c echo.Context) string {
	if ip := strings.TrimSpace(c.Request().Header.Get("X-Real-IP")); ip != "" {
		return ip
	}
	return c.RealIP()
}
