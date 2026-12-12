package handler

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fgjcarlos/nrcc/internal/model"
	"github.com/fgjcarlos/nrcc/internal/service"
)

func newResticHandler(t *testing.T) (*BackupHandler, string) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("NRCC_RESTIC_REPO", "")
	svc := service.NewBackupService(dir)
	if err := svc.SetResticConfigService(service.NewResticConfigService(dir, "synthetic-encryption-key")); err != nil {
		t.Fatal(err)
	}
	return NewBackupHandler(svc), dir
}

func TestResticConfigEndpointsRedactCredentialsAndRejectInvalidBody(t *testing.T) {
	h, dir := newResticHandler(t)
	const secret = "synthetic-restic-secret"
	put := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPut, "/api/backups/restic/config", strings.NewReader(`{"enabled":true,"repositoryType":"local","repository":"/tmp/synthetic-repo","password":"`+secret+`"}`))
	h.PutResticConfig(put, req)
	if put.Code != http.StatusOK || strings.Contains(put.Body.String(), secret) || !strings.Contains(put.Body.String(), `"passwordConfigured":true`) {
		t.Fatalf("PUT status=%d body=%s", put.Code, put.Body.String())
	}
	// #nosec G304 -- dir is an isolated t.TempDir() fixture.
	stored, err := os.ReadFile(filepath.Join(dir, "restic_config.json"))
	if err != nil || strings.Contains(string(stored), secret) {
		t.Fatalf("stored configuration leaked credential: err=%v", err)
	}

	before := string(stored)
	bad := httptest.NewRecorder()
	h.PutResticConfig(bad, httptest.NewRequest(http.MethodPut, "/api/backups/restic/config", strings.NewReader(`{"enabled":true,"unexpected":true}`)))
	// #nosec G304 -- dir is an isolated t.TempDir() fixture.
	after, err := os.ReadFile(filepath.Join(dir, "restic_config.json"))
	if err != nil || bad.Code != http.StatusBadRequest || string(after) != before {
		t.Fatalf("invalid body changed configuration: status=%d err=%v", bad.Code, err)
	}

	get := httptest.NewRecorder()
	h.GetResticConfig(get, httptest.NewRequest(http.MethodGet, "/api/backups/restic/config", nil))
	if get.Code != http.StatusOK || strings.Contains(get.Body.String(), secret) {
		t.Fatalf("GET status=%d body leaked credential: %s", get.Code, get.Body.String())
	}
}

func TestResticBackendCredentialsAreWriteOnlyThroughAPI(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		secrets    []string
		flags      []string
	}{
		{
			name:    "REST basic authentication",
			body:    `{"enabled":true,"repositoryType":"rest","repository":"https://backup.example.test/repo","username":"synthetic-rest-user","backendPassword":"synthetic-rest-password","password":"synthetic-repository-password"}`,
			secrets: []string{"synthetic-rest-user", "synthetic-rest-password", "synthetic-repository-password"},
			flags:   []string{`"usernameConfigured":true`, `"backendPasswordConfigured":true`, `"passwordConfigured":true`},
		},
		{
			name:    "SFTP identity",
			body:    `{"enabled":true,"repositoryType":"sftp","repository":"sftp://backup.example.test/srv/restic","username":"synthetic-ssh-user","sshPrivateKey":"synthetic-private-key","sshKnownHosts":"backup.example.test ssh-ed25519 c3ludGhldGljLWhvc3Qta2V5","password":"synthetic-repository-password"}`,
			secrets: []string{"synthetic-ssh-user", "synthetic-private-key", "c3ludGhldGljLWhvc3Qta2V5", "synthetic-repository-password"},
			flags:   []string{`"usernameConfigured":true`, `"sshPrivateKeyConfigured":true`, `"sshKnownHostsConfigured":true`, `"passwordConfigured":true`},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, dir := newResticHandler(t)
			w := httptest.NewRecorder()
			h.PutResticConfig(w, httptest.NewRequest(http.MethodPut, "/api/backups/restic/config", strings.NewReader(tc.body)))
			if w.Code != http.StatusOK {
				t.Fatalf("PUT status=%d body=%s", w.Code, w.Body.String())
			}
			for _, secret := range tc.secrets {
				if strings.Contains(w.Body.String(), secret) {
					t.Fatalf("API response exposed credential %q: %s", secret, w.Body.String())
				}
			}
			for _, flag := range tc.flags {
				if !strings.Contains(w.Body.String(), flag) {
					t.Errorf("API response missing configured flag %s: %s", flag, w.Body.String())
				}
			}
			// #nosec G304 -- dir is an isolated t.TempDir() fixture.
			stored, err := os.ReadFile(filepath.Join(dir, "restic_config.json"))
			if err != nil {
				t.Fatal(err)
			}
			for _, secret := range tc.secrets {
				if strings.Contains(string(stored), secret) {
					t.Fatalf("persisted API config exposed credential %q", secret)
				}
			}
		})
	}
}

func TestResticRetentionEndpointPersistsOptInPolicy(t *testing.T) {
	h, dir := newResticHandler(t)
	put := httptest.NewRecorder()
	h.PutResticRetention(put, httptest.NewRequest(http.MethodPut, "/api/backups/restic/retention", strings.NewReader(`{"keepDaily":2,"keepWeekly":1,"keepMonthly":0}`)))
	if put.Code != http.StatusOK || !strings.Contains(put.Body.String(), `"keepDaily":2`) {
		t.Fatalf("PUT status=%d body=%s", put.Code, put.Body.String())
	}
	// #nosec G304 -- dir is an isolated t.TempDir() fixture.
	stored, err := os.ReadFile(filepath.Join(dir, "restic_retention.json"))
	if err != nil || !strings.Contains(string(stored), `"keepWeekly": 1`) {
		t.Fatalf("retention not persisted: err=%v data=%s", err, stored)
	}
	before := string(stored)
	bad := httptest.NewRecorder()
	h.PutResticRetention(bad, httptest.NewRequest(http.MethodPut, "/api/backups/restic/retention", strings.NewReader(`{"keepDaily":-1}`)))
	// #nosec G304 -- dir is an isolated t.TempDir() fixture.
	after, err := os.ReadFile(filepath.Join(dir, "restic_retention.json"))
	if err != nil || bad.Code != http.StatusBadRequest || string(after) != before {
		t.Fatalf("negative policy changed state: status=%d err=%v", bad.Code, err)
	}
	status := httptest.NewRecorder()
	h.GetResticStatus(status, httptest.NewRequest(http.MethodGet, "/api/backups/restic/status", nil))
	if status.Code != http.StatusOK || !strings.Contains(status.Body.String(), `"enabled":false`) || !strings.Contains(status.Body.String(), `"keepDaily":2`) {
		t.Fatalf("GET status=%d body=%s", status.Code, status.Body.String())
	}
}

func TestResticLifecycleEndpointsHideToolOutput(t *testing.T) {
	h, _ := newResticHandler(t)
	binDir := t.TempDir()
	binary := filepath.Join(binDir, "restic")
	const secret = "synthetic-tool-output-secret"
	script := "#!/bin/sh\ncase \"$1\" in\ninit) exit 0 ;;\nsnapshots) printf '%s\\n' '" + secret + "'; exit 0 ;;\nesac\nexit 1\n"
	if err := os.WriteFile(binary, []byte(script), 0o600); err != nil {
		t.Fatal(err)
	}
	// #nosec G302 -- this synthetic script must be executable for handler invocation.
	if err := os.Chmod(binary, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir)
	if _, err := h.svc.ConfigureRestic(model.ResticConfigInput{Enabled: true, RepositoryType: "local", Repository: "/tmp/synthetic-repo", Password: "synthetic-config-password"}); err != nil {
		t.Fatal(err)
	}
	for _, endpoint := range []struct {
		name string
		call func(http.ResponseWriter, *http.Request)
	}{
		{"initialize", h.InitializeRestic},
		{"test", h.TestResticConnection},
	} {
		t.Run(endpoint.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			endpoint.call(w, httptest.NewRequest(http.MethodPost, "/api/backups/restic/"+endpoint.name, nil))
			if w.Code != http.StatusOK || strings.Contains(w.Body.String(), secret) || strings.Contains(w.Body.String(), "synthetic-config-password") {
				t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
			}
		})
	}
	if err := os.WriteFile(binary, []byte("#!/bin/sh\nprintf '%s\\n' '"+secret+"' >&2\nexit 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// #nosec G302 -- this synthetic script must be executable for handler invocation.
	if err := os.Chmod(binary, 0o700); err != nil {
		t.Fatal(err)
	}
	failed := httptest.NewRecorder()
	h.TestResticConnection(failed, httptest.NewRequest(http.MethodPost, "/api/backups/restic/test", nil))
	if failed.Code != http.StatusBadGateway || strings.Contains(failed.Body.String(), secret) || strings.Contains(failed.Body.String(), "synthetic-config-password") {
		t.Fatalf("failed test leaked tool output: status=%d body=%s", failed.Code, failed.Body.String())
	}
}
