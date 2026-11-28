package server

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/fgjcarlos/nrcc/internal/model"
)

// The UI calls GET /api/access/tailscale without a trailing slash; it must
// stay admin-only (#1080).
func TestTailscaleStatusRouteWithoutSlashIsAdminOnly(t *testing.T) {
	t.Setenv("NRCC_TAILSCALE_SOCKET", filepath.Join(t.TempDir(), "missing.sock"))
	srv, authSvc := newAuthzTestServer(t)
	for _, tc := range []struct {
		role model.UserRole
		want int
	}{{model.RoleViewer, http.StatusForbidden}, {model.RoleAdmin, http.StatusOK}} {
		req := httptest.NewRequest(http.MethodGet, "/api/access/tailscale", nil)
		req.Header.Set("Authorization", "Bearer "+tokenForRole(t, authSvc, string(tc.role)+"-ts", tc.role))
		w := httptest.NewRecorder()
		srv.router.ServeHTTP(w, req)
		if w.Code != tc.want {
			t.Fatalf("%s: status = %d, want %d, body = %s", tc.role, w.Code, tc.want, w.Body.String())
		}
	}
}
