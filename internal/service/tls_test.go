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

	want := filepath.Join(dir, "tls", "key.pem")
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

func TestStoreTLSFile_UsesFixedNamesAndReplacesPreviousFile(t *testing.T) {
	dir := t.TempDir()
	svc := NewIsolatedConfigService(dir)
	first, second := newTLSTestPair(t), newTLSTestPair(t)

	for kind, name := range map[string]string{"cert": "cert.pem", "ca": "ca.pem"} {
		got, err := svc.StoreTLSFile(kind, first.certPEM)
		if err != nil {
			t.Fatalf("StoreTLSFile(%s): %v", kind, err)
		}
		if filepath.Base(got) != name {
			t.Errorf("%s stored as %q, want %q", kind, filepath.Base(got), name)
		}
	}
	if _, err := svc.StoreTLSFile("cert", second.certPEM); err != nil {
		t.Fatalf("replace cert: %v", err)
	}
	// #nosec G304 -- path is rooted to t.TempDir().
	stored, _ := os.ReadFile(filepath.Join(dir, "tls", "cert.pem"))
	if string(stored) != string(second.certPEM) {
		t.Errorf("a second upload must replace the file")
	}
	entries, _ := os.ReadDir(filepath.Join(dir, "tls"))
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".") {
			t.Errorf("temporary file left behind: %s", entry.Name())
		}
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

	got, err := svc.StoreTLSFile("key", newTLSTestPair(t).keyPEM)
	if err != nil {
		t.Fatalf("StoreTLSFile: %v", err)
	}
	if got != "/data/tls/key.pem" {
		t.Fatalf("path = %q, want the container path /data/tls/key.pem", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "tls", "key.pem")); err != nil {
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
