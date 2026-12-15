package service

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fgjcarlos/nrcc/internal/model"
)

const (
	testCredentialSecret = "s3cret-passphrase-do-not-leak"
	testGeneratedKey     = "generated-key-do-not-leak"
	testCredentialBlob   = "encrypted-credentials-do-not-leak"
)

func credentialStoreFixture(t *testing.T, settings string, files map[string]string) (*ConfigService, string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "settings.js"), []byte(settings), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return NewIsolatedConfigService(dir), dir
}

func credsFile() map[string]string {
	return map[string]string{"flows_cred.json": `{"$":"` + testCredentialBlob + `"}`}
}

func TestCredentialStoreStatus_States(t *testing.T) {
	runtime := map[string]string{".config.runtime.json": `{"_credentialSecret":"` + testGeneratedKey + `"}`}
	merge := func(a, b map[string]string) map[string]string {
		out := map[string]string{}
		for _, m := range []map[string]string{a, b} {
			for k, v := range m {
				out[k] = v
			}
		}
		return out
	}
	cases := []struct {
		name     string
		settings string
		files    map[string]string
		want     string
	}{
		{"configured", "module.exports = { credentialSecret: \"" + testCredentialSecret + "\" };", credsFile(), "configured"},
		{"configured by expression", "module.exports = { credentialSecret: process.env.CRED_KEY };", credsFile(), "configured"},
		{"generated", "module.exports = { uiPort: 1880 };", merge(credsFile(), runtime), "generated"},
		{"plaintext", "module.exports = { credentialSecret: false };", credsFile(), "plaintext"},
		{"none", "module.exports = { credentialSecret: \"" + testCredentialSecret + "\" };", nil, "none"},
		{"no secret and no generated key is not claimed as generated", "module.exports = { uiPort: 1880 };", credsFile(), "unknown"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc, dir := credentialStoreFixture(t, tc.settings, tc.files)
			got, err := svc.CredentialStoreStatus()
			if err != nil {
				t.Fatalf("CredentialStoreStatus: %v", err)
			}
			if got.State != tc.want {
				t.Errorf("state = %q, want %q", got.State, tc.want)
			}
			if want := filepath.Join(dir, "flows_cred.json"); got.Path != want {
				t.Errorf("path = %q, want %q", got.Path, want)
			}
		})
	}
}

func TestCredentialStoreStatus_CustomFlowFileNaming(t *testing.T) {
	svc, dir := credentialStoreFixture(t, `module.exports = { flowFile: "prod.flows.json", credentialSecret: "x" };`,
		map[string]string{"prod.flows_cred.json": "{}"})
	got, err := svc.CredentialStoreStatus()
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(dir, "prod.flows_cred.json"); got.Path != want || got.State != "configured" {
		t.Errorf("got %+v, want path %q state configured", got, want)
	}
}

func TestCredentialStoreStatus_AbsoluteFlowFileAndUserDir(t *testing.T) {
	other := t.TempDir()
	svc, _ := credentialStoreFixture(t, `module.exports = { flowFile: "`+filepath.Join(other, "f.json")+`", credentialSecret: "x" };`, nil)
	got, err := svc.CredentialStoreStatus()
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(other, "f_cred.json"); got.Path != want || got.State != "none" {
		t.Errorf("got %+v, want path %q state none", got, want)
	}

	userDir := t.TempDir()
	svc, _ = credentialStoreFixture(t, `module.exports = { userDir: "`+userDir+`", credentialSecret: "x" };`, nil)
	got, err = svc.CredentialStoreStatus()
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(userDir, "flows_cred.json"); got.Path != want {
		t.Errorf("path = %q, want %q", got.Path, want)
	}
}

func TestCredentialStoreStatus_DockerReportsTheContainerPath(t *testing.T) {
	svc, dir := credentialStoreFixture(t, `module.exports = { credentialSecret: "x" };`, credsFile())
	svc.detectNodeRed = func() model.NodeRedEnvironment {
		return model.NodeRedEnvironment{Detected: true, Mode: model.InstallationModeDocker, UserDir: dir}
	}
	got, err := svc.CredentialStoreStatus()
	if err != nil {
		t.Fatal(err)
	}
	if got.Path != "/data/flows_cred.json" || got.State != "configured" {
		t.Errorf("got %+v, want /data/flows_cred.json configured (file present in the host mount)", got)
	}

	if err := os.Remove(filepath.Join(dir, "flows_cred.json")); err != nil {
		t.Fatal(err)
	}
	got, _ = svc.CredentialStoreStatus()
	if got.State != "none" {
		t.Errorf("state = %q, want none once the host-side file is gone", got.State)
	}
}

func TestCredentialStoreStatus_NeverExposesSecretsOrCredentials(t *testing.T) {
	files := credsFile()
	files[".config.runtime.json"] = `{"_credentialSecret":"` + testGeneratedKey + `"}`
	for _, settings := range []string{
		`module.exports = { credentialSecret: "` + testCredentialSecret + `" };`,
		`module.exports = { };`,
		`module.exports = { credentialSecret: false };`,
	} {
		svc, _ := credentialStoreFixture(t, settings, files)
		got, err := svc.CredentialStoreStatus()
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := json.Marshal(got)
		for _, secret := range []string{testCredentialSecret, testGeneratedKey, testCredentialBlob} {
			if strings.Contains(string(raw), secret) {
				t.Errorf("status %s leaks %q", raw, secret)
			}
		}
	}
}
