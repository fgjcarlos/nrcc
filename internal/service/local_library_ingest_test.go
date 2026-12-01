package service

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func makeLibraryZIP(t *testing.T, files map[string]string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "upload.zip")
	f, err := os.Create(path) // #nosec G304 -- t.TempDir() path
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func makeSymlinkLibraryZIP(t *testing.T) string {
	t.Helper()
	file, err := os.Create(filepath.Join(t.TempDir(), "symlink.zip"))
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(file)
	header := &zip.FileHeader{Name: "link.js"}
	header.SetMode(os.ModeSymlink | 0o777)
	if _, err := zw.CreateHeader(header); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	return file.Name()
}

func TestStageLocalLibrarySelectsPackageMainAndStagesFiles(t *testing.T) {
	archive := makeLibraryZIP(t, map[string]string{
		"package.json":  `{"main":"lib/start.cjs"}`,
		"lib/start.cjs": "module.exports = 1;\n",
		"data.json":     `{"ok":true}`,
	})
	live := t.TempDir()
	stage, err := StageLocalLibrary(LocalLibraryInput{Alias: "sample", SourcePath: archive}, live)
	if err != nil {
		t.Fatalf("StageLocalLibrary: %v", err)
	}
	if stage.EntryPoint != "lib/start.cjs" || stage.FileCount != 3 || stage.TotalBytes == 0 {
		t.Fatalf("unexpected stage metadata: %+v", stage)
	}
	got, err := os.ReadFile(filepath.Join(stage.Directory, "lib", "start.cjs"))
	if err != nil || string(got) != "module.exports = 1;\n" {
		t.Fatalf("staged entry = %q, err=%v", got, err)
	}
	entries, err := os.ReadDir(live)
	if err != nil || len(entries) != 1 || entries[0].Name() != filepath.Base(stage.Directory) {
		t.Fatalf("unexpected staging residue: entries=%v err=%v", entries, err)
	}
}

func TestStageLocalLibraryRejectsUnsafeOrInvalidInputWithoutResidue(t *testing.T) {
	valid := makeLibraryZIP(t, map[string]string{"index.js": "module.exports = 1;\n"})
	traversal := makeLibraryZIP(t, map[string]string{"../escape.js": "module.exports = 1;\n"})
	absolute := makeLibraryZIP(t, map[string]string{"/absolute.js": "module.exports = 1;\n"})
	backslash := makeLibraryZIP(t, map[string]string{`dir\\escape.js`: "module.exports = 1;\n"})
	invalid := makeLibraryZIP(t, map[string]string{"index.js": "module.exports = ;\n"})
	symlink := makeSymlinkLibraryZIP(t)
	for _, tc := range []struct {
		name, source string
	}{
		{"traversal", traversal}, {"absolute", absolute}, {"backslash", backslash}, {"invalid syntax", invalid}, {"symlink", symlink},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			live := filepath.Join(root, "live.js")
			if err := os.WriteFile(live, []byte("unchanged"), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := StageLocalLibrary(LocalLibraryInput{Alias: "sample", SourcePath: tc.source}, root); err == nil {
				t.Fatal("expected rejection")
			} else if tc.name == "invalid syntax" && !strings.Contains(err.Error(), "invalid JavaScript entry point") {
				t.Fatalf("syntax error mapped incorrectly: %v", err)
			}
			entries, err := os.ReadDir(root)
			got, readErr := os.ReadFile(live) // #nosec G304 -- t.TempDir() path
			if err != nil || len(entries) != 1 || entries[0].Name() != "live.js" || readErr != nil || string(got) != "unchanged" {
				t.Fatalf("failed ingestion changed staging/live data: entries=%v data=%q err=%v readErr=%v", entries, got, err, readErr)
			}
		})
	}
	root := t.TempDir()
	if _, err := StageLocalLibrary(LocalLibraryInput{Alias: "sample", SourcePath: valid, EntryPoint: "missing.js"}, root); err == nil {
		t.Fatal("expected missing explicit entry to be rejected")
	}
	entries, err := os.ReadDir(root)
	if err != nil || len(entries) != 0 {
		t.Fatalf("failed selection left staging residue: %v, %v", entries, err)
	}
}

func TestStageLocalLibrarySingleFileAndEntryPriority(t *testing.T) {
	for _, tc := range []struct {
		name, body, explicit, want string
	}{
		{"single js", "const value = 1;", "", "library.js"},
		{"explicit wins", "", "chosen.mjs", "chosen.mjs"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			input := LocalLibraryInput{Alias: "sample", SourcePath: ""}
			if tc.body != "" {
				input.SourcePath = filepath.Join(t.TempDir(), "library.js")
				if err := os.WriteFile(input.SourcePath, []byte(tc.body), 0o600); err != nil {
					t.Fatal(err)
				}
			} else {
				input.SourcePath = makeLibraryZIP(t, map[string]string{
					"index.js": "module.exports = 1;", "chosen.mjs": "export default 1;",
				})
			}
			input.EntryPoint = tc.explicit
			stage, err := StageLocalLibrary(input, root)
			if err != nil {
				t.Fatal(err)
			}
			if stage.EntryPoint != tc.want {
				t.Fatalf("entry = %q, want %q", stage.EntryPoint, tc.want)
			}
		})
	}
}

func TestStageLocalLibraryEnforcesSizeAndFileCountLimits(t *testing.T) {
	source := filepath.Join(t.TempDir(), "large.js")
	file, err := os.Create(source) // #nosec G304 -- t.TempDir() path
	if err != nil {
		t.Fatal(err)
	}
	if err := file.Truncate(localLibraryMaxBytes + 1); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	if _, err := StageLocalLibrary(LocalLibraryInput{Alias: "sample", SourcePath: source}, root); err == nil {
		t.Fatal("oversized file accepted")
	}
	entries, _ := os.ReadDir(root)
	if len(entries) != 0 {
		t.Fatalf("size rejection left residue: %v", entries)
	}

	members := make(map[string]string, localLibraryMaxFiles+1)
	for i := 0; i <= localLibraryMaxFiles; i++ {
		members[fmt.Sprintf("file-%03d.js", i)] = ""
	}
	archive := makeLibraryZIP(t, members)
	root = t.TempDir()
	if _, err := StageLocalLibrary(LocalLibraryInput{Alias: "sample", SourcePath: archive}, root); err == nil {
		t.Fatal("over-limit file count accepted")
	}
	entries, _ = os.ReadDir(root)
	if len(entries) != 0 {
		t.Fatalf("file-count rejection left residue: %v", entries)
	}
}

func TestStageLocalLibraryAcceptsUnicodeIdentifierAliases(t *testing.T) {
	archive := makeLibraryZIP(t, map[string]string{"index.js": "module.exports = 1;"})
	for _, alias := range []string{"caf\u00e9", "a\u0301", "$lib", "_lib", "a\u200cb", "\u2118x", "a\u00b7b"} {
		if _, err := StageLocalLibrary(LocalLibraryInput{Alias: alias, SourcePath: archive}, t.TempDir()); err != nil {
			t.Errorf("valid Unicode alias %q rejected: %v", alias, err)
		}
	}
}

func TestStageLocalLibraryRejectsInvalidAlias(t *testing.T) {
	archive := makeLibraryZIP(t, map[string]string{"index.js": "module.exports = 1;"})
	for _, alias := range []string{"", "bad-alias", "default", "1sample", "\u0301sample"} {
		root := t.TempDir()
		if _, err := StageLocalLibrary(LocalLibraryInput{Alias: alias, SourcePath: archive}, root); err == nil {
			t.Errorf("alias %q was accepted", alias)
		}
		entries, err := os.ReadDir(root)
		if err != nil || len(entries) != 0 {
			t.Errorf("alias rejection left residue: %v, %v", entries, err)
		}
	}
}

func TestStageLocalLibraryRejectsEmptyRootMember(t *testing.T) {
	archive := makeLibraryZIP(t, map[string]string{"/": "", "index.js": "module.exports = 1;"})
	root := t.TempDir()
	if _, err := StageLocalLibrary(LocalLibraryInput{Alias: "sample", SourcePath: archive}, root); err == nil || !strings.Contains(err.Error(), "unsafe library path") {
		t.Fatalf("got %v, want unsafe root-member error", err)
	}
	entries, _ := os.ReadDir(root)
	if len(entries) != 0 {
		t.Fatalf("rejected archive left residue: %v", entries)
	}
}

func TestStageLocalLibraryStagesDirectoryRelativeFiles(t *testing.T) {
	source := t.TempDir()
	if err := os.Mkdir(filepath.Join(source, "sub"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "package.json"), []byte(`{"main":"./sub/index.js"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "sub", "index.js"), []byte("module.exports = 1;"), 0o600); err != nil {
		t.Fatal(err)
	}
	stage, err := StageLocalLibrary(LocalLibraryInput{Alias: "sample", SourcePath: source}, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if stage.EntryPoint != "sub/index.js" {
		t.Fatalf("entry = %q", stage.EntryPoint)
	}
	got, err := os.ReadFile(filepath.Join(stage.Directory, "sub", "index.js"))
	if err != nil || string(got) != "module.exports = 1;" {
		t.Fatalf("staged file = %q, err=%v", got, err)
	}
}

func TestStageLocalLibraryNormalizesBenignPackageMain(t *testing.T) {
	archive := makeLibraryZIP(t, map[string]string{"package.json": `{"main":"./index.js"}`, "index.js": "module.exports = 1;"})
	stage, err := StageLocalLibrary(LocalLibraryInput{Alias: "sample", SourcePath: archive}, t.TempDir())
	if err != nil {
		t.Fatalf("benign ./ package main rejected: %v", err)
	}
	if stage.EntryPoint != "index.js" {
		t.Fatalf("entry = %q, want index.js", stage.EntryPoint)
	}
}

func TestStageLocalLibraryRejectsEscapingPackageMain(t *testing.T) {
	archive := makeLibraryZIP(t, map[string]string{"package.json": `{"main":"./../outside.js"}`, "index.js": "module.exports = 1;"})
	root := t.TempDir()
	if _, err := StageLocalLibrary(LocalLibraryInput{Alias: "sample", SourcePath: archive}, root); err == nil {
		t.Fatal("escaping package main accepted")
	}
	entries, _ := os.ReadDir(root)
	if len(entries) != 0 {
		t.Fatalf("rejected package main left residue: %v", entries)
	}
}

func TestStageLocalLibraryRequiresJSExplicitEntry(t *testing.T) {
	archive := makeLibraryZIP(t, map[string]string{"index.js": "module.exports = 1;", "data.json": `true`})
	root := t.TempDir()
	if _, err := StageLocalLibrary(LocalLibraryInput{Alias: "sample", SourcePath: archive, EntryPoint: "data.json"}, root); err == nil {
		t.Fatal("JSON support asset accepted as entry point")
	}
	entries, _ := os.ReadDir(root)
	if len(entries) != 0 {
		t.Fatalf("invalid entry selection left residue: %v", entries)
	}
}

func TestStageLocalLibraryRejectsOversizedCompressedArchive(t *testing.T) {
	valid := makeLibraryZIP(t, map[string]string{"index.js": "module.exports = 1;"})
	archive := filepath.Join(t.TempDir(), "large.zip")
	out, err := os.Create(archive) // #nosec G304 -- t.TempDir() path
	if err != nil {
		t.Fatal(err)
	}
	if _, err := out.Seek(33<<20, 0); err != nil {
		t.Fatal(err)
	}
	in, err := os.Open(valid) // #nosec G304 -- t.TempDir() path
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(out, in); err != nil {
		t.Fatal(err)
	}
	_ = in.Close()
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	if _, err := StageLocalLibrary(LocalLibraryInput{Alias: "sample", SourcePath: archive}, root); err == nil || !strings.Contains(err.Error(), "compressed archive size limit") {
		t.Fatalf("got %v, want compressed-size rejection", err)
	}
	entries, _ := os.ReadDir(root)
	if len(entries) != 0 {
		t.Fatalf("oversized archive left residue: %v", entries)
	}
}

func TestStageLocalLibraryRejectsNonAllowlistedFiles(t *testing.T) {
	archive := makeLibraryZIP(t, map[string]string{"index.js": "module.exports = 1;", "evil.bin": "x"})
	root := t.TempDir()
	if _, err := StageLocalLibrary(LocalLibraryInput{Alias: "sample", SourcePath: archive}, root); err == nil || !strings.Contains(err.Error(), "extension") {
		t.Fatalf("got %v, want extension error", err)
	}
	entries, _ := os.ReadDir(root)
	if len(entries) != 0 {
		t.Fatalf("failed ingestion left residue: %v", entries)
	}
}

func TestStageLocalLibraryKeepsNestedPathsAndRejectsEscapingArchiveMembers(t *testing.T) {
	nested := makeLibraryZIP(t, map[string]string{
		"package.json":        `{"main":"lib/deep/nested.mjs"}`,
		"lib/deep/nested.mjs": "export default 1;\n",
	})
	stage, err := StageLocalLibrary(LocalLibraryInput{Alias: "sample", SourcePath: nested}, t.TempDir())
	if err != nil || stage.EntryPoint != "lib/deep/nested.mjs" {
		t.Fatalf("nested stage = %+v, err=%v", stage, err)
	}
	if _, err := os.Stat(filepath.Join(stage.Directory, "lib", "deep", "nested.mjs")); err != nil {
		t.Fatalf("nested staged file: %v", err)
	}

	for _, member := range []string{"../escape.js", "/absolute.js", "lib/../../escape.js", `dir\escape.js`, `..\escape.js`, "C:/escape.js", "."} {
		t.Run(member, func(t *testing.T) {
			root := t.TempDir()
			stagingRoot := filepath.Join(root, "staging")
			if _, err := StageLocalLibrary(LocalLibraryInput{Alias: "sample", SourcePath: makeLibraryZIP(t, map[string]string{member: "module.exports = 1;\n"})}, stagingRoot); err == nil {
				t.Fatalf("archive member %q was staged", member)
			}
			if entries, err := os.ReadDir(root); err != nil || len(entries) != 0 {
				t.Fatalf("rejected member %q left residue: entries=%v err=%v", member, entries, err)
			}
			if err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
				if err != nil || entry.IsDir() {
					return err
				}
				if filepath.Base(path) == "escape.js" || filepath.Base(path) == "absolute.js" {
					t.Fatalf("rejected member %q wrote %s", member, path)
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestValidateLibrarySyntaxRequiresEntryInsideStagingRoot(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "staging")
	if err := os.MkdirAll(filepath.Join(root, "lib"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "lib", "nested.js"), []byte("module.exports = 1;\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(base, "outside.js")
	if err := os.WriteFile(outside, []byte("module.exports = 1;\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := validateLibrarySyntax(root, "lib/nested.js"); err != nil {
		t.Fatalf("nested staged entry rejected: %v", err)
	}
	for _, entry := range []string{"../outside.js", outside, ".", "./", "", filepath.Join("lib", "..")} {
		if err := validateLibrarySyntax(root, entry); !errors.Is(err, errLocalLibraryEscape) {
			t.Fatalf("entry %q: err = %v, want local-library escape rejection", entry, err)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "lib", "nested.js")); err != nil {
		t.Fatalf("rejected entry point changed the staging root: %v", err)
	}
	if info, err := os.Stat(root); err != nil || !info.IsDir() {
		t.Fatalf("rejected entry point removed the staging root: info=%v err=%v", info, err)
	}
}
