package server

import (
	"embed"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"

	"github.com/fgjcarlos/nrcc/internal/model"
)

func TestSPAHandlerUnknownAPIRouteReturnsJSON404(t *testing.T) {
	h := SPAHandler(embed.FS{})
	req := httptest.NewRequest(http.MethodPost, "/api/does-not-exist", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status=%d want=404 body=%s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Content-Type"); got != "application/json" {
		t.Fatalf("content-type=%q want application/json", got)
	}
	var response model.ApiErrorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response.Error == nil || response.Error.Code != "API_ROUTE_NOT_FOUND" {
		t.Fatalf("response=%+v", response)
	}
}

func TestSPACacheHeaders(t *testing.T) {
	h := spaFileHandler(fstest.MapFS{
		"index.html":          {Data: []byte("<html></html>")},
		"assets/index-abc.js": {Data: []byte("console.log(1)")},
		"favicon.svg":         {Data: []byte("<svg/>")},
	})
	cases := []struct{ path, want string }{
		{"/", "no-cache"},
		{"/overview", "no-cache"},
		{"/favicon.svg", "no-cache"},
		{"/assets/index-abc.js", "public, max-age=31536000, immutable"},
	}
	for _, tc := range cases {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tc.path, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: status %d", tc.path, rec.Code)
		}
		if got := rec.Header().Get("Cache-Control"); got != tc.want {
			t.Errorf("%s: Cache-Control = %q, want %q", tc.path, got, tc.want)
		}
	}
}
