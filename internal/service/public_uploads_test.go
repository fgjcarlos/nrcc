package service

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/fgjcarlos/nrcc/internal/model"
)

const pngBytes = "\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"

func listDir(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		t.Fatal(err)
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	sort.Strings(names)
	return names
}

func publicUploadsFixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	up := filepath.Join(dir, "uploads")
	writeTestFile(t, filepath.Join(up, "logo.png"), pngBytes)
	writeTestFile(t, filepath.Join(up, "notes.txt"), "secret notes")
	writeTestFile(t, filepath.Join(up, "backup.zip"), "PK\x03\x04 not public")
	writeTestFile(t, filepath.Join(up, "fake.png"), "<html>not an image</html>")
	// Image payload under an extension Node-RED would serve as text/html.
	writeTestFile(t, filepath.Join(up, "poly.html"), pngBytes)
	writeTestFile(t, filepath.Join(up, "huge.png"), pngBytes+strings.Repeat("x", MaxPublicImageBytes))
	if err := os.Symlink(filepath.Join(up, "notes.txt"), filepath.Join(up, "link.png")); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestSyncPublicUploads_OnlyValidatedImagesArePublic(t *testing.T) {
	dir := publicUploadsFixture(t)
	if err := SyncPublicUploads(dir); err != nil {
		t.Fatalf("SyncPublicUploads: %v", err)
	}
	got := listDir(t, filepath.Join(dir, PublicUploadsDir))
	if len(got) != 1 || got[0] != "logo.png" {
		t.Fatalf("public dir = %v, want only [logo.png]", got)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, PublicUploadsDir, "logo.png")); string(b) != pngBytes {
		t.Fatalf("published image content differs")
	}
}

func TestSyncPublicUploads_IdempotentAndLosesNothing(t *testing.T) {
	dir := publicUploadsFixture(t)
	before := listDir(t, filepath.Join(dir, "uploads"))
	for i := 0; i < 2; i++ {
		if err := SyncPublicUploads(dir); err != nil {
			t.Fatalf("run %d: %v", i, err)
		}
	}
	if after := listDir(t, filepath.Join(dir, "uploads")); strings.Join(after, ",") != strings.Join(before, ",") {
		t.Fatalf("uploads changed: before %v after %v", before, after)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "uploads", "notes.txt")); string(b) != "secret notes" {
		t.Fatalf("source upload content changed")
	}
	if got := listDir(t, filepath.Join(dir, PublicUploadsDir)); len(got) != 1 {
		t.Fatalf("public dir after second run = %v", got)
	}
}

func TestSyncPublicUploads_RemovesStaleCopies(t *testing.T) {
	dir := publicUploadsFixture(t)
	if err := SyncPublicUploads(dir); err != nil {
		t.Fatal(err)
	}
	pub := filepath.Join(dir, PublicUploadsDir)
	writeTestFile(t, filepath.Join(pub, "orphan.png"), pngBytes)
	// logo.png is replaced by a non-image upload of the same name.
	writeTestFile(t, filepath.Join(dir, "uploads", "logo.png"), "now text")
	if err := SyncPublicUploads(dir); err != nil {
		t.Fatal(err)
	}
	if got := listDir(t, pub); len(got) != 0 {
		t.Fatalf("public dir = %v, want empty", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "uploads", "logo.png")); err != nil {
		t.Fatalf("source upload must stay: %v", err)
	}
}

func TestSyncPublicUpload_PublishesAndUnpublishesOneFile(t *testing.T) {
	dir := publicUploadsFixture(t)
	pub := filepath.Join(dir, PublicUploadsDir)
	if err := SyncPublicUpload(dir, "logo.png"); err != nil {
		t.Fatal(err)
	}
	if err := SyncPublicUpload(dir, "notes.txt"); err != nil {
		t.Fatal(err)
	}
	if got := listDir(t, pub); len(got) != 1 || got[0] != "logo.png" {
		t.Fatalf("public dir = %v", got)
	}
	if err := os.Remove(filepath.Join(dir, "uploads", "logo.png")); err != nil {
		t.Fatal(err)
	}
	if err := SyncPublicUpload(dir, "logo.png"); err != nil {
		t.Fatal(err)
	}
	if got := listDir(t, pub); len(got) != 0 {
		t.Fatalf("public dir after delete = %v", got)
	}
	if err := SyncPublicUpload(dir, "../settings.js"); err == nil {
		t.Fatal("a name that is not a base name must be rejected")
	}
}

func TestEnsureHTTPStatic_PublicDirectory(t *testing.T) {
	const want = `httpStatic: "uploads-public",`
	cases := []struct {
		name, in string
		changed  bool
	}{
		{"added when missing", "module.exports = {\n  uiPort: 1880,\n}", true},
		{"legacy double quotes migrated", "module.exports = {\n  httpStatic: \"uploads\",\n  uiPort: 1880,\n}", true},
		{"legacy single quotes migrated", "module.exports = {\n  httpStatic: 'uploads',\n}", true},
		{"operator relative path untouched", "module.exports = {\n  httpStatic: 'uploads-custom',\n}", false},
		{"operator absolute path untouched", "module.exports = {\n  httpStatic: '/var/www',\n}", false},
		{"operator array untouched", "module.exports = {\n  httpStatic: [{path: 'uploads', root: '/x/'}],\n}", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out := ensureHTTPStatic(tc.in, PublicUploadsDir)
			if tc.changed != strings.Contains(out, want) {
				t.Fatalf("contains %q = %v, want %v:\n%s", want, !tc.changed, tc.changed, out)
			}
			if !tc.changed && out != tc.in {
				t.Fatalf("operator-authored httpStatic modified:\n%s", out)
			}
			if strings.Count(out, "httpStatic:") != 1 {
				t.Fatalf("want exactly one httpStatic:\n%s", out)
			}
			if again := ensureHTTPStatic(out, PublicUploadsDir); again != out {
				t.Fatalf("not idempotent:\n%s\n---\n%s", out, again)
			}
		})
	}
}

func TestSave_PointsHTTPStaticAtPublicDirectory(t *testing.T) {
	svc, dir := newThemeUploadsService(t, true)
	writeTestFile(t, filepath.Join(dir, "uploads", "notes.txt"), "secret notes")
	writeTestFile(t, filepath.Join(dir, "uploads", "header.png"), pngBytes)
	if err := svc.Save(model.DefaultNodeRedConfig()); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if got := readFileString(t, filepath.Join(dir, "settings.js")); !strings.Contains(got, `httpStatic: "uploads-public",`) {
		t.Fatalf("settings.js lacks the public httpStatic:\n%s", got)
	}
	for _, name := range listDir(t, filepath.Join(dir, PublicUploadsDir)) {
		if name == "notes.txt" || name == "legacy.png" {
			t.Fatalf("%s must not be public", name)
		}
	}
	if got := listDir(t, filepath.Join(dir, PublicUploadsDir)); len(got) != 1 || got[0] != "header.png" {
		t.Fatalf("public dir = %v, want [header.png]", got)
	}
}

func TestMigratePublicUploads(t *testing.T) {
	legacy := "module.exports = {\n  uiPort: 1880,\n  httpStatic: \"uploads\",\n}\n"
	custom := "module.exports = {\n  uiPort: 1880,\n  httpStatic: '/var/www',\n}\n"
	for name, tc := range map[string]struct {
		in      string
		migrate bool
	}{"legacy": {legacy, true}, "operator": {custom, false}} {
		t.Run(name, func(t *testing.T) {
			dir := publicUploadsFixture(t)
			settings := filepath.Join(dir, "settings.js")
			writeTestFile(t, settings, tc.in)
			svc := NewIsolatedConfigService(dir)
			for i := 0; i < 2; i++ {
				if err := svc.MigratePublicUploads(); err != nil {
					t.Fatalf("run %d: %v", i, err)
				}
			}
			got := readFileString(t, settings)
			if tc.migrate {
				if !strings.Contains(got, `httpStatic: "uploads-public",`) || strings.Count(got, "httpStatic:") != 1 {
					t.Fatalf("legacy value not migrated:\n%s", got)
				}
			} else if got != tc.in {
				t.Fatalf("operator settings changed:\n%s", got)
			}
			if pub := listDir(t, filepath.Join(dir, PublicUploadsDir)); len(pub) != 1 || pub[0] != "logo.png" {
				t.Fatalf("public dir = %v", pub)
			}
			if b, _ := os.ReadFile(filepath.Join(dir, "uploads", "notes.txt")); string(b) != "secret notes" {
				t.Fatal("upload lost")
			}
		})
	}
}

func TestMigratePublicUploads_NoSettingsFile(t *testing.T) {
	dir := publicUploadsFixture(t)
	if err := NewIsolatedConfigService(dir).MigratePublicUploads(); err != nil {
		t.Fatalf("MigratePublicUploads: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "settings.js")); !os.IsNotExist(err) {
		t.Fatalf("migration must not create settings.js (err=%v)", err)
	}
}

func TestRestore_RebuildsPublicUploads(t *testing.T) {
	dataDir := atomicRestoreDataDir(t)
	backupDir := filepath.Join(t.TempDir(), "backups")
	svc := NewBackupServiceWithBackupDir(dataDir, backupDir)
	writeTestFile(t, filepath.Join(dataDir, PublicUploadsDir, "stale.png"), pngBytes)
	writeAtomicRestoreArchiveVersion(t, backupDir, "pub-1", currentManifestVersion, map[string]string{
		"flows.json":        `[]`,
		"uploads/logo.png":  pngBytes,
		"uploads/notes.txt": "secret",
	})
	if err := svc.Restore("pub-1"); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if got := listDir(t, filepath.Join(dataDir, PublicUploadsDir)); len(got) != 1 || got[0] != "logo.png" {
		t.Fatalf("public dir after restore = %v, want [logo.png]", got)
	}
}

func TestBackupDoesNotDuplicatePublicCopies(t *testing.T) {
	dataDir := t.TempDir()
	writeTestFile(t, filepath.Join(dataDir, "uploads", "logo.png"), pngBytes)
	if err := SyncPublicUploads(dataDir); err != nil {
		t.Fatal(err)
	}
	files, err := NewBackupService(dataDir).filesForBackup(model.BackupConfig{})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if strings.Contains(f.dst, PublicUploadsDir) {
			t.Fatalf("derived public copy %s must not be archived", f.dst)
		}
	}
}
