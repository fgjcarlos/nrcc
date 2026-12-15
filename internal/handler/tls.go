package handler

import (
	"errors"
	"io"
	"net/http"

	"github.com/fgjcarlos/nrcc/internal/audit"
	"github.com/fgjcarlos/nrcc/internal/model"
	"github.com/fgjcarlos/nrcc/internal/service"
	"github.com/go-chi/chi/v5"
)

// tlsRequestOverhead is the multipart framing allowed on top of the file cap.
const tlsRequestOverhead = 16 << 10

// TLSHandler receives the TLS key, certificate and CA bundle that the
// configuration form points Node-RED at.
type TLSHandler struct {
	svc   *service.ConfigService
	audit *audit.Service
}

func NewTLSHandler(svc *service.ConfigService) *TLSHandler { return &TLSHandler{svc: svc} }

// SetAuditService injects the audit logger.
func (h *TLSHandler) SetAuditService(a *audit.Service) { h.audit = a }

// PostUpload stores one TLS file and returns the path Node-RED must use.
// POST /api/config/tls/{kind}   (kind: key | cert | ca, multipart field "file")
func (h *TLSHandler) PostUpload(w http.ResponseWriter, r *http.Request) {
	kind := chi.URLParam(r, "kind")
	r.Body = http.MaxBytesReader(w, r.Body, service.MaxTLSFileBytes+tlsRequestOverhead)
	// The 1 MiB in-memory budget is far above the cap, so the key is never
	// spooled to a temp file.
	// #nosec G120 -- the body is bounded by http.MaxBytesReader above.
	if err := r.ParseMultipartForm(1 << 20); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			model.RespondError(w, http.StatusRequestEntityTooLarge, "BODY_TOO_LARGE", "TLS file is too large")
			return
		}
		model.RespondError(w, http.StatusBadRequest, "INVALID_REQUEST", "Failed to parse form")
		return
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		model.RespondError(w, http.StatusBadRequest, "INVALID_REQUEST", "No file provided")
		return
	}
	defer func() { _ = file.Close() }()

	data, err := io.ReadAll(io.LimitReader(file, service.MaxTLSFileBytes+1))
	if err != nil {
		model.RespondError(w, http.StatusBadRequest, "INVALID_REQUEST", "Failed to read file")
		return
	}
	if len(data) > service.MaxTLSFileBytes {
		model.RespondError(w, http.StatusRequestEntityTooLarge, "BODY_TOO_LARGE", "TLS file is too large")
		return
	}

	path, err := h.svc.StoreTLSFile(kind, data)
	switch {
	case errors.Is(err, service.ErrTLSUnknownKind):
		model.RespondError(w, http.StatusBadRequest, "INVALID_REQUEST", "Unknown TLS file kind")
		return
	case errors.Is(err, service.ErrTLSInvalidPEM):
		model.RespondError(w, http.StatusBadRequest, "INVALID_PEM", err.Error())
		return
	case errors.Is(err, service.ErrTLSPairMismatch):
		model.RespondError(w, http.StatusBadRequest, "TLS_PAIR_MISMATCH", err.Error())
		return
	case errors.Is(err, service.ErrTLSDirUnsafe):
		model.RespondError(w, http.StatusConflict, "TLS_DIR_UNSAFE", err.Error())
		return
	case errors.Is(err, service.ErrTLSPathUnmappable):
		model.RespondError(w, http.StatusConflict, "TLS_PATH_UNMAPPABLE", err.Error())
		return
	case err != nil:
		model.RespondError(w, http.StatusInternalServerError, "UPLOAD_ERROR", "Unable to store the TLS file")
		return
	}

	if h.audit != nil {
		h.audit.Log(r, "", "TLS_UPLOAD", kind, "ok", nil)
	}
	model.RespondJSON(w, http.StatusCreated, map[string]string{"kind": kind, "path": path})
}
