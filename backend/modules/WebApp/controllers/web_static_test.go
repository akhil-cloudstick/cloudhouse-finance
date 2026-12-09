package controllers

import (
	"cloudhouse/backend/auth"
	common "cloudhouse/backend/common/controllers"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/labstack/echo/v4"
)

// gateServer serves a tiny web root (index, superadmin and app pages) with the given gate login.
func gateServer(t *testing.T, user, password string) *echo.Echo {
	t.Helper()
	root := t.TempDir()
	for _, name := range []string{"index.html", "superadmin.html", "app.html", "login.html"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(name), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	e := echo.New()
	e.GET("/api/v1/ping", func(c echo.Context) error { return c.String(http.StatusOK, "pong") })
	Register(e, root, user, password)
	return e
}

func gateRequest(e *echo.Echo, host, path, user, password string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req = req.WithContext(auth.WithRequestHost(req.Context(), host))
	if user != "" || password != "" {
		req.SetBasicAuth(user, password)
	}
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	return rec
}

func TestSuperAdminGate(t *testing.T) {
	prev := common.BaseDomain
	common.BaseDomain = "cloudhousefinance.com"
	t.Cleanup(func() { common.BaseDomain = prev })

	const sa = "superadmin.cloudhousefinance.com"
	e := gateServer(t, "gate", "s3cret")

	if rec := gateRequest(e, sa, "/", "", ""); rec.Code != http.StatusUnauthorized ||
		rec.Header().Get("WWW-Authenticate") == "" {
		t.Fatalf("no login: want 401 with WWW-Authenticate, got %d %q", rec.Code, rec.Header().Get("WWW-Authenticate"))
	}
	if rec := gateRequest(e, sa, "/login", "gate", "wrong"); rec.Code != http.StatusUnauthorized {
		t.Fatalf("wrong password: want 401, got %d", rec.Code)
	}
	if rec := gateRequest(e, sa, "/", "gate", "s3cret"); rec.Code != http.StatusOK || rec.Body.String() != "superadmin.html" {
		t.Fatalf("right login: want superadmin page, got %d %q", rec.Code, rec.Body.String())
	}
	// The API on the superadmin address (ERP console, apps) never asks for the gate login.
	if rec := gateRequest(e, sa, "/api/v1/ping", "", ""); rec.Code != http.StatusOK {
		t.Fatalf("api: want 200 without gate login, got %d", rec.Code)
	}
	// A business's own address never sees the gate.
	if rec := gateRequest(e, "ctfi.cloudhousefinance.com", "/dashboard", "", ""); rec.Code != http.StatusOK {
		t.Fatalf("business host: want 200 without gate login, got %d", rec.Code)
	}
}

func TestSuperAdminGateOffWhenNotSet(t *testing.T) {
	prev := common.BaseDomain
	common.BaseDomain = "cloudhousefinance.com"
	t.Cleanup(func() { common.BaseDomain = prev })

	for _, login := range [][2]string{{"", ""}, {"gate", ""}, {"", "s3cret"}} {
		e := gateServer(t, login[0], login[1])
		if rec := gateRequest(e, "superadmin.cloudhousefinance.com", "/", "", ""); rec.Code != http.StatusOK {
			t.Fatalf("gate %q/%q: want it off (200), got %d", login[0], login[1], rec.Code)
		}
	}
}
