package service

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/fgjcarlos/nrcc/internal/model"
)

// TestSchedulerSkipsAutomaticBackupWhileRestorePending proves a scheduled run
// never archives the mixed tree and records why it did not run (#1128).
func TestSchedulerSkipsAutomaticBackupWhileRestorePending(t *testing.T) {
	f := newPendingRestoreFixture(t)
	archivesBefore, err := filepath.Glob(filepath.Join(f.backupDir, "*.zip"))
	if err != nil {
		t.Fatal(err)
	}

	f.svc.scheduler.runAutomaticBackup()

	archivesAfter, _ := filepath.Glob(filepath.Join(f.backupDir, "*.zip"))
	if len(archivesAfter) != len(archivesBefore) {
		t.Fatalf("scheduled run wrote an archive: %d before, %d after", len(archivesBefore), len(archivesAfter))
	}
	status := f.svc.SchedulerStatus()
	if status.LastSuccessAt != "" || status.LastBackupID != "" {
		t.Fatalf("status records a success: %+v", status)
	}
	if !strings.Contains(status.LastError, "restore") || !strings.Contains(status.LastError, "restart NRCC") {
		t.Fatalf("LastError = %q, want the pending-restore explanation", status.LastError)
	}
	obs, err := f.svc.Observability()
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, event := range obs.RecentEvents {
		if event.Type == model.BackupEventTypeSchedulerRun && event.Status == "error" && strings.Contains(event.Message, "restore") {
			found = true
		}
	}
	if !found {
		t.Fatalf("no scheduler error event mentioning the pending restore: %+v", obs.RecentEvents)
	}
}
