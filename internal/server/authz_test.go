package server

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/fgjcarlos/nrcc/internal/middleware"
	"github.com/fgjcarlos/nrcc/internal/model"
	"github.com/fgjcarlos/nrcc/internal/service"
	"github.com/fgjcarlos/nrcc/internal/store"
)

// newAuthzTestServer builds a server together with the auth service so the test
// can mint admin and viewer tokens for the same signing secret.
func newAuthzTestServer(t *testing.T) (*Server, *service.AuthService) {
	t.Helper()
	dir := t.TempDir()
	userStore := store.NewJSONStore[model.CCUsers](dir + "/users.json")
	sessionStore := store.NewJSONStore[model.RefreshSessions](dir + "/sessions.json")
	authSvc := service.NewAuthService("test-secret", userStore, sessionStore)
	srv := NewServerWithConfig(authSvc, Config{DataDir: dir, CORS: middleware.CORSConfig{}, HTTPLogger: discardHTTPLogger()})
	t.Cleanup(srv.Shutdown)
	return srv, authSvc
}

// newAuthzGateTestServer keeps the registered router and its middleware but
// stops permission probes before product handlers can mutate data or start jobs.
// Read/route-walk tests continue to use newAuthzTestServer without isolation.
func newAuthzGateTestServer(t *testing.T) (*Server, *service.AuthService) {
	t.Helper()
	srv, authSvc := newAuthzTestServer(t)
	isolateAuthzHandlers(t, srv.router)
	return srv, authSvc
}

func tokenForRole(t *testing.T, authSvc *service.AuthService, id string, role model.UserRole) string {
	t.Helper()
	now := time.Now().Format(time.RFC3339)
	user := &model.CCUser{
		ID:           id,
		Username:     id,
		PasswordHash: "hash",
		Role:         role,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if err := authSvc.CreateUser(user); err != nil {
		t.Fatal(err)
	}
	token, err := authSvc.GenerateToken(user)
	if err != nil {
		t.Fatalf("GenerateToken(%s): %v", role, err)
	}
	return token
}

var mutatingRoutes = []struct{ method, path string }{
	{http.MethodPost, "/api/backups/"},
	{http.MethodPost, "/api/backups/config"},
	{http.MethodDelete, "/api/backups/some-id"},
	// Backup download exposes cc-users.json (bcrypt hashes) and
	// flows_cred.json — viewer must not reach it.
	{http.MethodGet, "/api/backups/some-id/download"},
	{http.MethodPost, "/api/backups/some-id/restore"},
	// Provider snapshots leak provider name + remote repo layout
	// (fingerprintable); the sibling GetBackupProvider is already gated
	// for the same reason.
	{http.MethodGet, "/api/backups/provider/snapshots"},
	{http.MethodPost, "/api/scheduler/config"},
	{http.MethodPatch, "/api/storage/retention"},
	{http.MethodPost, "/api/env/"},
	{http.MethodDelete, "/api/env/SOME_KEY"},
	// GET /api/env/dotenv returns raw .env unfiltered, defeating
	// the masking on GET /api/env. Admin-only.
	{http.MethodGet, "/api/env/dotenv"},
	{http.MethodPut, "/api/env/dotenv"},
	{http.MethodPost, "/api/flows/versions"},
	{http.MethodPost, "/api/flows/versions/v1/revert"},
	{http.MethodPost, "/api/libraries/install"},
	{http.MethodDelete, "/api/libraries/some-pkg"},
	{http.MethodPost, "/api/updates/apply"},
	{http.MethodPost, "/api/files/upload"},
	{http.MethodPost, "/api/config/tls/key"},
	{http.MethodDelete, "/api/files/some-file"},
	{http.MethodPost, "/api/dashboards/access"},
}

// TestAuthz_ViewerForbiddenOnMutatingRoutes is a regression test: a viewer
// token must be rejected with 403 on every state-mutating endpoint.
func TestAuthz_ViewerForbiddenOnMutatingRoutes(t *testing.T) {
	srv, authSvc := newAuthzGateTestServer(t)
	viewerToken := tokenForRole(t, authSvc, "viewer", model.RoleViewer)

	for _, route := range mutatingRoutes {
		req := httptest.NewRequest(route.method, route.path, nil)
		req.Header.Set("Authorization", "Bearer "+viewerToken)
		rec := httptest.NewRecorder()

		srv.ServeHTTP(rec, req)

		if rec.Code != http.StatusForbidden {
			t.Errorf("viewer %s %s: expected 403, got %d", route.method, route.path, rec.Code)
		}
		if rec.Header().Get("X-Authz-Gate") != "" {
			t.Errorf("viewer %s %s: reached the gate sentinel", route.method, route.path)
		}
	}
}

// TestAuthz_AdminPassesAdminGate verifies the admin role passes the registered
// middleware chain and reaches the sentinel, without running product handlers.
func TestAuthz_AdminPassesAdminGate(t *testing.T) {
	srv, authSvc := newAuthzGateTestServer(t)
	adminToken := tokenForRole(t, authSvc, "admin", model.RoleAdmin)

	for _, route := range mutatingRoutes {
		req := httptest.NewRequest(route.method, route.path, nil)
		req.Header.Set("Authorization", "Bearer "+adminToken)
		rec := httptest.NewRecorder()

		srv.ServeHTTP(rec, req)

		if rec.Code != http.StatusNoContent || rec.Header().Get("X-Authz-Gate") != "passed" || rec.Body.Len() != 0 {
			t.Errorf("admin %s %s: expected gate sentinel with 204 and empty body, got status=%d marker=%q body=%q",
				route.method, route.path, rec.Code, rec.Header().Get("X-Authz-Gate"), rec.Body.String())
		}
	}
}

// TestAuthz_DemotedAdminTokenForbidden is a regression test: an access token
// issued while the user was an admin must lose admin rights as soon as the
// stored role changes, without waiting for the token to expire.
func TestAuthz_DemotedAdminTokenForbidden(t *testing.T) {
	srv, authSvc := newAuthzGateTestServer(t)
	tokenForRole(t, authSvc, "root", model.RoleAdmin) // keeps the last-admin guard out of the way
	adminToken := tokenForRole(t, authSvc, "demoted", model.RoleAdmin)
	if _, err := authSvc.UpdateUserRole("demoted", model.RoleViewer, time.Now().Format(time.RFC3339)); err != nil {
		t.Fatal(err)
	}

	for _, route := range mutatingRoutes {
		req := httptest.NewRequest(route.method, route.path, nil)
		req.Header.Set("Authorization", "Bearer "+adminToken)
		rec := httptest.NewRecorder()

		srv.ServeHTTP(rec, req)

		if rec.Code != http.StatusForbidden || rec.Header().Get("X-Authz-Gate") != "" {
			t.Errorf("demoted admin %s %s: expected 403 without gate sentinel, got %d marker=%q",
				route.method, route.path, rec.Code, rec.Header().Get("X-Authz-Gate"))
		}
	}
}

// TestAuthz_ViewerCanReadGetEndpoints ensures the admin gate did not regress
// read access — viewers must still reach GET endpoints.
func TestAuthz_ViewerCanReadGetEndpoints(t *testing.T) {
	srv, authSvc := newAuthzTestServer(t)
	viewerToken := tokenForRole(t, authSvc, "viewer", model.RoleViewer)

	reads := []string{
		"/api/backups/",
		"/api/env/",
		"/api/flows/",
		"/api/libraries/",
		"/api/updates/status",
	}
	for _, path := range reads {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Authorization", "Bearer "+viewerToken)
		rec := httptest.NewRecorder()

		srv.ServeHTTP(rec, req)

		if rec.Code == http.StatusForbidden || rec.Code == http.StatusUnauthorized {
			t.Errorf("viewer GET %s: read access regressed, got %d", path, rec.Code)
		}
	}
}
