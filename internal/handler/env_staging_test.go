package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/fgjcarlos/nrcc/internal/audit"
	"github.com/fgjcarlos/nrcc/internal/middleware"
	"github.com/fgjcarlos/nrcc/internal/model"
	"github.com/fgjcarlos/nrcc/internal/service"
	"github.com/go-chi/chi/v5"
)

const (
	roleAdmin  = "admin"
	roleViewer = "viewer"
	driftFlows = `[{"id":"g","type":"global-config","env":[{"name":"DRIFT","value":"from-node-red","type":"str"}]}]`
)

type envFixture struct {
	t       *testing.T
	dir     string
	svc     *service.EnvService
	pm      *service.ProcessManager
	handler *EnvHandler
	launch  string // file with one line per Node-RED launch
}

// newEnvFixture wires an EnvHandler to a real ProcessManager whose child is a
// shell stand-in that records every launch. Nothing is started yet.
func newEnvFixture(t *testing.T, key string) *envFixture {
	t.Helper()
	dir := t.TempDir()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	_ = listener.Close()
	t.Setenv("NODE_RED_PORT", strconv.Itoa(port))

	launch := filepath.Join(t.TempDir(), "launches")
	cmd := filepath.Join(t.TempDir(), "node-red")
	script := "#!/bin/sh\necho launch >> \"" + launch + "\"\n[ -z \"$BREAK_NODE_RED\" ] || exit 1\ntrap 'exit 0' TERM INT\nwhile :; do sleep 1; done\n"
	// #nosec G306 -- executable fixture in a temp dir.
	if err := os.WriteFile(cmd, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	svc := service.NewEnvService(service.NewIsolatedConfigService(dir), key)
	pm := service.NewProcessManager(cmd, dir)
	pm.SetEnvService(svc)
	t.Cleanup(func() { _ = pm.Stop(context.Background()) })
	h := NewEnvHandler(svc, dir)
	h.SetProcessManager(pm)
	return &envFixture{t: t, dir: dir, svc: svc, pm: pm, handler: h, launch: launch}
}

func (f *envFixture) launches() int {
	data, err := os.ReadFile(f.launch)
	if err != nil {
		return 0
	}
	return strings.Count(string(data), "launch")
}

func (f *envFixture) start() {
	f.t.Helper()
	if err := f.pm.Start(); err != nil {
		f.t.Fatalf("start: %v", err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for f.launches() < 1 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
}

func (f *envFixture) file(name string) []byte {
	// #nosec G304 -- test fixture path inside t.TempDir().
	data, err := os.ReadFile(filepath.Join(f.dir, name))
	if err != nil {
		return nil
	}
	return data
}

func (f *envFixture) write(name, content string) {
	f.t.Helper()
	if err := os.WriteFile(filepath.Join(f.dir, name), []byte(content), 0o600); err != nil {
		f.t.Fatal(err)
	}
}

func asRole(r *http.Request, role string) *http.Request {
	if role == "" {
		return r
	}
	claims := &model.Claims{Username: role, Role: model.RoleViewer}
	if role == roleAdmin {
		claims.Role = model.RoleAdmin
	}
	return r.WithContext(context.WithValue(r.Context(), middleware.CtxKeyUser, claims))
}

type envResponse struct {
	Code int
	Data map[string]any
	Err  string
}

func (f *envFixture) do(method, path, body, role string) envResponse {
	f.t.Helper()
	router := chi.NewRouter()
	router.Get("/api/env", f.handler.GetEnv)
	router.Get("/api/env/effective", f.handler.GetEffectiveEnv)
	router.Post("/api/env", f.handler.PostEnv)
	router.Post("/api/env/apply", f.handler.ApplyEnv)
	router.Post("/api/env/bulk", f.handler.BulkEnv)
	router.Post("/api/env/import-from-node-red", f.handler.ImportFromNodeRedEnv)
	router.Put("/api/env/dotenv", f.handler.PutDotenv)
	router.Delete("/api/env/{key}", f.handler.DeleteEnv)
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, asRole(req, role))
	out := envResponse{Code: w.Code}
	var envelope struct {
		Data  json.RawMessage `json:"data"`
		Error *struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &envelope); err != nil {
		f.t.Fatalf("decode %s: %v", w.Body.String(), err)
	}
	if envelope.Error != nil {
		out.Err = envelope.Error.Code
	}
	_ = json.Unmarshal(envelope.Data, &out.Data)
	return out
}

func TestEnvStaging_MutationsNeverTouchRunningNodeRed(t *testing.T) {
	f := newEnvFixture(t, "staging-key")
	f.write("flows.json", driftFlows)
	f.start()
	flowsAtLaunch := f.file("flows.json")
	pidBefore := f.pm.Status().PID

	calls := []struct {
		name, method, path, body string
		wantMsg                  string
	}{
		{"post", http.MethodPost, "/api/env", `{"key":"API_URL","value":"https://x"}`, "Environment variable set"},
		{"post secret", http.MethodPost, "/api/env", `{"key":"TOKEN","value":"hunter2-secret","type":"secret"}`, "Environment variable set"},
		{"delete", http.MethodDelete, "/api/env/API_URL", "", "Environment variable deleted"},
		{"dotenv", http.MethodPut, "/api/env/dotenv", `{"content":"A=1"}`, ".env file saved"},
	}
	for _, c := range calls {
		got := f.do(c.method, c.path, c.body, roleAdmin)
		if got.Code != http.StatusOK || got.Data["message"] != c.wantMsg || got.Data["restarted"] != false || got.Data["pendingRestart"] != true {
			t.Fatalf("%s: status=%d data=%v err=%s", c.name, got.Code, got.Data, got.Err)
		}
	}
	bulk := f.do(http.MethodPost, "/api/env/bulk", `{"content":"B1=1\nB2=2","commit":true}`, roleAdmin)
	if bulk.Code != http.StatusOK || bulk.Data["valid"] != true || bulk.Data["restarted"] != false || bulk.Data["pendingRestart"] != true {
		t.Fatalf("bulk: %d %v", bulk.Code, bulk.Data)
	}
	adopt := f.do(http.MethodPost, "/api/env/import-from-node-red", `{"commit":true}`, roleAdmin)
	if adopt.Code != http.StatusOK || adopt.Data["valid"] != true || adopt.Data["restarted"] != false || adopt.Data["pendingRestart"] != true {
		t.Fatalf("adopt: %d %v", adopt.Code, adopt.Data)
	}

	if got := f.launches(); got != 1 {
		t.Fatalf("Node-RED launches = %d, want 1 (staging must not restart it)", got)
	}
	if f.pm.Status().Status != "running" || f.pm.Status().PID != pidBefore {
		t.Fatalf("Node-RED was stopped or replaced: %+v", f.pm.Status())
	}
	if !bytes.Equal(f.file("flows.json"), flowsAtLaunch) {
		t.Fatalf("flows.json written while Node-RED runs:\n%s", f.file("flows.json"))
	}
	if bytes.Contains(f.file("config.json"), []byte("hunter2-secret")) {
		t.Fatal("secret stored in plaintext")
	}
}

func TestEnvStaging_RejectedInputLeavesStoreUnchanged(t *testing.T) {
	f := newEnvFixture(t, "")
	f.start()
	before := f.file("config.json")
	for _, c := range []struct {
		name, body string
		status     int
		code       string
	}{
		{"bad key", `{"key":"A=B","value":"x"}`, http.StatusBadRequest, "INVALID_REQUEST"},
		{"bad number", `{"key":"N","value":"x","type":"number"}`, http.StatusBadRequest, "INVALID_VALUE"},
		{"secret without key", `{"key":"S","value":"x","type":"secret"}`, http.StatusServiceUnavailable, "ENCRYPTION_KEY_REQUIRED"},
	} {
		got := f.do(http.MethodPost, "/api/env", c.body, roleAdmin)
		if got.Code != c.status || got.Err != c.code {
			t.Fatalf("%s: status=%d code=%q", c.name, got.Code, got.Err)
		}
	}
	if !bytes.Equal(before, f.file("config.json")) || f.launches() != 1 {
		t.Fatal("rejected input changed the store or restarted Node-RED")
	}
}

func TestEnvStaging_StoppedReconcilesMirrorAndIsNotPending(t *testing.T) {
	f := newEnvFixture(t, "")
	got := f.do(http.MethodPost, "/api/env", `{"key":"API_URL","value":"https://x"}`, roleAdmin)
	if got.Code != http.StatusOK || got.Data["restarted"] != false || got.Data["pendingRestart"] != false {
		t.Fatalf("stopped POST: %d %v", got.Code, got.Data)
	}
	if !strings.Contains(string(f.file("flows.json")), `"name": "API_URL"`) {
		t.Fatalf("mirror not reconciled while stopped: %s", f.file("flows.json"))
	}
	if f.launches() != 0 {
		t.Fatal("staging started Node-RED")
	}
	del := f.do(http.MethodDelete, "/api/env/API_URL", "", roleAdmin)
	if del.Code != http.StatusOK || del.Data["pendingRestart"] != false || strings.Contains(string(f.file("flows.json")), "API_URL") {
		t.Fatalf("stopped DELETE: %d %v flows=%s", del.Code, del.Data, f.file("flows.json"))
	}
}

func TestEnvApply_RestartsExactlyOnceAndClearsPending(t *testing.T) {
	f := newEnvFixture(t, "")
	f.start()
	f.do(http.MethodPost, "/api/env", `{"key":"A","value":"1"}`, roleAdmin)
	f.do(http.MethodPost, "/api/env", `{"key":"B","value":"2"}`, roleAdmin)
	if eff := f.do(http.MethodGet, "/api/env/effective", "", roleAdmin); eff.Data["pendingRestart"] != true || eff.Data["runtime"] != "running" {
		t.Fatalf("effective before apply: %v", eff.Data)
	}

	got := f.do(http.MethodPost, "/api/env/apply", "", roleAdmin)
	if got.Code != http.StatusOK || got.Data["restarted"] != true || got.Data["pendingRestart"] != false || got.Data["message"] == "" {
		t.Fatalf("apply: %d %v err=%s", got.Code, got.Data, got.Err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for f.launches() < 2 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if n := f.launches(); n != 2 {
		t.Fatalf("launches = %d, want 2 (initial start + exactly one apply restart)", n)
	}
	flows := string(f.file("flows.json"))
	if !strings.Contains(flows, `"name": "A"`) || !strings.Contains(flows, `"name": "B"`) {
		t.Fatalf("restart did not reconcile the mirror: %s", flows)
	}
	if eff := f.do(http.MethodGet, "/api/env/effective", "", roleAdmin); eff.Data["pendingRestart"] != false {
		t.Fatalf("pending not cleared: %v", eff.Data)
	}
}

func TestEnvApply_StoppedReconcilesWithoutStarting(t *testing.T) {
	f := newEnvFixture(t, "")
	if err := f.svc.Set("A", "1", "string", "", false); err != nil {
		t.Fatal(err)
	}
	got := f.do(http.MethodPost, "/api/env/apply", "", roleAdmin)
	if got.Code != http.StatusOK || got.Data["restarted"] != false || got.Data["pendingRestart"] != false {
		t.Fatalf("apply: %d %v", got.Code, got.Data)
	}
	if f.launches() != 0 || !strings.Contains(string(f.file("flows.json")), `"name": "A"`) {
		t.Fatalf("launches=%d flows=%s", f.launches(), f.file("flows.json"))
	}
}

func TestEnvApply_UnmanagedRuntimeIs503(t *testing.T) {
	f := newEnvFixture(t, "")
	f.handler.SetManagedRuntime(false)
	got := f.do(http.MethodPost, "/api/env/apply", "", roleAdmin)
	if got.Code != http.StatusServiceUnavailable || got.Err != "NODE_RED_SYNC_UNAVAILABLE" {
		t.Fatalf("apply: %d %q", got.Code, got.Err)
	}
	if eff := f.do(http.MethodGet, "/api/env/effective", "", roleAdmin); eff.Data["runtime"] != "unmanaged" || eff.Data["pendingRestart"] != false {
		t.Fatalf("effective: %v", eff.Data)
	}
}

func TestEnvApply_BusyDataDirIs409AndDoesNotRestart(t *testing.T) {
	f := newEnvFixture(t, "")
	f.start()
	lock, err := os.OpenFile(filepath.Join(f.dir, "nrcc-data-op.lock"), os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lock.Close() }()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	got := f.do(http.MethodPost, "/api/env/apply", "", roleAdmin)
	if got.Code != http.StatusConflict || got.Err != "APPLY_IN_FLIGHT" || f.launches() != 1 {
		t.Fatalf("apply: %d %q launches=%d", got.Code, got.Err, f.launches())
	}
}

func TestEnvApply_WritesAuditEvent(t *testing.T) {
	f := newEnvFixture(t, "")
	auditDir := t.TempDir()
	auditSvc, err := audit.NewService(auditDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = auditSvc.Close() })
	f.handler.SetAuditService(auditSvc)
	if got := f.do(http.MethodPost, "/api/env/apply", "", roleAdmin); got.Code != http.StatusOK {
		t.Fatalf("apply: %d", got.Code)
	}
	found := false
	_ = filepath.WalkDir(auditDir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			// #nosec G122,G304 -- walks a t.TempDir().
			if data, readErr := os.ReadFile(p); readErr == nil && strings.Contains(string(data), "ENV_APPLY") {
				found = true
			}
		}
		return nil
	})
	if !found {
		t.Fatal("no ENV_APPLY audit event written")
	}
}

func TestEnvReads_WriteNothing(t *testing.T) {
	f := newEnvFixture(t, "read-key")
	if err := f.svc.Set("TOKEN", "read-secret", "secret", "", true); err != nil {
		t.Fatal(err)
	}
	f.write("flows.json", driftFlows)
	f.write(".env", "FROM_DOTENV=1\n")
	snapshot := func() map[string]string {
		out := map[string]string{}
		entries, _ := os.ReadDir(f.dir)
		for _, e := range entries {
			info, err := e.Info()
			if err != nil {
				t.Fatal(err)
			}
			out[e.Name()] = fmt.Sprintf("%d|%d|%s", info.Size(), info.ModTime().UnixNano(), f.file(e.Name()))
		}
		return out
	}
	before := snapshot()
	time.Sleep(20 * time.Millisecond)
	for _, path := range []string{"/api/env", "/api/env/effective"} {
		for _, role := range []string{roleAdmin, roleViewer, ""} {
			if got := f.do(http.MethodGet, path, "", role); got.Code != http.StatusOK {
				t.Fatalf("GET %s as %q: %d", path, role, got.Code)
			}
		}
	}
	after := snapshot()
	if len(before) != len(after) {
		t.Fatalf("GET changed the data dir listing: before=%d after=%d", len(before), len(after))
	}
	for name, was := range before {
		if after[name] != was {
			t.Fatalf("GET rewrote %s", name)
		}
	}
	if f.launches() != 0 {
		t.Fatal("GET started Node-RED")
	}
}

func TestEnvEffective_ResponseShapeAndMasking(t *testing.T) {
	f := newEnvFixture(t, "mask-key")
	for _, e := range [][]string{{"API_URL", "https://y", "string"}, {"TOKEN", "mask-secret", "secret"}} {
		if err := f.svc.Set(e[0], e[1], e[2], "d-"+e[0], e[2] == "secret"); err != nil {
			t.Fatal(err)
		}
	}
	f.write(".env", "API_URL=https://x\n")
	f.write("flows.json", driftFlows)
	t.Setenv("API_URL", "container-value")

	type row struct {
		Key, Value, Type, Description, Source string
		Encrypted, Managed                    bool
		Shadows                               []struct {
			Source, Value string
			Encrypted     bool
		}
	}
	read := func(role string) (rows map[string]row, unmanaged []any, data map[string]any) {
		got := f.do(http.MethodGet, "/api/env/effective", "", role)
		if got.Code != http.StatusOK {
			t.Fatalf("effective as %q: %d", role, got.Code)
		}
		raw, _ := json.Marshal(got.Data["variables"])
		var list []row
		if err := json.Unmarshal(raw, &list); err != nil {
			t.Fatal(err)
		}
		rows = map[string]row{}
		for _, r := range list {
			rows[r.Key] = r
		}
		unmanaged, _ = got.Data["unmanaged"].([]any)
		return rows, unmanaged, got.Data
	}

	rows, unmanaged, data := read(roleAdmin)
	api := rows["API_URL"]
	if api.Value != "https://x" || api.Source != "dotenv" || !api.Managed || api.Description != "d-API_URL" ||
		len(api.Shadows) != 2 || api.Shadows[0].Source != "nrcc" || api.Shadows[0].Value != "https://y" ||
		api.Shadows[1].Source != "container" || api.Shadows[1].Value != "********" {
		t.Fatalf("admin API_URL row: %+v", api)
	}
	if tok := rows["TOKEN"]; tok.Value != "" || !tok.Encrypted || tok.Type != "secret" || tok.Source != "nrcc" {
		t.Fatalf("admin TOKEN row: %+v", tok)
	}
	if d := rows["DRIFT"]; d.Value != "from-node-red" || d.Source != "node-red" || d.Managed || d.Type != "string" {
		t.Fatalf("admin DRIFT row: %+v", d)
	}
	if len(unmanaged) != 1 || unmanaged[0] != "DRIFT" || data["pendingRestart"] != false || data["runtime"] != "stopped" {
		t.Fatalf("envelope: %v", data)
	}

	for _, role := range []string{roleViewer, ""} {
		rows, _, _ := read(role)
		api := rows["API_URL"]
		if api.Value != "********" || api.Shadows[0].Value != "********" || api.Shadows[1].Value != "********" ||
			rows["DRIFT"].Value != "********" || rows["TOKEN"].Value != "" {
			t.Fatalf("role %q rows leak values: %+v", role, rows)
		}
	}
}

func TestEnvEffective_EmptyStateIsOKWithEmptyLists(t *testing.T) {
	f := newEnvFixture(t, "")
	got := f.do(http.MethodGet, "/api/env/effective", "", roleViewer)
	vars, _ := got.Data["variables"].([]any)
	unmanaged, _ := got.Data["unmanaged"].([]any)
	if got.Code != http.StatusOK || vars == nil || len(vars) != 0 || unmanaged == nil || len(unmanaged) != 0 ||
		got.Data["pendingRestart"] != false || got.Data["runtime"] != "stopped" {
		t.Fatalf("empty effective: %d %v", got.Code, got.Data)
	}
}
