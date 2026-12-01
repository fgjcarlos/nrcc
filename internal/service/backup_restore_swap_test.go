package service

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// writeInterruptedStaging builds a restore-staging directory with a journal and
// the previous versions it keeps, aged so that older sorts before newer.
func writeInterruptedStaging(t *testing.T, dataDir, name, journal string, replaced map[string]string, age time.Duration) string {
	t.Helper()
	staging := filepath.Join(dataDir, restoreStagingPrefix+name)
	if err := os.MkdirAll(staging, 0o750); err != nil {
		t.Fatalf("mkdir staging: %v", err)
	}
	if err := os.WriteFile(filepath.Join(staging, restoreJournalName), []byte(journal), 0o600); err != nil { // #nosec G306 -- test fixture.
		t.Fatalf("write journal: %v", err)
	}
	for rel, body := range replaced {
		writeTestFile(t, filepath.Join(staging, restoreReplacedDir, rel), body)
	}
	when := time.Now().Add(-age)
	if err := os.Chtimes(staging, when, when); err != nil {
		t.Fatalf("chtimes: %v", err)
	}
	return staging
}

func readTestFile(t *testing.T, path string) string {
	t.Helper()
	got, err := os.ReadFile(path) // #nosec G304 -- path is under t.TempDir().
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(got)
}

// TestRecoverInterruptedRestoreRollsBackEveryStagingDir covers #1127: two
// interrupted restores are both undone, newest first, so the data dir ends as
// the pre-restore set.
func TestRecoverInterruptedRestoreRollsBackEveryStagingDir(t *testing.T) {
	dataDir := t.TempDir()
	// State after restore A failed to roll back and restore B then ran: B
	// published its files and kept A's mixed flows.json.
	writeTestFile(t, filepath.Join(dataDir, "flows.json"), "B-NEW")
	writeTestFile(t, filepath.Join(dataDir, "cc-users.json"), "A-NEW")
	older := writeInterruptedStaging(t, dataDir, "a", "keep\tflows.json\nnew\tcc-users.json\n",
		map[string]string{"flows.json": "OLD"}, 2*time.Hour)
	newer := writeInterruptedStaging(t, dataDir, "b", "keep\tflows.json\n",
		map[string]string{"flows.json": "A-NEW"}, time.Hour)

	if _, err := RecoverInterruptedRestore(dataDir); err != nil {
		t.Fatalf("RecoverInterruptedRestore: %v", err)
	}
	if got := readTestFile(t, filepath.Join(dataDir, "flows.json")); got != "OLD" {
		t.Fatalf("flows.json = %q, want the pre-restore OLD", got)
	}
	if _, err := os.Stat(filepath.Join(dataDir, "cc-users.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("cc-users.json survived the rollback (stat err=%v)", err)
	}
	for _, dir := range []string{older, newer} {
		if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("staging %s survived recovery (stat err=%v)", dir, err)
		}
	}
}

// TestRecoverInterruptedRestoreFailureKeepsJournal covers #1127: a rollback
// that cannot finish returns an error naming the directory and leaves the
// journal for the next attempt. The failure is a non-empty directory sitting
// where flows.json must go back, which fails for root as well.
func TestRecoverInterruptedRestoreFailureKeepsJournal(t *testing.T) {
	dataDir := t.TempDir()
	writeTestFile(t, filepath.Join(dataDir, "flows.json", "blocker"), "x")
	staging := writeInterruptedStaging(t, dataDir, "stuck", "keep\tflows.json\n",
		map[string]string{"flows.json": "OLD"}, time.Hour)

	_, err := RecoverInterruptedRestore(dataDir)
	if err == nil {
		t.Fatal("RecoverInterruptedRestore returned nil, want the rollback failure")
	}
	if !strings.Contains(err.Error(), restoreStagingPrefix+"stuck") {
		t.Fatalf("error = %v, want it to name the staging directory", err)
	}
	if got := readTestFile(t, filepath.Join(staging, restoreJournalName)); got != "keep\tflows.json\n" {
		t.Fatalf("journal = %q, want it left untouched", got)
	}
	if got := readTestFile(t, filepath.Join(staging, restoreReplacedDir, "flows.json")); got != "OLD" {
		t.Fatalf(".replaced/flows.json = %q, want it kept for the next attempt", got)
	}
}

// TestRecoverInterruptedRestoreRefusesHeldLock covers #1127: while another
// restore, backup or apply holds the data-dir lock, recovery errors out and
// leaves every staging directory alone.
func TestRecoverInterruptedRestoreRefusesHeldLock(t *testing.T) {
	dataDir := t.TempDir()
	writeTestFile(t, filepath.Join(dataDir, "flows.json"), "NEW")
	staging := writeInterruptedStaging(t, dataDir, "busy", "keep\tflows.json\n",
		map[string]string{"flows.json": "OLD"}, time.Hour)

	release, err := acquireDataDirLock(dataDir)
	if err != nil {
		t.Fatalf("acquireDataDirLock: %v", err)
	}
	defer release()

	_, err = RecoverInterruptedRestore(dataDir)
	if !errors.Is(err, ErrDataDirBusy) {
		t.Fatalf("RecoverInterruptedRestore error = %v, want ErrDataDirBusy", err)
	}
	if got := readTestFile(t, filepath.Join(dataDir, "flows.json")); got != "NEW" {
		t.Fatalf("flows.json = %q, want it untouched while the lock is held", got)
	}
	if got := readTestFile(t, filepath.Join(staging, restoreReplacedDir, "flows.json")); got != "OLD" {
		t.Fatalf("staging was modified while the lock was held: %q", got)
	}
}

// blockRestoreTarget puts a non-empty directory where flows.json must be
// restored, so a rollback fails even when the tests run as root.
func blockRestoreTarget(t *testing.T, dataDir string) {
	t.Helper()
	writeTestFile(t, filepath.Join(dataDir, "flows.json", "blocker"), "x")
}

// TestRecoverInterruptedRestoreReleasesLockAndIgnoresStaleLockFile proves the
// lock is dropped after success, nothing-to-do and failure, and that a lock
// file left by a crashed process does not block recovery.
func TestRecoverInterruptedRestoreReleasesLockAndIgnoresStaleLockFile(t *testing.T) {
	dataDir := t.TempDir()
	writeTestFile(t, filepath.Join(dataDir, "nrcc-data-op.lock"), "")

	if got, err := RecoverInterruptedRestore(dataDir); got != "" || err != nil {
		t.Fatalf("nothing to do = (%q, %v), want (\"\", nil)", got, err)
	}
	release, err := acquireDataDirLock(dataDir)
	if err != nil {
		t.Fatalf("lock not released after a no-op recovery: %v", err)
	}
	release()

	blockRestoreTarget(t, dataDir)
	writeInterruptedStaging(t, dataDir, "s", "keep\tflows.json\n", map[string]string{"flows.json": "OLD"}, time.Hour)
	if _, err := RecoverInterruptedRestore(dataDir); err == nil {
		t.Fatal("RecoverInterruptedRestore returned nil, want the rollback failure")
	}
	release, err = acquireDataDirLock(dataDir)
	if err != nil {
		t.Fatalf("lock not released after a failed recovery: %v", err)
	}
	release()
}

// TestRecoverInterruptedRestoreReturnsRolledBackDir pins the success return
// value for a single interrupted restore.
func TestRecoverInterruptedRestoreReturnsRolledBackDir(t *testing.T) {
	dataDir := t.TempDir()
	writeTestFile(t, filepath.Join(dataDir, "flows.json"), "NEW")
	writeInterruptedStaging(t, dataDir, "x", "keep\tflows.json\n", map[string]string{"flows.json": "OLD"}, time.Hour)

	got, err := RecoverInterruptedRestore(dataDir)
	if err != nil || got != restoreStagingPrefix+"x" {
		t.Fatalf("RecoverInterruptedRestore = (%q, %v), want (%q, nil)", got, err, restoreStagingPrefix+"x")
	}
	if got := readTestFile(t, filepath.Join(dataDir, "flows.json")); got != "OLD" {
		t.Fatalf("flows.json = %q, want OLD", got)
	}
}

// TestRecoverInterruptedRestoreNewestFailureLeavesOlderUntouched proves the
// walk stops at the first failure: the older restore is neither rolled back nor
// removed while the newer one still has to be undone.
func TestRecoverInterruptedRestoreNewestFailureLeavesOlderUntouched(t *testing.T) {
	dataDir := t.TempDir()
	blockRestoreTarget(t, dataDir)
	writeTestFile(t, filepath.Join(dataDir, "cc-users.json"), "A")
	older := writeInterruptedStaging(t, dataDir, "a", "new\tcc-users.json\n", nil, 2*time.Hour)
	writeInterruptedStaging(t, dataDir, "b", "keep\tflows.json\n", map[string]string{"flows.json": "OLD"}, time.Hour)

	if _, err := RecoverInterruptedRestore(dataDir); err == nil {
		t.Fatal("RecoverInterruptedRestore returned nil, want the newest rollback failure")
	}
	if got := readTestFile(t, filepath.Join(dataDir, "cc-users.json")); got != "A" {
		t.Fatalf("cc-users.json = %q, want it untouched: the older restore was rolled back first", got)
	}
	if _, err := os.Stat(filepath.Join(older, restoreJournalName)); err != nil {
		t.Fatalf("older staging journal was removed: %v", err)
	}
}
