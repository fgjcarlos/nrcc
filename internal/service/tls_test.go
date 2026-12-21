package service

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fgjcarlos/nrcc/internal/model"
)

func TestStoreTLSFile_WritesPrivateFileUnderTLSDir(t *testing.T) {
	dir := t.TempDir()
	svc := NewIsolatedConfigService(dir)
	pair := newTLSTestPair(t)

	got, err := svc.StoreTLSFile("key", pair.keyPEM)
	if err != nil {
		t.Fatalf("StoreTLSFile: %v", err)
	}

	want := filepath.Join(dir, "tls", tlsStoredName("key", pair.keyPEM))
	if got != want {
		t.Fatalf("path = %q, want the host path %q", got, want)
	}
	if strings.Contains(got, "uploads") {
		t.Fatalf("TLS material must never live under uploads: %q", got)
	}
	info, err := os.Stat(want)
	if err != nil {
		t.Fatalf("stat stored file: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("file mode = %v, want 0600", info.Mode().Perm())
	}
	dirInfo, err := os.Stat(filepath.Join(dir, "tls"))
	if err != nil {
		t.Fatalf("stat tls dir: %v", err)
	}
	if dirInfo.Mode().Perm() != 0o700 {
		t.Errorf("dir mode = %v, want 0700", dirInfo.Mode().Perm())
	}
	// #nosec G304 -- want is rooted to t.TempDir().
	stored, err := os.ReadFile(want)
	if err != nil || string(stored) != string(pair.keyPEM) {
		t.Fatalf("stored content differs (err=%v)", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "uploads")); !os.IsNotExist(err) {
		t.Errorf("uploads directory must not be touched (err=%v)", err)
	}
}

func TestStoreTLSFile_UsesContentAddressedNamesPerKind(t *testing.T) {
	dir := t.TempDir()
	svc := NewIsolatedConfigService(dir)
	first, second := newTLSTestPair(t), newTLSTestPair(t)

	for kind, stem := range map[string]string{"cert": "cert", "ca": "ca"} {
		got, err := svc.StoreTLSFile(kind, first.certPEM)
		if err != nil {
			t.Fatalf("StoreTLSFile(%s): %v", kind, err)
		}
		if want := tlsStoredName(stem, first.certPEM); filepath.Base(got) != want {
			t.Errorf("%s stored as %q, want %q", kind, filepath.Base(got), want)
		}
	}
	secondPath, err := svc.StoreTLSFile("cert", second.certPEM)
	if err != nil {
		t.Fatalf("second cert: %v", err)
	}
	if filepath.Base(secondPath) == tlsStoredName("cert", first.certPEM) {
		t.Errorf("a different upload must get a different name, got %q", filepath.Base(secondPath))
	}
	// #nosec G304 -- path is rooted to t.TempDir().
	stored, _ := os.ReadFile(secondPath)
	if string(stored) != string(second.certPEM) {
		t.Errorf("the new path must hold the new content")
	}
	entries, _ := os.ReadDir(filepath.Join(dir, "tls"))
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".") {
			t.Errorf("temporary file left behind: %s", entry.Name())
		}
	}
}

func tlsFileExists(t *testing.T, p string) bool {
	t.Helper()
	_, err := os.Stat(p)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return err == nil
}

// An upload never replaces the file the stored configuration points at.
func TestStoreTLSFile_KeepsTheReferencedFileByteIdentical(t *testing.T) {
	dir := t.TempDir()
	svc := NewIsolatedConfigService(dir)
	original := newTLSTestPair(t)
	https := configureTLSPair(t, svc, dir, original)

	next, err := svc.StoreTLSFile("key", newTLSTestPair(t).keyPEM)
	if err != nil {
		t.Fatal(err)
	}
	if next == https.Key {
		t.Fatalf("the new upload reused the active path %q", next)
	}
	// #nosec G304 -- path is rooted to t.TempDir().
	got, err := os.ReadFile(https.Key)
	if err != nil || string(got) != string(original.keyPEM) {
		t.Fatalf("the active file changed or vanished (err=%v)", err)
	}
}

func TestStoreTLSFile_PrunesAnUnreferencedOlderUploadOfTheSameKind(t *testing.T) {
	dir := t.TempDir()
	svc := NewIsolatedConfigService(dir)
	first, err := svc.StoreTLSFile("key", newTLSTestPair(t).keyPEM)
	if err != nil {
		t.Fatal(err)
	}
	second, err := svc.StoreTLSFile("key", newTLSTestPair(t).keyPEM)
	if err != nil {
		t.Fatal(err)
	}
	if tlsFileExists(t, first) {
		t.Errorf("the unreferenced older upload must be pruned: %s", first)
	}
	if !tlsFileExists(t, second) {
		t.Errorf("the new upload must stay: %s", second)
	}
}

func TestStoreTLSFile_KeepsAReferencedLegacyFixedNameFile(t *testing.T) {
	dir := t.TempDir()
	svc := NewIsolatedConfigService(dir)
	pair := newTLSTestPair(t)
	tlsDir := filepath.Join(dir, "tls")
	if err := os.MkdirAll(tlsDir, 0o700); err != nil {
		t.Fatal(err)
	}
	legacyKey := writeTLSFixture(t, tlsDir, "key"+".pem", pair.keyPEM)
	legacyCert := writeTLSFixture(t, tlsDir, "cert"+".pem", pair.certPEM)
	cfg := model.DefaultNodeRedConfig()
	cfg.Https = &model.HttpsConfig{Key: legacyKey, Cert: legacyCert}
	if err := svc.Save(cfg); err != nil {
		t.Fatal(err)
	}

	if _, err := svc.StoreTLSFile("key", newTLSTestPair(t).keyPEM); err != nil {
		t.Fatal(err)
	}
	if !tlsFileExists(t, legacyKey) || !tlsFileExists(t, legacyCert) {
		t.Fatalf("referenced legacy fixed-name files must be kept")
	}

	// Once the configuration moves on, the legacy key is an ordinary stale upload.
	cfg = model.DefaultNodeRedConfig()
	if err := svc.Save(cfg); err != nil {
		t.Fatal(err)
	}
	if tlsFileExists(t, legacyKey) || tlsFileExists(t, legacyCert) {
		t.Fatalf("a save that drops the https block prunes the legacy files it stopped referencing")
	}
	// Stale legacy files that reappear (for example from a restored backup)
	// are pruned by the next upload of their own kind only.
	writeTLSFixture(t, tlsDir, filepath.Base(legacyKey), pair.keyPEM)
	writeTLSFixture(t, tlsDir, filepath.Base(legacyCert), pair.certPEM)
	if _, err := svc.StoreTLSFile("key", newTLSTestPair(t).keyPEM); err != nil {
		t.Fatal(err)
	}
	if tlsFileExists(t, legacyKey) {
		t.Errorf("an unreferenced legacy file is pruned like any stored upload")
	}
	if !tlsFileExists(t, legacyCert) {
		t.Errorf("a file of another kind must never be pruned by a key upload")
	}
}

func TestStoreTLSFile_NeverRemovesOtherKindsOrForeignFiles(t *testing.T) {
	dir := t.TempDir()
	svc := NewIsolatedConfigService(dir)
	pair := newTLSTestPair(t)
	tlsDir := filepath.Join(dir, "tls")
	other, err := svc.StoreTLSFile("cert", pair.certPEM)
	if err != nil {
		t.Fatal(err)
	}
	keep := []string{
		other,
		writeTLSFixture(t, tlsDir, "my-cert.pem", pair.certPEM),
		writeTLSFixture(t, tlsDir, "key-notes.pem", pair.keyPEM),
		writeTLSFixture(t, tlsDir, "key-0123456789ab.txt", pair.keyPEM),
		writeTLSFixture(t, tlsDir, "key-0123456789zz.pem", pair.keyPEM),
		writeTLSFixture(t, tlsDir, "keyring.pem", pair.keyPEM),
	}

	if _, err := svc.StoreTLSFile("key", newTLSTestPair(t).keyPEM); err != nil {
		t.Fatal(err)
	}
	for _, p := range keep {
		if !tlsFileExists(t, p) {
			t.Errorf("%s must never be removed", filepath.Base(p))
		}
	}
}

func TestStoreTLSFile_SameContentTwiceYieldsTheSamePath(t *testing.T) {
	dir := t.TempDir()
	svc := NewIsolatedConfigService(dir)
	pair := newTLSTestPair(t)

	first, err := svc.StoreTLSFile("key", pair.keyPEM)
	if err != nil {
		t.Fatal(err)
	}
	second, err := svc.StoreTLSFile("key", pair.keyPEM)
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Errorf("same content gave %q then %q", first, second)
	}
	if !tlsFileExists(t, second) {
		t.Errorf("the re-uploaded file must exist")
	}
}

func TestStoreTLSFile_RejectsInvalidInputWithoutWriting(t *testing.T) {
	pair := newTLSTestPair(t)
	cases := []struct {
		name string
		kind string
		data []byte
		want error
	}{
		{"unknown kind", "pfx", pair.keyPEM, ErrTLSUnknownKind},
		{"not pem", "key", []byte("just text"), ErrTLSInvalidPEM},
		{"empty", "cert", nil, ErrTLSInvalidPEM},
		{"certificate sent as key", "key", pair.certPEM, ErrTLSInvalidPEM},
		{"key sent as certificate", "cert", pair.keyPEM, ErrTLSInvalidPEM},
		{"key sent as ca", "ca", pair.keyPEM, ErrTLSInvalidPEM},
		{"garbage certificate", "cert", []byte("-----BEGIN CERTIFICATE-----\nAAAA\n-----END CERTIFICATE-----\n"), ErrTLSInvalidPEM},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			svc := NewIsolatedConfigService(dir)
			_, err := svc.StoreTLSFile(tc.kind, tc.data)
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			if _, statErr := os.Stat(filepath.Join(dir, "tls")); !os.IsNotExist(statErr) {
				t.Errorf("a rejected upload must not create the tls directory (err=%v)", statErr)
			}
		})
	}
}

func TestStoreTLSFile_DockerReturnsTheContainerPath(t *testing.T) {
	dir := t.TempDir()
	svc := NewIsolatedConfigService(dir)
	svc.detectNodeRed = func() model.NodeRedEnvironment {
		return model.NodeRedEnvironment{Detected: true, Mode: model.InstallationModeDocker, UserDir: dir}
	}

	pair := newTLSTestPair(t)
	got, err := svc.StoreTLSFile("key", pair.keyPEM)
	if err != nil {
		t.Fatalf("StoreTLSFile: %v", err)
	}
	name := tlsStoredName("key", pair.keyPEM)
	if got != "/data/tls/"+name {
		t.Fatalf("path = %q, want the container path /data/tls/%s", got, name)
	}
	if _, err := os.Stat(filepath.Join(dir, "tls", name)); err != nil {
		t.Fatalf("the file must live in the host dataDir: %v", err)
	}
}

func TestStoreTLSFile_DockerWithoutASharedMountIsRejectedWithoutWriting(t *testing.T) {
	dir := t.TempDir()
	svc := NewIsolatedConfigService(dir)
	svc.detectNodeRed = func() model.NodeRedEnvironment {
		return model.NodeRedEnvironment{Detected: true, Mode: model.InstallationModeDocker, UserDir: t.TempDir()}
	}

	_, err := svc.StoreTLSFile("key", newTLSTestPair(t).keyPEM)
	if !errors.Is(err, ErrTLSPathUnmappable) {
		t.Fatalf("err = %v, want ErrTLSPathUnmappable", err)
	}
	if _, statErr := os.Stat(filepath.Join(dir, "tls")); !os.IsNotExist(statErr) {
		t.Errorf("nothing may be written when Node-RED cannot see the file (err=%v)", statErr)
	}
}
