package server

import (
	"encoding/json"
	"fmt"
	"sync"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/fgjcarlos/nrcc/internal/middleware"
	"github.com/fgjcarlos/nrcc/internal/model"
	"github.com/fgjcarlos/nrcc/internal/service"
	"github.com/fgjcarlos/nrcc/internal/store"
)

func newSetupWindowServer(t *testing.T) (*Server, *service.AuthService, string) {
	t.Helper()
	dir := t.TempDir()
	authSvc := service.NewAuthService("test-secret",
		store.NewJSONStore[model.CCUsers](dir+"/cc-users.json"),
		store.NewJSONStore[model.RefreshSessions](dir+"/sessions.json"))
	srv := NewServerWithConfig(authSvc, Config{DataDir: dir, CORS: middleware.CORSConfig{}, HTTPLogger: discardHTTPLogger()})
	return srv, authSvc, dir
}

func authStatus(t *testing.T, srv http.Handler) map[string]bool {
	t.Helper()
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/auth/status", nil))
	var got struct {
		Data map[string]bool `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("status %d body=%s: %v", rec.Code, rec.Body.String(), err)
	}
	return got.Data
}

func postSetupWithoutToken(srv http.Handler) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/auth/setup",
		strings.NewReader(`{"username":"admin","password":"correct-horse-battery-staple"}`))
	req.Header.Set("Content-Type", "application/json")
	srv.ServeHTTP(rec, req)
	return rec
}

// Issue #1171: the window is opt-in; without NRCC_SETUP_WINDOW the first
// setup still needs the token.
func TestSetupWindowOffByDefault(t *testing.T) {
	t.Setenv("NRCC_SETUP_WINDOW", "")
	srv, _, _ := newSetupWindowServer(t)
	if got := authStatus(t, srv); got["setupWindowOpen"] || got["initialized"] {
		t.Fatalf("status=%v want window closed, not initialized", got)
	}
	if rec := postSetupWithoutToken(srv); rec.Code != http.StatusUnauthorized {
		t.Fatalf("setup status=%d want 401 body=%s", rec.Code, rec.Body.String())
	}
}

func TestSetupWindowFromEnv(t *testing.T) {
	t.Setenv("NRCC_SETUP_WINDOW", "10m")
	srv, authSvc, _ := newSetupWindowServer(t)
	if got := authStatus(t, srv); !got["setupWindowOpen"] {
		t.Fatalf("status=%v want window open", got)
	}
	if rec := postSetupWithoutToken(srv); rec.Code != http.StatusCreated {
		t.Fatalf("setup status=%d want 201 body=%s", rec.Code, rec.Body.String())
	}
	if authSvc.GetUserByUsername("admin") == nil {
		t.Fatal("window setup did not create the admin")
	}
	if got := authStatus(t, srv); got["setupWindowOpen"] || !got["initialized"] {
		t.Fatalf("status after setup=%v want initialized, window closed", got)
	}
}

func TestSetupWindowInvalidEnvStaysClosed(t *testing.T) {
	t.Setenv("NRCC_SETUP_WINDOW", "forever")
	srv, _, _ := newSetupWindowServer(t)
	if got := authStatus(t, srv); got["setupWindowOpen"] {
		t.Fatalf("status=%v want window closed for an invalid value", got)
	}
}

func TestAdminBootstrapFromEnv(t *testing.T) {
	t.Setenv("NRCC_ADMIN_USERNAME", "admin")
	t.Setenv("NRCC_ADMIN_PASSWORD", "correct-horse-battery-staple")
	srv, authSvc, dir := newSetupWindowServer(t)
	if got := authStatus(t, srv); !got["initialized"] {
		t.Fatalf("status=%v want initialized by env bootstrap", got)
	}
	users, _ := authSvc.GetAllUsers()
	if len(users) != 1 || users[0].Role != model.RoleAdmin {
		t.Fatalf("users=%+v want one admin", users)
	}
	// A second boot with the same env must not add or replace anyone.
	_ = NewServerWithConfig(authSvc, Config{DataDir: dir, CORS: middleware.CORSConfig{}, HTTPLogger: discardHTTPLogger()})
	again, _ := authSvc.GetAllUsers()
	if len(again) != 1 || again[0].ID != users[0].ID || again[0].PasswordHash != users[0].PasswordHash {
		t.Fatalf("second boot changed users: %+v", again)
	}
}

// Concurrent window setups must still create exactly one administrator.
func TestSetupWindowConcurrentClaimsCreateOneAdmin(t *testing.T) {
	t.Setenv("NRCC_SETUP_WINDOW", "10m")
	srv, authSvc, _ := newSetupWindowServer(t)
	const n = 20
	codes := make([]int, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "/api/auth/setup",
				strings.NewReader(fmt.Sprintf(`{"username":"admin%d","password":"correct-horse-battery-staple"}`, i)))
			req.Header.Set("Content-Type", "application/json")
			req.RemoteAddr = fmt.Sprintf("10.0.0.%d:1234", i+1)
			srv.ServeHTTP(rec, req)
			codes[i] = rec.Code
		}()
	}
	wg.Wait()
	created := 0
	for _, c := range codes {
		switch c {
		case http.StatusCreated:
			created++
		case http.StatusConflict:
		default:
			t.Fatalf("unexpected status %d in %v", c, codes)
		}
	}
	users, _ := authSvc.GetAllUsers()
	if created != 1 || len(users) != 1 {
		t.Fatalf("created=%d users=%d want 1/1 (codes %v)", created, len(users), codes)
	}
}
