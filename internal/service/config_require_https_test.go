package service

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/fgjcarlos/nrcc/internal/model"
)

const requireHTTPSWithoutTLSError = "requireHttps needs a TLS listener: set the https key and cert paths"

// TestValidate_RequireHttpsNeedsTLSListener: with requireHttps Node-RED
// redirects every plain-http request to https, so without a TLS listener the
// editor (and the readiness probe) become unreachable.
func TestValidate_RequireHttpsNeedsTLSListener(t *testing.T) {
	cases := []struct {
		name  string
		https *model.HttpsConfig
		want  string
	}{
		{"no https block", nil, requireHTTPSWithoutTLSError},
		{"key only", &model.HttpsConfig{Key: "/data/tls/tls-private"}, requireHTTPSWithoutTLSError},
		{"cert only", &model.HttpsConfig{Cert: "/data/tls/tls-cert"}, requireHTTPSWithoutTLSError},
		{"key and cert", &model.HttpsConfig{Key: "/data/tls/tls-private", Cert: "/data/tls/tls-cert"}, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc := NewIsolatedConfigService(t.TempDir())
			cfg := model.DefaultNodeRedConfig()
			cfg.RequireHttps = true
			cfg.Https = tc.https
			err := svc.Validate(cfg)
			got := ""
			if err != nil {
				got = err.Error()
			}
			if got != tc.want {
				t.Fatalf("Validate() = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestValidate_RequireHttpsOffNeedsNoTLS pins the previous behavior: without
// requireHttps no TLS listener is needed.
func TestValidate_RequireHttpsOffNeedsNoTLS(t *testing.T) {
	svc := NewIsolatedConfigService(t.TempDir())
	cfg := model.DefaultNodeRedConfig()
	cfg.RequireHttps = false
	cfg.Https = nil
	if err := svc.Validate(cfg); err != nil {
		t.Fatalf("Validate() = %v, want nil", err)
	}
}

// TestSave_RejectsRequireHttpsWithoutTLS proves the rejected config writes
// neither the structured store nor settings.js.
func TestSave_RejectsRequireHttpsWithoutTLS(t *testing.T) {
	dir := t.TempDir()
	svc := NewIsolatedConfigService(dir)
	cfg := model.DefaultNodeRedConfig()
	cfg.RequireHttps = true

	err := svc.Save(cfg)
	if err == nil || err.Error() != requireHTTPSWithoutTLSError {
		t.Fatalf("Save() = %v, want %q", err, requireHTTPSWithoutTLSError)
	}
	for _, name := range []string{"config.json", "settings.js"} {
		if _, statErr := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(statErr) {
			t.Fatalf("Save wrote %s despite the validation error (stat err: %v)", name, statErr)
		}
	}
}
