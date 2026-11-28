package service

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

const testTailscaleKey = "tskey-auth-kTEST123-SECRETVALUE"

// fakeLocalAPI is an in-process tailscaled LocalAPI served on a unix socket.
type fakeLocalAPI struct {
	mu       sync.Mutex
	status   map[string]any
	requests []fakeLocalAPIRequest
	startErr string
}

type fakeLocalAPIRequest struct {
	Method, Path, Host, Body string
}

func (f *fakeLocalAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, fakeLocalAPIRequest{Method: r.Method, Path: r.URL.Path, Host: r.Host, Body: string(body)})
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/localapi/v0/status":
		_ = json.NewEncoder(w).Encode(f.status)
	case r.Method == http.MethodPost && r.URL.Path == "/localapi/v0/start":
		if f.startErr != "" {
			http.Error(w, `{"error":"`+f.startErr+`"}`, http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	case r.Method == http.MethodPost && r.URL.Path == "/localapi/v0/login-interactive",
		r.Method == http.MethodPost && r.URL.Path == "/localapi/v0/logout":
		w.WriteHeader(http.StatusNoContent)
	case r.Method == http.MethodPatch && r.URL.Path == "/localapi/v0/prefs":
		_, _ = w.Write([]byte(`{}`))
	default:
		http.NotFound(w, r)
	}
}

func (f *fakeLocalAPI) paths() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]string, 0, len(f.requests))
	for _, r := range f.requests {
		out = append(out, r.Method+" "+r.Path)
	}
	return out
}

func (f *fakeLocalAPI) request(method, path string) (fakeLocalAPIRequest, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, r := range f.requests {
		if r.Method == method && r.Path == path {
			return r, true
		}
	}
	return fakeLocalAPIRequest{}, false
}

// startFakeLocalAPI serves fake on a short unix socket path (sun_path is
// limited to ~108 bytes, so t.TempDir() can be too long).
func startFakeLocalAPI(t *testing.T, fake *fakeLocalAPI) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "ts")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	sock := filepath.Join(dir, "tailscaled.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: fake, ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })
	return sock
}

func runningStatus() map[string]any {
	return map[string]any{
		"BackendState": "Running",
		"HaveNodeKey":  true,
		"Self": map[string]any{
			"HostName":     "nrcc-edge",
			"DNSName":      "nrcc-edge.tail1234.ts.net.",
			"TailscaleIPs": []string{"100.101.102.103", "fd7a:115c:a1e0::1"},
			"Tags":         []string{"tag:nrcc"},
		},
		"CurrentTailnet": map[string]any{"MagicDNSSuffix": "tail1234.ts.net", "MagicDNSEnabled": true},
	}
}

func newTestTailscaleService(t *testing.T, fake *fakeLocalAPI) (*TailscaleService, string) {
	t.Helper()
	dataDir := t.TempDir()
	sock := filepath.Join(dataDir, "missing.sock")
	if fake != nil {
		sock = startFakeLocalAPI(t, fake)
	}
	return NewTailscaleService(dataDir, "encryption-key", WithTailscaleSocket(sock), WithTailscalePorts(3001, 1880)), dataDir
}

func TestTailscaleStatusWithoutSidecarIsLocalOnly(t *testing.T) {
	svc, _ := newTestTailscaleService(t, nil)
	st, err := svc.Status(context.Background())
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if st.Available || st.Connected || st.Exposure != TailscaleExposureLocal || st.URLs != nil {
		t.Fatalf("unexpected status without sidecar: %+v", st)
	}
}

func TestTailscaleStatusRunningReportsTailnetAndURLs(t *testing.T) {
	fake := &fakeLocalAPI{status: runningStatus()}
	svc, _ := newTestTailscaleService(t, fake)
	st, err := svc.Status(context.Background())
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if !st.Available || !st.Connected || st.Exposure != TailscaleExposureTailnet || st.BackendState != "Running" {
		t.Fatalf("unexpected running status: %+v", st)
	}
	if st.DNSName != "nrcc-edge.tail1234.ts.net" || st.Hostname != "nrcc-edge" {
		t.Fatalf("unexpected names: %+v", st)
	}
	if len(st.TailnetIPs) != 2 || st.TailnetIPs[0] != "100.101.102.103" {
		t.Fatalf("unexpected IPs: %v", st.TailnetIPs)
	}
	if st.URLs == nil || st.URLs.NRCC != "http://nrcc-edge.tail1234.ts.net:3001" || st.URLs.NodeRED != "http://nrcc-edge.tail1234.ts.net:1880" {
		t.Fatalf("unexpected URLs: %+v", st.URLs)
	}
	if r, ok := fake.request(http.MethodGet, "/localapi/v0/status"); !ok || r.Host != "local-tailscaled.sock" {
		t.Fatalf("status request must use the LocalAPI host, got %+v", r)
	}
}

func TestTailscaleStatusWithoutMagicDNSUsesIPv4URLs(t *testing.T) {
	status := runningStatus()
	status["CurrentTailnet"] = map[string]any{"MagicDNSEnabled": false}
	svc, _ := newTestTailscaleService(t, &fakeLocalAPI{status: status})
	st, err := svc.Status(context.Background())
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if st.URLs == nil || st.URLs.NRCC != "http://100.101.102.103:3001" || st.URLs.NodeRED != "http://100.101.102.103:1880" {
		t.Fatalf("unexpected URLs: %+v", st.URLs)
	}
}

func TestTailscaleConnectFreshNodeStartsWithKeyAndStoresItEncrypted(t *testing.T) {
	fake := &fakeLocalAPI{status: map[string]any{"BackendState": "NeedsLogin", "HaveNodeKey": false}}
	svc, dataDir := newTestTailscaleService(t, fake)
	err := svc.Connect(context.Background(), TailscaleConnectInput{AuthKey: testTailscaleKey, Hostname: "nrcc-edge", Tags: []string{"tag:nrcc"}})
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	start, ok := fake.request(http.MethodPost, "/localapi/v0/start")
	if !ok {
		t.Fatalf("start not called: %v", fake.paths())
	}
	var opts struct {
		AuthKey     string
		UpdatePrefs map[string]any
	}
	if err := json.Unmarshal([]byte(start.Body), &opts); err != nil {
		t.Fatalf("start body: %v", err)
	}
	if opts.AuthKey != testTailscaleKey || opts.UpdatePrefs["WantRunning"] != true || opts.UpdatePrefs["Hostname"] != "nrcc-edge" {
		t.Fatalf("unexpected start options: %s", start.Body)
	}
	if tags, _ := opts.UpdatePrefs["AdvertiseTags"].([]any); len(tags) != 1 || tags[0] != "tag:nrcc" {
		t.Fatalf("unexpected tags: %s", start.Body)
	}
	if _, ok := fake.request(http.MethodPost, "/localapi/v0/login-interactive"); !ok {
		t.Fatalf("fresh node must trigger login: %v", fake.paths())
	}
	raw, err := os.ReadFile(filepath.Join(dataDir, "tailscale-config.json")) // #nosec G304 -- t.TempDir() path
	if err != nil {
		t.Fatalf("read persisted config: %v", err)
	}
	if strings.Contains(string(raw), testTailscaleKey) || !strings.Contains(string(raw), "enc:") {
		t.Fatalf("auth key must be stored encrypted: %s", raw)
	}
	st, err := svc.Status(context.Background())
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if !st.AuthKeyConfigured || st.ConfiguredHostname != "nrcc-edge" || len(st.Tags) != 1 {
		t.Fatalf("status must reflect the stored settings: %+v", st)
	}
	encoded, _ := json.Marshal(st)
	if strings.Contains(string(encoded), testTailscaleKey) {
		t.Fatalf("status must never contain the auth key: %s", encoded)
	}
}

func TestTailscaleConnectReusesStoredKeyAndSkipsLoginForKnownNode(t *testing.T) {
	fake := &fakeLocalAPI{status: map[string]any{"BackendState": "NeedsLogin", "HaveNodeKey": false}}
	svc, _ := newTestTailscaleService(t, fake)
	if err := svc.Connect(context.Background(), TailscaleConnectInput{AuthKey: testTailscaleKey}); err != nil {
		t.Fatalf("first Connect: %v", err)
	}
	fake.mu.Lock()
	fake.requests = nil
	fake.status = map[string]any{"BackendState": "Stopped", "HaveNodeKey": true}
	fake.mu.Unlock()
	if err := svc.Connect(context.Background(), TailscaleConnectInput{}); err != nil {
		t.Fatalf("reconnect: %v", err)
	}
	start, _ := fake.request(http.MethodPost, "/localapi/v0/start")
	if !strings.Contains(start.Body, testTailscaleKey) {
		t.Fatalf("reconnect must reuse the stored key: %s", start.Body)
	}
	if _, ok := fake.request(http.MethodPost, "/localapi/v0/login-interactive"); ok {
		t.Fatalf("a node with a key must not re-login: %v", fake.paths())
	}
}

func TestTailscaleConnectValidation(t *testing.T) {
	cases := []struct {
		name string
		in   TailscaleConnectInput
		want error
	}{
		{"no key stored or supplied", TailscaleConnectInput{}, ErrTailscaleAuthKeyRequired},
		{"malformed key", TailscaleConnectInput{AuthKey: "not-a-key"}, ErrTailscaleInvalidAuthKey},
		{"key with whitespace", TailscaleConnectInput{AuthKey: "tskey-auth-a b"}, ErrTailscaleInvalidAuthKey},
		{"bad hostname", TailscaleConnectInput{AuthKey: testTailscaleKey, Hostname: "Bad_Host!"}, ErrTailscaleInvalidHostname},
		{"long hostname", TailscaleConnectInput{AuthKey: testTailscaleKey, Hostname: strings.Repeat("a", 64)}, ErrTailscaleInvalidHostname},
		{"bad tag", TailscaleConnectInput{AuthKey: testTailscaleKey, Tags: []string{"nrcc"}}, ErrTailscaleInvalidTag},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeLocalAPI{status: map[string]any{"BackendState": "NeedsLogin"}}
			svc, dataDir := newTestTailscaleService(t, fake)
			err := svc.Connect(context.Background(), tc.in)
			if !errors.Is(err, tc.want) {
				t.Fatalf("want %v, got %v", tc.want, err)
			}
			if len(fake.paths()) != 0 {
				t.Fatalf("invalid input must not reach the sidecar: %v", fake.paths())
			}
			if _, err := os.Stat(filepath.Join(dataDir, "tailscale-config.json")); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("invalid input must not persist settings: %v", err)
			}
		})
	}
}

func TestTailscaleConnectRequiresEncryptionKey(t *testing.T) {
	sock := startFakeLocalAPI(t, &fakeLocalAPI{status: map[string]any{"BackendState": "NeedsLogin"}})
	svc := NewTailscaleService(t.TempDir(), "", WithTailscaleSocket(sock))
	if err := svc.Connect(context.Background(), TailscaleConnectInput{AuthKey: testTailscaleKey}); !errors.Is(err, ErrTailscaleEncryptionKeyRequired) {
		t.Fatalf("want ErrTailscaleEncryptionKeyRequired, got %v", err)
	}
}

func TestTailscaleConnectWithoutSidecarIsUnavailable(t *testing.T) {
	svc, dataDir := newTestTailscaleService(t, nil)
	err := svc.Connect(context.Background(), TailscaleConnectInput{AuthKey: testTailscaleKey})
	if !errors.Is(err, ErrTailscaleUnavailable) {
		t.Fatalf("want ErrTailscaleUnavailable, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(dataDir, "tailscale-config.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a failed connect must not persist the key: %v", err)
	}
}

func TestTailscaleLocalAPIErrorNeverEchoesKey(t *testing.T) {
	fake := &fakeLocalAPI{status: map[string]any{"BackendState": "NeedsLogin"}, startErr: "invalid key " + testTailscaleKey}
	svc, _ := newTestTailscaleService(t, fake)
	err := svc.Connect(context.Background(), TailscaleConnectInput{AuthKey: testTailscaleKey})
	if !errors.Is(err, ErrTailscaleLocalAPI) {
		t.Fatalf("want ErrTailscaleLocalAPI, got %v", err)
	}
	if strings.Contains(err.Error(), testTailscaleKey) {
		t.Fatalf("error must redact the key: %v", err)
	}
}

func TestTailscaleDisconnectStopsWithoutForgettingKey(t *testing.T) {
	fake := &fakeLocalAPI{status: map[string]any{"BackendState": "NeedsLogin"}}
	svc, _ := newTestTailscaleService(t, fake)
	if err := svc.Connect(context.Background(), TailscaleConnectInput{AuthKey: testTailscaleKey}); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	if err := svc.Disconnect(context.Background()); err != nil {
		t.Fatalf("Disconnect: %v", err)
	}
	r, ok := fake.request(http.MethodPatch, "/localapi/v0/prefs")
	if !ok || !strings.Contains(r.Body, `"WantRunning":false`) || !strings.Contains(r.Body, `"WantRunningSet":true`) {
		t.Fatalf("disconnect must clear WantRunning: %+v", r)
	}
	st, _ := svc.Status(context.Background())
	if !st.AuthKeyConfigured {
		t.Fatal("disconnect must keep the stored key")
	}
}

func TestTailscaleLogoutForgetsStoredKey(t *testing.T) {
	fake := &fakeLocalAPI{status: map[string]any{"BackendState": "NeedsLogin"}}
	svc, _ := newTestTailscaleService(t, fake)
	if err := svc.Connect(context.Background(), TailscaleConnectInput{AuthKey: testTailscaleKey, Hostname: "nrcc-edge"}); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	if err := svc.Logout(context.Background()); err != nil {
		t.Fatalf("Logout: %v", err)
	}
	if _, ok := fake.request(http.MethodPost, "/localapi/v0/logout"); !ok {
		t.Fatalf("logout not called: %v", fake.paths())
	}
	st, _ := svc.Status(context.Background())
	if st.AuthKeyConfigured || st.ConfiguredHostname != "nrcc-edge" {
		t.Fatalf("logout must forget the key but keep the hostname: %+v", st)
	}
}

func TestTailscaleDisconnectWithoutSidecarIsUnavailable(t *testing.T) {
	svc, _ := newTestTailscaleService(t, nil)
	if err := svc.Disconnect(context.Background()); !errors.Is(err, ErrTailscaleUnavailable) {
		t.Fatalf("want ErrTailscaleUnavailable, got %v", err)
	}
	if err := svc.Logout(context.Background()); !errors.Is(err, ErrTailscaleUnavailable) {
		t.Fatalf("want ErrTailscaleUnavailable, got %v", err)
	}
}
