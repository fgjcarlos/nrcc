package service

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// installFakeTool lays out an npm-style install: a link on PATH to a script
// owned by a package.json. Every file gets the same timestamp, as npm does.
func installFakeTool(t *testing.T, root, version string) string {
	t.Helper()
	pkg := filepath.Join(root, "lib", "node_modules", "node-red")
	if err := os.MkdirAll(pkg, 0o750); err != nil {
		t.Fatal(err)
	}
	stamp := time.Date(1985, 10, 26, 8, 15, 0, 0, time.UTC)
	for name, content := range map[string]string{"red.js": "same script", "package.json": `{"version":"` + version + `"}`} {
		path := filepath.Join(pkg, name)
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, stamp, stamp); err != nil {
			t.Fatal(err)
		}
	}
	link := filepath.Join(root, "node-red")
	if err := os.Symlink(filepath.Join(pkg, "red.js"), link); err != nil && !os.IsExist(err) {
		t.Fatal(err)
	}
	return link
}

func TestHostService_DetectReusesVersionsUntilTheToolChanges(t *testing.T) {
	root := t.TempDir()
	link := installFakeTool(t, root, "5.0.7")
	version := "5.0.7"
	var runs atomic.Int32

	oldCommand, oldLookPath := execCommand, execLookPath
	t.Cleanup(func() { execCommand, execLookPath = oldCommand, oldLookPath })
	execLookPath = func(name string) (string, error) {
		if name == "node-red" {
			return link, nil
		}
		return "", &exec.Error{Name: name, Err: exec.ErrNotFound}
	}
	execCommand = func(name string, _ ...string) *exec.Cmd {
		if name != link { // pgrep, systemctl: live state, never cached
			return exec.Command("false")
		}
		runs.Add(1)
		return exec.Command("printf", "%s", "Node-RED v"+version+"\n")
	}

	svc := NewHostService(t.TempDir())
	for range 3 {
		if got := svc.Detect().NodeRed.Version; got != "5.0.7" {
			t.Fatalf("version = %q, want 5.0.7", got)
		}
	}
	if got := runs.Load(); got != 1 {
		t.Fatalf("node-red --version ran %d times, want 1", got)
	}

	version = "5.0.8"
	installFakeTool(t, root, version)
	if got := svc.Detect().NodeRed.Version; got != "5.0.8" {
		t.Fatalf("version after upgrade = %q, want 5.0.8", got)
	}
}

func TestCommandVersionCache_ExpiresAndSkipsFailures(t *testing.T) {
	path := installFakeTool(t, t.TempDir(), "1.0.0")
	var cache commandVersionCache
	runs := 0
	var fail error
	get := func() (string, error) {
		return cache.get("tool", path, func() (string, error) { runs++; return "v", fail })
	}

	fail = errors.New("boom")
	if _, err := get(); err == nil {
		t.Fatal("detection error was hidden")
	}
	fail = nil
	for range 2 {
		if v, err := get(); err != nil || v != "v" {
			t.Fatalf("get = %q, %v", v, err)
		}
	}
	if runs != 2 {
		t.Fatalf("detections = %d, want 2 (a failure is retried, a success is kept)", runs)
	}
	cache.entry("tool").expires = time.Now().Add(-time.Second)
	if _, err := get(); err != nil || runs != 3 {
		t.Fatalf("detections = %d, err = %v, want 3 after expiry", runs, err)
	}
}

func TestCommandVersionCache_ConcurrentCallersShareOneDetection(t *testing.T) {
	path := installFakeTool(t, t.TempDir(), "1.0.0")
	var cache commandVersionCache
	var runs atomic.Int32
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = cache.get("tool", path, func() (string, error) {
				runs.Add(1)
				time.Sleep(20 * time.Millisecond)
				return "v", nil
			})
		}()
	}
	wg.Wait()
	if got := runs.Load(); got != 1 {
		t.Fatalf("detections = %d, want 1", got)
	}
}
