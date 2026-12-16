package handler

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"io"
	"math/big"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fgjcarlos/nrcc/internal/model"
	"github.com/fgjcarlos/nrcc/internal/service"
	"github.com/go-chi/chi/v5"
)

// tlsPEMPair returns a throwaway certificate and key, PEM encoded.
func tlsPEMPair(t *testing.T) (certPEM, keyPEM []byte) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "nrcc-test"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
	}
	certDER, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certDER}),
		pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})
}

// writeTLSPEMPair stores a fresh matching key and certificate under dir and
// returns their paths.
func writeTLSPEMPair(t *testing.T, dir string) (keyPath, certPath string) {
	t.Helper()
	certPEM, keyPEM := tlsPEMPair(t)
	keyPath, certPath = filepath.Join(dir, "key.pem"), filepath.Join(dir, "cert.pem")
	if err := os.WriteFile(keyPath, keyPEM, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(certPath, certPEM, 0o600); err != nil {
		t.Fatal(err)
	}
	return keyPath, certPath
}

func tlsUploadRequest(t *testing.T, kind string, content []byte) *http.Request {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("file", "whatever-name.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(content); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	req, _ := adminRequest(t, http.MethodPost, "/api/config/tls/"+kind, nil)
	req = req.Clone(req.Context())
	req.Body = io.NopCloser(&body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	return withTLSKind(req, kind)
}

func withTLSKind(req *http.Request, kind string) *http.Request {
	route := chi.NewRouteContext()
	route.URLParams.Add("kind", kind)
	return req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, route))
}

type tlsUploadEnvelope struct {
	Success bool `json:"success"`
	Data    struct {
		Kind string `json:"kind"`
		Path string `json:"path"`
	} `json:"data"`
	Error *struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func serveTLSUpload(t *testing.T, dir, kind string, content []byte) (*httptest.ResponseRecorder, tlsUploadEnvelope) {
	t.Helper()
	h := NewTLSHandler(service.NewIsolatedConfigService(dir))
	req := tlsUploadRequest(t, kind, content)
	rec := httptest.NewRecorder()
	h.PostUpload(rec, req)
	var env tlsUploadEnvelope
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode %q: %v", rec.Body.String(), err)
	}
	return rec, env
}

func TestTLSHandler_StoresThePEMAndReturnsThePathNodeREDMustUse(t *testing.T) {
	dir := t.TempDir()
	certPEM, keyPEM := tlsPEMPair(t)

	for kind, tc := range map[string]struct {
		content []byte
		stem    string
	}{
		"key":  {keyPEM, "key"},
		"cert": {certPEM, "cert"},
		"ca":   {certPEM, "ca"},
	} {
		rec, env := serveTLSUpload(t, dir, kind, tc.content)
		if rec.Code != http.StatusCreated {
			t.Fatalf("%s: status = %d, body = %s", kind, rec.Code, rec.Body.String())
		}
		sum := sha256.Sum256(tc.content)
		want := filepath.Join(dir, "tls", tc.stem+"-"+hex.EncodeToString(sum[:])[:12]+".pem")
		if env.Data.Path != want || env.Data.Kind != kind {
			t.Errorf("%s: data = %+v, want path %q", kind, env.Data, want)
		}
		info, err := os.Stat(want)
		if err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("%s: stored file err=%v mode=%v, want 0600", kind, err, info)
		}
		if strings.Contains(rec.Body.String(), "PRIVATE KEY") {
			t.Errorf("%s: the response must never echo key material", kind)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "uploads")); !os.IsNotExist(err) {
		t.Errorf("TLS material must never be written under uploads (err=%v)", err)
	}
}

func TestTLSHandler_RejectsNonPEMAndUnknownKinds(t *testing.T) {
	certPEM, _ := tlsPEMPair(t)
	for name, tc := range map[string]struct {
		kind    string
		content []byte
		status  int
		code    string
	}{
		"not pem":      {"key", []byte("hello"), http.StatusBadRequest, "INVALID_PEM"},
		"wrong kind":   {"key", certPEM, http.StatusBadRequest, "INVALID_PEM"},
		"unknown kind": {"pfx", certPEM, http.StatusBadRequest, "INVALID_REQUEST"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			rec, env := serveTLSUpload(t, dir, tc.kind, tc.content)
			if rec.Code != tc.status || env.Error == nil || env.Error.Code != tc.code {
				t.Fatalf("status = %d, body = %s; want %d %s", rec.Code, rec.Body.String(), tc.status, tc.code)
			}
			if _, err := os.Stat(filepath.Join(dir, "tls")); !os.IsNotExist(err) {
				t.Errorf("a rejected upload must not create the tls directory (err=%v)", err)
			}
		})
	}
}

func TestTLSHandler_RejectsOversizedUploads(t *testing.T) {
	// One byte over the file cap, and a body far past the request cap.
	for name, size := range map[string]int{"just over the cap": service.MaxTLSFileBytes + 1, "far over the cap": 2 << 20} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			rec, env := serveTLSUpload(t, dir, "ca", bytes.Repeat([]byte("A"), size))
			if rec.Code != http.StatusRequestEntityTooLarge || env.Error == nil || env.Error.Code != "BODY_TOO_LARGE" {
				t.Fatalf("status = %d, body = %s; want 413 BODY_TOO_LARGE", rec.Code, rec.Body.String())
			}
			if _, err := os.Stat(filepath.Join(dir, "tls")); !os.IsNotExist(err) {
				t.Errorf("an oversized upload must not create the tls directory (err=%v)", err)
			}
		})
	}
}

func TestTLSHandler_RejectsAMissingFilePart(t *testing.T) {
	h := NewTLSHandler(service.NewIsolatedConfigService(t.TempDir()))
	req, rec := adminRequest(t, http.MethodPost, "/api/config/tls/key", []byte(`{}`))
	h.PostUpload(rec, withTLSKind(req, "key"))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400; body = %s", rec.Code, rec.Body.String())
	}
}

// A3: the dry-run validation inspects the TLS files of a changed https block
// for an admin, and never touches the filesystem for anyone else (the route is
// open to every authenticated role, so it must not be a file-existence oracle).
func TestConfigHandler_ValidateConfig_ChecksTLSFilesForAdminsOnly(t *testing.T) {
	f := newApplyHandlerFixture(t)
	missing := filepath.Join(f.dir, "missing.pem")
	payload := model.NodeRedConfig{
		Port: 1880, UIPort: 1880, HTTPAdminRoot: "/", HTTPNodeRoot: "/",
		Https: &model.HttpsConfig{Key: missing, Cert: missing},
	}
	body, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}

	req, w := requestWithRole(t, http.MethodPost, "/api/config/validate", body, model.RoleAdmin)
	NewConfigHandler(f.svc).ValidateConfig(w, req)
	var env tlsUploadEnvelope
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	if w.Code != http.StatusBadRequest || env.Error == nil || env.Error.Code != "VALIDATION_ERROR" ||
		!strings.HasPrefix(env.Error.Message, "httpsKey:") {
		t.Fatalf("admin: status = %d, body = %s; want 400 VALIDATION_ERROR naming httpsKey", w.Code, w.Body.String())
	}

	req, w = requestWithRole(t, http.MethodPost, "/api/config/validate", body, model.RoleViewer)
	NewConfigHandler(f.svc).ValidateConfig(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("viewer: status = %d, body = %s; want 200 without any file check", w.Code, w.Body.String())
	}
}

// Files NRCC manages are re-checked even when the https block is unchanged:
// an upload that left the pair broken is reported by the next validation.
func TestConfigHandler_ValidateConfig_ReportsABrokenManagedPairOfAnUnchangedBlock(t *testing.T) {
	f := newApplyHandlerFixture(t)
	certPEM, keyPEM := tlsPEMPair(t)
	keyPath, err := f.svc.StoreTLSFile("key", keyPEM)
	if err != nil {
		t.Fatal(err)
	}
	certPath, err := f.svc.StoreTLSFile("cert", certPEM)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := f.svc.Get()
	if err != nil {
		t.Fatal(err)
	}
	cfg.Https = &model.HttpsConfig{Key: keyPath, Cert: certPath}
	if err := f.svc.Save(cfg); err != nil {
		t.Fatalf("configure TLS: %v", err)
	}
	// The managed certificate file is replaced on disk, leaving a broken pair.
	otherCert, _ := tlsPEMPair(t)
	if err := os.WriteFile(certPath, otherCert, 0o600); err != nil {
		t.Fatal(err)
	}

	body, err := json.Marshal(model.NodeRedConfig{
		Port: 1880, UIPort: 1880, HTTPAdminRoot: "/", HTTPNodeRoot: "/",
		Https: &model.HttpsConfig{Key: keyPath, Cert: certPath},
	})
	if err != nil {
		t.Fatal(err)
	}
	req, w := requestWithRole(t, http.MethodPost, "/api/config/validate", body, model.RoleAdmin)
	NewConfigHandler(f.svc).ValidateConfig(w, req)
	var env tlsUploadEnvelope
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	if w.Code != http.StatusBadRequest || env.Error == nil || !strings.HasPrefix(env.Error.Message, "httpsKey:") {
		t.Fatalf("status = %d, body = %s; want 400 naming httpsKey", w.Code, w.Body.String())
	}
}
