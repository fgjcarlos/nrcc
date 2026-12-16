package handler

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"testing"

	"github.com/go-chi/chi/v5"
)

const testPNG = "\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"

func filesRouter(h *FilesHandler) http.Handler {
	r := chi.NewRouter()
	r.Post("/api/files/upload", h.PostUpload)
	r.Delete("/api/files/{name}", h.DeleteFile)
	r.Get("/uploads/{name}", h.ServeImage)
	return r
}

func uploadFile(t *testing.T, r http.Handler, name, body string) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	part, err := mw.CreateFormFile("file", name)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = part.Write([]byte(body))
	_ = mw.Close()
	req := httptest.NewRequest(http.MethodPost, "/api/files/upload", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

// nodeRedServed lists what Node-RED's httpStatic ("uploads-public") serves.
func nodeRedServed(t *testing.T, dataDir string) []string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(dataDir, "uploads-public"))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	sort.Strings(names)
	return names
}

func TestUpload_OnlyImagesReachTheNodeREDServedDirectory(t *testing.T) {
	dir := t.TempDir()
	r := filesRouter(NewFilesHandler(dir))

	for name, body := range map[string]string{"logo.png": testPNG, "notes.txt": "secret", "poly.html": testPNG, "fake.png": "<html>"} {
		if w := uploadFile(t, r, name, body); w.Code != http.StatusCreated {
			t.Fatalf("upload %s = %d: %s", name, w.Code, w.Body.String())
		}
	}
	if got := nodeRedServed(t, dir); len(got) != 1 || got[0] != "logo.png" {
		t.Fatalf("Node-RED served dir = %v, want [logo.png]", got)
	}
	// Every upload is still kept and the image URL on NRCC keeps working.
	for _, name := range []string{"logo.png", "notes.txt", "poly.html", "fake.png"} {
		if _, err := os.Stat(filepath.Join(dir, "uploads", name)); err != nil {
			t.Fatalf("upload %s lost: %v", name, err)
		}
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/uploads/logo.png", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("GET /uploads/logo.png = %d", w.Code)
	}
}

func TestUpload_OverwritingImageWithNonImageUnpublishesIt(t *testing.T) {
	dir := t.TempDir()
	r := filesRouter(NewFilesHandler(dir))
	uploadFile(t, r, "logo.png", testPNG)
	if got := nodeRedServed(t, dir); len(got) != 1 {
		t.Fatalf("setup: served = %v", got)
	}
	if w := uploadFile(t, r, "logo.png", "now plain text"); w.Code != http.StatusCreated {
		t.Fatalf("overwrite = %d", w.Code)
	}
	if got := nodeRedServed(t, dir); len(got) != 0 {
		t.Fatalf("served after overwrite = %v, want none", got)
	}
}

func TestDelete_RemovesThePublicCopy(t *testing.T) {
	dir := t.TempDir()
	r := filesRouter(NewFilesHandler(dir))
	uploadFile(t, r, "logo.png", testPNG)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodDelete, "/api/files/logo.png", nil))
	if w.Code != http.StatusNoContent {
		t.Fatalf("delete = %d: %s", w.Code, w.Body.String())
	}
	if got := nodeRedServed(t, dir); len(got) != 0 {
		t.Fatalf("served after delete = %v", got)
	}
}
