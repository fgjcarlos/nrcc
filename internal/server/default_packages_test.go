package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fgjcarlos/nrcc/internal/middleware"
	"github.com/fgjcarlos/nrcc/internal/model"
	"github.com/fgjcarlos/nrcc/internal/service"
	"github.com/fgjcarlos/nrcc/internal/store"
)

// TestReportDefaultPackagesAuditsAttempts pins issue #1167: every boot-time
// install attempt lands in the audit log; a package that was already present
// or opted out is not an operator-visible change and is not audited.
func TestReportDefaultPackagesAuditsAttempts(t *testing.T) {
	dir := t.TempDir()
	authSvc := service.NewAuthService("test-secret",
		store.NewJSONStore[model.CCUsers](dir+"/users.json"),
		store.NewJSONStore[model.RefreshSessions](dir+"/sessions.json"))
	srv := NewServerWithConfig(authSvc, Config{DataDir: dir, CORS: middleware.CORSConfig{}, HTTPLogger: discardHTTPLogger()})

	srv.ReportDefaultPackages([]service.DefaultPackageResult{
		{Name: "pkg-installed", Spec: "pkg-installed@1.0.0", Outcome: service.DefaultPackageInstalled},
		{Name: "pkg-failed", Spec: "pkg-failed@1.0.0", Outcome: service.DefaultPackageFailed, Error: "npm error code ENOTFOUND"},
		{Name: "pkg-present", Outcome: service.DefaultPackagePresent},
		{Name: "pkg-optout", Outcome: service.DefaultPackageOptedOut},
	})

	var log strings.Builder
	entries, err := os.ReadDir(filepath.Join(dir, "audit"))
	if err != nil {
		t.Fatalf("read audit dir: %v", err)
	}
	for _, e := range entries {
		if e.Type().IsRegular() {
			data, _ := os.ReadFile(filepath.Join(dir, "audit", e.Name())) // #nosec G304 -- test temp dir
			log.Write(data)
		}
	}
	got := log.String()
	if n := strings.Count(got, "LIBRARY_DEFAULT_INSTALL"); n != 2 {
		t.Fatalf("LIBRARY_DEFAULT_INSTALL events = %d, want 2; log:\n%s", n, got)
	}
	for _, want := range []string{"pkg-installed", "pkg-failed", "ENOTFOUND"} {
		if !strings.Contains(got, want) {
			t.Fatalf("audit log lacks %q:\n%s", want, got)
		}
	}
	for _, unwanted := range []string{"pkg-present", "pkg-optout"} {
		if strings.Contains(got, unwanted) {
			t.Fatalf("audit log records %q:\n%s", unwanted, got)
		}
	}
}
