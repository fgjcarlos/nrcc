package handler

import (
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/fgjcarlos/nrcc/internal/model"
	setupstate "github.com/fgjcarlos/nrcc/internal/setup"
)

// Issue #1171: an open first-run setup window lets the first administrator be
// created without the setup token; outside it the token rules stay unchanged.

func TestSetupWindow_OpenAllowsFirstAdminWithoutToken(t *testing.T) {
	h, authSvc, tokenPath, _ := newFirstBootSetupHandler(t)
	h.SetSetupWindow(time.Now().Add(time.Hour))

	response := performSetupRequest(h, "admin@example.com", "")
	if response.Code != http.StatusCreated {
		t.Fatalf("setup status=%d want=%d body=%s", response.Code, http.StatusCreated, response.Body.String())
	}
	user := authSvc.GetUserByUsername("admin@example.com")
	if user == nil || user.Role != model.RoleAdmin {
		t.Fatalf("window setup did not create an administrator: %+v", user)
	}
	if _, err := os.Stat(tokenPath); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("token file remains after window setup: %v", err)
	}
}

func TestSetupWindow_ExpiredRequiresToken(t *testing.T) {
	h, authSvc, tokenPath, token := newFirstBootSetupHandler(t)
	h.SetSetupWindow(time.Now().Add(-time.Second))

	response := performSetupRequest(h, "admin@example.com", "")
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("setup status=%d want=%d body=%s", response.Code, http.StatusUnauthorized, response.Body.String())
	}
	if authSvc.GetUserByUsername("admin@example.com") != nil {
		t.Fatal("setup after the window created an administrator without the token")
	}
	if got, err := setupstate.ReadTokenFile(tokenPath); err != nil || got.Raw != token.Raw {
		t.Fatalf("rejected setup changed token: token=%q err=%v", got.Raw, err)
	}

	withToken := performSetupRequest(h, "admin@example.com", token.Raw)
	if withToken.Code != http.StatusCreated {
		t.Fatalf("token setup status=%d want=%d body=%s", withToken.Code, http.StatusCreated, withToken.Body.String())
	}
}

func TestSetupWindow_OpenDoesNotBypassTokenOnceConfigured(t *testing.T) {
	h, authSvc, tokenPath, token := newFirstBootSetupHandler(t)
	h.SetSetupWindow(time.Now().Add(time.Hour))
	now := model.NowISO8601()
	if err := authSvc.CreateUser(&model.CCUser{ID: "existing", Username: "existing@example.com", PasswordHash: "hash", Role: model.RoleAdmin, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}

	response := performSetupRequest(h, "intruder@example.com", "")
	if response.Code != http.StatusConflict {
		t.Fatalf("setup status=%d want=%d body=%s", response.Code, http.StatusConflict, response.Body.String())
	}
	users, err := authSvc.GetAllUsers()
	if err != nil || len(users) != 1 || users[0].Username != "existing@example.com" {
		t.Fatalf("users after rejected setup=%+v err=%v", users, err)
	}
	if got, err := setupstate.ReadTokenFile(tokenPath); err != nil || got.Raw != token.Raw {
		t.Fatalf("rejected setup changed token: token=%q err=%v", got.Raw, err)
	}
}

func TestSetupWindow_StatusReportsWindow(t *testing.T) {
	cases := []struct {
		name       string
		windowEnd  time.Time
		configured bool
		want       StatusResponse
	}{
		{"off", time.Time{}, false, StatusResponse{Initialized: false, SetupWindowOpen: false}},
		{"open", time.Now().Add(time.Hour), false, StatusResponse{Initialized: false, SetupWindowOpen: true}},
		{"expired", time.Now().Add(-time.Second), false, StatusResponse{Initialized: false, SetupWindowOpen: false}},
		{"configured", time.Now().Add(time.Hour), true, StatusResponse{Initialized: true, SetupWindowOpen: false}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h, authSvc, _, _ := newFirstBootSetupHandler(t)
			h.SetSetupWindow(tc.windowEnd)
			if tc.configured {
				now := model.NowISO8601()
				if err := authSvc.CreateUser(&model.CCUser{ID: "u1", Username: "u1", PasswordHash: "hash", Role: model.RoleAdmin, CreatedAt: now, UpdatedAt: now}); err != nil {
					t.Fatal(err)
				}
			}
			rec := httptest.NewRecorder()
			h.GetStatus(rec, httptest.NewRequest(http.MethodGet, "/api/auth/status", nil))
			var envelope struct {
				Data StatusResponse `json:"data"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
				t.Fatalf("decode status: %v body=%s", err, rec.Body.String())
			}
			if got := envelope.Data; got != tc.want {
				t.Fatalf("status=%+v want=%+v", envelope.Data, tc.want)
			}
		})
	}
}
