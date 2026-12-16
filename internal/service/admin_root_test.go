package service

import (
	"errors"
	"testing"
)

func TestAdminSettingsPathFollowsHTTPAdminRoot(t *testing.T) {
	for _, tc := range []struct {
		name, content, want string
	}{
		{"absent", "module.exports = { uiPort: 1880 };", "/settings"},
		{"root", "module.exports = { httpAdminRoot: '/' };", "/settings"},
		{"custom", "module.exports = { uiPort: 1880, httpAdminRoot: '/admin' };", "/admin/settings"},
		{"normalized", `module.exports = { "httpAdminRoot": "admin/" };`, "/admin/settings"},
		{"commented out", "module.exports = {\n  //httpAdminRoot: '/admin',\n  uiPort: 1880,\n};", "/settings"},
		{"stock template preamble", "const path = require('path');\nmodule.exports = { uiPort: process.env.PORT || 1880, httpAdminRoot: '/red' };", "/red/settings"},
		{"env fallback literal", "module.exports = { httpAdminRoot: process.env.ADMIN_ROOT || '/admin' };", "/admin/settings"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := AdminSettingsPath(tc.content)
			if err != nil || got != tc.want {
				t.Fatalf("AdminSettingsPath = %q, %v; want %q", got, err, tc.want)
			}
		})
	}
}

func TestAdminSettingsPathRejectsDisabledOrDynamicRoot(t *testing.T) {
	if _, err := AdminSettingsPath("module.exports = { httpAdminRoot: false };"); !errors.Is(err, ErrAdminAPIDisabled) {
		t.Fatalf("httpAdminRoot false error = %v, want ErrAdminAPIDisabled", err)
	}
	for _, content := range []string{
		"module.exports = { httpAdminRoot: process.env.ADMIN_ROOT };",
		"module.exports = { httpAdminRoot: '/a', httpAdminRoot: '/b' };",
		"module.exports = {",
	} {
		if _, err := AdminSettingsPath(content); err == nil {
			t.Fatalf("AdminSettingsPath(%q) accepted an unprovable admin root", content)
		}
	}
}

func TestAdminSettingsPathForRoot(t *testing.T) {
	for root, want := range map[string]string{"": "/settings", "/": "/settings", "/admin": "/admin/settings", "/admin/": "/admin/settings"} {
		if got := AdminSettingsPathForRoot(root); got != want {
			t.Fatalf("AdminSettingsPathForRoot(%q) = %q, want %q", root, got, want)
		}
	}
}

func TestSettingsDefineHTTPS(t *testing.T) {
	for _, tc := range []struct {
		name, content string
		want          bool
	}{
		{"block with fs calls", "const fs = require('fs');\nmodule.exports = { uiPort: 1880, https: { key: require('fs').readFileSync('/k.pem'), cert: fs.readFileSync('/c.pem') } };", true},
		{"function value", "module.exports = { https: function() { return { key: 'k' }; } };", true},
		{"direct require call", "module.exports = { https: require('./tls') };", true},
		{"quoted key", `module.exports = { "https": { key: 'k' } };`, true},
		{"commented out", "module.exports = {\n  // https: { key: 'k' },\n  uiPort: 1880,\n};", false},
		{"false", "module.exports = { https: false };", false},
		{"null", "module.exports = { https: null };", false},
		{"absent", "module.exports = { uiPort: 1880 };", false},
		{"nested https is not the listener", "module.exports = { editorTheme: { https: { a: 1 } } };", false},
		{"requireHttps alone", "module.exports = { requireHttps: true };", false},
		{"syntax error", "module.exports = {", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := SettingsDefineHTTPS(tc.content); got != tc.want {
				t.Fatalf("SettingsDefineHTTPS = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestAdminReadinessURLUsesHTTPSSchemeWhenSettingsDefineTLS(t *testing.T) {
	for _, tc := range []struct{ content, want string }{
		{"module.exports = { https: { key: require('fs').readFileSync('/k') }, httpAdminRoot: '/admin' };", "https://127.0.0.1:1881/admin/settings"},
		{"module.exports = { https: false };", "http://127.0.0.1:1881/settings"},
	} {
		got, err := AdminReadinessURL(1881, tc.content)
		if err != nil || got != tc.want {
			t.Fatalf("AdminReadinessURL = %q, %v; want %q", got, err, tc.want)
		}
	}
}
