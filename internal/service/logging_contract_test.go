package service

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fgjcarlos/nrcc/internal/model"
)

// handWrittenLoggingFixture carries an operator-owned `internal` block
// (Node-RED ignores it: it has no handler function) and a console block
// whose metrics value is a JavaScript expression.
const handWrittenLoggingFixture = `module.exports = {
  uiPort: 1880,
  httpAdminRoot: '/',
  httpNodeRoot: '/',
  logging: {
    console: { level: 'info', metrics: process.env.X === "1", audit: false },
    internal: { level: 'debug', metrics: process.env.Y === "1" },
  },
}
`

func seedSettings(t *testing.T, content string) (*ConfigService, string) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.js")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("seed: %v", err)
	}
	return NewIsolatedConfigService(dir), path
}

func readSettings(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path) // #nosec G304 -- path is derived from t.TempDir().
	if err != nil {
		t.Fatalf("read settings.js: %v", err)
	}
	return string(data)
}

// S4: NRCC never writes logging.internal: Node-RED ignores a handler without
// a handler function.
func TestPatchSettingsJS_DoesNotWriteInternalHandler(t *testing.T) {
	source := "module.exports = {\n  uiPort: 1880,\n}\n"
	cfg := model.DefaultNodeRedConfig()
	cfg.Logging = map[string]any{
		"console":  map[string]any{"level": "debug"},
		"internal": map[string]any{"level": "trace", "metrics": true},
	}

	patched := patchSettingsJS(source, cfg)

	if strings.Contains(patched, "internal") {
		t.Errorf("patched settings.js wrote the internal handler:\n%s", patched)
	}
	if !strings.Contains(patched, "console: { level: 'debug' }") {
		t.Errorf("patched settings.js lost the console values:\n%s", patched)
	}
	if generated := generateSettingsJS(cfg); strings.Contains(generated, "internal") {
		t.Errorf("generated settings.js wrote the internal handler:\n%s", generated)
	}
}

// S4: a hand-written internal block survives a save byte for byte, even when
// the payload carries different internal values and the console changes.
func TestSave_LeavesHandWrittenInternalBlockUntouched(t *testing.T) {
	svc, path := seedSettings(t, handWrittenLoggingFixture)

	cfg, err := svc.Get()
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	cfg.Logging = map[string]any{
		"console":  map[string]any{"level": "warn"},
		"internal": map[string]any{"level": "error", "metrics": true, "audit": true},
	}
	if err := svc.Save(cfg); err != nil {
		t.Fatalf("Save: %v", err)
	}

	written := readSettings(t, path)
	wantInternal := `internal: { level: 'debug', metrics: process.env.Y === "1" },`
	if !strings.Contains(written, wantInternal) {
		t.Errorf("hand-written internal block changed:\n%s", written)
	}
	if !strings.Contains(written, "console: { level: 'warn', metrics: process.env.X === \"1\", audit: false }") {
		t.Errorf("console level was not applied or other console values changed:\n%s", written)
	}
}

// S5: a save that carries only some logging properties (or none) never
// rewrites the others: a non-literal expression survives.
func TestSave_KeepsNonLiteralLoggingValues(t *testing.T) {
	cases := []struct {
		name    string
		logging any
		want    string
	}{
		{"unrelated field", nil, `console: { level: 'info', metrics: process.env.X === "1", audit: false }`},
		{"level only", map[string]any{"console": map[string]any{"level": "debug"}},
			`console: { level: 'debug', metrics: process.env.X === "1", audit: false }`},
		{"audit only", map[string]any{"console": map[string]any{"audit": true}},
			`console: { level: 'info', metrics: process.env.X === "1", audit: true }`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc, path := seedSettings(t, handWrittenLoggingFixture)
			cfg, err := svc.Get()
			if err != nil {
				t.Fatalf("Get: %v", err)
			}
			cfg.UIPort, cfg.Port = 1881, 1881
			cfg.Logging = tc.logging
			if err := svc.Save(cfg); err != nil {
				t.Fatalf("Save: %v", err)
			}
			written := readSettings(t, path)
			if !strings.Contains(written, tc.want) {
				t.Errorf("console block = want %s in:\n%s", tc.want, written)
			}
			if !strings.Contains(written, "uiPort: 1881") {
				t.Errorf("uiPort was not saved:\n%s", written)
			}
		})
	}
}

// S5/PRESERVE: editing the console level, metrics and audit still works.
func TestSave_EditsConsoleLevelMetricsAudit(t *testing.T) {
	svc, path := seedSettings(t, loggingFixture)
	cfg, err := svc.Get()
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	cfg.Logging = map[string]any{
		"console": map[string]any{"level": "trace", "metrics": true, "audit": true},
	}
	if err := svc.Save(cfg); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if written := readSettings(t, path); !strings.Contains(written, "console: { level: 'trace', metrics: true, audit: true }") {
		t.Errorf("console edit did not reach settings.js:\n%s", written)
	}
}

// S6: levels outside the Node-RED set are rejected, naming the field.
func TestValidate_RejectsInvalidLoggingLevel(t *testing.T) {
	svc := NewIsolatedConfigService(t.TempDir())
	for _, level := range []any{"verbose", "INFO", "", 3} {
		cfg := model.DefaultNodeRedConfig()
		cfg.Logging = map[string]any{"console": map[string]any{"level": level}}
		err := svc.Validate(cfg)
		if err == nil || !strings.Contains(err.Error(), "logging.console.level") {
			t.Errorf("Validate(level=%v) = %v, want an error naming logging.console.level", level, err)
		}
	}
	for _, level := range []string{"fatal", "error", "warn", "info", "debug", "trace", "off"} {
		cfg := model.DefaultNodeRedConfig()
		cfg.Logging = map[string]any{"console": map[string]any{"level": level}}
		if err := svc.Validate(cfg); err != nil {
			t.Errorf("Validate(level=%s) = %v, want nil", level, err)
		}
	}
}

// S6: a rejected save leaves settings.js untouched.
func TestSave_RejectsInvalidLoggingLevelWithoutWriting(t *testing.T) {
	svc, path := seedSettings(t, loggingFixture)
	cfg, err := svc.Get()
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	cfg.Logging = map[string]any{"console": map[string]any{"level": "verbose"}}
	if err := svc.Save(cfg); err == nil || !strings.Contains(err.Error(), "logging.console.level") {
		t.Fatalf("Save error = %v, want logging.console.level", err)
	}
	if got := readSettings(t, path); got != loggingFixture {
		t.Errorf("rejected save changed settings.js:\n%s", got)
	}
}

// S6: only the submitted console level is validated. An internal level in the
// payload is ignored, and a level already on disk never blocks a save.
func TestValidate_IgnoresInternalLevel(t *testing.T) {
	cfg := model.DefaultNodeRedConfig()
	cfg.Logging = map[string]any{"internal": map[string]any{"level": "verbose"}}
	if err := NewIsolatedConfigService(t.TempDir()).Validate(cfg); err != nil {
		t.Errorf("Validate = %v, want nil", err)
	}
}

func TestSave_KeepsInvalidLevelOnDiskWhenLoggingNotSubmitted(t *testing.T) {
	source := strings.Replace(handWrittenLoggingFixture, "level: 'debug'", "level: 'verbos'", 1)
	svc, path := seedSettings(t, source)
	cfg, err := svc.Get()
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	cfg.UIPort, cfg.Port, cfg.Logging = 1881, 1881, nil
	if err := svc.Save(cfg); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if got := readSettings(t, path); !strings.Contains(got, `internal: { level: 'verbos', metrics: process.env.Y === "1" }`) {
		t.Errorf("hand-written internal block changed:\n%s", got)
	}
}
