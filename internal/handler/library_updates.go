package handler

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/fgjcarlos/nrcc/internal/model"
	"github.com/fgjcarlos/nrcc/internal/service"
)

// updatesLookupTimeout bounds one registry/GitHub round for the page.
const updatesLookupTimeout = 45 * time.Second

// libraryName reads the {name} URL parameter; scoped names arrive with the
// slash percent-encoded.
func libraryName(r *http.Request) string {
	name := chi.URLParam(r, "name")
	if decoded, err := url.PathUnescape(name); err == nil {
		return decoded
	}
	return name
}

// GetLibraryUpdates compares installed packages with the npm registry.
// GET /api/libraries/updates
func (h *LibraryHandler) GetLibraryUpdates(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), updatesLookupTimeout)
	defer cancel()
	updates, err := h.svc.Updates(ctx)
	if err != nil {
		model.RespondError(w, http.StatusInternalServerError, "LIBRARY_UPDATES_ERROR", err.Error())
		return
	}
	model.RespondJSON(w, http.StatusOK, updates)
}

// GetLibraryChangelog lists the releases newer than the installed version.
// GET /api/libraries/{name}/changelog
func (h *LibraryHandler) GetLibraryChangelog(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), updatesLookupTimeout)
	defer cancel()
	changelog, err := h.svc.Changelog(ctx, libraryName(r))
	if err != nil {
		respondLibraryUpdateError(w, err, http.StatusBadGateway, "CHANGELOG_ERROR")
		return
	}
	model.RespondJSON(w, http.StatusOK, changelog)
}

// PostLibraryUpdate installs the latest release and restarts Node-RED.
// POST /api/libraries/{name}/update
func (h *LibraryHandler) PostLibraryUpdate(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(service.WithApplyHTTPRequest(r.Context(), r), installHandlerTimeout)
	defer cancel()
	version, err := h.svc.UpdateLibrary(ctx, libraryName(r))
	if h.libraryMetrics != nil {
		h.libraryMetrics.RecordLibraryOperation("update", err == nil)
	}
	if err != nil && version == "" {
		respondLibraryUpdateError(w, err, http.StatusInternalServerError, "UPDATE_ERROR")
		return
	}
	resp := map[string]any{"name": libraryName(r), "version": version}
	if err != nil {
		// Installed, but Node-RED did not restart cleanly.
		resp["warning"] = err.Error()
	}
	model.RespondJSON(w, http.StatusOK, resp)
}

func respondLibraryUpdateError(w http.ResponseWriter, err error, status int, code string) {
	switch {
	case errors.Is(err, service.ErrInvalidPackageName):
		model.RespondError(w, http.StatusBadRequest, "INVALID_PACKAGE_NAME", err.Error())
	case errors.Is(err, service.ErrLibraryNotInstalled):
		model.RespondError(w, http.StatusNotFound, "LIBRARY_NOT_INSTALLED", err.Error())
	default:
		model.RespondError(w, status, code, err.Error())
	}
}
