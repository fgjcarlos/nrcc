package server

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/fgjcarlos/nrcc/internal/model"
)

func TestLocalLibraryRoutesAreAdminOnly(t *testing.T) {
	srv, authSvc := newAuthzTestServer(t)
	admin := tokenForRole(t, authSvc, "local-library-admin", model.RoleAdmin)
	viewer := tokenForRole(t, authSvc, "local-library-viewer", model.RoleViewer)
	cases := []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/libraries/local"},
		{http.MethodPut, "/api/libraries/local/sample"},
		{http.MethodDelete, "/api/libraries/local/sample"},
	}
	for _, tc := range cases {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			for _, check := range []struct {
				name  string
				token string
				want  int
			}{{"no credentials", "", http.StatusUnauthorized}, {"viewer", viewer, http.StatusForbidden}} {
				t.Run(check.name, func(t *testing.T) {
					req := httptest.NewRequest(tc.method, tc.path, nil)
					if check.token != "" {
						req.Header.Set("Authorization", "Bearer "+check.token)
					}
					rec := httptest.NewRecorder()
					srv.ServeHTTP(rec, req)
					if rec.Code != check.want {
						t.Fatalf("status = %d, want %d; body=%s", rec.Code, check.want, rec.Body.String())
					}
				})
			}
			req := httptest.NewRequest(tc.method, tc.path, nil)
			req.Header.Set("Authorization", "Bearer "+admin)
			rec := httptest.NewRecorder()
			srv.ServeHTTP(rec, req)
			if rec.Code == http.StatusUnauthorized || rec.Code == http.StatusForbidden {
				t.Fatalf("admin did not reach local-library route: %d %s", rec.Code, rec.Body.String())
			}
			if tc.method == http.MethodGet && rec.Code != http.StatusOK {
				t.Fatalf("admin GET status = %d, want 200; body=%s", rec.Code, rec.Body.String())
			}
		})
	}
}
