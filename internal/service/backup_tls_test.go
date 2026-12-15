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
	if _, err := svc.StoreTLSFile("key", pair.keyPEM); err != nil {
		t.Fatalf("store key: %v", err)
	}
	if _, err := svc.StoreTLSFile("cert", pair.certPEM); err != nil {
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

	for name, want := range map[string][]byte{"key.pem": pair.keyPEM, "cert.pem": pair.certPEM} {
		path := filepath.Join(dataDir, "tls", name)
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
