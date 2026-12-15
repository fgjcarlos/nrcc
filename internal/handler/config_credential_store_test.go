package handler

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fgjcarlos/nrcc/internal/model"
)

// The fixtures below are invented test values, never real credentials.
const (
	credentialStoreSecretFixture = "audit-store-secret-fixture"  //nolint:gosec // G101 test fixture.
	credentialStoreBlobFixture   = "audit-store-blob-fixture"    //nolint:gosec // G101 test fixture.
	credentialStoreKeyFixture    = "audit-store-runtime-fixture" //nolint:gosec // G101 test fixture.
)

func TestConfigHandler_GetConfig_ReportsTheCredentialStoreWithoutSecrets(t *testing.T) {
	f := newApplyHandlerFixture(t)
	writeFile := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(f.dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	writeFile("settings.js", `module.exports = { uiPort: 1880, flowFile: "flows.json", credentialSecret: "`+credentialStoreSecretFixture+`" };`)
	writeFile("flows_cred.json", `{"$":"`+credentialStoreBlobFixture+`"}`)
	writeFile(".config.runtime.json", `{"_credentialSecret":"`+credentialStoreKeyFixture+`"}`)

	for _, role := range []model.UserRole{model.RoleAdmin, model.RoleViewer} {
		req, w := requestWithRole(t, http.MethodGet, "/api/config", nil, role)
		NewConfigHandler(f.svc).GetConfig(w, req)

		if w.Code != http.StatusOK {
			t.Fatalf("%s: status = %d, want 200; body = %s", role, w.Code, w.Body.String())
		}
		for _, secret := range []string{credentialStoreSecretFixture, credentialStoreBlobFixture, credentialStoreKeyFixture} {
			if strings.Contains(w.Body.String(), secret) {
				t.Errorf("%s: response leaks %q", role, secret)
			}
		}
		// NodeRedConfig drops response-only fields when decoding, so read the raw shape.
		var resp struct {
			Data struct {
				CredentialStore *model.CredentialStoreStatus `json:"credentialStore"`
			} `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
			t.Fatal(err)
		}
		want := model.CredentialStoreStatus{Path: filepath.Join(f.dir, "flows_cred.json"), State: "configured"}
		if resp.Data.CredentialStore == nil || *resp.Data.CredentialStore != want {
			t.Errorf("%s: credentialStore = %+v, want %+v", role, resp.Data.CredentialStore, want)
		}
	}
}

func TestConfigHandler_SaveConfig_IgnoresAClientSuppliedCredentialStore(t *testing.T) {
	var cfg model.NodeRedConfig
	if err := json.Unmarshal([]byte(`{"credentialStore":{"path":"/etc/passwd","state":"configured"}}`), &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.CredentialStore != nil {
		t.Errorf("credentialStore is response-only; decoded %+v", cfg.CredentialStore)
	}
}
