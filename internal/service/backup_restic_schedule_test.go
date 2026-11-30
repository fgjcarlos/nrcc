package service

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/fgjcarlos/nrcc/internal/model"
)

func TestResticSchedulerStatusDistinguishesLocalBackupFailure(t *testing.T) {
	dir := t.TempDir()
	blockedBackupDir := filepath.Join(dir, "not-a-directory")
	if err := os.WriteFile(blockedBackupDir, []byte("file"), 0o600); err != nil {
		t.Fatal(err)
	}
	svc := NewBackupServiceWithBackupDir(dir, blockedBackupDir)
	if err := svc.SetResticConfigService(NewResticConfigService(dir, "synthetic-encryption-key")); err != nil {
		t.Fatal(err)
	}
	provider, err := NewResticProvider(ResticConfig{Binary: "/unused", Repo: "/tmp/synthetic-repo", Password: "synthetic-password"})
	if err != nil {
		t.Fatal(err)
	}
	svc.SetBackupProvider(provider)
	svc.scheduler.runAutomaticBackup()
	svc.SetBackupProvider(nil)
	status, err := svc.ResticStatus(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if status.LastResult != "local_backup_failed" || status.LastError != "Local backup failed" || status.LastRunAt == "" {
		t.Fatalf("local backup failure status = %+v", status)
	}
	if status.LastError == blockedBackupDir {
		t.Fatal("status exposed local backup path")
	}
}

func TestResticRetentionPolicyDefaultsToNoDeletion(t *testing.T) {
	policy, err := NewResticConfigService(t.TempDir(), "synthetic-key").Retention()
	if err != nil {
		t.Fatal(err)
	}
	if policy != (model.ResticRetentionPolicy{}) {
		t.Fatalf("default policy = %+v", policy)
	}
}
