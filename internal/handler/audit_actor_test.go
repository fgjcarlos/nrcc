package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/fgjcarlos/nrcc/internal/audit"
	"github.com/fgjcarlos/nrcc/internal/middleware"
	"github.com/fgjcarlos/nrcc/internal/model"
	"github.com/fgjcarlos/nrcc/internal/service"
)

// TestDeleteBackup_AuditRecordsActor is the #1132 handler-level case: the
// handler passes an empty actor, so the audit record must get the username
// from the request claims.
func TestDeleteBackup_AuditRecordsActor(t *testing.T) {
	dataDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dataDir, "flows.json"), []byte(`[{"id":"1"}]`), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	svc := service.NewBackupService(dataDir)
	backup, err := svc.CreateTyped(model.BackupTypeManual, "to-delete")
	if err != nil {
		t.Fatalf("CreateTyped: %v", err)
	}

	auditDir := t.TempDir()
	auditSvc, err := audit.NewService(auditDir)
	if err != nil {
		t.Fatalf("audit.NewService: %v", err)
	}
	h := NewBackupHandler(svc)
	h.SetAuditService(auditSvc)

	router := chi.NewRouter()
	router.Delete("/api/backups/{id}", h.DeleteBackup)
	req := httptest.NewRequest(http.MethodDelete, "/api/backups/"+backup.ID, nil)
	req = req.WithContext(context.WithValue(req.Context(), middleware.CtxKeyUser, &model.Claims{Username: "alice", Role: model.RoleAdmin}))
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204: %s", rec.Code, rec.Body.String())
	}
	_ = auditSvc.Close()

	data, err := os.ReadFile(filepath.Join(auditDir, "audit", "audit.jsonl")) //nolint:gosec // G304: path is under a t.TempDir() created by this test.
	if err != nil {
		t.Fatalf("read audit log: %v", err)
	}
	var event audit.Event
	if err := json.Unmarshal(data, &event); err != nil {
		t.Fatalf("unmarshal: %v\nraw: %s", err, data)
	}
	if event.Action != "BACKUP_DELETE" || event.Actor != "alice" {
		t.Errorf("event = %+v, want action BACKUP_DELETE actor alice", event)
	}
}
