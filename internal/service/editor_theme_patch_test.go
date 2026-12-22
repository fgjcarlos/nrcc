package service

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fgjcarlos/nrcc/internal/model"
)

func themeConfig(theme map[string]any) model.NodeRedConfig {
	cfg := model.DefaultNodeRedConfig()
	if theme != nil {
		cfg.EditorTheme = theme
	}
	return cfg
}

func TestPatchEditorTheme_StockSettingsChangesOnlyTheTitle(t *testing.T) {
	stock := stockSettings(t)
	cfg, err := NewIsolatedConfigService(t.TempDir()).parseConfigFromContent(stock)
	if err != nil {
		t.Fatal(err)
	}
	if untouched := patchEditorTheme(stock, cfg); untouched != stock {
		t.Error("a save without theme changes rewrote the block")
	}
	theme := cfg.EditorTheme.(map[string]any)
	theme["page"] = map[string]any{"title": "Plant 8"}

	patched := patchEditorTheme(stock, cfg)

	added := "        page: { title: \"Plant 8\" },\n"
	if strings.Count(patched, added) != 1 || strings.Replace(patched, added, "", 1) != stock {
		t.Errorf("more than the title changed:\n%s", patched)
	}
	if again := patchEditorTheme(patched, cfg); again != patched {
		t.Error("a second save is not a no-op")
	}
}

func TestPatchEditorTheme(t *testing.T) {
	title := map[string]any{"page": map[string]any{"title": "New"}, "projects": map[string]any{"enabled": false}}
	tests := map[string]struct {
		theme      map[string]any
		body, want string
	}{
		"replaces a value and keeps its comments": {title,
			"{\n    page: { title: 'Old' /* shown */, custom: 1 }, // page\n    projects: { enabled: false, workflow: { mode: 'auto' } } // last\n  }",
			"{\n    page: { title: \"New\" /* shown */, custom: 1 }, // page\n    projects: { enabled: false, workflow: { mode: 'auto' } } // last\n  },"},
		"adds the missing comma before a trailing comment": {title,
			"{\n    projects: { enabled: false } // last\n  }",
			"{\n    projects: { enabled: false }, // last\n    page: { title: \"New\" },\n  },"},
		"fills an object that holds only comments": {title,
			"{\n    page: {\n      // title: 'x'\n    },\n    projects: { enabled: false },\n  }",
			"{\n    page: {\n      // title: 'x'\n      title: \"New\",\n    },\n    projects: { enabled: false },\n  },"},
		"single line": {title, "{ projects: { enabled: false } }", "{ projects: { enabled: false }, page: { title: \"New\" } },"},
		"empty":       {title, "{}", "{ page: { title: \"New\" }, projects: { enabled: false } },"},
		"removes cleared options and empty sections": {title,
			"{\n    theme: 'dark',\n    login: { image: '/a.png' },\n    palette: { editable: false, allowList: ['*'] },\n    page: { title: 'New' },\n    projects: { enabled: false },\n    tours: false\n  }",
			"{\n    palette: { allowList: ['*'] },\n    page: { title: 'New' },\n    projects: { enabled: false },\n  },"},
		"keeps computed options": {title,
			"{\n    header: { title: process.env.NAME },\n    ...shared,\n    tours: isDemo,\n    page: { title: 'New' },\n    projects: { enabled: false },\n  }",
			"{\n    header: { title: process.env.NAME },\n    ...shared,\n    tours: isDemo,\n    page: { title: 'New' },\n    projects: { enabled: false },\n  },"},
		"no theme in the configuration removes nothing": {nil,
			"{ theme: 'dark', projects: { enabled: false } }", "{ theme: 'dark', projects: { enabled: false } },"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			wrap := func(entry string) string {
				return "const shared = {}, isDemo = false;\nmodule.exports = {\n  editorTheme: " + entry + "\n}\n"
			}
			got := patchEditorTheme(wrap(tc.body), themeConfig(tc.theme))
			want := wrap(tc.want)
			if strings.Join(strings.Fields(got), " ") != strings.Join(strings.Fields(want), " ") {
				t.Errorf("got:\n%s\nwant:\n%s", got, want)
			}
			if again := patchEditorTheme(got, themeConfig(tc.theme)); again != got {
				t.Errorf("not idempotent:\n%s", again)
			}
			checkNodeSyntax(t, got)
		})
	}
}

func checkNodeSyntax(t *testing.T, content string) {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Log("node is not installed; syntax not checked")
		return
	}
	path := filepath.Join(t.TempDir(), "settings.js")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	// #nosec G204 -- fixed command on a test file.
	if out, err := exec.Command(node, "--check", path).CombinedOutput(); err != nil {
		t.Errorf("invalid JavaScript: %v\n%s\n%s", err, out, content)
	}
}

func TestPatchEditorTheme_VariableIsKeptWithoutValues(t *testing.T) {
	content := "module.exports = {\n  editorTheme: sharedTheme,\n}\n"
	if got := patchEditorTheme(content, themeConfig(nil)); got != content {
		t.Errorf("got:\n%s", got)
	}
}

func TestSave_KeepsPageCSSThePayloadOmits(t *testing.T) {
	for name, tc := range map[string]struct {
		page map[string]any
		kept bool
	}{
		"omitted": {map[string]any{"title": "New"}, true},
		"cleared": {map[string]any{"title": "New", "css": ""}, false},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			svc := NewIsolatedConfigService(dir)
			path := filepath.Join(dir, "settings.js")
			source := "module.exports = {\n  uiPort: 1880,\n  editorTheme: { page: { title: 'Old', css: '/own.css' } },\n}\n"
			if err := os.WriteFile(path, []byte(source), 0o600); err != nil {
				t.Fatal(err)
			}
			for range 2 { // before and after the saved configuration exists
				if err := svc.Save(themeConfig(map[string]any{"page": tc.page})); err != nil {
					t.Fatal(err)
				}
				if got := strings.Contains(readFileString(t, path), "/own.css"); got != tc.kept {
					t.Errorf("page.css kept = %v:\n%s", got, readFileString(t, path))
				}
			}
		})
	}
}

func TestSave_KeepsCodeEditorOptionsThePayloadOmits(t *testing.T) {
	const source = "module.exports = {\n  uiPort: 1880,\n  editorTheme: {\n    codeEditor: { lib: \"ace\", options: { theme: \"vs-dark\", fontSize: 14 } },\n  },\n}\n"
	page := map[string]any{"title": "New"}
	for name, tc := range map[string]struct {
		source string
		theme  map[string]any
		want   string
	}{
		"omitted":      {source, map[string]any{"page": page}, `codeEditor: { lib: "ace", options: { theme: "vs-dark", fontSize: 14 } }`},
		"lib only":     {source, map[string]any{"codeEditor": map[string]any{"lib": "monaco"}}, `codeEditor: { lib: "monaco", options: { theme: "vs-dark", fontSize: 14 } }`},
		"option only":  {source, map[string]any{"codeEditor": map[string]any{"options": map[string]any{"fontSize": 18}}}, `codeEditor: { lib: "ace", options: { theme: "vs-dark", fontSize: 18 } }`},
		"null clears":  {source, map[string]any{"codeEditor": map[string]any{"lib": nil}}, `codeEditor: { options: { theme: "vs-dark", fontSize: 14 } }`},
		"never set":    {"module.exports = {\n  uiPort: 1880,\n}\n", map[string]any{"page": page}, ""},
		"newly chosen": {"module.exports = {\n  uiPort: 1880,\n}\n", map[string]any{"codeEditor": map[string]any{"lib": "ace"}}, `codeEditor: { lib: "ace" }`},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			svc := NewIsolatedConfigService(dir)
			path := filepath.Join(dir, "settings.js")
			if err := os.WriteFile(path, []byte(tc.source), 0o600); err != nil {
				t.Fatal(err)
			}
			for range 2 { // before and after the saved configuration exists
				if err := svc.Save(themeConfig(tc.theme)); err != nil {
					t.Fatal(err)
				}
				got := readFileString(t, path)
				if strings.Contains(got, "codeEditor") != (tc.want != "") || !strings.Contains(strings.Join(strings.Fields(got), " "), tc.want) {
					t.Errorf("want %q in:\n%s", tc.want, got)
				}
			}
		})
	}
}

func TestReconcileRawSettings_ReadsTheThemeOfASourceTheSandboxRefuses(t *testing.T) {
	svc := NewIsolatedConfigService(t.TempDir())
	if _, err := svc.Update(func(current *model.NodeRedConfig) error {
		*current = themeConfig(map[string]any{"page": map[string]any{"title": "Stale"}})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	snapshot, err := svc.ReconcileRawSettings(stockSettings(t))
	if err != nil {
		t.Fatal(err)
	}
	theme, _ := snapshot.Committed.EditorTheme.(map[string]any)
	editor, _ := theme["codeEditor"].(map[string]any)
	if theme["page"] != nil || editor["lib"] != "monaco" {
		t.Errorf("theme = %v", theme)
	}
}
