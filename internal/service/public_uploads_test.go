package service

import (
	"log"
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
	if b, _ := os.ReadFile(filepath.Join(dir, PublicUploadsDir, "logo.png")); string(b) != pngBytes { //nolint:gosec // G304 path is under t.TempDir().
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
	if b, _ := os.ReadFile(filepath.Join(dir, "uploads", "notes.txt")); string(b) != "secret notes" { //nolint:gosec // G304 path is under t.TempDir().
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
			if b, _ := os.ReadFile(filepath.Join(dir, "uploads", "notes.txt")); string(b) != "secret notes" { //nolint:gosec // G304 path is under t.TempDir().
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

func captureLog(t *testing.T) *strings.Builder {
	t.Helper()
	var buf strings.Builder
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	return &buf
}

const legacySettings = "module.exports = {\n  uiPort: 1880,\n  httpStatic: \"uploads\",\n}\n"

func TestMigratePublicUploads_SkipsProtectedSettings(t *testing.T) {
	t.Run("read-only file", func(t *testing.T) {
		dir := publicUploadsFixture(t)
		settings := filepath.Join(dir, "settings.js")
		writeTestFile(t, settings, legacySettings)
		if err := os.Chmod(settings, 0o444); err != nil { //nolint:gosec // G302 read-only settings.js is the case under test.
			t.Fatal(err)
		}
		logs := captureLog(t)
		if err := NewIsolatedConfigService(dir).MigratePublicUploads(); err != nil {
			t.Fatalf("MigratePublicUploads: %v", err)
		}
		if got := readFileString(t, settings); got != legacySettings {
			t.Fatalf("read-only settings.js was rewritten:\n%s", got)
		}
		if info, _ := os.Stat(settings); info.Mode().Perm() != 0o444 {
			t.Fatalf("mode changed to %v", info.Mode().Perm())
		}
		if out := logs.String(); !strings.Contains(out, "WARN") || !strings.Contains(out, settings) || !strings.Contains(out, `httpStatic: "uploads"`) {
			t.Fatalf("warning must name the file and the remaining exposure, got %q", out)
		}
		if pub := listDir(t, filepath.Join(dir, PublicUploadsDir)); len(pub) != 1 {
			t.Fatalf("images must still be published, got %v", pub)
		}
	})
	t.Run("symlinked settings.js", func(t *testing.T) {
		dir := publicUploadsFixture(t)
		target := filepath.Join(t.TempDir(), "real-settings.js")
		writeTestFile(t, target, legacySettings)
		link := filepath.Join(dir, "settings.js")
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
		logs := captureLog(t)
		if err := NewIsolatedConfigService(dir).MigratePublicUploads(); err != nil {
			t.Fatalf("MigratePublicUploads: %v", err)
		}
		if got := readFileString(t, target); got != legacySettings {
			t.Fatalf("symlink target was rewritten:\n%s", got)
		}
		if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
			t.Fatalf("symlink was replaced (err=%v)", err)
		}
		if out := logs.String(); !strings.Contains(out, "WARN") || !strings.Contains(out, link) {
			t.Fatalf("warning must name the file, got %q", out)
		}
	})
}

// Durable probes of the public-image rule.

func TestSyncPublicUploads_DangerousNamesAndPayloads(t *testing.T) {
	dir := t.TempDir()
	up := filepath.Join(dir, "uploads")
	writeTestFile(t, filepath.Join(up, "ok.png"), pngBytes)
	writeTestFile(t, filepath.Join(up, "ok.JPG"), "\xff\xd8\xff\xe0\x00\x10JFIF")
	writeTestFile(t, filepath.Join(up, "ok.gif"), "GIF89a\x01\x00\x01\x00")
	// None of these may be public.
	for name, body := range map[string]string{
		"vector.svg":   `<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`,
		"vector.png":   `<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`,
		"page.html":    "<html><script>alert(1)</script></html>",
		"png.html":     pngBytes + "<script>alert(1)</script>",
		"png.svg":      pngBytes,
		"png.js":       pngBytes,
		"png":          pngBytes,
		".png":         "text",
		"png.php":      pngBytes,
		"png.png.exe":  pngBytes,
		"script.js":    "alert(1)",
		"settings.js":  "module.exports = {}",
		"empty.png":    "",
		"flows.json":   "[]",
		".htaccess":    "x",
		"credentials":  "secret",
		"a b.png.txt":  pngBytes,
		"text.png":     "plain text pretending to be a png",
		"dir.png.d":    "x",
		"zip.png":      "PK\x03\x04",
		"gz.png":       "\x1f\x8b\x08",
		"pdf.png":      "%PDF-1.4",
		"exe.png":      "MZ\x90\x00",
		"truncated.px": pngBytes,
	} {
		writeTestFile(t, filepath.Join(up, name), body)
	}
	if err := SyncPublicUploads(dir); err != nil {
		t.Fatal(err)
	}
	got := listDir(t, filepath.Join(dir, PublicUploadsDir))
	want := []string{"ok.JPG", "ok.gif", "ok.png"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("public dir = %v, want %v", got, want)
	}
}

func TestSyncPublicUploads_ForeignEntriesInPublicDirectory(t *testing.T) {
	dir := publicUploadsFixture(t)
	pub := filepath.Join(dir, PublicUploadsDir)
	writeTestFile(t, filepath.Join(pub, "foreign.txt"), "x")
	writeTestFile(t, filepath.Join(pub, "foreign.png"), pngBytes)
	outside := filepath.Join(t.TempDir(), "outside.txt")
	writeTestFile(t, outside, "outside data")
	if err := os.Symlink(outside, filepath.Join(pub, "leak.png")); err != nil {
		t.Fatal(err)
	}
	// A symlink in uploads whose name also exists as a public symlink.
	if err := os.Symlink(outside, filepath.Join(dir, "uploads", "leak.png")); err != nil {
		t.Fatal(err)
	}
	if err := SyncPublicUploads(dir); err != nil {
		t.Fatal(err)
	}
	if got := listDir(t, pub); len(got) != 1 || got[0] != "logo.png" {
		t.Fatalf("public dir = %v, want [logo.png]", got)
	}
	if got := readFileString(t, outside); got != "outside data" {
		t.Fatalf("symlink target modified: %q", got)
	}
}

func TestSyncPublicUploads_SizeBoundary(t *testing.T) {
	dir := t.TempDir()
	up := filepath.Join(dir, "uploads")
	pad := func(n int) string { return pngBytes + strings.Repeat("x", n-len(pngBytes)) }
	writeTestFile(t, filepath.Join(up, "exact.png"), pad(MaxPublicImageBytes))
	writeTestFile(t, filepath.Join(up, "over.png"), pad(MaxPublicImageBytes+1))
	if err := SyncPublicUploads(dir); err != nil {
		t.Fatal(err)
	}
	if got := listDir(t, filepath.Join(dir, PublicUploadsDir)); len(got) != 1 || got[0] != "exact.png" {
		t.Fatalf("public dir = %v, want [exact.png]", got)
	}
	info, err := os.Stat(filepath.Join(dir, PublicUploadsDir, "exact.png"))
	if err != nil || info.Size() != MaxPublicImageBytes {
		t.Fatalf("exact-size copy truncated: %v size=%v", err, info)
	}
}

func TestEnsureHTTPStatic_RewriteScope(t *testing.T) {
	cases := []struct {
		name, line string
		rewritten  bool
	}{
		{"double quotes", `  httpStatic: "uploads",`, true},
		{"single quotes", `  httpStatic: 'uploads',`, true},
		{"no trailing comma", `  httpStatic: "uploads"`, true},
		{"spacing", `  httpStatic   :   "uploads"  ,`, true},
		{"commented out", `  // httpStatic: "uploads",`, false},
		{"absolute", `  httpStatic: "/uploads",`, false},
		{"dot relative", `  httpStatic: "./uploads",`, false},
		{"trailing slash", `  httpStatic: "uploads/",`, false},
		{"other dir", `  httpStatic: "uploads2",`, false},
		{"array", `  httpStatic: [{path: "uploads", root: "/"}],`, false},
		{"expression", `  httpStatic: process.env.STATIC || "uploads",`, false},
		{"template literal", "  httpStatic: `uploads`,", false},
		{"mixed quotes", `  httpStatic: "uploads',`, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := "module.exports = {\n  uiPort: 1880,\n" + tc.line + "\n}\n"
			out := ensureHTTPStatic(in, PublicUploadsDir)
			if tc.rewritten {
				if !strings.Contains(out, `"uploads-public"`) || strings.Contains(out, `"uploads"`) || strings.Contains(out, `'uploads'`) {
					t.Fatalf("not rewritten:\n%s", out)
				}
				return
			}
			if !strings.Contains(out, tc.line) {
				t.Fatalf("operator line changed:\n%s", out)
			}
		})
	}
}

func TestMigratePublicUploads_SyntaxBrokenSettings(t *testing.T) {
	dir := publicUploadsFixture(t)
	settings := filepath.Join(dir, "settings.js")
	broken := "module.exports = {\n  uiPort: 1880,\n  httpStatic: 'uploads',\n  this is not javascript (((\n"
	writeTestFile(t, settings, broken)
	svc := NewIsolatedConfigService(dir)
	if err := svc.MigratePublicUploads(); err != nil {
		t.Fatalf("MigratePublicUploads: %v", err)
	}
	// Only the legacy value changes; the rest of the file is byte-identical.
	want := strings.Replace(broken, "'uploads'", `"uploads-public"`, 1)
	if got := readFileString(t, settings); got != want {
		t.Fatalf("settings.js = %q, want %q", got, want)
	}
}
