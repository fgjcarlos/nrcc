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
	plainFile := map[string]string{"flows_cred.json": `{"b1":{"user":"u","password":"` + testCredentialBlob + `"}}`}
	cases := []struct {
		name     string
		settings string
		files    map[string]string
		want     string
	}{
		{"configured", "module.exports = { flowFile: \"flows.json\", credentialSecret: \"" + testCredentialSecret + "\" };", credsFile(), "configured"},
		{"configured by expression", "module.exports = { flowFile: \"flows.json\", credentialSecret: process.env.CRED_KEY };", credsFile(), "configured"},
		{"generated", "module.exports = { flowFile: \"flows.json\", uiPort: 1880 };", merge(credsFile(), runtime), "generated"},
		{"plaintext", "module.exports = { flowFile: \"flows.json\", credentialSecret: false };", credsFile(), "plaintext"},
		{"secret set but the file is still plain text", "module.exports = { flowFile: \"flows.json\", credentialSecret: \"" + testCredentialSecret + "\" };", plainFile, "pending"},
		{"generated key but the file is still plain text", "module.exports = { flowFile: \"flows.json\" };", merge(plainFile, runtime), "pending"},
		{"plain text with encryption off", "module.exports = { flowFile: \"flows.json\", credentialSecret: false };", plainFile, "plaintext"},
		{"no stored credentials", "module.exports = { flowFile: \"flows.json\", credentialSecret: \"" + testCredentialSecret + "\" };", map[string]string{"flows_cred.json": "{}"}, "configured"},
		{"unparsable file is not claimed as plain text", "module.exports = { flowFile: \"flows.json\", credentialSecret: \"" + testCredentialSecret + "\" };", map[string]string{"flows_cred.json": "{"}, "configured"},
		{"none", "module.exports = { flowFile: \"flows.json\", credentialSecret: \"" + testCredentialSecret + "\" };", nil, "none"},
		{"no secret and no generated key is not claimed as generated", "module.exports = { flowFile: \"flows.json\", uiPort: 1880 };", credsFile(), "unknown"},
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

func TestCredentialStoreStatus_IgnoresCommentedAndNestedSettings(t *testing.T) {
	// The stock Node-RED template carries commented-out examples; none of them
	// is a setting. The launch userDir is the settings directory, never a
	// userDir written in settings.js.
	svc, dir := credentialStoreFixture(t, `module.exports = {
    flowFile: "flows.json",
    //userDir: '/home/nol/.node-red/',
    //flowFile: 'other.json',
    /* credentialSecret: "block-commented" */
    //credentialSecret: "line-commented",
    functionGlobalContext: { credentialSecret: "nested", flowFile: "nested.json" },
};`, map[string]string{
		"flows_cred.json":      "{}",
		".config.runtime.json": `{"_credentialSecret":"` + testGeneratedKey + `"}`,
	})
	got, err := svc.CredentialStoreStatus()
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(dir, "flows_cred.json"); got.Path != want || got.State != "generated" {
		t.Errorf("got %+v, want path %q state generated", got, want)
	}
}

func TestCredentialStoreStatus_UnsetFlowFileIsNamedAfterTheHost(t *testing.T) {
	host, err := os.Hostname()
	if err != nil {
		t.Skip("no hostname")
	}
	svc, dir := credentialStoreFixture(t, `module.exports = { credentialSecret: "x" };`,
		map[string]string{"flows_" + host + "_cred.json": "{}"})
	got, err := svc.CredentialStoreStatus()
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(dir, "flows_"+host+"_cred.json"); got.Path != want || got.State != "configured" {
		t.Errorf("got %+v, want path %q state configured", got, want)
	}
}

func TestCredentialStoreStatus_RelativeFlowFileWithADirectoryIsNotClaimedMissing(t *testing.T) {
	// Node-RED resolves "./flows/f.json" against its working directory, which
	// NRCC cannot know: report the path as given and the state from settings.
	svc, _ := credentialStoreFixture(t, `module.exports = { flowFile: "./flows/f.json", credentialSecret: "x" };`, nil)
	got, err := svc.CredentialStoreStatus()
	if err != nil {
		t.Fatal(err)
	}
	if got.Path != filepath.Join("flows", "f_cred.json") || got.State != "configured" {
		t.Errorf("got %+v, want path flows/f_cred.json state configured", got)
	}
}

func TestCredentialStoreStatus_ManagedLaunchUserDirOverridesSettings(t *testing.T) {
	launch := t.TempDir()
	t.Setenv("NODE_RED_USER_DIR", launch)
	svc, _ := credentialStoreFixture(t, `module.exports = { flowFile: "flows.json", userDir: "/somewhere/else", credentialSecret: "x" };`, nil)
	svc.detectNodeRed = func() model.NodeRedEnvironment {
		return model.NodeRedEnvironment{Detected: true, Mode: model.InstallationModeNative, ManagedByNRCC: true}
	}
	got, err := svc.CredentialStoreStatus()
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(launch, "flows_cred.json"); got.Path != want {
		t.Errorf("path = %q, want %q (--userDir wins over settings.js userDir)", got.Path, want)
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

}

func TestCredentialStoreStatus_DockerReportsTheContainerPath(t *testing.T) {
	svc, dir := credentialStoreFixture(t, `module.exports = { flowFile: "flows.json", credentialSecret: "x" };`, credsFile())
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
		`module.exports = { flowFile: "flows.json", credentialSecret: "` + testCredentialSecret + `" };`,
		`module.exports = { flowFile: "flows.json" };`,
		`module.exports = { flowFile: "flows.json", credentialSecret: false };`,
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

func TestCredentialStoreStatus_StockTemplateShapeAndDynamicFlowFile(t *testing.T) {
	// Several top-level statements, like the stock template.
	svc, dir := credentialStoreFixture(t, "var fs = require('fs');\nmodule.exports = { flowFile: 'flows.json', credentialSecret: false };\n", credsFile())
	got, err := svc.CredentialStoreStatus()
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(dir, "flows_cred.json"); got.Path != want || got.State != "plaintext" {
		t.Errorf("got %+v, want path %q state plaintext", got, want)
	}

	// A computed flowFile cannot be resolved statically: no path, and the
	// state still comes from settings.
	svc, _ = credentialStoreFixture(t, `module.exports = { flowFile: process.env.FLOWS, credentialSecret: "x" };`, nil)
	got, err = svc.CredentialStoreStatus()
	if err != nil {
		t.Fatal(err)
	}
	if got.Path != "" || got.State != "configured" {
		t.Errorf("got %+v, want empty path and state configured", got)
	}
}

func TestCredentialStoreStatus_DockerUnsetFlowFileIsFlowsJSON(t *testing.T) {
	// The official image starts Node-RED with FLOWS=flows.json.
	svc, dir := credentialStoreFixture(t, `module.exports = { credentialSecret: "x" };`, credsFile())
	svc.detectNodeRed = func() model.NodeRedEnvironment {
		return model.NodeRedEnvironment{Detected: true, Mode: model.InstallationModeDocker, UserDir: dir}
	}
	got, err := svc.CredentialStoreStatus()
	if err != nil {
		t.Fatal(err)
	}
	if got.Path != "/data/flows_cred.json" || got.State != "configured" {
		t.Errorf("got %+v, want /data/flows_cred.json configured", got)
	}
}
