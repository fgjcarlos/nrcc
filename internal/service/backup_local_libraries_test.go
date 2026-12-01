package service

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fgjcarlos/nrcc/internal/model"
)

func TestFailedLocalLibraryRestoreKeepsCurrentCopy(t *testing.T) {
	dataDir := t.TempDir()
	backupDir := filepath.Join(t.TempDir(), "backups")
	if err := os.MkdirAll(backupDir, 0o750); err != nil {
		t.Fatal(err)
	}
	svc := NewBackupServiceWithBackupDir(dataDir, backupDir)
	writeTestFile(t, filepath.Join(dataDir, "lib", "libraries.json"), `{"libraries":{}}`)
	writeTestFile(t, filepath.Join(dataDir, "lib", "tool", "gen-2", "index.js"), "current copy")
	if err := os.WriteFile(filepath.Join(backupDir, "invalid-library-restore.zip"), []byte("not a zip archive"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := svc.Restore("invalid-library-restore"); err == nil {
		t.Fatal("Restore accepted an unsafe local library manifest")
	}
	got, err := os.ReadFile(filepath.Join(dataDir, "lib", "tool", "gen-2", "index.js")) // #nosec G304 -- t.TempDir() path
	if err != nil || string(got) != "current copy" {
		t.Fatalf("current library copy = %q, %v; want it preserved", got, err)
	}
	entries, err := os.ReadDir(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.IsDir() && strings.HasPrefix(entry.Name(), restoreStagingPrefix) {
			t.Fatalf("restore staging survived failed restore: %s", entry.Name())
		}
	}
}

func TestBackupRestoresRegisteredLocalLibraryWithSettings(t *testing.T) {
	dataDir := t.TempDir()
	settings := "module.exports = { functionGlobalContext: { tool: require('/data/lib/tool/gen-1/index.js') } };\n"
	writeTestFile(t, filepath.Join(dataDir, "settings.js"), settings)
	writeTestFile(t, filepath.Join(dataDir, "package.json"), `{"name":"nrcc-test","dependencies":{"sample":"file:lib/tool/gen-1/.nrcc-package"}}`)
	writeTestFile(t, filepath.Join(dataDir, "lib", "libraries.json"), `{"libraries":{"tool":{"alias":"tool","entryPoint":"index.js","directory":"tool/gen-1","size":22,"updatedAt":"2026-01-01T00:00:00Z","packageName":"sample","packageVersion":"1.0.0"}}}`)
	writeTestFile(t, filepath.Join(dataDir, "lib", "tool", "gen-1", "index.js"), "module.exports = 'registered';\n")
	writeTestFile(t, filepath.Join(dataDir, "lib", "tool", "gen-1", ".nrcc-package", "package.json"), `{"name":"sample","version":"1.0.0","main":"index.js"}`)
	writeTestFile(t, filepath.Join(dataDir, "lib", "tool", "gen-1", ".nrcc-package", "index.js"), "module.exports = require('../index.js');\n")
	writeTestFile(t, filepath.Join(dataDir, "lib", "unmanaged", "secret.js"), "must not be backed up")

	svc := NewBackupService(dataDir)
	config := defaultBackupConfig
	config.IncludePackageJSON = false
	if _, err := svc.SaveConfig(config); err != nil {
		t.Fatal(err)
	}
	backup, err := svc.CreateTyped(model.BackupTypeManual, "local-library")
	if err != nil {
		t.Fatalf("CreateTyped: %v", err)
	}
	file, err := os.Open(backup.Path)
	if err != nil {
		t.Fatal(err)
	}
	info, err := file.Stat()
	if err != nil {
		t.Fatal(err)
	}
	archive, err := zip.NewReader(file, info.Size())
	_ = file.Close()
	if err != nil {
		t.Fatal(err)
	}
	included := map[string]bool{}
	for _, entry := range archive.File {
		included[entry.Name] = true
	}
	for _, name := range []string{"settings.js", "package.json", "lib/libraries.json", "lib/tool/gen-1/index.js", "lib/tool/gen-1/.nrcc-package/package.json", "lib/tool/gen-1/.nrcc-package/index.js"} {
		if !included[name] {
			t.Errorf("backup omitted registered library file %s", name)
		}
	}
	if included["lib/unmanaged/secret.js"] {
		t.Fatal("backup included unrelated data under lib")
	}

	if err := os.RemoveAll(filepath.Join(dataDir, "lib")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "settings.js"), []byte("module.exports = {};\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := svc.Restore(backup.ID); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	for name, want := range map[string]string{
		"settings.js":                               settings,
		"package.json":                              `{"name":"nrcc-test","dependencies":{"sample":"file:lib/tool/gen-1/.nrcc-package"}}`,
		"lib/libraries.json":                        `{"libraries":{"tool":{"alias":"tool","entryPoint":"index.js","directory":"tool/gen-1","size":22,"updatedAt":"2026-01-01T00:00:00Z","packageName":"sample","packageVersion":"1.0.0"}}}`,
		"lib/tool/gen-1/index.js":                   "module.exports = 'registered';\n",
		"lib/tool/gen-1/.nrcc-package/package.json": `{"name":"sample","version":"1.0.0","main":"index.js"}`,
		"lib/tool/gen-1/.nrcc-package/index.js":     "module.exports = require('../index.js');\n",
	} {
		got, err := os.ReadFile(filepath.Join(dataDir, filepath.FromSlash(name))) // #nosec G304 -- t.TempDir() path
		if err != nil || string(got) != want {
			t.Errorf("restored %s = %q, %v; want %q", name, got, err, want)
		}
	}
}
