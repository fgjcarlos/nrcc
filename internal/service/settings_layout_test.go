package service

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dop251/goja"
)

// evalSettings runs a settings.js source and returns module.exports.
func evalSettings(t *testing.T, source string) map[string]any {
	t.Helper()
	vm := goja.New()
	value, err := vm.RunString("var module = {}, process = { env: {} }; function require(name) { return { name: name, readFileSync: function (path) { return path; } }; }\n" + source + "\n;module.exports")
	if err != nil {
		t.Fatalf("invalid settings.js: %v\n%s", err, source)
	}
	settings, ok := value.Export().(map[string]any)
	if !ok {
		t.Fatalf("module.exports is not an object:\n%s", source)
	}
	return settings
}

func TestSave_WritesEverySettingsLayout(t *testing.T) {
	for name, source := range map[string]string{
		"one line":                     `module.exports = { uiPort: 1880, flowFile: "old.json", custom: { lang: "x" } };`,
		"one line, no semicolon":       `module.exports = {uiPort:1880,flowFile:"old.json",custom:{lang:"x"}}`,
		"brace after the last value":   "module.exports = {\n  uiPort: 1880,\n  custom: { lang: \"x\" },\n  flowFile: \"old.json\" };\n",
		"first property on brace line": "module.exports = { uiPort: 1880,\n  custom: { lang: \"x\" },\n  flowFile: \"old.json\",\n};\n",
		"shared line":                  "module.exports = {\n  uiPort: 1880, flowFile: \"old.json\",\n  custom: { lang: \"x\" },\n};\n",
		"comment after the value":      "module.exports = {\n  uiPort: 1880, // keep me\n  flowFile: \"old.json\", /* keep me */\n  custom: { lang: \"x\" } // keep me\n};\n",
		"code after the export":        "module.exports = {\n  uiPort: 1880,\n  flowFile: \"old.json\",\n  custom: { lang: \"x\" },\n};\n// keep me\n",
		"quoted keys":                  "module.exports = {\n  \"uiPort\": 1880,\n  'flowFile': \"old.json\",\n  \"custom\": { \"lang\": \"x\" }\n};\n",
		"nested key at line start":     "module.exports = {\n  custom: {\n    lang: \"x\",\n  },\n  uiPort: process.env.PORT || 1880,\n  flowFile: \"old.json\"\n};\n",
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			svc := NewIsolatedConfigService(dir)
			path := filepath.Join(dir, "settings.js")
			if err := os.WriteFile(path, []byte(source), 0o600); err != nil {
				t.Fatal(err)
			}
			cfg := themeConfig(map[string]any{"page": map[string]any{"title": "Plant"}})
			cfg.Port, cfg.UIPort, cfg.FlowFile, cfg.Lang = 1999, 1999, "new.json", "de"
			var first string
			for range 2 {
				if err := svc.Save(cfg); err != nil {
					t.Fatal(err)
				}
				saved := readFileString(t, path)
				settings := evalSettings(t, saved)
				theme, _ := settings["editorTheme"].(map[string]any)
				page, _ := theme["page"].(map[string]any)
				custom, _ := settings["custom"].(map[string]any)
				if settings["uiPort"] != int64(1999) || settings["flowFile"] != "new.json" || settings["lang"] != "de" || page["title"] != "Plant" || custom["lang"] != "x" {
					t.Errorf("settings = %v\n%s", settings, saved)
				}
				if strings.Count(saved, "uiPort") != 1 || strings.Count(saved, "keep me") != strings.Count(source, "keep me") {
					t.Errorf("duplicate property or lost comment:\n%s", saved)
				}
				if first == "" {
					first = saved
				} else if saved != first {
					t.Errorf("second save changed the file:\n%s\n---\n%s", first, saved)
				}
			}
		})
	}
}

func TestSettingsBlocksOnASharedLine(t *testing.T) {
	const source = `module.exports = { uiPort: 1880, https: { key: require("fs").readFileSync("/k.pem") }, env: [{ name: "A", value: "b]", type: "str" }], httpStatic: "/srv/own", functionGlobalContext: { os: require("os") }, logging: { console: { level: "warn" } } };`
	cfg, err := NewIsolatedConfigService(t.TempDir()).parseConfigFromContent(source)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Https == nil || cfg.Https.Key != "/k.pem" {
		t.Errorf("https = %+v", cfg.Https)
	}
	if got := parseLoggingBlock(source)["console"]["level"]; got != "warn" {
		t.Errorf("logging level = %v", got)
	}
	if got := ensureHTTPStatic(source, PublicUploadsDir); got != source {
		t.Errorf("the operator's httpStatic changed:\n%s", got)
	}
	legacy := strings.Replace(source, "/srv/own", "uploads", 1)
	if got := evalSettings(t, ensureHTTPStatic(legacy, PublicUploadsDir))["httpStatic"]; got != PublicUploadsDir {
		t.Errorf("legacy httpStatic = %v", got)
	}
	removed := evalSettings(t, removeArrayKey(removeObjectKey(source, "https"), "env"))
	if removed["https"] != nil || removed["env"] != nil || removed["httpStatic"] != "/srv/own" {
		t.Errorf("after removing https and env: %v", removed)
	}
	globals, _ := evalSettings(t, activateLibraryInSettings(source, "lodash", "_", true))["functionGlobalContext"].(map[string]any)
	osModule, _ := globals["os"].(map[string]any)
	lodash, _ := globals["_"].(map[string]any)
	if osModule["name"] != "os" || lodash["name"] != "lodash" {
		t.Errorf("functionGlobalContext = %v", globals)
	}
}

func TestSave_RefusesASourceItCannotEdit(t *testing.T) {
	const source = "const settings = { uiPort: 1880 };\nmodule.exports = settings;\n"
	dir := t.TempDir()
	svc := NewIsolatedConfigService(dir)
	path := filepath.Join(dir, "settings.js")
	if err := os.WriteFile(path, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := themeConfig(map[string]any{"page": map[string]any{"title": "Plant"}})
	if err := svc.Save(cfg); !errors.Is(err, ErrSourceNotExports) {
		t.Errorf("Save error = %v", err)
	}
	if _, err := svc.CommitStructured(cfg); !errors.Is(err, ErrSourceNotExports) {
		t.Errorf("CommitStructured error = %v", err)
	}
	if readFileString(t, path) != source || svc.store.Exists() {
		t.Error("a refused save changed settings.js or the stored configuration")
	}
}
