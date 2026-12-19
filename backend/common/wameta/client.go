package wameta

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// client talks to the Graph API. Every call takes the token to use: the system user's for the shared number, the
// business's own for its own number.
type client struct {
	version string
	http    *http.Client
}

func newClient(version string) *client {
	return &client{version: version, http: &http.Client{Timeout: 30 * time.Second}}
}

// APIError is an error answer from Meta.
type APIError struct {
	Status  int
	Code    int
	Subcode int
	Message string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("meta %d/%d: %s", e.Code, e.Subcode, e.Message)
}

// Meta error codes the queue treats specially.
const (
	codeReEngagement  = 131047 // more than 24 hours since the customer's last message: only a template may go
	codeUndeliverable = 131026 // the number is not on WhatsApp, or cannot receive
)

// transient errors are retried later; everything else fails the message.
func transient(err error) bool {
	var ae *APIError
	if !errors.As(err, &ae) {
		return true // network trouble
	}
	if ae.Status >= 500 {
		return true
	}
	switch ae.Code {
	case 1, 2, 4, 80007, 130429, 131000, 131048, 131056, 133004:
		return true
	}
	return false
}

func (c *client) do(ctx context.Context, method, path, token string, body any, out any) error {
	var rd io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(raw)
	}
	u := path
	if !strings.HasPrefix(path, "https://") {
		u = "https://graph.facebook.com/" + c.version + "/" + strings.TrimPrefix(path, "/")
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rd)
	if err != nil {
		return err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode >= 300 {
		var e struct {
			Error struct {
				Message   string `json:"message"`
				Code      int    `json:"code"`
				Subcode   int    `json:"error_subcode"`
				ErrorData struct {
					Details string `json:"details"`
				} `json:"error_data"`
			} `json:"error"`
		}
		_ = json.Unmarshal(raw, &e)
		msg := e.Error.Message
		if e.Error.ErrorData.Details != "" {
			msg += ": " + e.Error.ErrorData.Details
		}
		if msg == "" {
			msg = truncate(string(raw), 300)
		}
		return &APIError{Status: resp.StatusCode, Code: e.Error.Code, Subcode: e.Error.Subcode, Message: msg}
	}
	if out != nil && len(raw) > 0 {
		return json.Unmarshal(raw, out)
	}
	return nil
}

// sendMessage posts one message from a number and returns Meta's message id (wamid).
func (c *client) sendMessage(ctx context.Context, token, phoneID string, payload map[string]any) (string, error) {
	payload["messaging_product"] = "whatsapp"
	var out struct {
		Messages []struct {
			ID string `json:"id"`
		} `json:"messages"`
	}
	if err := c.do(ctx, http.MethodPost, phoneID+"/messages", token, payload, &out); err != nil {
		return "", err
	}
	if len(out.Messages) == 0 || out.Messages[0].ID == "" {
		return "", &APIError{Status: 500, Message: "Meta gave no message id"}
	}
	return out.Messages[0].ID, nil
}

// phoneInfo is what Meta reports about a number.
type phoneInfo struct {
	DisplayPhone string `json:"display_phone_number"`
	VerifiedName string `json:"verified_name"`
	Quality      string `json:"quality_rating"`
	Tier         string `json:"messaging_limit_tier"`
	NameStatus   string `json:"name_status"`
}

func (c *client) phoneInfo(ctx context.Context, token, phoneID string) (phoneInfo, error) {
	var out phoneInfo
	err := c.do(ctx, http.MethodGet, phoneID+"?fields=display_phone_number,verified_name,quality_rating,messaging_limit_tier,name_status", token, nil, &out)
	return out, err
}

// remoteTemplate is a template as Meta lists it.
type remoteTemplate struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Language string `json:"language"`
	Status   string `json:"status"`
	Category string `json:"category"`
	Reason   string `json:"rejected_reason"`
}

func (c *client) listTemplates(ctx context.Context, token, waba string) ([]remoteTemplate, error) {
	var all []remoteTemplate
	next := waba + "/message_templates?fields=id,name,language,status,category,rejected_reason&limit=200"
	for i := 0; next != "" && i < 20; i++ {
		var page struct {
			Data   []remoteTemplate `json:"data"`
			Paging struct {
				Next string `json:"next"`
			} `json:"paging"`
		}
		if err := c.do(ctx, http.MethodGet, next, token, nil, &page); err != nil {
			return all, err
		}
		all = append(all, page.Data...)
		next = page.Paging.Next
	}
	return all, nil
}

func (c *client) createTemplate(ctx context.Context, token, waba string, body map[string]any) (string, string, error) {
	var out struct {
		ID       string `json:"id"`
		Status   string `json:"status"`
		Category string `json:"category"`
	}
	err := c.do(ctx, http.MethodPost, waba+"/message_templates", token, body, &out)
	return out.ID, out.Status, err
}

// exchangeCode swaps an Embedded Signup code for the business's token.
func (c *client) exchangeCode(ctx context.Context, appID, appSecret, code string) (string, error) {
	q := url.Values{"client_id": {appID}, "client_secret": {appSecret}, "code": {code}}
	var out struct {
		AccessToken string `json:"access_token"`
	}
	if err := c.do(ctx, http.MethodGet, "oauth/access_token?"+q.Encode(), "", nil, &out); err != nil {
		return "", err
	}
	if out.AccessToken == "" {
		return "", errors.New("Meta gave no access token")
	}
	return out.AccessToken, nil
}

// subscribeApp makes Meta send the account's webhooks to this app.
func (c *client) subscribeApp(ctx context.Context, token, waba string) error {
	return c.do(ctx, http.MethodPost, waba+"/subscribed_apps", token, map[string]any{}, nil)
}

// registerPhone puts a number on the Cloud API with its two-step PIN.
func (c *client) registerPhone(ctx context.Context, token, phoneID, pin string) error {
	return c.do(ctx, http.MethodPost, phoneID+"/register", token, map[string]any{"messaging_product": "whatsapp", "pin": pin}, nil)
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}
