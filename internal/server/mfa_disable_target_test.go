package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/fgjcarlos/nrcc/internal/middleware"
	"github.com/fgjcarlos/nrcc/internal/model"
)

// A viewer turns off their own MFA without naming themselves; userId only
// matters when an admin acts on someone else.
func TestMfaDisableRoute_TargetDefaultsToCaller(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		want       int
	}{
		{"no userId", `{"password":"x"}`, http.StatusNoContent},
		{"own userId", `{"userId":"viewer-1","password":"x"}`, http.StatusNoContent},
		{"other userId", `{"userId":"admin-1","password":"x"}`, http.StatusForbidden},
		{"malformed body", `{`, http.StatusForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
			req := httptest.NewRequest(http.MethodPost, "/api/auth/mfa/disable", strings.NewReader(tc.body))
			req = req.WithContext(context.WithValue(req.Context(), middleware.CtxKeyUser,
				&model.Claims{UserID: "viewer-1", Username: "viewer", Role: model.RoleViewer}))
			rec := httptest.NewRecorder()
			middleware.RequireSelfOrAdmin(mfaDisableTarget)(next).ServeHTTP(rec, req)
			if rec.Code != tc.want {
				t.Fatalf("status = %d, want %d", rec.Code, tc.want)
			}
		})
	}
}
