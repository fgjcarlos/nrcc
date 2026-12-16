package service

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/fgjcarlos/nrcc/internal/model"
)

// TestBackupIncludesTLSFilesAndRestoresThemPrivate pins S7: the uploaded TLS
// material rides along in the backup (like settings.js) and comes back with
// private permissions, so a restore onto a clean volume keeps TLS working.
func TestBackupIncludesTLSFilesAndRestoresThemPrivate(t *testing.T) {
	dataDir := t.TempDir()
	pair := newTLSTestPair(t)
	writeTestFile(t, filepath.Join(dataDir, "flows.json"), `[]`)
	svc := NewIsolatedConfigService(dataDir)
	keyPath, err := svc.StoreTLSFile("key", pair.keyPEM)
	if err != nil {
		t.Fatalf("store key: %v", err)
	}
	certPath, err := svc.StoreTLSFile("cert", pair.certPEM)
	if err != nil {
		t.Fatalf("store cert: %v", err)
	}

	backups := NewBackupService(dataDir)
	backup, err := backups.CreateTyped(model.BackupTypeManual, "tls")
	if err != nil {
		t.Fatalf("CreateTyped: %v", err)
	}
	if err := os.RemoveAll(filepath.Join(dataDir, "tls")); err != nil {
		t.Fatal(err)
	}
	if err := backups.Restore(backup.ID); err != nil {
		t.Fatalf("Restore: %v", err)
	}

	for path, want := range map[string][]byte{keyPath: pair.keyPEM, certPath: pair.certPEM} {
		name := filepath.Base(path)
		// #nosec G304 -- path is rooted to t.TempDir().
		got, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("restored %s: %v", name, err)
		}
		if string(got) != string(want) {
			t.Errorf("restored %s differs from the original", name)
		}
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Errorf("restored %s mode = %v, want 0600", name, info.Mode().Perm())
		}
	}
	dirInfo, err := os.Stat(filepath.Join(dataDir, "tls"))
	if err != nil {
		t.Fatal(err)
	}
	if dirInfo.Mode().Perm() != 0o700 {
		t.Errorf("restored tls dir mode = %v, want 0700", dirInfo.Mode().Perm())
	}
}
