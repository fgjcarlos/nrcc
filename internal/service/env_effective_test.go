package service

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/fgjcarlos/nrcc/internal/model"
)

const driftFlows = `[{"id":"g","type":"global-config","env":[` +
	`{"name":"PD","value":"d-nr","type":"str"},{"name":"PE","value":"e-nr","type":"str"}]}]`

func writeFileT(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func readFileT(t *testing.T, path string) []byte {
	t.Helper()
	// #nosec G304 -- test fixture path from t.TempDir().
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// layeredEnvService builds the fixture used by the layering tests: PA is in
// dotenv + NRCC + container, PB is an NRCC secret, PC an NRCC number, PD is in
// dotenv + drift, PE is drift only and PZ is container only.
func layeredEnvService(t *testing.T) *EnvService {
	t.Helper()
	dir := t.TempDir()
	svc := NewEnvService(NewIsolatedConfigService(dir), "layer-test-key")
	for _, e := range []struct {
		key, value, typ, desc string
		enc                   bool
	}{
		{"PA", "a-nrcc", "string", "da", false},
		{"PB", "s3cret-value", "secret", "", true},
		{"PC", "3", "number", "", false},
	} {
		if err := svc.Set(e.key, e.value, e.typ, e.desc, e.enc); err != nil {
			t.Fatal(err)
		}
	}
	writeFileT(t, filepath.Join(dir, ".env"), "PA=a-dot\nPD=d-dot\n")
	writeFileT(t, filepath.Join(dir, "flows.json"), driftFlows)
	t.Setenv("PA", "a-container")
	t.Setenv("PZ", "only-container")
	return svc
}

func TestEffective_LayersShadowsAndSorting(t *testing.T) {
	got, err := layeredEnvService(t).Effective(true)
	if err != nil {
		t.Fatal(err)
	}
	want := EffectiveEnv{
		Variables: []EffectiveEnvVar{
			{Key: "PA", Value: "a-dot", Type: "string", Description: "da", Source: "dotenv", Managed: true, Shadows: []EnvShadow{
				{Source: "nrcc", Value: "a-nrcc"}, {Source: "container", Value: "********"}}},
			{Key: "PB", Value: "", Type: "secret", Encrypted: true, Source: "nrcc", Managed: true, Shadows: []EnvShadow{}},
			{Key: "PC", Value: "3", Type: "number", Source: "nrcc", Managed: true, Shadows: []EnvShadow{}},
			{Key: "PD", Value: "d-nr", Type: "string", Source: "node-red", Shadows: []EnvShadow{{Source: "dotenv", Value: "d-dot"}}},
			{Key: "PE", Value: "e-nr", Type: "string", Source: "node-red", Shadows: []EnvShadow{}},
		},
		Unmanaged: []string{"PD", "PE"},
	}
	if !reflect.DeepEqual(got, want) {
		gotJSON, _ := json.MarshalIndent(got, "", " ")
		wantJSON, _ := json.MarshalIndent(want, "", " ")
		t.Fatalf("effective env mismatch\n got: %s\nwant: %s", gotJSON, wantJSON)
	}
}

func TestEffective_MasksEverythingButBlankForNonAdmins(t *testing.T) {
	got, err := layeredEnvService(t).Effective(false)
	if err != nil {
		t.Fatal(err)
	}
	values := map[string]string{}
	for _, row := range got.Variables {
		values[row.Key] = row.Value
		for _, shadow := range row.Shadows {
			values[row.Key+"/"+shadow.Source] = shadow.Value
		}
	}
	want := map[string]string{
		"PA": "********", "PA/nrcc": "********", "PA/container": "********",
		"PB": "", "PC": "********", "PD": "********", "PD/dotenv": "********", "PE": "********",
	}
	if !reflect.DeepEqual(values, want) {
		t.Fatalf("non-admin values = %v, want %v", values, want)
	}
}

func TestEffective_EmptyStateIsEmptyListsNotNull(t *testing.T) {
	got, err := NewEnvService(NewIsolatedConfigService(t.TempDir())).Effective(true)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(got)
	if string(data) != `{"variables":[],"unmanaged":[]}` {
		t.Fatalf("empty effective env = %s", data)
	}
}

// countExec swaps the host-detection process hooks and counts every use.
func countExec(t *testing.T) *atomic.Int32 {
	t.Helper()
	var calls atomic.Int32
	prevCmd, prevLook := execCommand, execLookPath
	execCommand = func(name string, args ...string) *exec.Cmd {
		calls.Add(1)
		return prevCmd(name, args...)
	}
	execLookPath = func(name string) (string, error) {
		calls.Add(1)
		return prevLook(name)
	}
	t.Cleanup(func() { execCommand, execLookPath = prevCmd, prevLook })
	return &calls
}

func TestEnvReads_DoNotShellOutOrWrite(t *testing.T) {
	dir := t.TempDir()
	// A legacy entry makes the old List migrate (write) on read.
	legacy := model.DefaultNodeRedConfig()
	legacy.EnvVars = []model.EnvVar{{Key: "LEGACY", Value: "v", Type: "plain"}, {Key: "OLD", Value: "x", Encrypted: true, Type: "secret"}}
	configSvc := NewConfigService(dir) // real HostService: Detect would exec
	if err := configSvc.store.Write(legacy); err != nil {
		t.Fatal(err)
	}
	writeFileT(t, filepath.Join(dir, "flows.json"), driftFlows)
	storePath, flowsPath := filepath.Join(dir, "config.json"), filepath.Join(dir, "flows.json")
	old := time.Now().Add(-time.Hour)
	for _, p := range []string{storePath, flowsPath} {
		if err := os.Chtimes(p, old, old); err != nil {
			t.Fatal(err)
		}
	}
	storeBefore, flowsBefore := readFileT(t, storePath), readFileT(t, flowsPath)
	svc := NewEnvService(configSvc, "read-test-key")

	calls := countExec(t)
	listed, err := svc.List()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Effective(true); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Fingerprint(); err != nil {
		t.Fatal(err)
	}
	if n := calls.Load(); n != 0 {
		t.Fatalf("read paths made %d exec/LookPath calls, want 0", n)
	}
	// Sanity: the probe does see the decorated read the old code used.
	if _, err := configSvc.Get(); err != nil {
		t.Fatal(err)
	}
	if calls.Load() == 0 {
		t.Fatal("exec probe is not wired: ConfigService.Get made no exec/LookPath call")
	}

	if listed[0].Type != "string" || listed[1].Type != "secret" {
		t.Fatalf("List must migrate the in-memory view: %+v", listed)
	}
	for _, p := range []string{storePath, flowsPath} {
		if info, err := os.Stat(p); err != nil || time.Since(info.ModTime()) < 30*time.Minute {
			t.Fatalf("%s was rewritten by a read path", p)
		}
	}
	if !bytes.Equal(storeBefore, readFileT(t, storePath)) || !bytes.Equal(flowsBefore, readFileT(t, flowsPath)) {
		t.Fatal("read paths changed the store or flows.json")
	}
	if _, err := os.Stat(filepath.Join(dir, envMirrorSidecar)); !os.IsNotExist(err) {
		t.Fatalf("read paths created the mirror sidecar (err=%v)", err)
	}
}

func TestSet_KeepsSecretsEncryptedAtRest(t *testing.T) {
	dir := t.TempDir()
	svc := NewEnvService(NewIsolatedConfigService(dir), "at-rest-key")
	if err := svc.Set("TOKEN", "plain-secret-value", "secret", "", true); err != nil {
		t.Fatal(err)
	}
	if err := svc.Set("PUBLIC", "visible", "string", "", false); err != nil {
		t.Fatal(err)
	}
	if err := svc.ReconcileMirror(); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"config.json", "flows.json", envMirrorSidecar} {
		// #nosec G304 -- test fixture path inside t.TempDir().
		if data, err := os.ReadFile(filepath.Join(dir, name)); err == nil && strings.Contains(string(data), "plain-secret-value") {
			t.Fatalf("%s contains the plaintext secret: %s", name, data)
		}
	}
	if all, err := svc.GetAll(); err != nil || all["TOKEN"] != "plain-secret-value" {
		t.Fatalf("GetAll must decrypt for the child env: %v, %v", all, err)
	}
}

func TestMigrateStoredEnv_IsTheOnlyWriterOfTheMigration(t *testing.T) {
	configSvc := NewIsolatedConfigService(t.TempDir())
	legacy := model.DefaultNodeRedConfig()
	legacy.EnvVars = []model.EnvVar{{Key: "LEGACY", Value: "v"}}
	if err := configSvc.store.Write(legacy); err != nil {
		t.Fatal(err)
	}
	svc := NewEnvService(configSvc)
	before := readFileT(t, filepath.Join(configSvc.dataDir, "config.json"))
	if _, err := svc.List(); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, readFileT(t, filepath.Join(configSvc.dataDir, "config.json"))) {
		t.Fatal("List wrote the store")
	}
	if err := svc.MigrateStoredEnv(); err != nil {
		t.Fatal(err)
	}
	persisted, err := configSvc.store.Read()
	if err != nil || persisted.EnvVars[0].Type != "string" {
		t.Fatalf("MigrateStoredEnv did not persist the type: %+v, %v", persisted.EnvVars, err)
	}
}

func TestFingerprint_TracksStoreAndDotenvWithoutLeakingValues(t *testing.T) {
	dir := t.TempDir()
	svc := NewEnvService(NewIsolatedConfigService(dir), "fp-key")
	empty, _ := svc.Fingerprint()
	if err := svc.Set("TOKEN", "fp-plaintext", "secret", "", true); err != nil {
		t.Fatal(err)
	}
	withSecret, _ := svc.Fingerprint()
	writeFileT(t, filepath.Join(dir, ".env"), "A=1\n")
	withDotenv, _ := svc.Fingerprint()
	again, _ := svc.Fingerprint()
	if empty == withSecret || withSecret == withDotenv || withDotenv != again {
		t.Fatalf("fingerprints: empty=%s secret=%s dotenv=%s again=%s", empty, withSecret, withDotenv, again)
	}
	if len(withSecret) != 64 || strings.Contains(withSecret, "plaintext") {
		t.Fatalf("fingerprint is not an opaque hash: %q", withSecret)
	}
	// Re-encrypting the same value (new nonce) must not look like a change.
	if err := svc.Set("TOKEN", "fp-plaintext", "secret", "", true); err != nil {
		t.Fatal(err)
	}
	if same, _ := svc.Fingerprint(); same != withDotenv {
		t.Fatal("fingerprint changed although the decrypted store did not")
	}
}

func mirrorEnv(t *testing.T, dir string) map[string]nodeRedGlobalEnv {
	t.Helper()
	out := map[string]nodeRedGlobalEnv{}
	for _, e := range readGlobalEnv(t, dir) {
		out[e.Name] = e
	}
	return out
}

func TestReconcileMirror_UpsertsRemovesAndKeepsUnmanaged(t *testing.T) {
	dir := t.TempDir()
	writeFileT(t, filepath.Join(dir, "flows.json"), `[{"id":"g","type":"global-config","env":[{"name":"MANUAL","value":"keep","type":"str"}]}]`)
	svc := NewEnvService(NewIsolatedConfigService(dir), "mirror-key")
	for _, e := range []struct {
		key, value, typ string
		enc             bool
	}{{"KEEP", "1", "number", false}, {"GONE", "x", "string", false}, {"SHADOWED", "x", "string", false}, {"BECOMES_SECRET", "x", "string", false}} {
		if err := svc.Set(e.key, e.value, e.typ, "", e.enc); err != nil {
			t.Fatal(err)
		}
	}
	if err := svc.ReconcileMirror(); err != nil {
		t.Fatal(err)
	}
	got := mirrorEnv(t, dir)
	if len(got) != 5 || got["KEEP"] != (nodeRedGlobalEnv{Name: "KEEP", Value: "1", Type: "num"}) || got["MANUAL"].Value != "keep" {
		t.Fatalf("initial mirror = %#v", got)
	}

	if err := svc.Delete("GONE"); err != nil {
		t.Fatal(err)
	}
	if err := svc.Set("BECOMES_SECRET", "hidden", "secret", "", true); err != nil {
		t.Fatal(err)
	}
	writeFileT(t, filepath.Join(dir, ".env"), "SHADOWED=dotenv\n")
	if err := svc.Set("KEEP", "2", "number", "", false); err != nil {
		t.Fatal(err)
	}
	// A fresh service proves removals survive an NRCC restart via the sidecar.
	if err := NewEnvService(NewIsolatedConfigService(dir), "mirror-key").ReconcileMirror(); err != nil {
		t.Fatal(err)
	}
	got = mirrorEnv(t, dir)
	if len(got) != 2 || got["KEEP"].Value != "2" || got["MANUAL"].Value != "keep" {
		t.Fatalf("reconciled mirror = %#v, want only KEEP=2 and the unmanaged MANUAL", got)
	}
	if side := readFileT(t, filepath.Join(dir, envMirrorSidecar)); string(side) != `["KEEP"]` {
		t.Fatalf("sidecar = %s, want [\"KEEP\"]", side)
	}
}

func TestReconcileMirror_NoOpWhenUnchanged(t *testing.T) {
	dir := t.TempDir()
	svc := NewEnvService(NewIsolatedConfigService(dir))
	if err := svc.Set("A", "1", "string", "", false); err != nil {
		t.Fatal(err)
	}
	if err := svc.ReconcileMirror(); err != nil {
		t.Fatal(err)
	}
	flowsPath, sidePath := filepath.Join(dir, "flows.json"), filepath.Join(dir, envMirrorSidecar)
	old := time.Now().Add(-time.Hour)
	for _, p := range []string{flowsPath, sidePath} {
		if err := os.Chtimes(p, old, old); err != nil {
			t.Fatal(err)
		}
	}
	if err := svc.ReconcileMirror(); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{flowsPath, sidePath} {
		if info, err := os.Stat(p); err != nil || time.Since(info.ModTime()) < 30*time.Minute {
			t.Fatalf("%s was rewritten by an unchanged reconcile", p)
		}
	}
}

func TestReconcileMirror_EmptyStoreCreatesNothing(t *testing.T) {
	dir := t.TempDir()
	if err := NewEnvService(NewIsolatedConfigService(dir)).ReconcileMirror(); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 0 {
		t.Fatalf("empty reconcile created files: %v", entries)
	}
}

// envLauncher writes a Node-RED stand-in that records each launch and idles.
func envLauncher(t *testing.T) (cmd, record string) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	_ = listener.Close()
	t.Setenv("NODE_RED_PORT", strconv.Itoa(port))
	record = filepath.Join(t.TempDir(), "launches")
	cmd = filepath.Join(t.TempDir(), "node-red")
	script := "#!/bin/sh\necho launch >> \"" + record + "\"\ntrap 'exit 0' TERM INT\nwhile :; do sleep 1; done\n"
	// #nosec G306 -- executable fixture in a temp dir.
	if err := os.WriteFile(cmd, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return cmd, record
}

func TestProcessManager_LaunchReconcilesMirrorAndTracksPendingRestart(t *testing.T) {
	dir := t.TempDir()
	cmd, _ := envLauncher(t)
	svc := NewEnvService(NewIsolatedConfigService(dir), "pm-key")
	if err := svc.Set("API_URL", "https://x", "string", "", false); err != nil {
		t.Fatal(err)
	}
	pm := NewProcessManager(cmd, dir)
	pm.SetEnvService(svc)
	if pm.EnvRestartPending() {
		t.Fatal("pending restart reported while stopped")
	}
	if err := pm.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pm.Stop(context.Background()) })

	if got := mirrorEnv(t, dir); got["API_URL"].Value != "https://x" {
		t.Fatalf("launch did not reconcile the mirror: %#v", got)
	}
	if pm.EnvRestartPending() {
		t.Fatal("pending restart right after launch")
	}
	if err := svc.Set("API_URL", "https://y", "string", "", false); err != nil {
		t.Fatal(err)
	}
	if !pm.EnvRestartPending() {
		t.Fatal("store change after launch must be pending")
	}
	if got := mirrorEnv(t, dir); got["API_URL"].Value != "https://x" {
		t.Fatalf("flows.json changed while Node-RED runs: %#v", got)
	}
	if err := pm.Restart(context.Background()); err != nil {
		t.Fatal(err)
	}
	if pm.EnvRestartPending() {
		t.Fatal("restart must clear the pending state")
	}
	if got := mirrorEnv(t, dir); got["API_URL"].Value != "https://y" {
		t.Fatalf("restart did not deliver the staged value: %#v", got)
	}
	if err := pm.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	if pm.EnvRestartPending() {
		t.Fatal("pending restart reported while stopped")
	}
}

func TestProcessManager_LaunchSurvivesMirrorFailure(t *testing.T) {
	dir := t.TempDir()
	cmd, _ := envLauncher(t)
	writeFileT(t, filepath.Join(dir, "flows.json"), `[{"id":]`)
	svc := NewEnvService(NewIsolatedConfigService(dir))
	if err := svc.Set("A", "1", "string", "", false); err != nil {
		t.Fatal(err)
	}
	pm := NewProcessManager(cmd, dir)
	pm.SetEnvService(svc)
	if err := pm.Start(); err != nil {
		t.Fatalf("a mirror failure must not block the launch: %v", err)
	}
	t.Cleanup(func() { _ = pm.Stop(context.Background()) })
}

func TestReconcileMirror_NeverMirrorsSecretsOrLegacySecretType(t *testing.T) {
	dir := t.TempDir()
	cs := NewIsolatedConfigService(dir)
	cfg := model.DefaultNodeRedConfig()
	cfg.EnvVars = []model.EnvVar{{Key: "LEG", Value: "legacy-plain-secret", Type: "secret"}}
	if err := cs.store.Write(cfg); err != nil {
		t.Fatal(err)
	}
	svc := NewEnvService(cs, "k")
	if err := svc.Set("ENC", "encrypted-secret", "secret", "", true); err != nil {
		t.Fatal(err)
	}
	if err := svc.Set("PLAIN", "p", "string", "", false); err != nil {
		t.Fatal(err)
	}
	if err := svc.ReconcileMirror(); err != nil {
		t.Fatal(err)
	}
	out := string(readFileT(t, filepath.Join(dir, "flows.json"))) + string(readFileT(t, filepath.Join(dir, envMirrorSidecar)))
	for _, leak := range []string{"legacy-plain-secret", "encrypted-secret", "LEG", "ENC"} {
		if strings.Contains(out, leak) {
			t.Errorf("%q reached flows.json or the sidecar", leak)
		}
	}
	for _, reveal := range []bool{false, true} {
		effective, err := svc.Effective(reveal)
		if err != nil {
			t.Fatal(err)
		}
		for _, row := range effective.Variables {
			if (row.Key == "LEG" || row.Key == "ENC") && row.Value != "" {
				t.Errorf("reveal=%v: secret %s exposed as %q", reveal, row.Key, row.Value)
			}
		}
	}
}
