package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/fgjcarlos/nrcc/internal/model"
	"github.com/fgjcarlos/nrcc/internal/service"
)

// TestGetDefaultPackages_ReportsBootFailure pins issue #1167: the Libraries
// page reads the pinned version and the npm error of a failed boot install.
func TestGetDefaultPackages_ReportsBootFailure(t *testing.T) {
	svc := service.NewLibraryService(t.TempDir())
	svc.SetDefaultPackageResults([]service.DefaultPackageResult{{
		Name: "@fgjcarlos/node-red-tessera", Outcome: service.DefaultPackageFailed, Error: "npm error code ENOTFOUND",
	}})
	h := NewLibraryHandler(svc)

	rec := httptest.NewRecorder()
	h.GetDefaultPackages(rec, httptest.NewRequest(http.MethodGet, "/api/libraries/defaults", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
	}
	var body struct {
		Data []model.DefaultPackageInfo `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v (%s)", err, rec.Body)
	}
	if len(body.Data) != 1 {
		t.Fatalf("data = %+v, want one default package", body.Data)
	}
	got := body.Data[0]
	if got.Name != "@fgjcarlos/node-red-tessera" || got.PinnedVersion == "" || got.InstalledVersion != "" ||
		got.LastOutcome != "failed" || got.LastError != "npm error code ENOTFOUND" || got.OptedOut {
		t.Fatalf("default package = %+v", got)
	}
}
