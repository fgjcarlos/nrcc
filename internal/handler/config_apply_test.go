package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/fgjcarlos/nrcc/internal/middleware"
	"github.com/fgjcarlos/nrcc/internal/model"
	"github.com/fgjcarlos/nrcc/internal/service"
)

// applyHandlerFixture wires the slice C ConfigApplyHandler
// with an isolated config service + apply coordinator. The
// recorder captures the audit events the handler + coordinator
// emit so tests can assert the failure_stage envelope.
type applyHandlerFixture struct {
	dir          string
	svc          *service.ConfigService
	apply        *service.ApplyService
	coordinator  *service.ApplyCoordinator
	handler      *ConfigApplyHandler
	settingsPath string
	recorder     *applyHandlerRecorder
}

type applyHandlerRecorder struct {
	mu     sync.Mutex
	events []handlerRecordedAudit
}

type handlerRecordedAudit struct {
	Action       string
	Result       string
	FailureStage string
	ApplyStage   string
}

func (r *applyHandlerRecorder) Log(_ *http.Request, _, action, _, result string, meta map[string]string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events = append(r.events, handlerRecordedAudit{
		Action:       action,
		Result:       result,
		FailureStage: meta["failure_stage"],
		ApplyStage:   meta["apply_stage"],
	})
}

func newApplyHandlerFixture(t *testing.T) *applyHandlerFixture {
	t.Helper()
	dir := t.TempDir()
	svc := service.NewIsolatedConfigService(dir)
	settingsPath := filepath.Join(dir, "settings.js")
	if err := os.WriteFile(settingsPath, []byte(validSettingsJSDoc(t)), 0o600); err != nil {
		t.Fatalf("seed: %v", err)
	}
	rec := &applyHandlerRecorder{}
	apply := service.NewApplyService(svc, rec.Log)
	coord := service.NewApplyCoordinator(apply)
	handler := NewConfigApplyHandler(svc, coord)
	handler.SetAuditService(nil) // audit is via the recorder, not the in-memory audit.Service
	return &applyHandlerFixture{
		dir:          dir,
		svc:          svc,
		apply:        apply,
		coordinator:  coord,
		handler:      handler,
		settingsPath: settingsPath,
		recorder:     rec,
	}
}

// validSettingsJSDoc is a minimal but parseable settings.js
// for the handler tests. We mirror the slice A
// validSettingsJS helper but keep this file self-contained so
// the handler package can compile independently of the
// service-test helper.
func validSettingsJSDoc(t *testing.T) string {
	t.Helper()
	return `module.exports = {
  uiPort: 1880,
  httpAdminRoot: '/',
  httpNodeRoot: '/',
  credentialSecret: 'initial-secret-value',
  adminAuth: null,
};
`
}

// adminRequest builds an httptest.NewRequest with admin
// claims injected into the context so the handler's
// authorisation check passes. Returns the request + a
// recorder to capture the response.
func adminRequest(t *testing.T, method, target string, body []byte) (*http.Request, *httptest.ResponseRecorder) {
	t.Helper()
	var r *http.Request
	if body != nil {
		r = httptest.NewRequest(method, target, bytes.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
	} else {
		r = httptest.NewRequest(method, target, nil)
	}
	ctx := context.WithValue(r.Context(), middleware.CtxKeyUser, &model.Claims{
		Username: "admin",
		Role:     model.RoleAdmin,
	})
	return r.WithContext(ctx), httptest.NewRecorder()
}

// decodeRevisionConflict decodes the 409 envelope the slice C
// handlers emit so tests can assert the live/provided fields.
func decodeRevisionConflict(t *testing.T, body []byte) (liveRevision, providedRevision string, ok bool) {
	t.Helper()
	var env struct {
		Error *struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
		Data *struct {
			LiveRevision     model.SourceRevision `json:"liveRevision"`
			ProvidedRevision string               `json:"providedRevision"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		t.Fatalf("decode envelope: %v", err)
	}
	if env.Error == nil || env.Error.Code != "SETTINGS_REVISION_CONFLICT" {
		return "", "", false
	}
	if env.Data == nil {
		return "", "", false
	}
	return env.Data.LiveRevision.Fingerprint, env.Data.ProvidedRevision, true
}

// liveRevision reads the live document's revision through the
// config service for the handler tests.
func (f *applyHandlerFixture) liveRevision(t *testing.T) model.SourceRevision {
	t.Helper()
	doc, err := f.svc.GetRawSettings()
	if err != nil {
		t.Fatalf("GetRawSettings: %v", err)
	}
	return doc.Revision
}

// TestApplyStructuredHandler_HappyPath drives
// POST /api/config/apply with a valid payload and asserts a
// 200 + audit envelope.
func TestApplyStructuredHandler_HappyPath(t *testing.T) {
	f := newApplyHandlerFixture(t)

	preApplyRevision := f.liveRevision(t).Fingerprint

	payload := map[string]interface{}{
		"uiPort":          7777,
		"httpAdminRoot":   "/",
		"httpNodeRoot":    "/",
		"projectsEnabled": false,
		"logging":         map[string]interface{}{},
	}
	body, _ := json.Marshal(payload)
	req, w := adminRequest(t, http.MethodPost, "/api/config/apply", body)

	f.handler.ApplyStructured(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body = %s", w.Code, w.Body.String())
	}
	var envelope model.ApiResponse[ApplyStructuredResponse]
	if err := json.Unmarshal(w.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	resp := envelope.Data
	if resp.Configuration.UIPort != 7777 {
		t.Errorf("Configuration.UIPort = %d, want 7777", resp.Configuration.UIPort)
	}
	if resp.Configuration.Port != 7777 {
		t.Errorf("Configuration.Port = %d, want 7777 (UIPort fallback)", resp.Configuration.Port)
	}
	if resp.Document.Revision.Fingerprint == "" {
		t.Error("Document.Revision.Fingerprint is empty")
	}
	if resp.Document.Revision.Fingerprint == preApplyRevision {
		t.Errorf("Document.Revision.Fingerprint did not advance after apply: %s",
			resp.Document.Revision.Fingerprint)
	}
	// Audit envelope: the apply coordinator must have
	// emitted apply.success with failure_stage=ok. Other
	// events (apply.start etc.) are emitted by slice A's
	// ApplyService.
	if len(f.recorder.events) == 0 {
		t.Fatal("no audit events recorded")
	}
	var sawSuccess bool
	for _, ev := range f.recorder.events {
		if ev.Action == "apply.success" && ev.FailureStage == "ok" {
			sawSuccess = true
		}
	}
	if !sawSuccess {
		t.Errorf("did not see apply.success with failure_stage=ok; events: %+v", f.recorder.events)
	}
}

// TestApplyStructuredHandler_StaleRevisionRejected drives the
// structured apply with a stale expectedRevision and asserts
// the 409 SETTINGS_REVISION_CONFLICT envelope.
func TestApplyStructuredHandler_StaleRevisionRejected(t *testing.T) {
	f := newApplyHandlerFixture(t)
	original := f.svc.GetDefault()
	if err := f.svc.Save(original); err != nil {
		t.Fatalf("seed config: %v", err)
	}
	before, err := os.ReadFile(filepath.Join(f.dir, "config.json"))
	if err != nil {
		t.Fatalf("read seeded config: %v", err)
	}

	stale := f.liveRevision(t)
	stale.Fingerprint = strings.Repeat("a", 64)

	payload := map[string]interface{}{
		"uiPort":           7777,
		"httpAdminRoot":    "/",
		"httpNodeRoot":     "/",
		"projectsEnabled":  false,
		"logging":          map[string]interface{}{},
		"expectedRevision": stale.Fingerprint,
	}
	body, _ := json.Marshal(payload)
	req, w := adminRequest(t, http.MethodPost, "/api/config/apply", body)

	f.handler.ApplyStructured(w, req)

	if w.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409; body = %s", w.Code, w.Body.String())
	}
	liveFP, providedFP, ok := decodeRevisionConflict(t, w.Body.Bytes())
	if !ok {
		t.Fatalf("response did not decode as SETTINGS_REVISION_CONFLICT envelope: %s", w.Body.String())
	}
	if liveFP != f.liveRevision(t).Fingerprint {
		t.Errorf("envelope liveRevision = %q, want %q", liveFP, f.liveRevision(t).Fingerprint)
	}
	if providedFP != stale.Fingerprint {
		t.Errorf("envelope providedRevision = %q, want %q", providedFP, stale.Fingerprint)
	}
	after, err := os.ReadFile(filepath.Join(f.dir, "config.json"))
	if err != nil {
		t.Fatalf("read config after stale rejection: %v", err)
	}
	if string(after) != string(before) {
		t.Fatal("config.json changed despite stale revision rejection")
	}
}

// TestApplyStructuredHandler_RequiresAdmin ensures the handler
// rejects non-admin requests. The middleware enforces this on
// the route; the handler itself trusts the claim-in-context
// contract documented on SaveConfig.
func TestApplyStructuredHandler_RequiresAdminClaims(t *testing.T) {
	f := newApplyHandlerFixture(t)
	req := httptest.NewRequest(http.MethodPost, "/api/config/apply", nil)
	w := httptest.NewRecorder()
	f.handler.ApplyStructured(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401 (no claims)", w.Code)
	}
}

// TestApplyRawHandler_HappyPath covers POST /api/config/apply/raw.
func TestApplyRawHandler_HappyPath(t *testing.T) {
	f := newApplyHandlerFixture(t)
	live := f.liveRevision(t)
	const content = `module.exports = { uiPort: 1880, httpAdminRoot: '/', httpNodeRoot: '/' };` + "\n"

	body, _ := json.Marshal(ApplyRawRequest{
		Content:          content,
		ExpectedRevision: live.Fingerprint,
	})
	req, w := adminRequest(t, http.MethodPost, "/api/config/apply/raw", body)
	f.handler.ApplyRaw(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body = %s", w.Code, w.Body.String())
	}
	var envelope model.ApiResponse[ApplyRawResponse]
	if err := json.Unmarshal(w.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	resp := envelope.Data
	if resp.Document.Path != f.settingsPath {
		t.Errorf("Document.Path = %q, want %q", resp.Document.Path, f.settingsPath)
	}
	if resp.Document.Revision.Fingerprint == "" {
		t.Error("Document.Revision.Fingerprint is empty after raw apply")
	}
}

// TestApplyRawHandler_StaleRevisionRejected covers the raw
// path's 409 SETTINGS_REVISION_CONFLICT envelope.
func TestApplyRawHandler_StaleRevisionRejected(t *testing.T) {
	f := newApplyHandlerFixture(t)
	stale := f.liveRevision(t)
	stale.Fingerprint = strings.Repeat("b", 64)

	body, _ := json.Marshal(ApplyRawRequest{
		Content:          `module.exports = { uiPort: 1880 };` + "\n",
		ExpectedRevision: stale.Fingerprint,
	})
	req, w := adminRequest(t, http.MethodPost, "/api/config/apply/raw", body)
	f.handler.ApplyRaw(w, req)

	if w.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409; body = %s", w.Code, w.Body.String())
	}
	liveFP, providedFP, ok := decodeRevisionConflict(t, w.Body.Bytes())
	if !ok {
		t.Fatalf("response did not decode as SETTINGS_REVISION_CONFLICT envelope: %s", w.Body.String())
	}
	if liveFP != f.liveRevision(t).Fingerprint {
		t.Errorf("envelope liveRevision = %q, want %q", liveFP, f.liveRevision(t).Fingerprint)
	}
	if providedFP != stale.Fingerprint {
		t.Errorf("envelope providedRevision = %q, want %q", providedFP, stale.Fingerprint)
	}
}

// TestApplyRawHandler_EmptyContentRejected covers the boundary
// check: an empty content payload is a 400 INVALID_REQUEST
// before any apply work happens.
func TestApplyRawHandler_EmptyContentRejected(t *testing.T) {
	f := newApplyHandlerFixture(t)
	body, _ := json.Marshal(ApplyRawRequest{Content: ""})
	req, w := adminRequest(t, http.MethodPost, "/api/config/apply/raw", body)
	f.handler.ApplyRaw(w, req)
	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400; body = %s", w.Code, w.Body.String())
	}
}

// TestConfigHandler_SaveConfig_DelegatesToApplyCoordinator
// exercises the slice C delegation on the existing
// POST /api/config endpoint: when an ApplyCoordinator is
// wired, SaveConfig routes through it and the settings.js
// write goes through the apply transaction.
func TestConfigHandler_SaveConfig_DelegatesToApplyCoordinator(t *testing.T) {
	dir := t.TempDir()
	svc := service.NewIsolatedConfigService(dir)
	settingsPath := filepath.Join(dir, "settings.js")
	if err := os.WriteFile(settingsPath, []byte(validSettingsJSDoc(t)), 0o600); err != nil {
		t.Fatalf("seed: %v", err)
	}

	rec := &applyHandlerRecorder{}
	apply := service.NewApplyService(svc, rec.Log)
	coord := service.NewApplyCoordinator(apply)

	h := NewConfigHandler(svc)
	h.SetApplyCoordinator(coord)

	payload := map[string]interface{}{
		"uiPort":          7777,
		"httpAdminRoot":   "/",
		"httpNodeRoot":    "/",
		"projectsEnabled": false,
		"logging":         map[string]interface{}{},
	}
	body, _ := json.Marshal(payload)
	req, w := adminRequest(t, http.MethodPost, "/api/config", body)
	h.SaveConfig(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body = %s", w.Code, w.Body.String())
	}

	// The apply transaction must have emitted
	// apply.success — the legacy path emits nothing of the
	// kind.
	var sawSuccess bool
	for _, ev := range rec.events {
		if ev.Action == "apply.success" && ev.FailureStage == "ok" {
			sawSuccess = true
		}
	}
	if !sawSuccess {
		t.Errorf("expected apply.success in audit events; got: %+v", rec.events)
	}

	// On-disk file reflects the new uiPort (via the apply
	// transaction's atomic write).
	// #nosec G304 -- settingsPath is derived from t.TempDir(), not user input.
	got, err := os.ReadFile(settingsPath)
	if err != nil {
		t.Fatalf("read settings.js: %v", err)
	}
	if !strings.Contains(string(got), "uiPort: 7777") {
		t.Errorf("settings.js was not updated via the apply transaction: %s", got)
	}
}

// TestSettingsHandler_SaveRaw_DelegatesToApplyCoordinator
// mirrors the structured test for the raw surface.
func TestSettingsHandler_SaveRaw_DelegatesToApplyCoordinator(t *testing.T) {
	dir := t.TempDir()
	svc := service.NewIsolatedConfigService(dir)
	settingsPath := filepath.Join(dir, "settings.js")
	if err := os.WriteFile(settingsPath, []byte(validSettingsJSDoc(t)), 0o600); err != nil {
		t.Fatalf("seed: %v", err)
	}

	rec := &applyHandlerRecorder{}
	apply := service.NewApplyService(svc, rec.Log)
	coord := service.NewApplyCoordinator(apply)

	h := NewSettingsHandler(svc)
	h.SetApplyCoordinator(coord)

	doc, err := svc.GetRawSettings()
	if err != nil {
		t.Fatalf("seed GetRawSettings: %v", err)
	}

	body, _ := json.Marshal(RawSettingsRequest{
		Content:          `module.exports = { uiPort: 9999, httpAdminRoot: '/', httpNodeRoot: '/' };` + "\n",
		ExpectedRevision: doc.Revision.Fingerprint,
	})
	req, w := adminRequest(t, http.MethodPost, "/api/settings/raw", body)
	h.SaveRaw(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body = %s", w.Code, w.Body.String())
	}
	var sawSuccess bool
	for _, ev := range rec.events {
		if ev.Action == "apply.success" && ev.FailureStage == "ok" {
			sawSuccess = true
		}
	}
	if !sawSuccess {
		t.Errorf("expected apply.success in audit events; got: %+v", rec.events)
	}
	// #nosec G304 -- settingsPath is derived from t.TempDir(), not user input.
	got, err := os.ReadFile(settingsPath)
	if err != nil {
		t.Fatalf("read settings.js: %v", err)
	}
	if !strings.Contains(string(got), "uiPort: 9999") {
		t.Errorf("settings.js was not updated via the apply transaction: %s", got)
	}
}

// TestReleaseAuditStructuredApplyMustHonorLogging is a regression test:
// a structured apply must render the logging values the
// operator submitted instead of the constant info/false/false block.
func TestReleaseAuditStructuredApplyMustHonorLogging(t *testing.T) {
	f := newApplyHandlerFixture(t)
	body, err := json.Marshal(map[string]interface{}{
		"uiPort": 1880, "httpAdminRoot": "/", "httpNodeRoot": "/",
		"logging":          map[string]interface{}{"console": map[string]interface{}{"level": "debug", "metrics": true}},
		"expectedRevision": f.liveRevision(t).Fingerprint,
	})
	if err != nil {
		t.Fatal(err)
	}
	req, w := adminRequest(t, http.MethodPost, "/api/config/apply", body)
	f.handler.ApplyStructured(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	source, err := os.ReadFile(f.settingsPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(source), "debug") {
		t.Error("successful apply rendered logging.console.level=info instead of debug")
	}
}

// TestApplyStructuredHandler_LoggingRoundTrip asserts the logging values
// the operator submits through the API reach settings.js and are reported
// by the structured read.
func TestApplyStructuredHandler_LoggingRoundTrip(t *testing.T) {
	f := newApplyHandlerFixture(t)
	body, err := json.Marshal(map[string]interface{}{
		"uiPort": 1880, "httpAdminRoot": "/", "httpNodeRoot": "/",
		"logging": map[string]interface{}{
			"console":  map[string]interface{}{"level": "debug", "metrics": true},
			"internal": map[string]interface{}{"level": "warn"}, // ignored: NRCC does not write it
		},
		"expectedRevision": f.liveRevision(t).Fingerprint,
	})
	if err != nil {
		t.Fatal(err)
	}
	req, w := adminRequest(t, http.MethodPost, "/api/config/apply", body)
	f.handler.ApplyStructured(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}

	source, err := os.ReadFile(f.settingsPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(source), "console: { level: 'debug', metrics: true }") {
		t.Errorf("settings.js does not carry the submitted logging values:\n%s", source)
	}
	if strings.Contains(string(source), "internal") {
		t.Errorf("settings.js carries an internal handler NRCC must not write:\n%s", source)
	}

	var envelope model.ApiResponse[ApplyStructuredResponse]
	if err := json.Unmarshal(w.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	logging, ok := envelope.Data.Configuration.Logging.(map[string]interface{})
	if !ok {
		t.Fatalf("the response does not carry the logging block: %+v", envelope.Data.Configuration.Logging)
	}
	console, ok := logging["console"].(map[string]interface{})
	if !ok {
		t.Fatalf("the response does not carry the console handler: %+v", logging)
	}
	if console["level"] != "debug" {
		t.Errorf("the response reports console level %v, want debug", console["level"])
	}
	if console["metrics"] != true {
		t.Errorf("the response reports console metrics %v, want true", console["metrics"])
	}
}

// TestReleaseAuditViewerMustNotReceiveTLSOrCredentialSecrets is a
// regression test: the configuration response must never
// carry the write-only secrets, for any role.
func TestReleaseAuditViewerMustNotReceiveTLSOrCredentialSecrets(t *testing.T) {
	f := newApplyHandlerFixture(t)
	cfg, err := f.svc.Get()
	if err != nil {
		t.Fatal(err)
	}
	cfg.CredentialSecret = "audit-credential-fixture"                                                           //nolint:gosec // G101 test fixture, not a credential.
	cfg.Https = &model.HttpsConfig{Key: "/tmp/key.pem", Cert: "/tmp/cert.pem", Passphrase: "audit-tls-fixture"} //nolint:gosec // G101 test fixture, not a credential.
	if err := f.svc.Save(cfg); err != nil {
		t.Fatal(err)
	}
	req, w := adminRequest(t, http.MethodGet, "/api/config", nil)
	req = req.WithContext(context.WithValue(req.Context(), middleware.CtxKeyUser, &model.Claims{Username: "viewer", Role: model.RoleViewer}))
	NewConfigHandler(f.svc).GetConfig(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d", w.Code)
	}
	for _, secret := range []string{"audit-credential-fixture", "audit-tls-fixture"} {
		if strings.Contains(w.Body.String(), secret) {
			t.Errorf("viewer response includes %s", secret)
		}
	}
}

// TestReleaseAuditRapidAppliesMustKeepDistinctSnapshots is a
// regression test: two successful applies that land inside
// the same second must not share a snapshot path, because the second one
// would destroy the recovery point of the first one.
func TestReleaseAuditRapidAppliesMustKeepDistinctSnapshots(t *testing.T) {
	f := newApplyHandlerFixture(t)
	f.apply.WithClock(func() time.Time { return time.Date(2026, 10, 14, 12, 0, 0, 0, time.UTC) })
	var snapshots []string
	for _, content := range []string{
		"module.exports = {uiPort: 7777};",
		"module.exports = {uiPort: 8888};",
	} {
		result, err := f.coordinator.Apply(context.Background(), service.ApplyRequest{
			Path: f.settingsPath, Content: content, Expected: f.liveRevision(t),
			BackupDir: f.dir + "/backups", Capabilities: f.svc.ConfigurationCapabilities(),
		})
		if err != nil {
			t.Fatal(err)
		}
		snapshots = append(snapshots, result.BackupPath)
	}
	if snapshots[0] == snapshots[1] {
		t.Errorf("two successful transactions reused and overwrote snapshot %s", snapshots[0])
	}
}

// TestReleaseAuditRapidAppliesMustKeepExactPreviousBytes proves every
// snapshot of a rapid apply holds the exact bytes of the state its own
// transaction replaced, so each of them can be used to recover.
func TestReleaseAuditRapidAppliesMustKeepExactPreviousBytes(t *testing.T) {
	f := newApplyHandlerFixture(t)
	f.apply.WithClock(func() time.Time { return time.Date(2026, 10, 14, 12, 0, 0, 0, time.UTC) })
	seeded, err := os.ReadFile(f.settingsPath)
	if err != nil {
		t.Fatal(err)
	}

	contents := []string{
		"module.exports = {uiPort: 7777};",
		"module.exports = {uiPort: 8888};",
	}
	// The state every transaction is expected to snapshot: the seeded
	// content for the first one, the first candidate for the second one.
	wantStates := []string{string(seeded), contents[0]}

	var snapshots []string
	for _, content := range contents {
		result, err := f.coordinator.Apply(context.Background(), service.ApplyRequest{
			Path: f.settingsPath, Content: content, Expected: f.liveRevision(t),
			BackupDir: f.dir + "/backups", Capabilities: f.svc.ConfigurationCapabilities(),
		})
		if err != nil {
			t.Fatal(err)
		}
		snapshots = append(snapshots, result.BackupPath)
	}

	for i, snapshot := range snapshots {
		// #nosec G304 -- snapshot is the test-controlled backup path returned by the apply.
		data, err := os.ReadFile(snapshot)
		if err != nil {
			t.Fatalf("read snapshot %d: %v", i, err)
		}
		if string(data) != wantStates[i] {
			t.Errorf("snapshot %d holds %q, want %q", i, data, wantStates[i])
		}
	}
}

// TestApplyStructuredHandler_RejectsInvalidLoggingLevel asserts a level
// outside Node-RED's set is a 400 VALIDATION_ERROR naming the field, and
// settings.js stays untouched.
func TestApplyStructuredHandler_RejectsInvalidLoggingLevel(t *testing.T) {
	f := newApplyHandlerFixture(t)
	before, err := os.ReadFile(f.settingsPath)
	if err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(map[string]interface{}{
		"uiPort": 1880, "httpAdminRoot": "/", "httpNodeRoot": "/",
		"logging":          map[string]interface{}{"console": map[string]interface{}{"level": "verbose"}},
		"expectedRevision": f.liveRevision(t).Fingerprint,
	})
	if err != nil {
		t.Fatal(err)
	}
	req, w := adminRequest(t, http.MethodPost, "/api/config/apply", body)
	f.handler.ApplyStructured(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400; body = %s", w.Code, w.Body.String())
	}
	var envelope struct {
		Error struct{ Code, Message string }
	}
	if err := json.Unmarshal(w.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	if envelope.Error.Code != "VALIDATION_ERROR" || !strings.Contains(envelope.Error.Message, "logging.console.level") {
		t.Errorf("unexpected error envelope: %s", w.Body.String())
	}
	after, err := os.ReadFile(f.settingsPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(before) {
		t.Errorf("rejected save changed settings.js:\n%s", after)
	}
}

// invalidLevelOnDisk are hand-written logging entries with a level Node-RED
// does not know. They are the operator's: an unrelated save keeps them.
var invalidLevelOnDisk = map[string]string{
	"internal typo":  "  logging: {\n    console: { level: 'info' },\n    internal: { level: 'verbos' },\n  },\n",
	"custom handler": "  logging: {\n    console: { level: 'info' },\n    audit: { level: 'nope', handler: function () { return function () {}; } },\n  },\n",
	"console typo":   "  logging: {\n    console: { level: 'verbos' },\n  },\n",
}

func seedLoggingBlock(t *testing.T, f *applyHandlerFixture, block string) string {
	t.Helper()
	source := strings.Replace(validSettingsJSDoc(t), "  adminAuth: null,\n", "  adminAuth: null,\n"+block, 1)
	if err := os.WriteFile(f.settingsPath, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	return block
}

func TestApplyStructuredHandler_UnrelatedSaveIgnoresHandWrittenInvalidLevel(t *testing.T) {
	for name, block := range invalidLevelOnDisk {
		t.Run(name, func(t *testing.T) {
			f := newApplyHandlerFixture(t)
			seedLoggingBlock(t, f, block)
			body, err := json.Marshal(map[string]interface{}{
				"uiPort": 1881, "httpAdminRoot": "/", "httpNodeRoot": "/",
				"expectedRevision": f.liveRevision(t).Fingerprint,
			})
			if err != nil {
				t.Fatal(err)
			}
			req, w := adminRequest(t, http.MethodPost, "/api/config/apply", body)
			f.handler.ApplyStructured(w, req)
			if w.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200; body = %s", w.Code, w.Body.String())
			}
			got, err := os.ReadFile(f.settingsPath)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(got), block) {
				t.Errorf("hand-written logging block changed:\n%s", got)
			}
			if !strings.Contains(string(got), "uiPort: 1881") {
				t.Errorf("uiPort was not saved:\n%s", got)
			}
		})
	}
}

func TestApplyStructuredHandler_IgnoresInternalLevelInPayload(t *testing.T) {
	f := newApplyHandlerFixture(t)
	body, err := json.Marshal(map[string]interface{}{
		"uiPort": 1880, "httpAdminRoot": "/", "httpNodeRoot": "/",
		"logging":          map[string]interface{}{"internal": map[string]interface{}{"level": "verbose"}},
		"expectedRevision": f.liveRevision(t).Fingerprint,
	})
	if err != nil {
		t.Fatal(err)
	}
	req, w := adminRequest(t, http.MethodPost, "/api/config/apply", body)
	f.handler.ApplyStructured(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body = %s", w.Code, w.Body.String())
	}
	got, err := os.ReadFile(f.settingsPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(got), "verbose") {
		t.Errorf("an internal level in the payload was written:\n%s", got)
	}
}

func TestApplyRawHandler_KeepsHandWrittenInvalidLevel(t *testing.T) {
	f := newApplyHandlerFixture(t)
	block := invalidLevelOnDisk["internal typo"]
	source := seedLoggingBlock(t, f, block)
	content := strings.Replace(validSettingsJSDoc(t), "  adminAuth: null,\n", "  adminAuth: null,\n"+block, 1)
	content = strings.Replace(content, "uiPort: 1880", "uiPort: 1881", 1)
	_ = source
	body, err := json.Marshal(ApplyRawRequest{Content: content, ExpectedRevision: f.liveRevision(t).Fingerprint})
	if err != nil {
		t.Fatal(err)
	}
	req, w := adminRequest(t, http.MethodPost, "/api/config/apply/raw", body)
	f.handler.ApplyRaw(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body = %s", w.Code, w.Body.String())
	}
	got, err := os.ReadFile(f.settingsPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), block) || !strings.Contains(string(got), "uiPort: 1881") {
		t.Errorf("raw save did not keep the block and apply the edit:\n%s", got)
	}
}
