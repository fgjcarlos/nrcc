package service

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/fgjcarlos/nrcc/internal/model"
)

// B2: a symlinked <dataDir>/tls must never be followed.
func TestStoreTLSFile_RefusesASymlinkedTLSDirectory(t *testing.T) {
	dir, outside := t.TempDir(), t.TempDir()
	if err := os.Chmod(outside, 0o755); err != nil { //nolint:gosec // the test needs a known, non-private mode to prove it is left alone.
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "tls")); err != nil {
		t.Fatal(err)
	}

	_, err := NewIsolatedConfigService(dir).StoreTLSFile("key", newTLSTestPair(t).keyPEM)
	if !errors.Is(err, ErrTLSDirUnsafe) {
		t.Fatalf("err = %v, want ErrTLSDirUnsafe", err)
	}
	entries, _ := os.ReadDir(outside)
	if len(entries) != 0 {
		t.Errorf("nothing may be written through the symlink, found %d entries", len(entries))
	}
	info, err := os.Stat(outside)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o755 {
		t.Errorf("the symlink target's mode changed to %v", info.Mode().Perm())
	}
}

func TestStoreTLSFile_RefusesATLSPathThatIsAFile(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "tls"), "not a directory")
	_, err := NewIsolatedConfigService(dir).StoreTLSFile("key", newTLSTestPair(t).keyPEM)
	if !errors.Is(err, ErrTLSDirUnsafe) {
		t.Fatalf("err = %v, want ErrTLSDirUnsafe", err)
	}
}

// A1: restore must leave tls/ private even when it already existed open.
func TestRestoreTightensAnExistingTLSDirectory(t *testing.T) {
	dataDir := t.TempDir()
	pair := newTLSTestPair(t)
	writeTestFile(t, filepath.Join(dataDir, "flows.json"), `[]`)
	if _, err := NewIsolatedConfigService(dataDir).StoreTLSFile("key", pair.keyPEM); err != nil {
		t.Fatal(err)
	}
	backups := NewBackupService(dataDir)
	backup, err := backups.CreateTyped(model.BackupTypeManual, "tls-mode")
	if err != nil {
		t.Fatal(err)
	}
	tlsDir := filepath.Join(dataDir, "tls")
	if err := os.Chmod(tlsDir, 0o777); err != nil { //nolint:gosec // the test needs an open directory to prove restore closes it.
		t.Fatal(err)
	}

	if err := backups.Restore(backup.ID); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	info, err := os.Lstat(tlsDir)
	if err != nil {
		t.Fatal(err)
	}
	if !info.IsDir() || info.Mode().Perm() != 0o700 {
		t.Errorf("restored tls dir = %v (dir=%v), want a 0700 directory", info.Mode().Perm(), info.IsDir())
	}
}

func TestRestoreRefusesASymlinkedTLSDirectory(t *testing.T) {
	dataDir, outside := t.TempDir(), t.TempDir()
	pair := newTLSTestPair(t)
	writeTestFile(t, filepath.Join(dataDir, "flows.json"), `[]`)
	if _, err := NewIsolatedConfigService(dataDir).StoreTLSFile("key", pair.keyPEM); err != nil {
		t.Fatal(err)
	}
	backups := NewBackupService(dataDir)
	backup, err := backups.CreateTyped(model.BackupTypeManual, "tls-symlink")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(dataDir, "tls"), filepath.Join(outside, "moved")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dataDir, "tls")); err != nil {
		t.Fatal(err)
	}

	if err := backups.Restore(backup.ID); err == nil {
		t.Fatal("restore must not publish TLS files through a symlinked tls directory")
	}
	if _, err := os.Stat(filepath.Join(outside, "key.pem")); !os.IsNotExist(err) {
		t.Errorf("a key was written through the symlink (err=%v)", err)
	}
}

// A2: a re-upload at an unchanged path skips the save-time check, so the
// upload itself must keep the configured pair consistent.
func configureTLSPair(t *testing.T, svc *ConfigService, dir string, pair tlsTestPair) *model.HttpsConfig {
	t.Helper()
	keyPath, err := svc.StoreTLSFile("key", pair.keyPEM)
	if err != nil {
		t.Fatal(err)
	}
	certPath, err := svc.StoreTLSFile("cert", pair.certPEM)
	if err != nil {
		t.Fatal(err)
	}
	cfg := model.DefaultNodeRedConfig()
	cfg.Https = &model.HttpsConfig{Key: keyPath, Cert: certPath}
	if err := svc.Save(cfg); err != nil {
		t.Fatalf("configure TLS: %v", err)
	}
	return cfg.Https
}

func TestStoreTLSFile_RejectsAMismatchedReuploadAndKeepsTheOldFile(t *testing.T) {
	for _, kind := range []string{"key", "cert"} {
		t.Run(kind, func(t *testing.T) {
			dir := t.TempDir()
			svc := NewIsolatedConfigService(dir)
			pair, other := newTLSTestPair(t), newTLSTestPair(t)
			https := configureTLSPair(t, svc, dir, pair)
			target, wrongContent, field := https.Key, other.keyPEM, "httpsKey"
			if kind == "cert" {
				target, wrongContent, field = https.Cert, other.certPEM, "httpsCert"
			}
			before := readFileString(t, target)

			_, err := svc.StoreTLSFile(kind, wrongContent)

			if !errors.Is(err, ErrTLSPairMismatch) {
				t.Fatalf("err = %v, want ErrTLSPairMismatch", err)
			}
			mustFailNaming(t, err, field, "does not match")
			if readFileString(t, target) != before {
				t.Errorf("a rejected upload must leave the existing %s untouched", kind)
			}
		})
	}
}

func TestStoreTLSFile_AcceptsAMatchingReuploadAndUnconfiguredUploads(t *testing.T) {
	dir := t.TempDir()
	svc := NewIsolatedConfigService(dir)
	pair := newTLSTestPair(t)
	configureTLSPair(t, svc, dir, pair)

	// Same key again: still a pair.
	if _, err := svc.StoreTLSFile("key", pair.keyPEM); err != nil {
		t.Fatalf("a matching re-upload must pass: %v", err)
	}
	// The CA is not part of the pair.
	if _, err := svc.StoreTLSFile("ca", newTLSTestPair(t).certPEM); err != nil {
		t.Fatalf("a CA upload must pass: %v", err)
	}

	// Nothing configured: the first upload of each half has nothing to match.
	fresh := NewIsolatedConfigService(t.TempDir())
	if _, err := fresh.StoreTLSFile("key", newTLSTestPair(t).keyPEM); err != nil {
		t.Fatalf("first key upload must pass: %v", err)
	}
	if _, err := fresh.StoreTLSFile("cert", newTLSTestPair(t).certPEM); err != nil {
		t.Fatalf("first cert upload must pass: %v", err)
	}
}

// An encrypted key cannot be matched until the operator enters its
// passphrase, so it is never rejected on upload.
func TestStoreTLSFile_DoesNotRejectAnEncryptedKeyItCannotOpen(t *testing.T) {
	dir := t.TempDir()
	svc := NewIsolatedConfigService(dir)
	configureTLSPair(t, svc, dir, newTLSTestPair(t))
	replacement := newTLSTestPair(t)
	encrypted := encryptPKCS8(t, replacement.keyDER, tlsTestPassphrase)

	if _, err := svc.StoreTLSFile("key", encrypted); err != nil {
		t.Fatalf("an encrypted key must be accepted: %v", err)
	}
}

// A3: the dry-run check is consistent with save/apply.
func TestValidateChange_ChecksTheFilesOfAChangedHTTPSBlock(t *testing.T) {
	dir := t.TempDir()
	svc := NewIsolatedConfigService(dir)
	missing := filepath.Join(dir, "missing.pem")

	cfg := model.DefaultNodeRedConfig()
	cfg.Https = &model.HttpsConfig{Key: missing, Cert: missing}
	mustFailNaming(t, svc.ValidateChange(cfg, true), "httpsKey", "not found")
	if err := svc.ValidateChange(cfg, false); err != nil {
		t.Fatalf("without file access the TLS files are not inspected: %v", err)
	}

	keyPath, certPath := writeTLSPair(t, dir)
	cfg.Https = &model.HttpsConfig{Key: keyPath, Cert: certPath}
	if err := svc.ValidateChange(cfg, true); err != nil {
		t.Fatalf("a valid pair must pass: %v", err)
	}
}

func TestValidateChange_DoesNotRecheckAnUnchangedBlockAndKeepsTheStoredPassphrase(t *testing.T) {
	dir := t.TempDir()
	svc := NewIsolatedConfigService(dir)
	keyPath, certPath := writeTLSPair(t, dir)
	cfg := model.DefaultNodeRedConfig()
	cfg.Https = &model.HttpsConfig{Key: keyPath, Cert: certPath, Passphrase: tlsTestPassphrase}
	if err := svc.Save(cfg); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(keyPath); err != nil {
		t.Fatal(err)
	}

	// The form echoes the block without the write-only passphrase.
	echoed := model.DefaultNodeRedConfig()
	echoed.Https = &model.HttpsConfig{Key: keyPath, Cert: certPath}
	if err := svc.ValidateChange(echoed, true); err != nil {
		t.Fatalf("an unchanged https block must not be re-checked: %v", err)
	}
}
