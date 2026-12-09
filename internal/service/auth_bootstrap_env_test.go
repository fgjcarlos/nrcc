package service

import (
	"path/filepath"
	"testing"

	"github.com/fgjcarlos/nrcc/internal/model"
	"github.com/fgjcarlos/nrcc/internal/store"
)

func newBootstrapAuthService(t *testing.T) *AuthService {
	t.Helper()
	dir := t.TempDir()
	return NewAuthService("test-secret",
		store.NewJSONStore[model.CCUsers](filepath.Join(dir, "cc-users.json")),
		store.NewJSONStore[model.RefreshSessions](filepath.Join(dir, "sessions.json")))
}

// Issue #1171: NRCC_ADMIN_USERNAME / NRCC_ADMIN_PASSWORD create exactly one
// admin, only on an empty user store, and never touch an existing account.
func TestBootstrapAdminFromEnv(t *testing.T) {
	const strong = "correct-horse-battery-staple"
	cases := []struct {
		name, username, password string
		wantCreated, wantErr     bool
	}{
		{"unset", "", "", false, false},
		{"username only", "admin", "", false, true},
		{"password only", "", strong, false, true},
		{"weak password", "admin", "short", false, true},
		{"valid", "  Admin ", strong, true, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := newBootstrapAuthService(t)
			created, err := s.BootstrapAdminFromEnv(tc.username, tc.password)
			if created != tc.wantCreated || (err != nil) != tc.wantErr {
				t.Fatalf("created=%v err=%v; want created=%v err=%v", created, err, tc.wantCreated, tc.wantErr)
			}
			users, _ := s.GetAllUsers()
			if !tc.wantCreated {
				if len(users) != 0 {
					t.Fatalf("users=%d want 0", len(users))
				}
				return
			}
			if len(users) != 1 || users[0].Username != "admin" || users[0].Role != model.RoleAdmin {
				t.Fatalf("users=%+v want one admin named admin", users)
			}
			if !s.VerifyPassword(users[0].PasswordHash, strong) {
				t.Fatal("bootstrapped admin password does not verify")
			}
		})
	}
}

func TestBootstrapAdminFromEnvKeepsExistingUsers(t *testing.T) {
	s := newBootstrapAuthService(t)
	now := model.NowISO8601()
	existing := &model.CCUser{ID: "existing", Username: "admin", PasswordHash: "old-hash", Role: model.RoleViewer, CreatedAt: now, UpdatedAt: now}
	if err := s.CreateUser(existing); err != nil {
		t.Fatal(err)
	}
	created, err := s.BootstrapAdminFromEnv("admin", "correct-horse-battery-staple")
	if created || err != nil {
		t.Fatalf("created=%v err=%v; want false, nil", created, err)
	}
	users, _ := s.GetAllUsers()
	if len(users) != 1 || users[0].PasswordHash != "old-hash" || users[0].Role != model.RoleViewer {
		t.Fatalf("existing account changed: %+v", users)
	}
}
