package service

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestResolveNpmBinPrefersNpmBinEnv verifies that NPM_BIN env var takes precedence
// over PATH lookups and candidate paths.
func TestResolveNpmBinPrefersNpmBinEnv(t *testing.T) {
	t.Setenv("NPM_BIN", "/custom/path/npm")

	got := resolveNpmBin()
	want := "/custom/path/npm"
	if got != want {
		t.Errorf("resolveNpmBin() = %q; want %q", got, want)
	}
}

// TestNpmInstallRejectsInvalidPackage verifies that Install returns an error
// wrapping ErrInvalidPackageName before ever invoking npm.
func TestNpmInstallRejectsInvalidPackage(t *testing.T) {
	pm := NewNpmPackageManager(t.TempDir())

	err := pm.Install(context.Background(), "evil; rm -rf /")
	if err == nil {
		t.Fatal("Install: expected error for invalid package name, got nil")
	}
	if !errors.Is(err, ErrInvalidPackageName) {
		t.Errorf("Install: expected ErrInvalidPackageName, got: %v", err)
	}
}

// TestLibraryCheckPropagatesNpmError verifies that Check returns a non-nil error
// when the npm binary cannot run, instead of silently swallowing it.
// This covers the swallowed-error bug from the previous Check implementation.
func TestLibraryCheckPropagatesNpmError(t *testing.T) {
	pm := &NpmPackageManager{
		WorkDir: t.TempDir(),
		Bin:     "/nonexistent/definitely-not-npm",
	}

	svc := NewLibraryServiceWithPackageManager(t.TempDir(), pm)

	ok, err := svc.Check(context.Background(), "express")
	if ok {
		t.Error("Check: expected false when npm binary is missing, got true")
	}
	if err == nil {
		t.Error("Check: expected non-nil error when npm binary is missing, got nil (swallowed error bug)")
	}
}

// TestNpmInstallErrorCarriesNpmStderr pins issue #1167: the Libraries page
// shows why a default package could not be installed, so the error must carry
// npm's own message rather than only the exit status.
func TestNpmInstallErrorCarriesNpmStderr(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "npm")
	script := "#!/bin/sh\n[ \"$1\" = --version ] && exit 0\necho 'npm error code ENOTFOUND' >&2\nexit 1\n"
	// #nosec G306 -- a fake npm must be executable.
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	pm := &NpmPackageManager{WorkDir: dir, Bin: bin}
	err := pm.Install(context.Background(), "node-red-contrib-x@1.0.0")
	if err == nil || !strings.Contains(err.Error(), "npm error code ENOTFOUND") {
		t.Fatalf("Install error = %v, want npm stderr in it", err)
	}
}

// TestNpmInstallSaveExact pins issue #1167: a default package is declared with
// its exact version, so a restore's dependency sync reinstalls the pin, while
// operator installs keep npm's default range.
func TestNpmInstallSaveExact(t *testing.T) {
	for _, exact := range []bool{false, true} {
		dir := t.TempDir()
		bin := filepath.Join(dir, "npm")
		script := "#!/bin/sh\n[ \"$1\" = --version ] && exit 0\necho \"$@\" > \"$(dirname \"$0\")/args\"\n"
		// #nosec G306 -- a fake npm must be executable.
		if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
			t.Fatal(err)
		}
		pm := &NpmPackageManager{WorkDir: dir, Bin: bin, SaveExact: exact}
		if err := pm.Install(context.Background(), "node-red-contrib-x@1.0.0"); err != nil {
			t.Fatalf("Install: %v", err)
		}
		args, err := os.ReadFile(filepath.Join(dir, "args")) // #nosec G304 -- test temp dir
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(string(args), "--save-exact"); got != exact {
			t.Fatalf("SaveExact=%v: npm args %q", exact, args)
		}
	}
}
