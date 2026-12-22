package service

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

// auditedCoordinator captures the request every audit event was recorded with.
func auditedCoordinator(t *testing.T) (*applyCoordinatorFixture, *ApplyCoordinator, *[]*http.Request) {
	t.Helper()
	f := newApplyCoordinatorFixture(t)
	seen := &[]*http.Request{}
	apply := NewApplyService(f.svc, func(r *http.Request, _, _, _, _ string, _ map[string]string) {
		*seen = append(*seen, r)
	})
	adapter := &fakeAdapter{name: "runtime"}
	return f, NewRuntimeApplyCoordinator(apply, func(ApplyRequest) (ApplyAdapter, error) { return adapter, nil }), seen
}

func assertAllRequests(t *testing.T, seen []*http.Request, want *http.Request) {
	t.Helper()
	if len(seen) == 0 {
		t.Fatal("no audit event was recorded")
	}
	for i, r := range seen {
		if r != want {
			t.Errorf("event %d recorded request %p, want %p", i, r, want)
		}
	}
}

func TestLibraryActivationIsAuditedWithTheCallersRequest(t *testing.T) {
	f, coordinator, seen := auditedCoordinator(t)
	update := LibrarySettingsUpdater(coordinator, f.svc, func() bool { return true })
	r := httptest.NewRequest(http.MethodPost, "/api/libraries/install", nil)

	restarted, err := update(WithApplyHTTPRequest(r.Context(), r), activateLodash)
	if err != nil || !restarted {
		t.Fatalf("update = (%t, %v), want (true, nil)", restarted, err)
	}
	assertAllRequests(t, *seen, r)
}

// The local library builds its own request inside the transaction callback.
func TestApplyTransactionCandidateKeepsTheCallersRequest(t *testing.T) {
	f, coordinator, seen := auditedCoordinator(t)
	r := httptest.NewRequest(http.MethodPost, "/api/libraries/install", nil)
	base := ApplyRequest{Path: f.settingsPath, Expected: f.liveRevision(t), BackupDir: filepath.Join(f.dir, "backups", "settings")}
	_, err := coordinator.ApplyWithTransaction(WithApplyHTTPRequest(r.Context(), r), base, func(apply func(ApplyRequest) (ApplyResult, error)) (ApplyResult, error) {
		candidate := base
		candidate.Content = activateLodash(readFile(t, f.settingsPath))
		return apply(candidate)
	})
	if err != nil {
		t.Fatal(err)
	}
	assertAllRequests(t, *seen, r)
}
