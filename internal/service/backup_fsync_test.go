package service

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fgjcarlos/nrcc/internal/model"
)

// stubBackupSyncHooks replaces the durability hooks for one test and returns
// the ordered event log. dirErr, when set, is returned by the directory sync.
func stubBackupSyncHooks(t *testing.T, dirErr error, onDir func(dir string)) *[]string {
	t.Helper()
	events := &[]string{}
	prevFile, prevDir := backupSyncFileHook, backupSyncDirHook
	backupSyncFileHook = func(f *os.File) error {
		*events = append(*events, "file:"+filepath.Base(f.Name()))
		return f.Sync()
	}
	backupSyncDirHook = func(dir string) error {
		*events = append(*events, "dir:"+dir)
		if onDir != nil {
			onDir(dir)
		}
		return dirErr
	}
	t.Cleanup(func() { backupSyncFileHook, backupSyncDirHook = prevFile, prevDir })
	return events
}

func newFsyncTestService(t *testing.T, retentionAuto int) (*BackupService, string) {
	t.Helper()
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "flows.json"), `[{"id":"1"}]`)
	svc := NewBackupService(dir)
	if _, err := svc.SaveConfig(model.BackupConfig{
		Schedule:      "disabled",
		RetentionAuto: retentionAuto, RetentionManual: 5, RetentionPreRestore: 5,
		IncludeConfig: true, IncludeSettings: true, IncludeFlowsCred: true, IncludePackageJSON: true,
	}); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}
	return svc, filepath.Join(dir, "backups")
}

func TestCreateBackupSyncsPublishedFileAndDirBeforeRetention(t *testing.T) {
	svc, backupDir := newFsyncTestService(t, 1)
	first, err := svc.CreateTyped(model.BackupTypeAuto, "auto-1")
	if err != nil {
		t.Fatalf("first backup: %v", err)
	}

	var oldPresentAtDirSync bool
	events := stubBackupSyncHooks(t, nil, func(string) {
		_, statErr := os.Stat(filepath.Join(backupDir, first.ID+".zip"))
		oldPresentAtDirSync = statErr == nil
	})
	second, err := svc.CreateTyped(model.BackupTypeAuto, "auto-2")
	if err != nil {
		t.Fatalf("second backup: %v", err)
	}

	var rewrittenSyncs, dirSyncs int
	for i, ev := range *events {
		switch {
		case strings.HasPrefix(ev, "file:") && strings.Contains(ev, ".rewriting-"):
			rewrittenSyncs++
			if dirSyncs != 0 {
				t.Fatalf("rewritten file synced after the directory: %v", *events)
			}
		case strings.HasPrefix(ev, "dir:"):
			dirSyncs++
			if ev != "dir:"+backupDir || i != len(*events)-1 {
				t.Fatalf("unexpected directory sync %q in %v", ev, *events)
			}
		}
	}
	if rewrittenSyncs != 1 || dirSyncs != 1 {
		t.Fatalf("want 1 rewritten-file sync and 1 dir sync, got %d/%d: %v", rewrittenSyncs, dirSyncs, *events)
	}
	if !oldPresentAtDirSync {
		t.Fatal("older archive was already pruned when the directory was synced")
	}
	if _, err := os.Stat(filepath.Join(backupDir, first.ID+".zip")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("retention should prune the older archive after the sync, err=%v", err)
	}
	if _, err := os.Stat(filepath.Join(backupDir, second.ID+".zip")); err != nil {
		t.Fatalf("new archive missing: %v", err)
	}
}

func TestCreateBackupDirSyncFailureFailsAndSkipsRetention(t *testing.T) {
	svc, backupDir := newFsyncTestService(t, 1)
	first, err := svc.CreateTyped(model.BackupTypeAuto, "auto-1")
	if err != nil {
		t.Fatalf("first backup: %v", err)
	}

	stubBackupSyncHooks(t, errors.New("simulated dir sync failure"), nil)
	if _, err := svc.CreateTyped(model.BackupTypeAuto, "auto-2"); err == nil {
		t.Fatal("expected an error when the backup directory sync fails")
	}
	if _, err := os.Stat(filepath.Join(backupDir, first.ID+".zip")); err != nil {
		t.Fatalf("older archive must survive a failed backup: %v", err)
	}
	entries, err := os.ReadDir(backupDir)
	if err != nil {
		t.Fatal(err)
	}
	zips := 0
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".zip") {
			zips++
		}
	}
	if zips != 1 {
		t.Fatalf("failed backup must not leave a published archive; got %d zips", zips)
	}
}
