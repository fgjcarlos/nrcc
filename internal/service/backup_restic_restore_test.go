package service

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fgjcarlos/nrcc/internal/model"
)

func assertNoResticRestoreStaging(t *testing.T, dataDir string) {
	t.Helper()
	entries, err := os.ReadDir(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), "restic-restore-download-") {
			t.Fatalf("remote snapshot staging survived restore: %s", entry.Name())
		}
	}
}

type archiveSnapshotProvider struct {
	archive string
}

type symlinkSnapshotProvider struct {
	archive string
}

func (p symlinkSnapshotProvider) Name() string                                     { return "restic" }
func (p symlinkSnapshotProvider) Snapshot(context.Context, string) (string, error) { return "", nil }
func (p symlinkSnapshotProvider) List(context.Context) ([]RemoteBackup, error)     { return nil, nil }
func (p symlinkSnapshotProvider) Restore(_ context.Context, _, dst, root string) error {
	if err := ValidateRestoreDestination(dst, root); err != nil {
		return err
	}
	return os.Symlink(p.archive, filepath.Join(dst, filepath.Base(p.archive)))
}

func (p archiveSnapshotProvider) Name() string                                     { return "restic" }
func (p archiveSnapshotProvider) Snapshot(context.Context, string) (string, error) { return "", nil }
func (p archiveSnapshotProvider) List(context.Context) ([]RemoteBackup, error)     { return nil, nil }
func (p archiveSnapshotProvider) Restore(_ context.Context, _, dst, root string) error {
	if err := ValidateRestoreDestination(dst, root); err != nil {
		return err
	}
	path := filepath.Join(dst, filepath.Base(p.archive))
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return err
	}
	body, err := os.ReadFile(p.archive)
	if err != nil {
		return err
	}
	// #nosec G703 -- filepath.Base confines the fixture filename to the validated destination.
	return os.WriteFile(path, body, 0o600)
}

func TestRestoreProviderSnapshotValidatesAndAtomicallyRestoresLegacyArchive(t *testing.T) {
	dataDir := atomicRestoreDataDir(t)
	backupDir := filepath.Join(t.TempDir(), "backups")
	svc := NewBackupServiceWithBackupDir(dataDir, backupDir)
	remoteDir := t.TempDir()
	remoteArchive := filepath.Join(remoteDir, "legacy-restic-snapshot.zip")
	writeAtomicRestoreArchive(t, remoteDir, "legacy-restic-snapshot", map[string]string{
		"flows.json": `[ {"id":"RESTORED"} ]`,
	})
	if err := os.Rename(filepath.Join(remoteDir, "legacy-restic-snapshot.zip"), remoteArchive); err != nil {
		t.Fatal(err)
	}
	svc.SetBackupProvider(archiveSnapshotProvider{archive: remoteArchive})

	preRestoreID, err := svc.RestoreProviderSnapshot(context.Background(), "0123456789abcdef")
	if err != nil {
		t.Fatalf("RestoreProviderSnapshot: %v", err)
	}
	if preRestoreID == "" {
		t.Fatal("RestoreProviderSnapshot returned an empty pre-restore backup id")
	}
	// #nosec G304 -- dataDir is test-owned and flows.json is a fixed fixture path.
	got, err := os.ReadFile(filepath.Join(dataDir, "flows.json"))
	if err != nil || string(got) != `[ {"id":"RESTORED"} ]` {
		t.Fatalf("flows.json = %q, %v; want validated snapshot contents", got, err)
	}
	if _, err := os.Stat(filepath.Join(backupDir, preRestoreID+".zip")); err != nil {
		t.Fatalf("pre-restore safety backup missing: %v", err)
	}
	entries, err := os.ReadDir(backupDir)
	if err != nil || len(entries) != 1 || entries[0].Name() != preRestoreID+".zip" {
		t.Fatalf("temporary remote archive was not cleaned up: entries=%v err=%v", entries, err)
	}
	assertNoResticRestoreStaging(t, dataDir)
}

func TestRestoreProviderSnapshotAcceptsLegacyResticArchiveSnapshot(t *testing.T) {
	binary := resticBinary(t)
	dataDir := atomicRestoreDataDir(t)
	backupDir := filepath.Join(t.TempDir(), "backups")
	svc := NewBackupServiceWithBackupDir(dataDir, backupDir)
	const archiveID = "legacy-restic-archive"
	writeAtomicRestoreArchive(t, backupDir, archiveID, map[string]string{
		"flows.json": `[ {"id":"RESTIC-RESTORED"} ]`,
	})
	provider, err := NewResticProvider(ResticConfig{
		Binary:   binary,
		Repo:     filepath.Join(t.TempDir(), "repo"),
		Password: testResticPassword,
		CacheDir: filepath.Join(t.TempDir(), "cache"),
	})
	if err != nil {
		t.Fatal(err)
	}
	remoteID, err := provider.Snapshot(context.Background(), filepath.Join(backupDir, archiveID+".zip"))
	if err != nil {
		t.Fatalf("Snapshot legacy archive: %v", err)
	}
	svc.SetBackupProvider(provider)
	preRestoreID, err := svc.RestoreProviderSnapshot(context.Background(), remoteID)
	if err != nil {
		t.Fatalf("RestoreProviderSnapshot legacy Restic archive: %v", err)
	}
	deadline := time.After(30 * time.Second)
	poll := time.NewTicker(10 * time.Millisecond)
	defer poll.Stop()
	for {
		observability, err := svc.Observability()
		if err != nil {
			t.Fatalf("read backup events: %v", err)
		}
		finished := false
		for _, event := range observability.RecentEvents {
			if event.Type == model.BackupEventTypeProviderPush && event.BackupID == preRestoreID {
				finished = true
				break
			}
		}
		if finished {
			break
		}
		select {
		case <-deadline:
			t.Fatal("pre-restore remote backup did not finish before test cleanup")
		case <-poll.C:
		}
	}
	// #nosec G304 -- dataDir is test-owned and flows.json is a fixed fixture path.
	got, err := os.ReadFile(filepath.Join(dataDir, "flows.json"))
	if err != nil || string(got) != `[ {"id":"RESTIC-RESTORED"} ]` {
		t.Fatalf("flows.json = %q, %v; want restored legacy snapshot contents", got, err)
	}
}

func TestRestoreProviderSnapshotDoesNotFollowArchiveSymlink(t *testing.T) {
	dataDir := atomicRestoreDataDir(t)
	backupDir := filepath.Join(t.TempDir(), "backups")
	svc := NewBackupServiceWithBackupDir(dataDir, backupDir)
	outside := filepath.Join(t.TempDir(), "outside.zip")
	writeAtomicRestoreArchive(t, filepath.Dir(outside), strings.TrimSuffix(filepath.Base(outside), ".zip"), map[string]string{
		"flows.json": `[{"id":"OUTSIDE"}]`,
	})
	svc.SetBackupProvider(symlinkSnapshotProvider{archive: outside})

	if _, err := svc.RestoreProviderSnapshot(context.Background(), "0123456789abcdef"); err == nil {
		t.Fatal("RestoreProviderSnapshot followed an archive symlink")
	}
	assertRestoredSet(t, dataDir)
	assertNoResticRestoreStaging(t, dataDir)
	if entries, err := os.ReadDir(backupDir); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	} else if len(entries) != 0 {
		t.Fatalf("symlink snapshot created local backup state: %v", entries)
	}
}

func TestRestoreProviderSnapshotRejectsInvalidArchiveBeforeLiveMutation(t *testing.T) {
	dataDir := atomicRestoreDataDir(t)
	svc := NewBackupService(dataDir)
	invalid := filepath.Join(t.TempDir(), "not-a-backup.zip")
	if err := os.WriteFile(invalid, []byte("unvalidated snapshot payload"), 0o600); err != nil {
		t.Fatal(err)
	}
	svc.SetBackupProvider(archiveSnapshotProvider{archive: invalid})

	if _, err := svc.RestoreProviderSnapshot(context.Background(), "0123456789abcdef"); err == nil {
		t.Fatal("RestoreProviderSnapshot accepted a non-NRCC archive")
	}
	assertRestoredSet(t, dataDir)
	assertNoResticRestoreStaging(t, dataDir)
	entries, err := os.ReadDir(svc.backupDir)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("invalid snapshot created local backup state: %v", entries)
	}
}
