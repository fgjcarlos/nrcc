package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/fgjcarlos/nrcc/internal/model"
)

func appearanceConfig(svc *ConfigService, theme any, colors *model.EditorColorsConfig) model.NodeRedConfig {
	cfg := svc.GetDefault()
	cfg.EditorTheme = theme
	cfg.EditorColors = colors
	return cfg
}

func sampleColors() *model.EditorColorsConfig {
	return &model.EditorColorsConfig{
		HeaderBackground:    "#112233",
		HeaderText:          "#fff",
		Accent:              "#ff0000",
		WorkspaceBackground: "#0a0a0a",
		SidebarBackground:   "#202020",
		EnvironmentBanner:   "#cc8800",
	}
}

// renderedEditorTheme renders cfg to settings.js, evaluates it and returns
// the editorTheme object Node-RED would read.
func renderedEditorTheme(t *testing.T, svc *ConfigService, cfg model.NodeRedConfig) (string, map[string]any) {
	t.Helper()
	content := svc.renderSettings(cfg)
	exported, err := exportSettingsObject(content)
	if err != nil {
		t.Fatalf("export rendered settings: %v\n%s", err, content)
	}
	theme, _ := exported["editorTheme"].(map[string]any)
	return content, theme
}

func TestRenderEditorTheme_EmitsThemeAndKeepsExistingKeys(t *testing.T) {
	svc := NewIsolatedConfigService(t.TempDir())
	cfg := appearanceConfig(svc, map[string]any{
		"theme":      "dracula",
		"page":       map[string]any{"title": "My NR", "favicon": "/uploads/f.png"},
		"header":     map[string]any{"title": "Hdr"},
		"palette":    map[string]any{"editable": false},
		"codeEditor": map[string]any{"lib": "monaco"},
		"projects":   map[string]any{"enabled": true},
	}, nil)

	_, theme := renderedEditorTheme(t, svc, cfg)
	if theme["theme"] != "dracula" {
		t.Fatalf("theme = %v, want dracula", theme["theme"])
	}
	page, _ := theme["page"].(map[string]any)
	if page["title"] != "My NR" {
		t.Errorf("page.title = %v", page["title"])
	}
	if page["favicon"] != filepath.Join(svc.uploadsDir(), "f.png") {
		t.Errorf("page.favicon = %v", page["favicon"])
	}
	if hdr, _ := theme["header"].(map[string]any); hdr["title"] != "Hdr" {
		t.Errorf("header = %v", theme["header"])
	}
	if pal, _ := theme["palette"].(map[string]any); pal["editable"] != false {
		t.Errorf("palette = %v", theme["palette"])
	}
	if ce, _ := theme["codeEditor"].(map[string]any); ce["lib"] != "monaco" {
		t.Errorf("codeEditor = %v", theme["codeEditor"])
	}
	if pr, _ := theme["projects"].(map[string]any); pr["enabled"] != true {
		t.Errorf("projects = %v", theme["projects"])
	}
}

func TestRenderEditorTheme_DefaultEmitsNoThemeNorGeneratedCSS(t *testing.T) {
	svc := NewIsolatedConfigService(t.TempDir())
	cfg := appearanceConfig(svc, map[string]any{
		"theme": "",
		"page":  map[string]any{"title": "My NR"},
	}, &model.EditorColorsConfig{})

	content, theme := renderedEditorTheme(t, svc, cfg)
	if _, ok := theme["theme"]; ok {
		t.Errorf("Default rendered a theme key: %v", theme)
	}
	if strings.Contains(content, "nrcc-theme.css") {
		t.Errorf("Default rendered the generated stylesheet path:\n%s", content)
	}
	if page, _ := theme["page"].(map[string]any); page["title"] != "My NR" {
		t.Errorf("page.title = %v", theme["page"])
	}
}

func TestRenderEditorTheme_EmptyMapWithColorsStillRendersPageCSS(t *testing.T) {
	svc := NewIsolatedConfigService(t.TempDir())
	_, theme := renderedEditorTheme(t, svc, appearanceConfig(svc, nil, sampleColors()))
	page, _ := theme["page"].(map[string]any)
	if page["css"] != svc.editorStylesheetPath() {
		t.Fatalf("page.css = %v, want %s", page["css"], svc.editorStylesheetPath())
	}
}

func TestRenderEditorTheme_RoundTripsThemeAndGeneratedCSS(t *testing.T) {
	dir := t.TempDir()
	svc := NewIsolatedConfigService(dir)
	cfg := appearanceConfig(svc, map[string]any{"theme": "nord-not-checked-here"}, sampleColors())
	cfg.EditorTheme = map[string]any{"theme": "monokai"}

	content, theme := renderedEditorTheme(t, svc, cfg)
	want := filepath.Join(dir, "nrcc-theme.css")
	if abs, err := filepath.Abs(dir); err == nil {
		want = filepath.Join(abs, "nrcc-theme.css")
	}
	page, _ := theme["page"].(map[string]any)
	if theme["theme"] != "monokai" || page["css"] != want {
		t.Fatalf("round trip theme=%v page=%v, want monokai and %s", theme["theme"], page, want)
	}

	// The parsed value fed back (the reconcile path) must not duplicate the entry.
	again := appearanceConfig(svc, theme, sampleColors())
	_, theme2 := renderedEditorTheme(t, svc, again)
	if page2, _ := theme2["page"].(map[string]any); page2["css"] != want {
		t.Fatalf("second round trip page.css = %v, want %s\n%s", page2["css"], want, content)
	}
}

func TestMergeEditorPageCSS(t *testing.T) {
	const gen = "/data/nrcc-theme.css"
	cssOf := func(v any) any {
		m, _ := v.(map[string]any)
		page, _ := m["page"].(map[string]any)
		return page["css"]
	}
	tests := []struct {
		name   string
		theme  any
		active bool
		want   any
	}{
		{"colors append generated path", map[string]any{}, true, gen},
		{"operator string kept first", map[string]any{"page": map[string]any{"css": "/op.css"}}, true, []any{"/op.css", gen}},
		{"operator array kept in order", map[string]any{"page": map[string]any{"css": []any{"/a.css", "/b.css"}}}, true, []any{"/a.css", "/b.css", gen}},
		{"round-tripped string not duplicated", map[string]any{"page": map[string]any{"css": gen}}, true, gen},
		{"round-tripped array not duplicated", map[string]any{"page": map[string]any{"css": []any{"/op.css", gen}}}, true, []any{"/op.css", gen}},
		{"cleared removes generated keeps operator", map[string]any{"page": map[string]any{"css": []any{"/op.css", gen}}}, false, "/op.css"},
		{"cleared removes lone generated", map[string]any{"page": map[string]any{"css": gen}}, false, nil},
		{"inactive operator array left as authored", map[string]any{"page": map[string]any{"css": []any{"/a.css"}}}, false, []any{"/a.css"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := cssOf(mergeEditorPageCSS(tc.theme, gen, tc.active)); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("page.css = %#v, want %#v", got, tc.want)
			}
		})
	}
}

func TestMergeEditorPageCSS_DoesNotMutateInput(t *testing.T) {
	in := map[string]any{"page": map[string]any{"title": "t", "css": []any{"/op.css"}}}
	_ = mergeEditorPageCSS(in, "/data/nrcc-theme.css", true)
	page := in["page"].(map[string]any)
	if !reflect.DeepEqual(page["css"], []any{"/op.css"}) || page["title"] != "t" {
		t.Fatalf("input mutated: %#v", in)
	}
}

func TestValidate_EditorAppearance(t *testing.T) {
	svc := NewIsolatedConfigService(t.TempDir())
	bad := []struct {
		name    string
		cfg     model.NodeRedConfig
		wantErr string
	}{
		{"non-string theme", appearanceConfig(svc, map[string]any{"theme": 3}, nil), "editorTheme.theme"},
	}
	for _, v := range []string{"red", "#12345", "#zzzzzz", "url(x)"} {
		bad = append(bad, struct {
			name    string
			cfg     model.NodeRedConfig
			wantErr string
		}{"bad color " + v, appearanceConfig(svc, nil, &model.EditorColorsConfig{HeaderBackground: v}), "editorColors.headerBackground must be a hex color like #1a2b3c"})
	}
	for _, tc := range bad {
		t.Run(tc.name, func(t *testing.T) {
			err := svc.Validate(tc.cfg)
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("Validate err = %v, want containing %q", err, tc.wantErr)
			}
		})
	}
	for _, name := range []string{"", "dracula", "tokyo-night-storm", "zendesk-garden"} {
		if err := svc.Validate(appearanceConfig(svc, map[string]any{"theme": name}, sampleColors())); err != nil {
			t.Errorf("theme %q rejected: %v", name, err)
		}
	}
	for _, name := range []string{"nord", "Dracula", "../x", `dracula"}`} {
		err := validateEditorThemeChange(model.NodeRedConfig{}, appearanceConfig(svc, map[string]any{"theme": name}, nil))
		if want := fmt.Sprintf("editorTheme.theme %q is not a known theme preset", name); err == nil || err.Error() != want {
			t.Errorf("theme %q: err = %v, want %q", name, err, want)
		}
	}
	if got := len(knownEditorThemes); got != 36 {
		t.Errorf("known themes = %d, want 36", got)
	}
}

func TestCommitStructured_RejectedAppearanceChangesNothing(t *testing.T) {
	dir := t.TempDir()
	svc := NewIsolatedConfigService(dir)
	if err := svc.Save(svc.GetDefault()); err != nil {
		t.Fatalf("seed: %v", err)
	}
	// #nosec G304 -- the path is derived from t.TempDir() and a literal filename.
	storeBefore, _ := os.ReadFile(filepath.Join(dir, "config.json"))
	// #nosec G304 -- the path is derived from t.TempDir() and a literal filename.
	settingsBefore, _ := os.ReadFile(filepath.Join(dir, "settings.js"))

	for _, cfg := range []model.NodeRedConfig{
		appearanceConfig(svc, map[string]any{"theme": "nope"}, sampleColors()),
		appearanceConfig(svc, nil, &model.EditorColorsConfig{Accent: "red", HeaderBackground: "#123456"}),
	} {
		if _, err := svc.CommitStructured(cfg); err == nil {
			t.Fatal("CommitStructured accepted an invalid appearance")
		}
	}
	// #nosec G304 -- the path is derived from t.TempDir() and a literal filename.
	storeAfter, _ := os.ReadFile(filepath.Join(dir, "config.json"))
	// #nosec G304 -- the path is derived from t.TempDir() and a literal filename.
	settingsAfter, _ := os.ReadFile(filepath.Join(dir, "settings.js"))
	if string(storeBefore) != string(storeAfter) || string(settingsBefore) != string(settingsAfter) {
		t.Error("a rejected config changed the store or settings.js")
	}
	if _, err := os.Stat(filepath.Join(dir, "nrcc-theme.css")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("stylesheet written for a rejected config: %v", err)
	}
}

func TestGenerateEditorCSS(t *testing.T) {
	css := generateEditorCSS(sampleColors())
	if !strings.HasPrefix(css, "/* Generated by NRCC") {
		t.Errorf("css does not start with the generated-file comment:\n%s", css)
	}
	for _, want := range []string{
		"--red-ui-header-background: #112233;",
		"--red-ui-header-text-color: #fff;",
		"--red-ui-header-menu-color: #fff;",
		"--red-ui-deploy-button-background: #ff0000;",
		"--red-ui-text-color-link: #ff0000;",
		"--red-ui-node-selected-color: #ff0000;",
		"--red-ui-view-background: #0a0a0a;",
		"--red-ui-primary-background: #202020;",
		"#red-ui-header",
		"#cc8800",
	} {
		if !strings.Contains(css, want) {
			t.Errorf("css misses %q:\n%s", want, css)
		}
	}
	partial := generateEditorCSS(&model.EditorColorsConfig{WorkspaceBackground: "#000"})
	if !strings.Contains(partial, "--red-ui-view-background: #000;") || strings.Contains(partial, "header") || strings.Contains(partial, "primary-background") {
		t.Errorf("partial css emits unset fields:\n%s", partial)
	}
}

func TestSave_SyncsEditorStylesheet(t *testing.T) {
	dir := t.TempDir()
	svc := NewIsolatedConfigService(dir)
	path := filepath.Join(dir, "nrcc-theme.css")

	if err := svc.Save(appearanceConfig(svc, nil, sampleColors())); err != nil {
		t.Fatalf("save: %v", err)
	}
	// #nosec G304 -- the path is derived from t.TempDir() and a literal filename.
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("stylesheet not written: %v", err)
	}
	if !strings.Contains(string(data), "--red-ui-header-background: #112233;") {
		t.Errorf("stylesheet content:\n%s", data)
	}
	// #nosec G304 -- the path is derived from t.TempDir() and a literal filename.
	settings, _ := os.ReadFile(filepath.Join(dir, "settings.js"))
	if !strings.Contains(string(settings), "nrcc-theme.css") {
		t.Errorf("settings.js does not reference the stylesheet:\n%s", settings)
	}

	if err := svc.Save(appearanceConfig(svc, nil, nil)); err != nil {
		t.Fatalf("save default: %v", err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("Default left the stylesheet behind: %v", err)
	}
	// #nosec G304 -- the path is derived from t.TempDir() and a literal filename.
	settings, _ = os.ReadFile(filepath.Join(dir, "settings.js"))
	if strings.Contains(string(settings), "nrcc-theme.css") {
		t.Errorf("Default left the stylesheet reference:\n%s", settings)
	}
	// Removing an absent stylesheet is not an error.
	if err := svc.Save(appearanceConfig(svc, nil, nil)); err != nil {
		t.Fatalf("second default save: %v", err)
	}
}

func TestStructuredCommitAndRestore_SyncEditorStylesheet(t *testing.T) {
	dir := t.TempDir()
	svc := NewIsolatedConfigService(dir)
	path := filepath.Join(dir, "nrcc-theme.css")

	// Previous state: no colors; commit adds them; restore removes them again.
	if err := svc.Save(svc.GetDefault()); err != nil {
		t.Fatalf("seed: %v", err)
	}
	state, err := svc.CommitStructured(appearanceConfig(svc, nil, sampleColors()))
	if err != nil {
		t.Fatalf("commit: %v", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("commit did not write the stylesheet: %v", err)
	}
	if err := svc.RestoreStructured(state); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("restore left the stylesheet: %v", err)
	}

	// Previous state: colors; commit removes them; restore brings the file back.
	if err := svc.Save(appearanceConfig(svc, nil, sampleColors())); err != nil {
		t.Fatalf("seed colors: %v", err)
	}
	state, err = svc.CommitStructured(appearanceConfig(svc, nil, nil))
	if err != nil {
		t.Fatalf("commit default: %v", err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("commit left the stylesheet: %v", err)
	}
	if err := svc.RestoreStructured(state); err != nil {
		t.Fatalf("restore: %v", err)
	}
	// #nosec G304 -- the path is derived from t.TempDir() and a literal filename.
	data, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(data), "#112233") {
		t.Errorf("restore did not bring the stylesheet back: %v %s", err, data)
	}
}

func themePackageJSON(dir string) string {
	return filepath.Join(dir, "node_modules", "@node-red-contrib-themes", "theme-collection", "package.json")
}

func TestEnsureEditorThemePackage(t *testing.T) {
	var specs []string
	newSvc := func(t *testing.T, installErr error) (*ConfigService, string) {
		dir := t.TempDir()
		specs = nil
		svc := NewIsolatedConfigService(dir)
		svc.SetThemePackageInstaller(func(_ context.Context, spec string) error {
			specs = append(specs, spec)
			return installErr
		})
		return svc, dir
	}
	withTheme := func(svc *ConfigService, name string) model.NodeRedConfig {
		return appearanceConfig(svc, map[string]any{"theme": name}, sampleColors())
	}

	t.Run("skips Default", func(t *testing.T) {
		svc, _ := newSvc(t, nil)
		if err := svc.EnsureEditorThemePackage(context.Background(), withTheme(svc, "")); err != nil || len(specs) != 0 {
			t.Fatalf("err=%v specs=%v", err, specs)
		}
	})
	t.Run("skips when installed", func(t *testing.T) {
		svc, dir := newSvc(t, nil)
		if err := os.MkdirAll(filepath.Dir(themePackageJSON(dir)), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(themePackageJSON(dir), []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := svc.EnsureEditorThemePackage(context.Background(), withTheme(svc, "dracula")); err != nil || len(specs) != 0 {
			t.Fatalf("err=%v specs=%v", err, specs)
		}
	})
	t.Run("installs the pinned spec when missing", func(t *testing.T) {
		svc, _ := newSvc(t, nil)
		if err := svc.EnsureEditorThemePackage(context.Background(), withTheme(svc, "dracula")); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(specs, []string{"@node-red-contrib-themes/theme-collection@5.0.1"}) {
			t.Fatalf("specs = %v", specs)
		}
	})
	t.Run("surfaces installer failures", func(t *testing.T) {
		boom := errors.New("npm exploded")
		svc, _ := newSvc(t, boom)
		if err := svc.EnsureEditorThemePackage(context.Background(), withTheme(svc, "dracula")); !errors.Is(err, boom) {
			t.Fatalf("err = %v, want %v", err, boom)
		}
	})
	t.Run("pinned spec is a valid package name", func(t *testing.T) {
		if err := ValidatePackageName(editorThemePackageSpec); err != nil {
			t.Fatal(err)
		}
	})
}

// A theme NRCC does not ship (a third-party theme plugin written into
// settings.js) survives the raw reconcile and later saves, and needs no
// collection install; changing to another unknown theme is still rejected.
func TestCustomThemeFromSourceIsKept(t *testing.T) {
	dir := t.TempDir()
	svc := NewIsolatedConfigService(dir)
	if err := svc.Save(svc.GetDefault()); err != nil {
		t.Fatalf("seed: %v", err)
	}
	custom := appearanceConfig(svc, map[string]any{"theme": "custom-corp"}, nil)
	if _, err := svc.ReconcileRawSettings(svc.renderSettings(custom)); err != nil {
		t.Fatalf("raw reconcile rejected a custom theme: %v", err)
	}
	if err := svc.Save(custom); err != nil {
		t.Fatalf("save with the live custom theme: %v", err)
	}
	// #nosec G304 -- the path is derived from t.TempDir() and a literal filename.
	settings, _ := os.ReadFile(filepath.Join(dir, "settings.js"))
	if !strings.Contains(string(settings), `theme: "custom-corp"`) {
		t.Errorf("settings.js lost the custom theme:\n%s", settings)
	}
	other := appearanceConfig(svc, map[string]any{"theme": "other-custom"}, nil)
	if err := svc.Save(other); err == nil || !strings.Contains(err.Error(), `editorTheme.theme "other-custom" is not a known theme preset`) {
		t.Errorf("switching to another unknown theme: err = %v", err)
	}
	called := false
	svc.SetThemePackageInstaller(func(context.Context, string) error { called = true; return nil })
	if err := svc.EnsureEditorThemePackage(context.Background(), custom); err != nil || called {
		t.Errorf("custom theme install: err=%v called=%v, want no install", err, called)
	}
}

func TestApplyCoordinator_ThemeInstallFailureRestoresStore(t *testing.T) {
	f := newApplyCoordinatorFixture(t)
	if err := f.svc.Save(f.svc.GetDefault()); err != nil {
		t.Fatalf("seed: %v", err)
	}
	boom := errors.New("npm exploded")
	f.svc.SetThemePackageInstaller(func(context.Context, string) error { return boom })
	// #nosec G304 -- the path is derived from t.TempDir() and a literal filename.
	storeBefore, _ := os.ReadFile(filepath.Join(f.dir, "config.json"))
	cfg := appearanceConfig(f.svc, map[string]any{"theme": "dracula"}, nil)

	_, err := f.coordinator.Apply(context.Background(), ApplyRequest{
		Path:             f.settingsPath,
		StructuredConfig: &cfg,
		Expected:         f.liveRevision(t),
		Actor:            "test",
	})
	var applyErr *ApplyError
	if !errors.As(err, &applyErr) || applyErr.Stage != ApplyStageValidate || !errors.Is(err, boom) {
		t.Fatalf("err = %v, want validate-stage ApplyError wrapping the installer error", err)
	}
	// #nosec G304 -- the path is derived from t.TempDir() and a literal filename.
	storeAfter, _ := os.ReadFile(filepath.Join(f.dir, "config.json"))
	got, err := f.svc.Get()
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if theme, _ := got.EditorTheme.(map[string]any); theme["theme"] != nil {
		t.Errorf("store kept the theme after the failed install (before=%s after=%s)", storeBefore, storeAfter)
	}
	events := f.recorder.snapshot()
	if len(events) == 0 || events[len(events)-1].Action != "apply.failure" || events[len(events)-1].MetaCopy["apply_stage"] != "validate" {
		t.Errorf("audit events = %+v, want a validate-stage apply.failure last", events)
	}
}
