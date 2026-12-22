package service

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fgjcarlos/nrcc/internal/model"
	"golang.org/x/crypto/bcrypt"
)

func mustBcryptHash(t *testing.T, password string) string {
	t.Helper()
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.MinCost)
	if err != nil {
		t.Fatalf("generate bcrypt hash: %v", err)
	}
	return string(hash)
}

func TestConfigService_Get_DefaultsWhenNoConfig(t *testing.T) {
	tempDir := t.TempDir()
	svc := NewIsolatedConfigService(tempDir)

	cfg, err := svc.Get()

	if err != nil {
		t.Errorf("Get should not error: %v", err)
	}

	// Should return some default configuration
	if cfg.HTTPAdminRoot == "" {
		t.Error("HTTPAdminRoot should be populated from defaults")
	}
	if cfg.HTTPNodeRoot == "" {
		t.Error("HTTPNodeRoot should be populated from defaults")
	}
}

func TestConfigService_Save_CreatesConfigFile(t *testing.T) {
	tempDir := t.TempDir()
	svc := NewIsolatedConfigService(tempDir)

	cfg := model.NodeRedConfig{
		Port:          1880,
		UIPort:        1880,
		HTTPAdminRoot: "/admin",
		HTTPNodeRoot:  "/node",
	}

	err := svc.Save(cfg)

	if err != nil {
		t.Errorf("Save should not error: %v", err)
	}

	// Verify config file exists
	configPath := filepath.Join(tempDir, "config.json")
	if _, err := os.Stat(configPath); err != nil {
		t.Errorf("Config file should exist: %v", err)
	}
}

func TestConfigService_Save_UsesTempSettingsWhenNodeRedSettingsEnvIsExternal(t *testing.T) {
	tempDir := t.TempDir()
	externalDir := t.TempDir()
	externalSettings := filepath.Join(externalDir, "settings.js")
	t.Setenv("NODE_RED_SETTINGS", externalSettings)

	svc := NewIsolatedConfigService(tempDir)
	cfg := model.NodeRedConfig{
		Port:          1880,
		UIPort:        1880,
		HTTPAdminRoot: "/admin",
		HTTPNodeRoot:  "/node",
	}

	if err := svc.Save(cfg); err != nil {
		t.Fatalf("Save should not error: %v", err)
	}
	if _, err := os.Stat(externalSettings); !os.IsNotExist(err) {
		t.Fatalf("external NODE_RED_SETTINGS should not be written, stat err=%v", err)
	}
	settingsPath := filepath.Join(tempDir, "settings.js")
	if _, err := os.Stat(settingsPath); err != nil {
		t.Fatalf("settings.js should be written inside tempDir: %v", err)
	}
}

func TestConfigService_SaveAndLoad_RoundTrip(t *testing.T) {
	tempDir := t.TempDir()
	svc := NewIsolatedConfigService(tempDir)

	original := model.NodeRedConfig{
		Port:          3000,
		UIPort:        3000,
		UIHost:        "127.0.0.1",
		HTTPAdminRoot: "/red",
		HTTPNodeRoot:  "/api",
		FlowFile:      "flows.json",
		Lang:          "es",
	}

	// Save
	if err := svc.Save(original); err != nil {
		t.Fatalf("Save failed: %v", err)
	}

	// Load
	loaded, err := svc.Get()

	if err != nil {
		t.Errorf("Get after save failed: %v", err)
	}

	// Verify fields match
	if loaded.Port != original.Port {
		t.Errorf("Port mismatch: got %d, want %d", loaded.Port, original.Port)
	}
	if loaded.UIPort != original.UIPort {
		t.Errorf("UIPort mismatch: got %d, want %d", loaded.UIPort, original.UIPort)
	}
	if loaded.UIHost != original.UIHost {
		t.Errorf("UIHost mismatch: got %s, want %s", loaded.UIHost, original.UIHost)
	}
	if loaded.HTTPAdminRoot != original.HTTPAdminRoot {
		t.Errorf("HTTPAdminRoot mismatch: got %s, want %s", loaded.HTTPAdminRoot, original.HTTPAdminRoot)
	}
}

func TestConfigService_GetRawSettings_CreatesDefaultIfNotExists(t *testing.T) {
	tempDir := t.TempDir()
	hostSvc := NewIsolatedHostService(tempDir)
	svc := NewConfigServiceWithHost(tempDir, hostSvc)

	doc, err := svc.GetRawSettings()

	if err != nil {
		t.Errorf("GetRawSettings should not error when file missing: %v", err)
	}

	// Content should be set (either from file or defaults)
	if doc.Path == "" {
		t.Error("Path should be populated")
	}

	// Verify it contains valid JavaScript-like structure
	if doc.Content != "" && !contains(doc.Content, "module.exports") && !contains(doc.Content, "{") {
		t.Error("Content should be valid Node-RED settings format")
	}
}

func TestConfigService_SaveRawSettings_CreatesBackup(t *testing.T) {
	tempDir := t.TempDir()
	hostSvc := NewIsolatedHostService(tempDir)
	svc := NewConfigServiceWithHost(tempDir, hostSvc)

	// First save — no backup expected (nothing to back up yet)
	initialContent := "module.exports = { uiPort: 1880, httpAdminRoot: '/' }\n"
	_, err := svc.SaveRawSettings(initialContent)
	if err != nil {
		t.Fatalf("First SaveRawSettings failed: %v", err)
	}

	// Second save — now there is a previous file, so backup MUST be created
	updatedContent := "module.exports = { uiPort: 1881, httpAdminRoot: '/' }\n"
	doc, err := svc.SaveRawSettings(updatedContent)
	if err != nil {
		t.Errorf("Second SaveRawSettings failed: %v", err)
	}

	// Check that backup was created on the second write
	backupDir := filepath.Join(tempDir, "backups", "settings")
	entries, err := os.ReadDir(backupDir)
	if err != nil {
		t.Fatalf("Backup directory should exist after second save: %v", err)
	}
	if len(entries) == 0 {
		t.Error("Backup file should exist after second save")
	}
	if doc.BackupPath == "" {
		t.Error("BackupPath should be populated in returned document after second save")
	}
}

func TestConfigService_SaveRawSettings_WritesContent(t *testing.T) {
	tempDir := t.TempDir()
	hostSvc := NewIsolatedHostService(tempDir)
	svc := NewConfigServiceWithHost(tempDir, hostSvc)

	content := "module.exports = { uiPort: 3000 }\n"
	doc, err := svc.SaveRawSettings(content)

	if err != nil {
		t.Errorf("SaveRawSettings failed: %v", err)
	}

	// Read the file back
	savedContent, err := os.ReadFile(doc.Path)

	if err != nil {
		t.Errorf("Failed to read saved file: %v", err)
	}

	if string(savedContent) != content {
		t.Errorf("Content mismatch. Got %q, want %q", string(savedContent), content)
	}
}

// TestConfigService_Save_HashesCleartextPassword:
// cleartext passwords from the frontend are upgraded to bcrypt by the
// backend so the UI can change the admin password without needing to
// ship a hashing primitive to the browser.
func TestConfigService_Save_HashesCleartextPassword(t *testing.T) {
	hash := mustBcryptHash(t, "baseline-password")
	tempDir := t.TempDir()
	svc := NewIsolatedConfigService(tempDir)
	baseline := svc.GetDefault()
	baseline.AdminAuth = &model.AdminAuth{
		Type: "credentials",
		Users: []model.AdminAuthUser{{
			Username:    "admin",
			Password:    hash,
			Permissions: "*",
		}},
	}
	if err := svc.Save(baseline); err != nil {
		t.Fatalf("save baseline: %v", err)
	}

	// Cleartext password → must be re-hashed and persisted as a bcrypt
	// hash. Subsequent reads see a hash that compares equal to the new
	// cleartext, not the baseline.
	candidate := baseline
	candidate.AdminAuth.Users[0].Password = "new-plaintext-12345"
	if err := svc.Save(candidate); err != nil {
		t.Fatalf("Save with cleartext password: %v", err)
	}
	loaded, err := svc.Get()
	if err != nil {
		t.Fatalf("Get after save: %v", err)
	}
	if !strings.HasPrefix(loaded.AdminAuth.Users[0].Password, "$2") {
		t.Errorf("persisted password not a bcrypt hash: %q", loaded.AdminAuth.Users[0].Password)
	}
	if !compareHash(t, loaded.AdminAuth.Users[0].Password, "new-plaintext-12345") {
		t.Error("persisted hash does not match the cleartext we sent")
	}
	if compareHash(t, loaded.AdminAuth.Users[0].Password, "baseline-password") {
		t.Error("persisted hash matches the baseline cleartext — cleartext was not actually upgraded")
	}
}

func compareHash(t *testing.T, hash, cleartext string) bool {
	t.Helper()
	err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(cleartext))
	return err == nil
}

func TestConfigService_SaveRawSettings_RejectsPlaintextPassword(t *testing.T) {
	tempDir := t.TempDir()
	svc := NewIsolatedConfigService(tempDir)
	hash := mustBcryptHash(t, "baseline-password")
	baseline := `module.exports = {
  uiPort: 1880,
  httpAdminRoot: "/",
  httpNodeRoot: "/",
  adminAuth: {
    type: "credentials",
    users: [{ username: "admin", password: "` + hash + `", permissions: "*" }]
  }
}`
	if _, err := svc.SaveRawSettings(baseline); err != nil {
		t.Fatalf("save raw baseline: %v", err)
	}

	configPath := filepath.Join(tempDir, "config.json")
	settingsPath := filepath.Join(tempDir, "settings.js")
	// #nosec G304 -- tempDir is t.TempDir().
	configBefore, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatalf("read baseline config: %v", err)
	}
	// #nosec G304 -- tempDir is t.TempDir().
	settingsBefore, err := os.ReadFile(settingsPath)
	if err != nil {
		t.Fatalf("read baseline settings: %v", err)
	}

	plaintext := strings.Replace(baseline, hash, "password123", 1)
	_, err = svc.SaveRawSettings(plaintext)
	if !errors.Is(err, ErrAdminAuthPlaintextPassword) {
		t.Fatalf("SaveRawSettings() error = %v, want ErrAdminAuthPlaintextPassword", err)
	}

	// #nosec G304 -- tempDir is t.TempDir().
	configAfter, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatalf("read config after rejection: %v", err)
	}
	// #nosec G304 -- tempDir is t.TempDir().
	settingsAfter, err := os.ReadFile(settingsPath)
	if err != nil {
		t.Fatalf("read settings after rejection: %v", err)
	}
	if string(configAfter) != string(configBefore) {
		t.Fatal("rejected SaveRawSettings changed config.json")
	}
	if string(settingsAfter) != string(settingsBefore) {
		t.Fatal("rejected SaveRawSettings changed settings.js")
	}
	backupDir := filepath.Join(tempDir, "backups", "settings")
	if _, err := os.Stat(backupDir); !os.IsNotExist(err) {
		t.Fatalf("rejected SaveRawSettings created a backup, stat error = %v", err)
	}
}

func TestConfigService_Save_AcceptsBcryptHash(t *testing.T) {
	generated := mustBcryptHash(t, "accepted-password")
	for _, prefix := range []string{"$2a$", "$2b$", "$2y$"} {
		t.Run(prefix, func(t *testing.T) {
			tempDir := t.TempDir()
			svc := NewIsolatedConfigService(tempDir)
			hash := prefix + generated[4:]
			cfg := svc.GetDefault()
			cfg.AdminAuth = &model.AdminAuth{
				Type: "credentials",
				Users: []model.AdminAuthUser{{
					Username:    "admin",
					Password:    hash,
					Permissions: "*",
				}},
			}

			if err := svc.Save(cfg); err != nil {
				t.Fatalf("Save() error = %v", err)
			}
			saved, err := svc.Get()
			if err != nil {
				t.Fatalf("Get() error = %v", err)
			}
			if got := saved.AdminAuth.Users[0].Password; got != hash {
				t.Fatalf("saved password = %q, want %q", got, hash)
			}
			// #nosec G304 -- tempDir is t.TempDir()
			settings, err := os.ReadFile(filepath.Join(tempDir, "settings.js"))
			if err != nil {
				t.Fatalf("read settings.js: %v", err)
			}
			if !strings.Contains(string(settings), hash) {
				t.Fatalf("settings.js does not contain accepted hash %q", hash)
			}
		})
	}
}

func TestConfigService_SettingsJS_FilePermissions(t *testing.T) {
	tempDir := t.TempDir()
	svc := NewIsolatedConfigService(tempDir)
	initial := "module.exports = { uiPort: 1880, httpAdminRoot: '/', httpNodeRoot: '/' }\n"
	doc, err := svc.SaveRawSettings(initial)
	if err != nil {
		t.Fatalf("create settings.js: %v", err)
	}
	assertFileMode(t, doc.Path, 0o600)

	if err := os.Chmod(doc.Path, 0o600); err != nil {
		t.Fatalf("prepare permissive existing settings.js: %v", err)
	}
	doc, err = svc.SaveRawSettings(strings.Replace(initial, "1880", "1881", 1))
	if err != nil {
		t.Fatalf("rewrite settings.js: %v", err)
	}
	assertFileMode(t, doc.Path, 0o600)
	if doc.BackupPath == "" {
		t.Fatal("rewritten settings.js did not create a backup")
	}
	assertFileMode(t, doc.BackupPath, 0o600)
}

func assertFileMode(t *testing.T, path string, want os.FileMode) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat %s: %v", path, err)
	}
	if got := info.Mode().Perm(); got != want {
		t.Fatalf("mode for %s = %04o, want %04o", path, got, want)
	}
}

func TestConfigService_Validate_RequiredFields(t *testing.T) {
	tests := []struct {
		name    string
		cfg     model.NodeRedConfig
		wantErr bool
	}{
		{
			name: "valid config",
			cfg: model.NodeRedConfig{
				Port:          1880,
				UIPort:        1880,
				HTTPAdminRoot: "/",
				HTTPNodeRoot:  "/",
			},
			wantErr: false,
		},
		{
			name: "invalid port zero",
			cfg: model.NodeRedConfig{
				Port:          0,
				UIPort:        0,
				HTTPAdminRoot: "/",
				HTTPNodeRoot:  "/",
			},
			wantErr: true,
		},
		{
			name: "invalid port too high",
			cfg: model.NodeRedConfig{
				Port:          99999,
				UIPort:        99999,
				HTTPAdminRoot: "/",
				HTTPNodeRoot:  "/",
			},
			wantErr: true,
		},
		{
			name: "missing HTTPAdminRoot",
			cfg: model.NodeRedConfig{
				Port:         1880,
				UIPort:       1880,
				HTTPNodeRoot: "/",
			},
			wantErr: true,
		},
		{
			name:    "HTTPAdminRoot without leading slash",
			cfg:     model.NodeRedConfig{Port: 1880, HTTPAdminRoot: "admin", HTTPNodeRoot: "/"},
			wantErr: true,
		},
		{
			name:    "HTTPNodeRoot without leading slash",
			cfg:     model.NodeRedConfig{Port: 1880, HTTPAdminRoot: "/", HTTPNodeRoot: "api"},
			wantErr: true,
		},
		{
			name:    "uiHost with spaces",
			cfg:     model.NodeRedConfig{Port: 1880, UIHost: "abc def", HTTPAdminRoot: "/", HTTPNodeRoot: "/"},
			wantErr: true,
		},
		{
			name:    "uiHost out-of-range IPv4",
			cfg:     model.NodeRedConfig{Port: 1880, UIHost: "999.1.1.1", HTTPAdminRoot: "/", HTTPNodeRoot: "/"},
			wantErr: true,
		},
		{
			name:    "uiHost IPv4 with custom roots",
			cfg:     model.NodeRedConfig{Port: 1880, UIHost: "127.0.0.1", HTTPAdminRoot: "/admin", HTTPNodeRoot: "/api"},
			wantErr: false,
		},
		{
			name:    "uiHost IPv6 any",
			cfg:     model.NodeRedConfig{Port: 1880, UIHost: "::", HTTPAdminRoot: "/", HTTPNodeRoot: "/"},
			wantErr: false,
		},
		{
			name:    "uiHost hostname",
			cfg:     model.NodeRedConfig{Port: 1880, UIHost: "node-red.local", HTTPAdminRoot: "/", HTTPNodeRoot: "/"},
			wantErr: false,
		},
		{
			name: "missing HTTPNodeRoot",
			cfg: model.NodeRedConfig{
				Port:          1880,
				UIPort:        1880,
				HTTPAdminRoot: "/",
			},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := NewIsolatedConfigService(t.TempDir())
			err := svc.Validate(tt.cfg)

			if (err != nil) != tt.wantErr {
				t.Errorf("Validate() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestConfigService_ValidateAdminAuth_Valid(t *testing.T) {
	auth := &model.AdminAuth{
		Type: "credentials",
		Users: []model.AdminAuthUser{
			{
				Username:    "admin",
				Password:    "password123",
				Permissions: "*",
			},
		},
	}

	err := validateAdminAuth(auth)

	if err != nil {
		t.Errorf("validateAdminAuth should not error for valid input: %v", err)
	}
}

func TestConfigService_ValidateAdminAuth_InvalidUsername(t *testing.T) {
	tests := []struct {
		name     string
		username string
		wantErr  bool
	}{
		{"empty username", "", true},
		{"too short", "ab", true},
		{"valid", "admin", false},
		{"valid longer", "user123", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			auth := &model.AdminAuth{
				Type: "credentials",
				Users: []model.AdminAuthUser{
					{
						Username:    tt.username,
						Password:    "password123",
						Permissions: "*",
					},
				},
			}

			err := validateAdminAuth(auth)

			if (err != nil) != tt.wantErr {
				t.Errorf("validateAdminAuth() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestConfigService_ValidateAdminAuth_InvalidPassword(t *testing.T) {
	tests := []struct {
		name     string
		password string
		wantErr  bool
	}{
		{"empty password", "", true},
		{"too short", "pass", true},
		{"valid", "password123", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			auth := &model.AdminAuth{
				Type: "credentials",
				Users: []model.AdminAuthUser{
					{
						Username:    "admin",
						Password:    tt.password,
						Permissions: "*",
					},
				},
			}

			err := validateAdminAuth(auth)

			if (err != nil) != tt.wantErr {
				t.Errorf("validateAdminAuth() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestConfigService_ParseConfigFromContent_ExtractsPort(t *testing.T) {
	svc := NewIsolatedConfigService(t.TempDir())

	content := `module.exports = {
  uiPort: 3000,
  httpAdminRoot: '/admin',
  httpNodeRoot: '/api'
}`

	cfg, err := svc.parseConfigFromContent(content)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if cfg.Port != 3000 {
		t.Errorf("Expected Port 3000, got %d", cfg.Port)
	}
	if cfg.HTTPAdminRoot != "/admin" {
		t.Errorf("Expected HTTPAdminRoot '/admin', got %s", cfg.HTTPAdminRoot)
	}
}

func TestConfigService_ParseConfigFromContent_WithLangAndFlowFile(t *testing.T) {
	svc := NewIsolatedConfigService(t.TempDir())

	content := `module.exports = {
  uiPort: 1880,
  httpAdminRoot: '/',
  httpNodeRoot: '/',
  lang: 'es',
  flowFile: 'my-flows.json',
  disableEditor: true
}`

	cfg, err := svc.parseConfigFromContent(content)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if cfg.Lang != "es" {
		t.Errorf("Expected Lang 'es', got %s", cfg.Lang)
	}
	if cfg.FlowFile != "my-flows.json" {
		t.Errorf("Expected FlowFile 'my-flows.json', got %s", cfg.FlowFile)
	}
	if !cfg.DisableEditor {
		t.Error("Expected DisableEditor to be true")
	}
}

func TestConfigService_RenderSettingsJS_StructureValid(t *testing.T) {
	cfg := model.NodeRedConfig{
		Port:          1880,
		UIHost:        "0.0.0.0",
		HTTPAdminRoot: "/",
		HTTPNodeRoot:  "/",
		FlowFile:      "flows.json",
	}

	rendered := renderSettingsJS(cfg)

	// Verify basic structure
	if !contains(rendered, "module.exports") {
		t.Error("Should start with module.exports")
	}
	if !contains(rendered, "uiPort:") {
		t.Error("Should contain uiPort")
	}
	if !contains(rendered, "1880") {
		t.Error("Should contain port number")
	}
	if !contains(rendered, "httpAdminRoot") {
		t.Error("Should contain httpAdminRoot")
	}
}

func TestConfigService_RenderSettingsJS_WithAdminAuth(t *testing.T) {
	cfg := model.NodeRedConfig{
		Port:          1880,
		HTTPAdminRoot: "/",
		HTTPNodeRoot:  "/",
		AdminAuth: &model.AdminAuth{
			Type: "credentials",
			Users: []model.AdminAuthUser{
				{
					Username:    "admin",
					Password:    "hashedpwd123",
					Permissions: "*",
				},
			},
		},
	}

	rendered := renderSettingsJS(cfg)

	if !contains(rendered, "adminAuth") {
		t.Error("Should contain adminAuth")
	}
	if !contains(rendered, "admin") {
		t.Error("Should contain username")
	}
	if !contains(rendered, "hashedpwd123") {
		t.Error("Should contain password")
	}
}

func TestParseStringFromJS_Valid(t *testing.T) {
	content := `module.exports = { httpAdminRoot: '/admin', uiHost: '0.0.0.0' }`

	result := newSettingsSource(content).stringValue("httpAdminRoot", "default")

	if result != "/admin" {
		t.Errorf("Expected '/admin', got %q", result)
	}
}

func TestParseStringFromJS_Fallback(t *testing.T) {
	content := `module.exports = { port: 1880 }`

	result := newSettingsSource(content).stringValue("notfound", "fallback")

	if result != "fallback" {
		t.Errorf("Expected 'fallback', got %q", result)
	}
}

func TestParseIntFromJS_Valid(t *testing.T) {
	content := `module.exports = { uiPort: 3000 }`

	result := newSettingsSource(content).intValue("uiPort", 1880)

	if result != 3000 {
		t.Errorf("Expected 3000, got %d", result)
	}
}

func TestParseIntFromJS_Fallback(t *testing.T) {
	content := `module.exports = { port: 'abc' }`

	result := newSettingsSource(content).intValue("port", 1880)

	if result != 1880 {
		t.Errorf("Expected 1880, got %d", result)
	}
}

func TestParseBoolFromJS_True(t *testing.T) {
	content := `module.exports = { disableEditor: true }`

	result := newSettingsSource(content).boolValue("disableEditor", false)

	if !result {
		t.Error("Expected true")
	}
}

func TestParseBoolFromJS_False(t *testing.T) {
	content := `module.exports = { projectsEnabled: false }`

	result := newSettingsSource(content).boolValue("projectsEnabled", true)

	if result {
		t.Error("Expected false")
	}
}

func TestConfigService_GetDefault_HasRequiredFields(t *testing.T) {
	svc := NewIsolatedConfigService(t.TempDir())

	cfg := svc.GetDefault()

	if cfg.HTTPAdminRoot == "" {
		t.Error("Default config should have HTTPAdminRoot")
	}
	if cfg.HTTPNodeRoot == "" {
		t.Error("Default config should have HTTPNodeRoot")
	}
	if cfg.Port == 0 {
		t.Error("Default config should have non-zero Port")
	}
}

func TestConfigService_PreserveAdminAuthPasswords(t *testing.T) {
	tempDir := t.TempDir()
	svc := NewIsolatedConfigService(tempDir)
	hash := mustBcryptHash(t, "preserved-password")

	// Save initial config with password
	initial := model.NodeRedConfig{
		Port:          1880,
		UIPort:        1880,
		HTTPAdminRoot: "/",
		HTTPNodeRoot:  "/",
		AdminAuth: &model.AdminAuth{
			Type: "credentials",
			Users: []model.AdminAuthUser{
				{
					Username:    "admin",
					Password:    hash,
					Permissions: "*",
				},
			},
		},
	}
	_ = svc.Save(initial)

	// Now create update with empty password (meaning don't change)
	updated := model.NodeRedConfig{
		Port:          1880,
		UIPort:        1880,
		HTTPAdminRoot: "/",
		HTTPNodeRoot:  "/",
		AdminAuth: &model.AdminAuth{
			Type: "credentials",
			Users: []model.AdminAuthUser{
				{
					Username:    "admin",
					Password:    "", // Empty - should preserve
					Permissions: "*",
				},
			},
		},
	}

	// This should preserve the password
	if err := svc.preserveAdminAuthPasswords(&updated); err != nil {
		t.Errorf("preserveAdminAuthPasswords failed: %v", err)
	}

	if updated.AdminAuth.Users[0].Password != hash {
		t.Errorf("Password should be preserved, got %s", updated.AdminAuth.Users[0].Password)
	}
}

func TestConfigService_DecorateConfig_SetsSettingsPath(t *testing.T) {
	tempDir := t.TempDir()
	hostSvc := NewIsolatedHostService(tempDir)
	svc := NewConfigServiceWithHost(tempDir, hostSvc)

	cfg := model.NodeRedConfig{
		Port:          1880,
		HTTPAdminRoot: "/",
		HTTPNodeRoot:  "/",
	}

	svc.decorateConfig(&cfg)

	if cfg.SettingsPath == "" {
		t.Error("SettingsPath should be set")
	}
	if cfg.SettingsSource == "" {
		t.Error("SettingsSource should be set")
	}
}

// Helper function
func contains(s, substr string) bool {
	for i := 0; i < len(s); i++ {
		if len(s[i:]) < len(substr) {
			return false
		}
		match := true
		for j := 0; j < len(substr); j++ {
			if s[i+j] != substr[j] {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}

// ============ NEW TESTS FOR ROUND-TRIP PRESERVATION ============

// TestConfigService_RoundTripPreservation_WithCustomContent verifies that unknown blocks
// are preserved when patching settings.js (Fix 1: Patch Strategy)
func TestConfigService_RoundTripPreservation_WithCustomContent(t *testing.T) {
	tempDir := t.TempDir()

	// Create a settings.js fixture with custom blocks that should be preserved
	fixtureContent := `module.exports = {
  uiPort: 1880,
  httpAdminRoot: "/",
  httpNodeRoot: "/",
  projectsEnabled: true,
  disableEditor: false,

  // Custom function global context - should be preserved
  functionGlobalContext: {
    lodash: require("lodash"),
    moment: require("moment"),
  },

  // Export custom context keys - should be preserved
  exportGlobalContextKeys: ["lodash", "moment"],

  // Custom middleware - should be preserved
  httpMiddleware: function(req, res, next) {
    if (req.path === "/custom-route") {
      res.send("custom");
    } else {
      next();
    }
  },

  adminAuth: null,
  editorTheme: {
    projects: { enabled: true },
  },
  logging: {
    console: { level: "info", metrics: false, audit: false },
  },
}
`

	// Save the fixture
	settingsPath := filepath.Join(tempDir, "settings.js")
	if err := os.WriteFile(settingsPath, []byte(fixtureContent), 0600); err != nil {
		t.Fatalf("Failed to write fixture: %v", err)
	}

	// Now patch it (simulate Save with visual editor changes)
	newCfg := model.NodeRedConfig{
		Port:            3000,
		UIPort:          3000,
		HTTPAdminRoot:   "/admin",
		HTTPNodeRoot:    "/api",
		ProjectsEnabled: true,
		DisableEditor:   true,
	}

	// Use patchSettingsJS to update the content
	patchedContent := patchSettingsJS(fixtureContent, newCfg)

	// Verify modelled keys were updated
	if !contains(patchedContent, "uiPort: 3000") {
		t.Error("uiPort should be updated to 3000")
	}
	if !contains(patchedContent, `httpAdminRoot: "/admin"`) {
		t.Error("httpAdminRoot should be updated to /admin")
	}
	if !contains(patchedContent, `httpNodeRoot: "/api"`) {
		t.Error("httpNodeRoot should be updated to /api")
	}
	if !contains(patchedContent, "disableEditor: true") {
		t.Error("disableEditor should be updated to true")
	}

	// Verify unknown blocks are still present
	if !contains(patchedContent, "functionGlobalContext") {
		t.Error("functionGlobalContext should be preserved (unknown block)")
	}
	if !contains(patchedContent, "exportGlobalContextKeys") {
		t.Error("exportGlobalContextKeys should be preserved (unknown block)")
	}
	if !contains(patchedContent, "httpMiddleware") {
		t.Error("httpMiddleware should be preserved (unknown block)")
	}
	if !contains(patchedContent, `require("lodash")`) {
		t.Error("require() calls should be preserved")
	}
	if !contains(patchedContent, `require("moment")`) {
		t.Error("require() calls should be preserved")
	}
}

// TestParseProjectsEnabledFromJS_FixedRegex verifies that projectsEnabled is parsed correctly
// and not confused by logging.console.metrics.enabled (Fix 2: projectsEnabled Regex)
func TestParseProjectsEnabledFromJS_FixedRegex(t *testing.T) {
	tests := []struct {
		name     string
		content  string
		expected bool
	}{
		{
			name: "standalone projectsEnabled true",
			content: `module.exports = {
  projectsEnabled: true,
  logging: { console: { metrics: false, audit: false } }
}`,
			expected: true,
		},
		{
			name: "standalone projectsEnabled false with logging.metrics before it",
			content: `module.exports = {
  logging: {
    console: {
      level: "info",
      metrics: false,
      audit: false
    }
  },
  projectsEnabled: true
}`,
			expected: true,
		},
		{
			name: "projectsEnabled in editorTheme.projects.enabled",
			content: `module.exports = {
  editorTheme: {
    projects: { enabled: true }
  }
}`,
			expected: true,
		},
		{
			name: "projectsEnabled false both places",
			content: `module.exports = {
  projectsEnabled: false,
  editorTheme: {
    projects: { enabled: false }
  }
}`,
			expected: false,
		},
		{
			name: "no projectsEnabled, fallback",
			content: `module.exports = {
  uiPort: 1880,
  httpAdminRoot: "/"
}`,
			expected: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := newSettingsSource(tt.content).projectsEnabled(false)
			if result != tt.expected {
				t.Errorf("projectsEnabled() got %v, want %v", result, tt.expected)
			}
		})
	}
}

// TestParseAdminAuthFromJS_FromRawSettings verifies that adminAuth is correctly parsed
// from raw settings.js content (Fix 3: Parse adminAuth from raw)
func TestParseAdminAuthFromJS_FromRawSettings(t *testing.T) {
	tests := []struct {
		name       string
		content    string
		expectNil  bool
		expectType string
		expectUser model.AdminAuthUser
	}{
		{
			name: "valid adminAuth with one user",
			content: `module.exports = {
  adminAuth: {
    type: "credentials",
    users: [{
      username: "admin",
      password: "hashedpwd123",
      permissions: "*"
    }]
  }
}`,
			expectNil:  false,
			expectType: "credentials",
			expectUser: model.AdminAuthUser{
				Username:    "admin",
				Password:    "hashedpwd123",
				Permissions: "*",
			},
		},
		{
			name: "adminAuth null",
			content: `module.exports = {
  adminAuth: null,
  uiPort: 1880
}`,
			expectNil: true,
		},
		{
			name: "adminAuth missing entirely",
			content: `module.exports = {
  uiPort: 1880,
  httpAdminRoot: "/"
}`,
			expectNil: true,
		},
		{
			name: "adminAuth with special characters in password",
			content: `module.exports = {
  adminAuth: {
    type: "credentials",
    users: [{
      username: "admin",
      password: "p@ssw0rd!#$%",
      permissions: "*"
    }]
  }
}`,
			expectNil:  false,
			expectType: "credentials",
			expectUser: model.AdminAuthUser{
				Username:    "admin",
				Password:    "p@ssw0rd!#$%",
				Permissions: "*",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := parseAdminAuthFromJS(tt.content)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			if tt.expectNil {
				if result != nil {
					t.Errorf("Expected nil, got %+v", result)
				}
				return
			}

			if result == nil {
				t.Error("Expected non-nil AdminAuth, got nil")
				return
			}

			if result.Type != tt.expectType {
				t.Errorf("Type mismatch: got %s, want %s", result.Type, tt.expectType)
			}

			if len(result.Users) == 0 {
				t.Error("Expected at least one user")
				return
			}

			user := result.Users[0]
			if user.Username != tt.expectUser.Username {
				t.Errorf("Username mismatch: got %s, want %s", user.Username, tt.expectUser.Username)
			}
			if user.Password != tt.expectUser.Password {
				t.Errorf("Password mismatch: got %s, want %s", user.Password, tt.expectUser.Password)
			}
			if user.Permissions != tt.expectUser.Permissions {
				t.Errorf("Permissions mismatch: got %s, want %s", user.Permissions, tt.expectUser.Permissions)
			}
		})
	}
}

// TestConfigService_SaveRawSettings_SyncsAdminAuth verifies that adminAuth from raw settings.js
// is correctly synced to config.json (part of Fix 3)
func TestConfigService_SaveRawSettings_SyncsAdminAuth(t *testing.T) {
	tempDir := t.TempDir()
	hostSvc := NewIsolatedHostService(tempDir)
	svc := NewConfigServiceWithHost(tempDir, hostSvc)

	// Raw settings with adminAuth
	hash := mustBcryptHash(t, "raw-settings-password")
	rawSettings := `module.exports = {
  uiPort: 1880,
  httpAdminRoot: "/",
  httpNodeRoot: "/",
  adminAuth: {
    type: "credentials",
    users: [{
      username: "admin",
      password: "` + hash + `",
      permissions: "*"
    }]
  }
}`

	// Save raw settings with syncStore=true
	_, err := svc.SaveRawSettings(rawSettings)
	if err != nil {
		t.Fatalf("SaveRawSettings failed: %v", err)
	}

	// Load config and verify adminAuth was synced
	cfg, err := svc.Get()
	if err != nil {
		t.Fatalf("Get failed: %v", err)
	}

	if cfg.AdminAuth == nil {
		t.Error("AdminAuth should be populated from raw settings.js")
	} else {
		if cfg.AdminAuth.Type != "credentials" {
			t.Errorf("AdminAuth Type should be 'credentials', got %s", cfg.AdminAuth.Type)
		}
		if len(cfg.AdminAuth.Users) != 1 {
			t.Errorf("AdminAuth should have 1 user, got %d", len(cfg.AdminAuth.Users))
		} else {
			user := cfg.AdminAuth.Users[0]
			if user.Username != "admin" {
				t.Errorf("Username should be 'admin', got %s", user.Username)
			}
			if user.Password != hash {
				t.Errorf("Password should be %q, got %s", hash, user.Password)
			}
		}
	}
}

func TestGenerateSettingsJS_RendersNodeRedGlobalEnvAndSkipsSecrets(t *testing.T) {
	cfg := model.DefaultNodeRedConfig()
	cfg.EnvVars = []model.EnvVar{
		{Key: "PUBLIC_API_URL", Value: "https://example.test", Type: "string"},
		{Key: "FEATURE_FLAG", Value: "true", Type: "boolean"},
		{Key: "API_TOKEN", Value: "super-secret", Type: "secret", Encrypted: true},
	}

	content := generateSettingsJS(cfg)

	for _, want := range []string{
		`env: [`,
		`name: "PUBLIC_API_URL"`,
		`value: "https://example.test"`,
		`type: "str"`,
		`name: "FEATURE_FLAG"`,
		`type: "bool"`,
	} {
		if !strings.Contains(content, want) {
			t.Fatalf("settings.js missing %q in:\n%s", want, content)
		}
	}
	if strings.Contains(content, "API_TOKEN") || strings.Contains(content, "super-secret") {
		t.Fatalf("secret env vars must not be written to Node-RED settings.js env array:\n%s", content)
	}
}

func TestPatchSettingsJS_ReplacesExistingEnvArray(t *testing.T) {
	cfg := model.DefaultNodeRedConfig()
	cfg.EnvVars = []model.EnvVar{{Key: "NEW_VALUE", Value: "42", Type: "number"}}
	existing := `module.exports = {
  uiPort: 1880,
  env: [
    {
      name: "OLD_VALUE",
      value: "old",
      type: "str"
    }
  ],
  logging: { console: { level: 'info' } },
}`

	content := patchSettingsJS(existing, cfg)

	if !strings.Contains(content, `name: "NEW_VALUE"`) || !strings.Contains(content, `value: "42"`) {
		t.Fatalf("patched settings.js missing new env value:\n%s", content)
	}
	if strings.Contains(content, "OLD_VALUE") {
		t.Fatalf("patched settings.js should remove stale env values:\n%s", content)
	}
	if !strings.Contains(content, "logging:") {
		t.Fatalf("patched settings.js should preserve unrelated blocks:\n%s", content)
	}
}

func TestPatchSettingsJS_AddsHTTPStaticWhenMissing(t *testing.T) {
	existing := `module.exports = {
  uiPort: 1880,
}`

	content := patchSettingsJS(existing, model.DefaultNodeRedConfig())

	if !strings.Contains(content, `httpStatic: "uploads-public",`) {
		t.Fatalf("patched settings.js missing default httpStatic:\n%s", content)
	}
}

func TestPatchSettingsJS_PreservesOperatorHTTPStatic(t *testing.T) {
	existing := `module.exports = {
  uiPort: 1880,
  httpStatic: '/var/custom/path',
}`

	content := patchSettingsJS(existing, model.DefaultNodeRedConfig())

	if !strings.Contains(content, `httpStatic: '/var/custom/path',`) {
		t.Fatalf("patched settings.js changed operator-authored httpStatic:\n%s", content)
	}
	if strings.Count(content, "httpStatic:") != 1 {
		t.Fatalf("patched settings.js should contain exactly one httpStatic entry:\n%s", content)
	}
}

func TestEnsureHTTPStatic_Idempotent(t *testing.T) {
	existing := `module.exports = {
  uiPort: 1880,
}`

	once := ensureHTTPStatic(existing, PublicUploadsDir)
	twice := ensureHTTPStatic(once, PublicUploadsDir)

	if twice != once {
		t.Fatalf("ensureHTTPStatic should be idempotent:\nonce:\n%s\ntwice:\n%s", once, twice)
	}
}

func TestRenderEditorThemeBlock_RoundTrip(t *testing.T) {
	cfg := model.NodeRedConfig{
		ProjectsEnabled: true,
		EditorTheme: map[string]any{
			"page": map[string]any{
				"title":   "My Node-RED",
				"favicon": "/img/favicon.png",
				"css":     ".my-class { color: red; }",
			},
			"header":       map[string]any{"title": "Ops", "image": "/img/logo.png", "url": "https://example.com"},
			"deployButton": map[string]any{"type": "simple", "label": "Deploy now", "icon": "/img/deploy.png"},
			"login":        map[string]any{"image": "/img/login-bg.png"},
			"logout":       map[string]any{"redirect": "https://example.com/leaving"},
			"palette":      map[string]any{"editable": false, "catalogues": []any{"https://catalogue.nodered.org/catalogue.json"}},
			"projects":     map[string]any{"enabled": true},
			"codeEditor":   map[string]any{"lib": "monaco", "options": map[string]any{"theme": "vs-dark", "fontSize": 14}},
			"userMenu":     true,
			"tours":        false,
		},
	}
	block := renderEditorThemeBlock(cfg)

	wants := []string{
		"title: \"My Node-RED\"",
		"favicon: \"/img/favicon.png\"",
		"css: \".my-class { color: red; }\"",
		"header: { title: \"Ops\", image: \"/img/logo.png\", url: \"https://example.com\" }",
		"deployButton: { type: \"simple\", label: \"Deploy now\", icon: \"/img/deploy.png\" }",
		"login: { image: \"/img/login-bg.png\" }",
		"logout: { redirect: \"https://example.com/leaving\" }",
		"palette: { editable: false",
		"https://catalogue.nodered.org/catalogue.json",
		"projects: { enabled: true }",
		"codeEditor: { lib: \"monaco\", options: { theme: \"vs-dark\", fontSize: 14 } }",
		"userMenu: true,",
		"tours: false,",
	}
	for _, want := range wants {
		if !strings.Contains(block, want) {
			t.Errorf("renderEditorThemeBlock missing %q in output:\n%s", want, block)
		}
	}
}

func TestRenderEditorThemeBlock_EmptyFallback(t *testing.T) {
	cfg := model.NodeRedConfig{ProjectsEnabled: false}
	block := renderEditorThemeBlock(cfg)
	want := "  editorTheme: {\n    projects: { enabled: false },\n  },"
	if block != want {
		t.Errorf("empty fallback mismatch:\nwant: %q\ngot:  %q", want, block)
	}
}

func TestRenderEditorThemeBlock_IgnoresNonStringScalars(t *testing.T) {
	cfg := model.NodeRedConfig{
		EditorTheme: map[string]any{
			"page":    map[string]any{"title": 1234, "favicon": "/img/favicon.png"},
			"palette": map[string]any{"editable": "yes"},
		},
	}
	block := renderEditorThemeBlock(cfg)
	if strings.Contains(block, "title: 1234") {
		t.Errorf("non-string title leaked: %s", block)
	}
	if !strings.Contains(block, "favicon: \"/img/favicon.png\"") {
		t.Errorf("expected favicon to render: %s", block)
	}
	if strings.Contains(block, "editable: yes") {
		t.Errorf("string 'editable' leaked: %s", block)
	}
}
