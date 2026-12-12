package handler

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/fgjcarlos/nrcc/internal/service"
	"github.com/go-chi/chi/v5"
)

func localLibraryHandlerFixture(t *testing.T) (*LocalLibraryHandler, *service.LocalLibraryService, string) {
	t.Helper()
	dir := t.TempDir()
	config := service.NewIsolatedConfigService(dir)
	settings := "module.exports = {\n  uiPort: 1880,\n  httpAdminRoot: '/',\n  httpNodeRoot: '/',\n};\n"
	if err := os.WriteFile(filepath.Join(dir, "settings.js"), []byte(settings), 0o600); err != nil {
		t.Fatalf("seed settings: %v", err)
	}
	svc := service.NewLocalLibraryService(dir, config, service.NewApplyCoordinator(service.NewApplyService(config, nil)), func() bool { return false })
	return NewLocalLibraryHandler(svc), svc, dir
}

func localLibraryTestRouter(h *LocalLibraryHandler) http.Handler {
	r := chi.NewRouter()
	r.Get("/api/libraries/local", h.List)
	r.Put("/api/libraries/local/{alias}", h.Register)
	r.Delete("/api/libraries/local/{alias}", h.Remove)
	return r
}

func localLibraryMultipart(t *testing.T, fields map[string]string, files map[string]struct{ filename, body string }) (*bytes.Buffer, string) {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for name, value := range fields {
		if err := writer.WriteField(name, value); err != nil {
			t.Fatal(err)
		}
	}
	for name, file := range files {
		part, err := writer.CreateFormFile(name, file.filename)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write([]byte(file.body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return &body, writer.FormDataContentType()
}

func TestLocalLibraryHandlerListRegisterAndRemove(t *testing.T) {
	h, svc, dataDir := localLibraryHandlerFixture(t)
	router := localLibraryTestRouter(h)
	get := httptest.NewRecorder()
	router.ServeHTTP(get, httptest.NewRequest(http.MethodGet, "/api/libraries/local", nil))
	if get.Code != http.StatusOK || !strings.Contains(get.Body.String(), `"data":[]`) {
		t.Fatalf("empty list = %d %s", get.Code, get.Body.String())
	}

	body, contentType := localLibraryMultipart(t, map[string]string{"kind": "directory"}, map[string]struct{ filename, body string }{
		"file:index.js": {"untrusted-normalized-name.txt", "module.exports = 'safe';\n"},
	})
	put := httptest.NewRequest(http.MethodPut, "/api/libraries/local/sample", body)
	put.Header.Set("Content-Type", contentType)
	putRec := httptest.NewRecorder()
	router.ServeHTTP(putRec, put)
	if putRec.Code != http.StatusOK || !strings.Contains(putRec.Body.String(), `"alias":"sample"`) || strings.Contains(putRec.Body.String(), `"packageName"`) {
		t.Fatalf("register = %d %s", putRec.Code, putRec.Body.String())
	}
	listed, err := svc.List()
	if err != nil || len(listed) != 1 || listed[0].EntryPoint != "index.js" {
		t.Fatalf("service list after register = %+v, %v", listed, err)
	}
	settings, err := os.ReadFile(filepath.Join(dataDir, "settings.js")) // #nosec G304 -- t.TempDir() path
	if err != nil || !strings.Contains(string(settings), "nrcc:local-library") {
		t.Fatalf("settings activation = %s, %v", settings, err)
	}

	deleteRec := httptest.NewRecorder()
	router.ServeHTTP(deleteRec, httptest.NewRequest(http.MethodDelete, "/api/libraries/local/sample", nil))
	if deleteRec.Code != http.StatusNoContent {
		t.Fatalf("remove = %d %s", deleteRec.Code, deleteRec.Body.String())
	}
	listed, err = svc.List()
	if err != nil || len(listed) != 0 {
		t.Fatalf("service list after remove = %+v, %v", listed, err)
	}
}

func TestLocalLibraryHandlerExposesPackageWhenRequested(t *testing.T) {
	h, svc, _ := localLibraryHandlerFixture(t)
	router := localLibraryTestRouter(h)
	body, contentType := localLibraryMultipart(t, map[string]string{"kind": "directory", "exposePackage": "true"}, map[string]struct{ filename, body string }{
		"file:package.json": {"package.json", `{"name":"example-local-library","version":"1.0.0","main":"index.js"}`},
		"file:index.js":     {"index.js", "module.exports = 'package';\n"},
	})
	req := httptest.NewRequest(http.MethodPut, "/api/libraries/local/sample", body)
	req.Header.Set("Content-Type", contentType)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"packageName":"example-local-library"`) {
		t.Fatalf("package registration = %d %s", rec.Code, rec.Body.String())
	}
	listed, err := svc.List()
	if err != nil || len(listed) != 1 || listed[0].PackageName != "example-local-library" {
		t.Fatalf("service list after package registration = %+v, %v", listed, err)
	}
	listRec := httptest.NewRecorder()
	router.ServeHTTP(listRec, httptest.NewRequest(http.MethodGet, "/api/libraries/local", nil))
	if !strings.Contains(listRec.Body.String(), `"packageName":"example-local-library"`) {
		t.Fatalf("package name missing from list response: %s", listRec.Body.String())
	}

	falseBody, falseContentType := localLibraryMultipart(t, map[string]string{"kind": "directory", "exposePackage": "false"}, map[string]struct{ filename, body string }{
		"file:package.json": {"package.json", `{"name":"example-unexposed-library","version":"1.0.0","main":"index.js"}`},
		"file:index.js":     {"index.js", "module.exports = 'not exposed';\n"},
	})
	falseReq := httptest.NewRequest(http.MethodPut, "/api/libraries/local/unexposed", falseBody)
	falseReq.Header.Set("Content-Type", falseContentType)
	falseRec := httptest.NewRecorder()
	router.ServeHTTP(falseRec, falseReq)
	if falseRec.Code != http.StatusOK || strings.Contains(falseRec.Body.String(), `"packageName"`) {
		t.Fatalf("false package exposure = %d %s", falseRec.Code, falseRec.Body.String())
	}
}

func TestLocalLibraryHandlerRejectsInvalidPackageExposureWithoutMutation(t *testing.T) {
	h, svc, dataDir := localLibraryHandlerFixture(t)
	router := localLibraryTestRouter(h)
	validBody, contentType := localLibraryMultipart(t, map[string]string{"kind": "directory", "exposePackage": "true"}, map[string]struct{ filename, body string }{
		"file:package.json": {"package.json", `{"name":"example-local-library","version":"1.0.0","main":"index.js"}`},
		"file:index.js":     {"index.js", "module.exports = 'original';\n"},
	})
	validReq := httptest.NewRequest(http.MethodPut, "/api/libraries/local/sample", validBody)
	validReq.Header.Set("Content-Type", contentType)
	validRec := httptest.NewRecorder()
	router.ServeHTTP(validRec, validReq)
	if validRec.Code != http.StatusOK {
		t.Fatalf("initial package registration = %d %s", validRec.Code, validRec.Body.String())
	}
	beforeSettings, err := os.ReadFile(filepath.Join(dataDir, "settings.js")) // #nosec G304 -- t.TempDir() path
	if err != nil {
		t.Fatal(err)
	}
	beforeList, err := svc.List()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name   string
		values []string
	}{
		{name: "invalid value", values: []string{"yes"}},
		{name: "duplicate field", values: []string{"true", "false"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var body bytes.Buffer
			writer := multipart.NewWriter(&body)
			for _, field := range []struct{ name, value string }{{"kind", "directory"}} {
				if err := writer.WriteField(field.name, field.value); err != nil {
					t.Fatal(err)
				}
			}
			for _, value := range tc.values {
				if err := writer.WriteField("exposePackage", value); err != nil {
					t.Fatal(err)
				}
			}
			file, err := writer.CreateFormFile("file:index.js", "index.js")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := file.Write([]byte("module.exports = 'replacement';\n")); err != nil {
				t.Fatal(err)
			}
			if err := writer.Close(); err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequest(http.MethodPut, "/api/libraries/local/sample", &body)
			req.Header.Set("Content-Type", writer.FormDataContentType())
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400; body=%s", rec.Code, rec.Body.String())
			}
			var envelope struct {
				Error struct {
					Message string `json:"message"`
				} `json:"error"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil || envelope.Error.Message == "" {
				t.Fatalf("missing safe error envelope: err=%v body=%s", err, rec.Body.String())
			}
			afterSettings, err := os.ReadFile(filepath.Join(dataDir, "settings.js")) // #nosec G304 -- t.TempDir() path
			if err != nil || !bytes.Equal(beforeSettings, afterSettings) {
				t.Fatalf("rejected option changed settings: %v", err)
			}
			afterList, err := svc.List()
			if err != nil || !reflect.DeepEqual(afterList, beforeList) {
				t.Fatalf("rejected option changed library state: before=%+v after=%+v err=%v", beforeList, afterList, err)
			}
		})
	}
}

func TestLocalLibraryHandlerAcceptsSingleAndZipUploads(t *testing.T) {
	h, svc, _ := localLibraryHandlerFixture(t)
	router := localLibraryTestRouter(h)
	zipBytes := new(bytes.Buffer)
	archive := zip.NewWriter(zipBytes)
	part, err := archive.Create("index.js")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write([]byte("module.exports = 'safe zip';\n")); err != nil {
		t.Fatal(err)
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		alias    string
		kind     string
		filename string
		content  string
	}{
		{"single", "single", "safe.js", "module.exports = 'safe single';\n"},
		{"zipped", "zip", "safe.zip", zipBytes.String()},
	}
	for _, tc := range cases {
		body, contentType := localLibraryMultipart(t, map[string]string{"kind": tc.kind}, map[string]struct{ filename, body string }{
			"file": {tc.filename, tc.content},
		})
		req := httptest.NewRequest(http.MethodPut, "/api/libraries/local/"+tc.alias, body)
		req.Header.Set("Content-Type", contentType)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s upload = %d %s", tc.kind, rec.Code, rec.Body.String())
		}
	}
	listed, err := svc.List()
	if err != nil || len(listed) != 2 {
		t.Fatalf("libraries after single and ZIP uploads = %+v, %v", listed, err)
	}
}

func TestLocalLibraryHandlerCapsMultipartRequestBody(t *testing.T) {
	h, svc, dataDir := localLibraryHandlerFixture(t)
	router := localLibraryTestRouter(h)
	body, contentType := localLibraryMultipart(t, map[string]string{"kind": strings.Repeat("x", 34<<20)}, nil)
	req := httptest.NewRequest(http.MethodPut, "/api/libraries/local/sample", body)
	req.Header.Set("Content-Type", contentType)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized request status = %d, want 413; body=%s", rec.Code, rec.Body.String())
	}
	if listed, err := svc.List(); err != nil || len(listed) != 0 {
		t.Fatalf("oversized request changed libraries: %+v, %v", listed, err)
	}
	if _, err := os.Stat(filepath.Join(dataDir, "lib")); !os.IsNotExist(err) {
		t.Fatalf("oversized request changed managed library state: %v", err)
	}
}

func TestLocalLibraryHandlerRejectsDuplicatePathsAndExcessFiles(t *testing.T) {
	h, svc, dataDir := localLibraryHandlerFixture(t)
	router := localLibraryTestRouter(h)
	for _, tc := range []struct {
		name     string
		maxFiles bool
	}{
		{"duplicate path", false},
		{"excess files", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var body bytes.Buffer
			writer := multipart.NewWriter(&body)
			if err := writer.WriteField("kind", "directory"); err != nil {
				t.Fatal(err)
			}
			count := 2
			if tc.maxFiles {
				count = 257
			}
			for i := 0; i < count; i++ {
				name := "file:index.js"
				if tc.maxFiles {
					name = fmt.Sprintf("file:src/file-%03d.js", i)
				}
				part, err := writer.CreateFormFile(name, "safe.js")
				if err != nil {
					t.Fatal(err)
				}
				if !tc.maxFiles || i == 0 {
					if _, err := part.Write([]byte("module.exports = 1;\\n")); err != nil {
						t.Fatal(err)
					}
				}
			}
			if err := writer.Close(); err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequest(http.MethodPut, "/api/libraries/local/sample", &body)
			req.Header.Set("Content-Type", writer.FormDataContentType())
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			wantStatus := http.StatusBadRequest
			if tc.maxFiles {
				wantStatus = http.StatusRequestEntityTooLarge
			}
			if rec.Code != wantStatus {
				t.Fatalf("status = %d, want %d; body=%s", rec.Code, wantStatus, rec.Body.String())
			}
			listed, err := svc.List()
			if err != nil || len(listed) != 0 {
				t.Fatalf("rejected upload changed library list: %+v, %v", listed, err)
			}
			if _, err := os.Stat(filepath.Join(dataDir, "lib")); !os.IsNotExist(err) {
				t.Fatalf("rejected upload changed managed library state: %v", err)
			}
		})
	}
}

func TestLocalLibraryHandlerRejectsUploadWithoutManagedWrites(t *testing.T) {
	h, svc, dataDir := localLibraryHandlerFixture(t)
	router := localLibraryTestRouter(h)
	bad := []struct {
		name   string
		fields map[string]string
		files  map[string]struct{ filename, body string }
	}{
		{"unknown kind", map[string]string{"kind": "other"}, map[string]struct{ filename, body string }{"file": {"x.js", "module.exports = 1;"}}},
		{"directory traversal", map[string]string{"kind": "directory"}, map[string]struct{ filename, body string }{"file:../index.js": {"x.js", "module.exports = 1;"}}},
		{"invalid syntax", map[string]string{"kind": "single"}, map[string]struct{ filename, body string }{"file": {"x.js", "const = ;"}}},
	}
	for _, tc := range bad {
		t.Run(tc.name, func(t *testing.T) {
			beforeSettings, err := os.ReadFile(filepath.Join(dataDir, "settings.js")) // #nosec G304 -- t.TempDir() path
			if err != nil {
				t.Fatal(err)
			}
			beforeList, err := svc.List()
			if err != nil {
				t.Fatal(err)
			}
			body, contentType := localLibraryMultipart(t, tc.fields, tc.files)
			req := httptest.NewRequest(http.MethodPut, "/api/libraries/local/sample", body)
			req.Header.Set("Content-Type", contentType)
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400; body=%s", rec.Code, rec.Body.String())
			}
			var envelope struct {
				Error struct {
					Message string `json:"message"`
				} `json:"error"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil || envelope.Error.Message == "" {
				t.Fatalf("missing safe error envelope: err=%v body=%s", err, rec.Body.String())
			}
			if strings.Contains(envelope.Error.Message, "const = ;") || strings.Contains(envelope.Error.Message, dataDir) {
				t.Fatalf("validation response exposed source or host details: %q", envelope.Error.Message)
			}
			afterSettings, err := os.ReadFile(filepath.Join(dataDir, "settings.js")) // #nosec G304 -- t.TempDir() path
			if err != nil || !bytes.Equal(beforeSettings, afterSettings) {
				t.Fatalf("rejected upload changed settings: %v", err)
			}
			afterList, err := svc.List()
			if err != nil || len(afterList) != len(beforeList) {
				t.Fatalf("rejected upload changed library list: %+v, %v", afterList, err)
			}
			if _, err := os.Stat(filepath.Join(dataDir, "lib")); !os.IsNotExist(err) {
				t.Fatalf("rejected upload changed managed library state: %v", err)
			}
		})
	}
}
