package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fgjcarlos/nrcc/internal/service"
	"github.com/go-chi/chi/v5"
)

// markRestorePending leaves the journal a failed restore rollback keeps in the
// data dir (#1128).
func markRestorePending(t *testing.T, dataDir string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dataDir, "restore-staging-pending", ".replaced"), 0o750); err != nil {
		t.Fatal(err)
	}
}

func assertRestorePending409(t *testing.T, w *httptest.ResponseRecorder) {
	t.Helper()
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), `"RESTORE_PENDING"`) {
		t.Fatalf("status = %d body = %s, want 409 RESTORE_PENDING", w.Code, w.Body.String())
	}
}

func TestEnvApplyAnswers409WhileRestorePending(t *testing.T) {
	f := newEnvFixture(t, "")
	f.start()
	markRestorePending(t, f.dir)
	got := f.do(http.MethodPost, "/api/env/apply", "", roleAdmin)
	if got.Code != http.StatusConflict || got.Err != "RESTORE_PENDING" || f.launches() != 1 {
		t.Fatalf("apply: %d %q launches=%d, want 409 RESTORE_PENDING and no restart", got.Code, got.Err, f.launches())
	}
}

func TestLocalLibraryHandlerAnswers409WhileRestorePending(t *testing.T) {
	h, svc, dir := localLibraryHandlerFixture(t)
	markRestorePending(t, dir)
	router := localLibraryTestRouter(h)
	body, contentType := localLibraryMultipart(t, map[string]string{"kind": "directory"}, map[string]struct{ filename, body string }{
		"file:index.js": {"index.js", "module.exports = 'safe';\n"},
	})
	put := httptest.NewRequest(http.MethodPut, "/api/libraries/local/sample", body)
	put.Header.Set("Content-Type", contentType)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, put)
	assertRestorePending409(t, w)

	del := httptest.NewRecorder()
	router.ServeHTTP(del, httptest.NewRequest(http.MethodDelete, "/api/libraries/local/sample", nil))
	assertRestorePending409(t, del)
	if listed, err := svc.List(); err != nil || len(listed) != 0 {
		t.Fatalf("library registered while a restore was pending: %+v, %v", listed, err)
	}
}

func TestRuntimeStartAndRestartAnswer409WhileRestorePending(t *testing.T) {
	dir := t.TempDir()
	markRestorePending(t, dir)
	launches := filepath.Join(t.TempDir(), "launches")
	cmd := filepath.Join(t.TempDir(), "node-red")
	// #nosec G306 -- executable fixture in a temp dir.
	if err := os.WriteFile(cmd, []byte("#!/bin/sh\necho launch >> \""+launches+"\"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	pm := service.NewProcessManager(cmd, dir)
	t.Cleanup(func() { _ = pm.Stop(context.Background()) })
	h := NewSystemHandler()
	h.SetProcessManager(pm)
	h.SetDataDir(dir)

	for name, call := range map[string]http.HandlerFunc{"start": h.StartNodeRed, "restart": h.RestartNodeRed} {
		w := httptest.NewRecorder()
		call(w, httptest.NewRequest(http.MethodPost, "/api/runtime/"+name, nil))
		assertRestorePending409(t, w)
	}
	if _, err := os.Stat(launches); !os.IsNotExist(err) {
		t.Fatalf("Node-RED was launched while a restore was pending: %v", err)
	}
}

func TestFlowRevertAnswers409WhileRestorePending(t *testing.T) {
	dir := t.TempDir()
	markRestorePending(t, dir)
	h := NewFlowHandler(service.NewFlowService(dir))
	h.SetVersionService(service.NewFlowVersionService(dir))
	h.SetDataDir(dir)
	router := chi.NewRouter()
	router.Post("/api/flows/versions/{id}/revert", h.PostRevert)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/flows/versions/v1/revert", nil))
	assertRestorePending409(t, w)
}

type noopSnapshotProvider struct{}

func (noopSnapshotProvider) Name() string { return "fake" }
func (noopSnapshotProvider) Snapshot(context.Context, string) (string, error) {
	return "", nil
}
func (noopSnapshotProvider) List(context.Context) ([]service.RemoteBackup, error) { return nil, nil }
func (noopSnapshotProvider) Restore(context.Context, string, string, string) error {
	return nil
}

func TestRestoreProviderSnapshotAnswers409WhileRestorePending(t *testing.T) {
	dir := t.TempDir()
	markRestorePending(t, dir)
	svc := service.NewBackupService(dir)
	svc.SetBackupProvider(noopSnapshotProvider{})
	h := NewBackupHandler(svc)
	req := httptest.NewRequest(http.MethodPost, "/api/backups/provider/restore", strings.NewReader(`{"id":"snap"}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.RestoreProviderSnapshot(w, req)
	assertRestorePending409(t, w)
}
