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
	if _, err := os.Stat(filepath.Join(outside, tlsStoredName("key", pair.keyPEM))); !os.IsNotExist(err) {
		t.Errorf("a key was written through the symlink (err=%v)", err)
	}
}

// configureTLSPair uploads a pair and saves an https block pointing at it.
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

// Uploads only check the PEM kind: a pair that no longer matches is reported
// when it is saved, applied or validated, so replacing the key and then the
// certificate (the usual rotation) never deadlocks on the first upload.
func TestStoreTLSFile_RotatingKeyThenCertNeverRejectsAnUpload(t *testing.T) {
	dir := t.TempDir()
	svc := NewIsolatedConfigService(dir)
	https := configureTLSPair(t, svc, dir, newTLSTestPair(t))
	next := newTLSTestPair(t)

	if _, err := svc.StoreTLSFile("key", next.keyPEM); err != nil {
		t.Fatalf("a new key must be accepted even though the old cert is still there: %v", err)
	}
	if _, err := svc.StoreTLSFile("cert", next.certPEM); err != nil {
		t.Fatalf("a new cert must be accepted: %v", err)
	}

	cfg := model.DefaultNodeRedConfig()
	cfg.Https = https
	if err := svc.Save(cfg); err != nil {
		t.Fatalf("the rotated pair must save: %v", err)
	}
}

func TestSave_ReChecksManagedTLSFilesEvenWhenTheBlockIsUnchanged(t *testing.T) {
	dir := t.TempDir()
	svc := NewIsolatedConfigService(dir)
	https := configureTLSPair(t, svc, dir, newTLSTestPair(t))

	// Only the managed certificate file is replaced on disk: the pair is now broken.
	writeTLSFixture(t, filepath.Dir(https.Cert), filepath.Base(https.Cert), newTLSTestPair(t).certPEM)

	cfg := model.DefaultNodeRedConfig()
	cfg.Https = https
	cfg.UIPort, cfg.Port = 1881, 1881 // an unrelated change
	mustFailNaming(t, svc.Save(cfg), "httpsKey", "does not match", "httpsCert")
	mustFailNaming(t, svc.ValidateChange(cfg, true), "httpsKey", "does not match")
	if err := svc.ValidateChange(cfg, false); err != nil {
		t.Fatalf("without file access nothing is inspected: %v", err)
	}
}

func TestSave_ReChecksAManagedMissingFile(t *testing.T) {
	dir := t.TempDir()
	svc := NewIsolatedConfigService(dir)
	https := configureTLSPair(t, svc, dir, newTLSTestPair(t))
	if err := os.Remove(https.Cert); err != nil {
		t.Fatal(err)
	}
	cfg := model.DefaultNodeRedConfig()
	cfg.Https = https
	cfg.UIPort, cfg.Port = 1881, 1881
	mustFailNaming(t, svc.Save(cfg), "httpsCert", "not found")
}

func TestSave_DoesNotRecheckAnExternalHandWrittenBlockThatIsUnchanged(t *testing.T) {
	dir := t.TempDir()
	svc := NewIsolatedConfigService(dir)
	external := &model.HttpsConfig{Key: filepath.Join(t.TempDir(), "gone-key"), Cert: filepath.Join(t.TempDir(), "gone-cert")}
	if _, err := svc.Update(func(c *model.NodeRedConfig) error { c.Https = external; return nil }); err != nil {
		t.Fatal(err)
	}

	cfg := model.DefaultNodeRedConfig()
	cfg.Https = external
	cfg.UIPort, cfg.Port = 1881, 1881
	if err := svc.Save(cfg); err != nil {
		t.Fatalf("an unrelated save must not be blocked by an external file NRCC cannot judge: %v", err)
	}
	if err := svc.ValidateChange(cfg, true); err != nil {
		t.Fatalf("nor must a dry-run: %v", err)
	}
}

func TestIsManagedTLSPath(t *testing.T) {
	dir := t.TempDir()
	svc := NewIsolatedConfigService(dir)
	native := model.NodeRedEnvironment{}
	docker := model.NodeRedEnvironment{Mode: model.InstallationModeDocker, UserDir: dir}
	for name, tc := range map[string]struct {
		env  model.NodeRedEnvironment
		path string
		want bool
	}{
		"native inside tls":        {native, filepath.Join(dir, "tls", "key.pem"), true},
		"native sibling":           {native, filepath.Join(dir, "uploads", "key.pem"), false},
		"native traversal":         {native, filepath.Join(dir, "tls", "..", "settings.js"), false},
		"native external":          {native, "/etc/ssl/private/key.pem", false},
		"native relative":          {native, "tls/key.pem", false},
		"docker mapped":            {docker, "/data/tls/key.pem", true},
		"docker traversal":         {docker, "/data/tls/../settings.js", false},
		"docker outside the mount": {docker, "/etc/ssl/key.pem", false},
	} {
		t.Run(name, func(t *testing.T) {
			if got := svc.isManagedTLSPath(tc.env, tc.path); got != tc.want {
				t.Errorf("isManagedTLSPath(%q) = %v, want %v", tc.path, got, tc.want)
			}
		})
	}
}

// A symlink that stays inside the data directory is still refused: it could
// aim the key at the publicly served uploads directory.
func TestStoreTLSFile_RefusesATLSSymlinkInsideTheDataDirectory(t *testing.T) {
	dir := t.TempDir()
	uploads := filepath.Join(dir, "uploads")
	if err := os.Mkdir(uploads, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(uploads, filepath.Join(dir, "tls")); err != nil {
		t.Fatal(err)
	}
	_, err := NewIsolatedConfigService(dir).StoreTLSFile("key", newTLSTestPair(t).keyPEM)
	if !errors.Is(err, ErrTLSDirUnsafe) {
		t.Fatalf("err = %v, want ErrTLSDirUnsafe", err)
	}
	if entries, _ := os.ReadDir(uploads); len(entries) != 0 {
		t.Errorf("the key reached the uploads directory: %d entries", len(entries))
	}
}

// An encrypted key is accepted on upload; its passphrase is checked at save.
func TestStoreTLSFile_AcceptsAnEncryptedKey(t *testing.T) {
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

// R1: the destination of a TLS restore is bound to the tls directory that was
// verified, not re-resolved by name for every file. A tls -> uploads symlink
// swapped in mid-restore (uploads is served publicly) must not receive a key.
func TestRestoreKeepsWritingToTheVerifiedTLSDirectoryWhenItIsSwappedForASymlink(t *testing.T) {
	dataDir := t.TempDir()
	pair := newTLSTestPair(t)
	writeTestFile(t, filepath.Join(dataDir, "flows.json"), `[]`)
	svc := NewIsolatedConfigService(dataDir)
	for kind, data := range map[string][]byte{"key": pair.keyPEM, "cert": pair.certPEM, "ca": pair.certPEM} {
		if _, err := svc.StoreTLSFile(kind, data); err != nil {
			t.Fatal(err)
		}
	}
	uploads := filepath.Join(dataDir, "uploads")
	if err := os.MkdirAll(uploads, 0o750); err != nil {
		t.Fatal(err)
	}
	backups := NewBackupService(dataDir)
	backup, err := backups.CreateTyped(model.BackupTypeManual, "tls-race")
	if err != nil {
		t.Fatal(err)
	}
	// An attacker's rename can only keep the verified directory alive: it is
	// the swap target that must stay empty.
	previous := restoreSwapHook
	swapped := false
	restoreSwapHook = func(rel string) error {
		if swapped || !isTLSArchivePath(rel) {
			return nil
		}
		swapped = true
		tlsDir := filepath.Join(dataDir, "tls")
		if err := os.Rename(tlsDir, filepath.Join(dataDir, "tls-moved")); err != nil {
			return err
		}
		return os.Symlink(uploads, tlsDir)
	}
	t.Cleanup(func() { restoreSwapHook = previous })

	if err := backups.Restore(backup.ID); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if !swapped {
		t.Fatal("the hook never ran")
	}
	if entries, _ := os.ReadDir(uploads); len(entries) != 0 {
		t.Errorf("TLS material reached the publicly served uploads directory: %d entries", len(entries))
	}
	moved, _ := os.ReadDir(filepath.Join(dataDir, "tls-moved"))
	if len(moved) != 3 {
		t.Errorf("the remaining files must land in the verified directory, found %d of 3", len(moved))
	}
}

func TestRestoreOfAnExistingTLSFileKeepsThePreviousOneForRollback(t *testing.T) {
	dataDir := t.TempDir()
	pair, later := newTLSTestPair(t), newTLSTestPair(t)
	writeTestFile(t, filepath.Join(dataDir, "flows.json"), `[]`)
	svc := NewIsolatedConfigService(dataDir)
	keyPath, err := svc.StoreTLSFile("key", pair.keyPEM)
	if err != nil {
		t.Fatal(err)
	}
	backups := NewBackupService(dataDir)
	backup, err := backups.CreateTyped(model.BackupTypeManual, "tls-keep")
	if err != nil {
		t.Fatal(err)
	}
	// Uploads get their own name, so the file the restore will overwrite is
	// changed on disk directly.
	writeTLSFixture(t, filepath.Dir(keyPath), filepath.Base(keyPath), later.keyPEM)

	// Interrupt right after the TLS file is published: the rollback Restore
	// runs must bring the newer key back.
	previous := restoreSwapHook
	restoreSwapHook = func(rel string) error {
		if isTLSArchivePath(rel) {
			return errors.New("simulated process death")
		}
		return nil
	}
	t.Cleanup(func() { restoreSwapHook = previous })
	if err := backups.Restore(backup.ID); err == nil {
		t.Fatal("expected the simulated interruption")
	}
	if got := readFileString(t, keyPath); got != string(later.keyPEM) {
		t.Errorf("rollback must restore the key that was there before the restore")
	}
	info, err := os.Stat(keyPath)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("key mode after rollback = %v (err=%v), want 0600", info, err)
	}
}
