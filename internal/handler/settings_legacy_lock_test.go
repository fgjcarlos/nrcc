package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/fgjcarlos/nrcc/internal/middleware"
	"github.com/fgjcarlos/nrcc/internal/model"
	"github.com/fgjcarlos/nrcc/internal/service"
)

// #1135: the legacy raw save must answer 409 APPLY_IN_FLIGHT, like the other
// handlers, while another operation holds the data-dir lock, and must leave
// settings.js untouched.
func TestSettingsHandler_SaveRawLegacy_DataDirBusyIsConflict(t *testing.T) {
	dir := t.TempDir()
	configSvc := service.NewIsolatedConfigService(dir)
	const seed = "module.exports = { uiPort: 1880, httpAdminRoot: '/' }\n"
	if _, err := configSvc.SaveRawSettings(seed); err != nil {
		t.Fatalf("seed settings.js: %v", err)
	}
	path := filepath.Join(dir, "settings.js")
	before, err := os.ReadFile(path) //nolint:gosec // G304: path is under t.TempDir().
	if err != nil {
		t.Fatalf("read seed: %v", err)
	}

	body, _ := json.Marshal(RawSettingsRequest{Content: "module.exports = { uiPort: 1881, httpAdminRoot: '/' }\n"})
	req := httptest.NewRequest(http.MethodPost, "/api/settings/raw", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req = req.WithContext(context.WithValue(req.Context(), middleware.CtxKeyUser, &model.Claims{Username: "admin", Role: model.RoleAdmin}))
	w := httptest.NewRecorder()

	err = service.NewEnvService(configSvc).WithDataDirLock(func() error {
		NewSettingsHandler(configSvc).SaveRaw(w, req)
		return nil
	})
	if err != nil {
		t.Fatalf("hold data-dir lock: %v", err)
	}

	if w.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409; body %s", w.Code, w.Body.String())
	}
	var got model.ApiErrorResponse
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || got.Error.Code != "APPLY_IN_FLIGHT" {
		t.Errorf("error body = %s (%v), want code APPLY_IN_FLIGHT", w.Body.String(), err)
	}
	after, err := os.ReadFile(path) //nolint:gosec // G304: path is under t.TempDir().
	if err != nil || !bytes.Equal(before, after) {
		t.Errorf("settings.js changed while the lock was held (read err %v)", err)
	}
}
