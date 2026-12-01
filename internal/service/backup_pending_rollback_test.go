package service

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fgjcarlos/nrcc/internal/model"
)

// failRestoreAndItsRollback makes the second published file of a restore fail
// and corrupts the journal in the same step, so the immediate rollback fails
// too. No file permissions are involved, so it also works as root.
func failRestoreAndItsRollback(t *testing.T) {
	t.Helper()
	previous := restoreSwapHook
	calls := 0
	restoreSwapHook = func(string) error {
		calls++
		if calls != 2 {
			return nil
		}
		staging, err := filepath.Glob(filepath.Join(restoreHookDataDir, restoreStagingPrefix+"*"))
		if err != nil || len(staging) != 1 {
			t.Fatalf("staging dirs = %v, %v", staging, err)
		}
		// A journal line that escapes the data dir makes readRestoreJournal,
		// and therefore rollbackRestoreStaging, fail.
		journal, err := os.OpenFile(filepath.Join(staging[0], restoreJournalName), os.O_WRONLY|os.O_APPEND, 0o600)
		if err != nil {
			t.Fatalf("open journal: %v", err)
		}
		if _, err := journal.WriteString("keep\t../escape\n"); err != nil {
			t.Fatalf("corrupt journal: %v", err)
		}
		_ = journal.Close()
		return errors.New("simulated rename failure")
	}
	t.Cleanup(func() { restoreSwapHook = previous })
}

// restoreHookDataDir is the data dir failRestoreAndItsRollback inspects.
var restoreHookDataDir string

type pendingRestoreFixture struct {
	dataDir, backupDir string
	svc                *BackupService
}

// newPendingRestoreFixture runs a restore whose rollback fails and returns the
// service left holding a mixed data dir.
func newPendingRestoreFixture(t *testing.T) *pendingRestoreFixture {
	t.Helper()
	dataDir := atomicRestoreDataDir(t)
	backupDir := filepath.Join(t.TempDir(), "backups")
	svc := NewBackupServiceWithBackupDir(dataDir, backupDir)
	writeAtomicRestoreArchive(t, backupDir, "mix-pending", map[string]string{
		"flows.json":  `[{"id":"NEW-FLOWS"}]`,
		"settings.js": `module.exports = {NEW:true};`,
	})
	restoreHookDataDir = dataDir
	failRestoreAndItsRollback(t)
	if err := svc.Restore("mix-pending"); err == nil {
		t.Fatal("restore with a failing swap and rollback returned nil")
	}
	restoreSwapHook = nil
	return &pendingRestoreFixture{dataDir: dataDir, backupDir: backupDir, svc: svc}
}

func snapshotTree(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil || entry.IsDir() {
			return walkErr
		}
		data, err := os.ReadFile(path) //nolint:gosec // G304: path is under t.TempDir() / WalkDir of a test-owned root.
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		out[rel] = string(data)
		return nil
	})
	if err != nil {
		t.Fatalf("snapshot %s: %v", root, err)
	}
	return out
}

func assertTreeUnchanged(t *testing.T, root string, before map[string]string) {
	t.Helper()
	after := snapshotTree(t, root)
	if len(after) != len(before) {
		t.Fatalf("%s changed: %d files before, %d after", root, len(before), len(after))
	}
	for path, content := range before {
		if got, ok := after[path]; !ok || got != content {
			t.Fatalf("%s: %s changed or removed", root, path)
		}
	}
}

func TestPendingRestoreRefusesBackupAndRestore(t *testing.T) {
	f := newPendingRestoreFixture(t)
	writeAtomicRestoreArchive(t, f.backupDir, "other", map[string]string{"flows.json": `[]`})
	dataBefore, backupsBefore := snapshotTree(t, f.dataDir), snapshotTree(t, f.backupDir)

	checks := map[string]func() error{
		"Create":      func() error { _, err := f.svc.Create("x"); return err },
		"CreateTyped": func() error { _, err := f.svc.CreateTyped(model.BackupTypeAuto, ""); return err },
		"Restore":     func() error { return f.svc.Restore("other") },
		"RestoreWithSafetyBackup": func() error {
			_, err := f.svc.RestoreWithSafetyBackup("other")
			return err
		},
	}
	for name, call := range checks {
		if err := call(); !errors.Is(err, ErrRestorePending) {
			t.Errorf("%s error = %v, want ErrRestorePending", name, err)
		}
	}
	assertTreeUnchanged(t, f.dataDir, dataBefore)
	assertTreeUnchanged(t, f.backupDir, backupsBefore)
}

func TestPendingRestoreRefusalDoesNotQuiesceNodeRED(t *testing.T) {
	f := newPendingRestoreFixture(t)
	calls := 0
	f.svc.SetRestoreHooks(func() error { calls++; return nil }, func() error { calls++; return nil })
	if _, err := f.svc.RestoreWithSafetyBackup("mix-pending"); !errors.Is(err, ErrRestorePending) {
		t.Fatalf("error = %v, want ErrRestorePending", err)
	}
	if calls != 0 {
		t.Fatalf("quiesce/restart called %d times for a refused restore", calls)
	}
}

func TestFailedRollbackDoesNotRestartNodeRED(t *testing.T) {
	dataDir := atomicRestoreDataDir(t)
	backupDir := filepath.Join(t.TempDir(), "backups")
	svc := NewBackupServiceWithBackupDir(dataDir, backupDir)
	writeAtomicRestoreArchive(t, backupDir, "mix-restart", map[string]string{
		"flows.json":  `[{"id":"NEW-FLOWS"}]`,
		"settings.js": `module.exports = {NEW:true};`,
	})
	var quiesced, restarted, synced, readied int
	svc.SetRestoreHooks(func() error { quiesced++; return nil }, func() error { restarted++; return nil })
	svc.SetRestoreRecoveryHooks(
		func(context.Context) error { synced++; return nil },
		func(context.Context) error { readied++; return nil },
	)
	restoreHookDataDir = dataDir
	failRestoreAndItsRollback(t)

	_, err := svc.RestoreWithSafetyBackup("mix-restart")
	if !errors.Is(err, ErrRestorePending) {
		t.Fatalf("error = %v, want ErrRestorePending", err)
	}
	if !strings.Contains(err.Error(), "simulated rename failure") {
		t.Fatalf("error %q lost the original swap failure", err)
	}
	if quiesced != 1 || restarted != 0 || synced != 0 || readied != 0 {
		t.Fatalf("quiesce=%d restart=%d depsSync=%d ready=%d, want 1/0/0/0", quiesced, restarted, synced, readied)
	}
}

func TestRestoreWithoutPendingStagingBehavesAsBefore(t *testing.T) {
	dataDir := atomicRestoreDataDir(t)
	backupDir := filepath.Join(t.TempDir(), "backups")
	svc := NewBackupServiceWithBackupDir(dataDir, backupDir)
	writeAtomicRestoreArchive(t, backupDir, "plain", map[string]string{"flows.json": `[{"id":"NEW-FLOWS"}]`})
	// A staging dir without a journal never touched the data dir, so it does
	// not block anything.
	if err := os.Mkdir(filepath.Join(dataDir, restoreStagingPrefix+"unjournaled"), 0o750); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Create("ok"); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if _, err := svc.RestoreWithSafetyBackup("plain"); err != nil {
		t.Fatalf("RestoreWithSafetyBackup: %v", err)
	}
}

func TestPendingRestoreClearsAfterBootRecovery(t *testing.T) {
	f := newPendingRestoreFixture(t)
	// Repair the corrupted journal line the way a successful retry would see
	// it, then recover as the boot does.
	staging, _ := filepath.Glob(filepath.Join(f.dataDir, restoreStagingPrefix+"*"))
	journal := filepath.Join(staging[0], restoreJournalName)
	data, err := os.ReadFile(journal) //nolint:gosec // G304: journal path is inside a t.TempDir() data dir.
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(journal, []byte(strings.ReplaceAll(string(data), "keep\t../escape\n", "")), 0o600); err != nil { //nolint:gosec // G703: journal path is inside a t.TempDir() data dir.
		t.Fatal(err)
	}
	if _, err := RecoverInterruptedRestore(f.dataDir); err != nil {
		t.Fatalf("RecoverInterruptedRestore: %v", err)
	}
	if _, err := f.svc.Create("after-recovery"); err != nil {
		t.Fatalf("Create after recovery: %v", err)
	}
}

func TestPendingRestoreRefusesLocalLibraryChangeAndEnvLock(t *testing.T) {
	stubHostCommands(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "settings.js"), []byte(validSettingsJS(t)), 0o600); err != nil {
		t.Fatal(err)
	}
	config := NewIsolatedConfigService(dir)
	libraries := NewLocalLibraryService(dir, config, NewApplyCoordinator(NewApplyService(config, nil)), func() bool { return false })
	envSvc := NewEnvService(config, "")
	if err := os.MkdirAll(filepath.Join(dir, restoreStagingPrefix+"pending", restoreReplacedDir), 0o750); err != nil {
		t.Fatal(err)
	}
	// Create the lock file up front so the snapshot compares only real data.
	if release, err := acquireDataDirLock(dir); err != nil {
		t.Fatal(err)
	} else {
		release()
	}
	before := snapshotTree(t, dir)
	source := writeLocalLibrarySource(t, "module.exports = 'x';\n")

	if err := libraries.Register(context.Background(), "sample", source, ""); !errors.Is(err, ErrRestorePending) {
		t.Errorf("Register error = %v, want ErrRestorePending", err)
	}
	if err := libraries.Remove(context.Background(), "sample"); !errors.Is(err, ErrRestorePending) {
		t.Errorf("Remove error = %v, want ErrRestorePending", err)
	}
	ran := false
	if err := envSvc.WithDataDirLock(func() error { ran = true; return nil }); !errors.Is(err, ErrRestorePending) || ran {
		t.Errorf("WithDataDirLock error = %v ran=%t, want ErrRestorePending without running fn", err, ran)
	}
	assertTreeUnchanged(t, dir, before)
}

func TestPendingRestoreRefusesProviderSnapshotBeforeTouchingProvider(t *testing.T) {
	f := newPendingRestoreFixture(t)
	provider := &countingProvider{}
	f.svc.SetBackupProvider(provider)
	dataBefore := snapshotTree(t, f.dataDir)

	if _, err := f.svc.RestoreProviderSnapshot(context.Background(), "snap"); !errors.Is(err, ErrRestorePending) {
		t.Fatalf("error = %v, want ErrRestorePending", err)
	}
	if provider.restores != 0 {
		t.Fatalf("provider.Restore called %d times for a refused restore", provider.restores)
	}
	assertTreeUnchanged(t, f.dataDir, dataBefore)
}

type countingProvider struct{ restores int }

func (*countingProvider) Name() string { return "fake" }
func (*countingProvider) Snapshot(context.Context, string) (string, error) {
	return "", errors.New("unused")
}
func (*countingProvider) List(context.Context) ([]RemoteBackup, error) { return nil, nil }
func (p *countingProvider) Restore(context.Context, string, string, string) error {
	p.restores++
	return errors.New("unused")
}

func TestRestorePendingExportedGuard(t *testing.T) {
	dir := t.TempDir()
	if err := RestorePending(dir); err != nil {
		t.Fatalf("clean dir: %v", err)
	}
	if err := RestorePending(""); err != nil {
		t.Fatalf("empty dir: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(dir, restoreStagingPrefix+"x", restoreReplacedDir), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := RestorePending(dir); !errors.Is(err, ErrRestorePending) {
		t.Fatalf("pending dir: %v, want ErrRestorePending", err)
	}
}
