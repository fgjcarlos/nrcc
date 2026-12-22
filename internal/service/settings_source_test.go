package service

import (
	"os"
	"strings"
	"testing"

	"github.com/fgjcarlos/nrcc/internal/model"
)

// stockSettings is the unmodified settings.js of the node-red 5.0.10 package.
func stockSettings(t *testing.T) string {
	t.Helper()
	content, err := os.ReadFile("testdata/settings-nodered-5-stock.js")
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}

func TestParseConfig_StockSettingsIgnoresCommentedExamples(t *testing.T) {
	cfg, err := NewIsolatedConfigService(t.TempDir()).parseConfigFromContent(stockSettings(t))
	if err != nil {
		t.Fatal(err)
	}
	want := model.DefaultNodeRedConfig()
	if cfg.RequireHttps || cfg.Https != nil || cfg.DisableEditor || cfg.ProjectsEnabled || cfg.AdminAuth != nil {
		t.Errorf("commented settings are active: %+v", cfg)
	}
	if cfg.HTTPAdminRoot != want.HTTPAdminRoot || cfg.HTTPNodeRoot != want.HTTPNodeRoot || cfg.UIHost != want.UIHost ||
		cfg.UserDir != want.UserDir || cfg.NodesDir != want.NodesDir || cfg.Lang != want.Lang || cfg.CredentialSecret != "" {
		t.Errorf("commented strings are active: %+v", cfg)
	}
	if cfg.Port != 1880 || cfg.FlowFile != "flows.json" {
		t.Errorf("port = %d, flowFile = %q", cfg.Port, cfg.FlowFile)
	}
}

func TestPatchSettings_StockSettingsStaysUnaffectedByComments(t *testing.T) {
	cfg, err := NewIsolatedConfigService(t.TempDir()).parseConfigFromContent(stockSettings(t))
	if err != nil {
		t.Fatal(err)
	}
	cfg.EditorTheme = map[string]any{"page": map[string]any{"title": "Plant 7"}}
	patched := patchSettingsJS(stockSettings(t), cfg)
	after, err := NewIsolatedConfigService(t.TempDir()).parseConfigFromContent(patched)
	if err != nil {
		t.Fatal(err)
	}
	if after.UIHost != cfg.UIHost || after.HTTPAdminRoot != cfg.HTTPAdminRoot || after.RequireHttps || after.Port != 1880 {
		t.Errorf("patched settings drifted: %+v", after)
	}
	for _, example := range []string{"//uiHost:", "//httpAdminRoot:", "//requireHttps:", "//https:"} {
		if !strings.Contains(patched, example) {
			t.Errorf("the commented example %q was lost", example)
		}
	}
}

// The stock file reads process.env, which the sandbox refuses, so the declared
// keys come from the parsed source.
func TestReconcileRawSettings_CommentedKeysKeepTheMirror(t *testing.T) {
	svc := NewIsolatedConfigService(t.TempDir())
	if _, err := svc.Update(func(current *model.NodeRedConfig) error {
		*current = model.DefaultNodeRedConfig()
		current.Lang = "de"
		current.HTTPNodeRoot = "/api"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	snapshot, err := svc.ReconcileRawSettings(stockSettings(t))
	if err != nil {
		t.Fatal(err)
	}
	if got := snapshot.Committed; got.Lang != "de" || got.HTTPNodeRoot != "/api" {
		t.Errorf("a commented key reset the mirror: lang=%q httpNodeRoot=%q", got.Lang, got.HTTPNodeRoot)
	}
}

func TestSettingsSource_Values(t *testing.T) {
	const comments = "  // uiHost: '1.1.1.1',\n  /*\n  uiHost: '2.2.2.2',\n  requireHttps: true,\n  */\n"
	tests := map[string]string{
		"parsed":              "module.exports = {\n" + comments + "  nested: { uiHost: '3.3.3.3' },\n  uiHost: '0.0.0.0', // uiHost: '4.4.4.4'\n  uiPort: process.env.PORT || 1999,\n}",
		"export via variable": "const s = {\n" + comments + "  link: 'http://x', re: /[/'\"]\\/\\//,\n  uiHost: '0.0.0.0',\n  uiPort: process.env.PORT || 1999,\n}\nmodule.exports = s",
	}
	for name, content := range tests {
		t.Run(name, func(t *testing.T) {
			source := newSettingsSource(content)
			if (source.object != nil) != (name == "parsed") {
				t.Fatalf("unexpected parse outcome: %v", source.object)
			}
			if got := source.stringValue("uiHost", ""); got != "0.0.0.0" {
				t.Errorf("uiHost = %q", got)
			}
			if got := source.intValue("uiPort", 1880); got != 1999 {
				t.Errorf("uiPort = %d", got)
			}
			if source.boolValue("requireHttps", false) || source.declaredKeys()["requireHttps"] {
				t.Error("a commented requireHttps is active")
			}
		})
	}
}

func TestSettingsSource_CredentialSecretExpressionIsNotReported(t *testing.T) {
	source := newSettingsSource(`module.exports = { credentialSecret: process.env.SECRET || "dev" }`)
	if got := source.credentialSecret(); got != "" {
		t.Errorf("credentialSecret = %q; a save would overwrite the expression", got)
	}
}

func TestPatchSettings_BlockCommentedKeysAreNotReplaced(t *testing.T) {
	content := "module.exports = {\n  /*\n  uiHost: '9.9.9.9',\n  https: {\n    key: 'x',\n  },\n  */\n  uiPort: 1880,\n}\n"
	if _, _, found := findTopLevelBlock(content, "https"); found {
		t.Error("found a commented https block")
	}
	patched := replaceScalarKey(content, "uiHost", `"0.0.0.0"`)
	if !strings.Contains(patched, "uiHost: '9.9.9.9'") {
		t.Errorf("the comment was rewritten:\n%s", patched)
	}
	if got := newSettingsSource(patched).stringValue("uiHost", ""); got != "0.0.0.0" {
		t.Errorf("uiHost = %q in\n%s", got, patched)
	}
}
