package handler

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fgjcarlos/nrcc/internal/audit"
	"github.com/fgjcarlos/nrcc/internal/service"
)

const handlerTailscaleKey = "tskey-auth-kHANDLER-SECRET"

// newTailscaleHandler wires the handler to a fake LocalAPI on a unix socket.
// localapi == nil simulates a stack without the sidecar.
func newTailscaleHandler(t *testing.T, localapi http.HandlerFunc) *TailscaleHandler {
	t.Helper()
	dir, err := os.MkdirTemp("", "tsh")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	sock := filepath.Join(dir, "tailscaled.sock")
	if localapi != nil {
		ln, err := net.Listen("unix", sock)
		if err != nil {
			t.Fatal(err)
		}
		srv := &http.Server{Handler: localapi, ReadHeaderTimeout: 5 * time.Second}
		go func() { _ = srv.Serve(ln) }()
		t.Cleanup(func() { _ = srv.Close() })
	}
	svc := service.NewTailscaleService(t.TempDir(), "encryption-key", service.WithTailscaleSocket(sock))
	return NewTailscaleHandler(svc)
}

func okLocalAPI(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/localapi/v0/status" {
		_, _ = w.Write([]byte(`{"BackendState":"Running","HaveNodeKey":true,"Self":{"HostName":"nrcc","DNSName":"nrcc.tail.ts.net.","TailscaleIPs":["100.64.0.1"]},"CurrentTailnet":{"MagicDNSEnabled":true}}`))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func TestTailscaleHandlerStatusWithoutSidecar(t *testing.T) {
	h := newTailscaleHandler(t, nil)
	w := httptest.NewRecorder()
	h.GetStatus(w, aiRequest(http.MethodGet, "/api/access/tailscale", ""))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"available":false`) || !strings.Contains(w.Body.String(), `"exposure":"local"`) {
		t.Fatalf("status = %d body = %s", w.Code, w.Body.String())
	}
}

func TestTailscaleHandlerConnectNeverReturnsKey(t *testing.T) {
	h := newTailscaleHandler(t, okLocalAPI)
	w := httptest.NewRecorder()
	h.PostConnect(w, aiRequest(http.MethodPost, "/api/access/tailscale/connect", `{"authKey":"`+handlerTailscaleKey+`","hostname":"nrcc"}`))
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", w.Code, w.Body.String())
	}
	body := w.Body.String()
	if strings.Contains(body, handlerTailscaleKey) || !strings.Contains(body, `"authKeyConfigured":true`) || !strings.Contains(body, `"exposure":"tailnet"`) {
		t.Fatalf("unexpected connect body: %s", body)
	}
}

func TestTailscaleHandlerErrors(t *testing.T) {
	for _, tc := range []struct {
		name     string
		localapi http.HandlerFunc
		path     string
		body     string
		call     func(*TailscaleHandler) http.HandlerFunc
		status   int
		code     string
	}{
		{"invalid key", okLocalAPI, "/connect", `{"authKey":"bad"}`, func(h *TailscaleHandler) http.HandlerFunc { return h.PostConnect }, http.StatusBadRequest, "TAILSCALE_INVALID_AUTH_KEY"},
		{"missing key", okLocalAPI, "/connect", `{}`, func(h *TailscaleHandler) http.HandlerFunc { return h.PostConnect }, http.StatusBadRequest, "TAILSCALE_AUTH_KEY_REQUIRED"},
		{"invalid hostname", okLocalAPI, "/connect", `{"authKey":"` + handlerTailscaleKey + `","hostname":"A_B"}`, func(h *TailscaleHandler) http.HandlerFunc { return h.PostConnect }, http.StatusBadRequest, "TAILSCALE_INVALID_HOSTNAME"},
		{"invalid tag", okLocalAPI, "/connect", `{"authKey":"` + handlerTailscaleKey + `","tags":["x"]}`, func(h *TailscaleHandler) http.HandlerFunc { return h.PostConnect }, http.StatusBadRequest, "TAILSCALE_INVALID_TAG"},
		{"connect without sidecar", nil, "/connect", `{"authKey":"` + handlerTailscaleKey + `"}`, func(h *TailscaleHandler) http.HandlerFunc { return h.PostConnect }, http.StatusServiceUnavailable, "TAILSCALE_UNAVAILABLE"},
		{"disconnect without sidecar", nil, "/disconnect", ``, func(h *TailscaleHandler) http.HandlerFunc { return h.PostDisconnect }, http.StatusServiceUnavailable, "TAILSCALE_UNAVAILABLE"},
		{"logout without sidecar", nil, "/logout", ``, func(h *TailscaleHandler) http.HandlerFunc { return h.PostLogout }, http.StatusServiceUnavailable, "TAILSCALE_UNAVAILABLE"},
		{"sidecar rejects", func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/localapi/v0/start" {
				http.Error(w, `{"error":"bad `+handlerTailscaleKey+`"}`, http.StatusInternalServerError)
				return
			}
			okLocalAPI(w, r)
		}, "/connect", `{"authKey":"` + handlerTailscaleKey + `"}`, func(h *TailscaleHandler) http.HandlerFunc { return h.PostConnect }, http.StatusBadGateway, "TAILSCALE_ERROR"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newTailscaleHandler(t, tc.localapi)
			w := httptest.NewRecorder()
			tc.call(h)(w, aiRequest(http.MethodPost, "/api/access/tailscale"+tc.path, tc.body))
			if w.Code != tc.status || !strings.Contains(w.Body.String(), tc.code) {
				t.Fatalf("status = %d body = %s", w.Code, w.Body.String())
			}
			if strings.Contains(w.Body.String(), handlerTailscaleKey) {
				t.Fatalf("response leaked the auth key: %s", w.Body.String())
			}
		})
	}
}

func TestTailscaleHandlerDisconnectAndLogout(t *testing.T) {
	h := newTailscaleHandler(t, okLocalAPI)
	for _, call := range []http.HandlerFunc{h.PostDisconnect, h.PostLogout} {
		w := httptest.NewRecorder()
		call(w, aiRequest(http.MethodPost, "/api/access/tailscale", "").WithContext(context.Background()))
		if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"available":true`) {
			t.Fatalf("status = %d body = %s", w.Code, w.Body.String())
		}
	}
}

// A key pasted into the wrong field must not reach the audit log (#1080).
func TestTailscaleHandlerAuditNeverRecordsRejectedInput(t *testing.T) {
	h := newTailscaleHandler(t, okLocalAPI)
	auditDir := t.TempDir()
	auditSvc, err := audit.NewService(auditDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = auditSvc.Close() })
	h.SetAuditService(auditSvc)

	w := httptest.NewRecorder()
	h.PostConnect(w, aiRequest(http.MethodPost, "/api/access/tailscale/connect", `{"authKey":"`+handlerTailscaleKey+`","hostname":"tskey-auth-PASTED"}`))
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "TAILSCALE_INVALID_HOSTNAME") {
		t.Fatalf("status = %d body = %s", w.Code, w.Body.String())
	}
	logged := ""
	_ = filepath.WalkDir(auditDir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			// #nosec G122,G304 -- walks a t.TempDir().
			if data, readErr := os.ReadFile(p); readErr == nil {
				logged += string(data)
			}
		}
		return nil
	})
	if !strings.Contains(logged, "TAILSCALE_CONNECT") {
		t.Fatalf("connect attempt must be audited: %q", logged)
	}
	if strings.Contains(logged, "tskey-") {
		t.Fatalf("audit log recorded key material: %s", logged)
	}
}
