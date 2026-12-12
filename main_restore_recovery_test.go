package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestRecoverRestoreAtBootFailsClosed covers boot recovery: a rollback that fails is
// returned to main, which exits before Node-RED starts, and the journal stays.
func TestRecoverRestoreAtBootFailsClosed(t *testing.T) {
	dataDir := t.TempDir()
	// A non-empty directory where flows.json must be restored fails for root too.
	if err := os.MkdirAll(filepath.Join(dataDir, "flows.json"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "flows.json", "blocker"), []byte("x"), 0o600); err != nil { // #nosec G306 -- test fixture.
		t.Fatal(err)
	}
	staging := filepath.Join(dataDir, "restore-staging-stuck")
	if err := os.MkdirAll(filepath.Join(staging, ".replaced"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(staging, ".replaced", "flows.json"), []byte("OLD"), 0o600); err != nil { // #nosec G306 -- test fixture.
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(staging, ".applied"), []byte("keep\tflows.json\n"), 0o600); err != nil { // #nosec G306 -- test fixture.
		t.Fatal(err)
	}

	err := recoverRestoreAtBoot(dataDir)
	if err == nil || !strings.Contains(err.Error(), "restore-staging-stuck") {
		t.Fatalf("recoverRestoreAtBoot error = %v, want a failure naming the staging dir", err)
	}
	if _, statErr := os.Stat(filepath.Join(staging, ".applied")); statErr != nil {
		t.Fatalf("journal was not left for the next boot: %v", statErr)
	}
}

func TestRecoverRestoreAtBootNothingToDo(t *testing.T) {
	if err := recoverRestoreAtBoot(t.TempDir()); err != nil {
		t.Fatalf("recoverRestoreAtBoot on a clean data dir: %v", err)
	}
}
