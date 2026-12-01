package service

import (
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
)

// #1135: the legacy settings.js save path must hold the data-dir lock across
// its revision check and write, like the apply coordinator does.

func readSettingsFile(t *testing.T, path string) string {
	t.Helper()
	// #nosec G304 -- path is derived from t.TempDir().
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read settings.js: %v", err)
	}
	return string(b)
}

func TestSaveRawSettingsWithRevisionRefusesWhileDataDirLockHeld(t *testing.T) {
	f := newApplyCoordinatorFixture(t)
	before := readSettingsFile(t, f.settingsPath)
	rev := f.liveRevision(t)

	release, err := acquireDataDirLock(f.dir)
	if err != nil {
		t.Fatalf("acquire lock: %v", err)
	}
	defer release()

	_, err = f.svc.SaveRawSettingsWithRevision(strings.Replace(before, "1880", "1881", 1), rev)
	if !errors.Is(err, ErrDataDirBusy) {
		t.Fatalf("SaveRawSettingsWithRevision error = %v, want ErrDataDirBusy", err)
	}
	if got := readSettingsFile(t, f.settingsPath); got != before {
		t.Fatalf("settings.js changed while the data-dir lock was held:\n%s", got)
	}
}

func TestLibrarySettingsUpdaterFallbackRefusesWhileDataDirLockHeld(t *testing.T) {
	f := newApplyCoordinatorFixture(t)
	before := readSettingsFile(t, f.settingsPath)
	update := LibrarySettingsUpdater(nil, f.svc, func() bool { return false })

	release, err := acquireDataDirLock(f.dir)
	if err != nil {
		t.Fatalf("acquire lock: %v", err)
	}
	defer release()

	if _, err := update(t.Context(), activateLodash); !errors.Is(err, ErrDataDirBusy) {
		t.Fatalf("update error = %v, want ErrDataDirBusy", err)
	}
	if got := readSettingsFile(t, f.settingsPath); got != before {
		t.Fatalf("settings.js changed while the data-dir lock was held:\n%s", got)
	}
}

// Callers that already hold the lock (local library flows) must not
// self-deadlock or see a false ErrDataDirBusy.
func TestTransformRawSettingsWorksWithCallerHoldingDataDirLock(t *testing.T) {
	f := newApplyCoordinatorFixture(t)
	release, err := acquireDataDirLock(f.dir)
	if err != nil {
		t.Fatalf("acquire lock: %v", err)
	}
	defer release()

	if err := f.svc.TransformRawSettings(activateLodash); err != nil {
		t.Fatalf("TransformRawSettings under held lock: %v", err)
	}
	assertSettingsContain(t, f.settingsPath, `require("lodash")`)
}

// Two saves from the same revision: exactly one lands, the other is refused
// (busy or revision mismatch), and the file holds the winner's content.
func TestConcurrentSaveRawSettingsWithRevisionNeverBothSucceed(t *testing.T) {
	f := newApplyCoordinatorFixture(t)
	base := readSettingsFile(t, f.settingsPath)
	rev := f.liveRevision(t)
	contents := []string{strings.Replace(base, "1880", "1881", 1), strings.Replace(base, "1880", "1882", 1)}

	errs := make([]error, len(contents))
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range contents {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, errs[i] = f.svc.SaveRawSettingsWithRevision(contents[i], rev)
		}()
	}
	close(start)
	wg.Wait()

	wins := 0
	for i, err := range errs {
		switch {
		case err == nil:
			wins++
			if got := readSettingsFile(t, f.settingsPath); got != contents[i] {
				t.Errorf("winner %d content not on disk", i)
			}
		case !errors.Is(err, ErrDataDirBusy) && !errors.Is(err, ErrSourceRevisionMismatch):
			t.Errorf("save %d error = %v, want nil, ErrDataDirBusy or ErrSourceRevisionMismatch", i, err)
		}
	}
	if wins != 1 {
		t.Fatalf("successful saves = %d, want exactly 1 (errs: %v)", wins, errs)
	}
}
