package handler

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/fgjcarlos/nrcc/internal/model"
	"github.com/fgjcarlos/nrcc/internal/service"
)

const resticRequestTimeout = 30 * time.Second

type resticLifecycleResponse struct {
	Success  bool   `json:"success"`
	Provider string `json:"provider"`
}

// GetResticConfig returns the redacted admin view of the persisted configuration.
func (h *BackupHandler) GetResticConfig(w http.ResponseWriter, r *http.Request) {
	config, err := h.svc.ResticConfig()
	if err != nil {
		model.RespondError(w, http.StatusInternalServerError, "RESTIC_CONFIG_ERROR", "Unable to read Restic configuration")
		return
	}
	model.RespondJSON(w, http.StatusOK, config)
}

// PutResticConfig accepts the write-only credential shape and returns only its safe view.
func (h *BackupHandler) PutResticConfig(w http.ResponseWriter, r *http.Request) {
	var input model.ResticConfigInput
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		respondResticInvalidBody(w, err)
		return
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		respondResticInvalidBody(w, err)
		return
	}
	view, err := h.svc.ConfigureRestic(input)
	if err != nil {
		if errors.Is(err, service.ErrResticEncryptionKeyRequired) {
			model.RespondError(w, http.StatusServiceUnavailable, "RESTIC_ENCRYPTION_KEY_REQUIRED", "Restic credentials cannot be stored without NRCC_ENCRYPTION_KEY")
			return
		}
		model.RespondError(w, http.StatusBadRequest, "INVALID_RESTIC_CONFIG", "Restic configuration was rejected")
		return
	}
	model.RespondJSON(w, http.StatusOK, view)
}

func respondResticInvalidBody(w http.ResponseWriter, err error) {
	var maxBytesErr *http.MaxBytesError
	if err != nil && errors.As(err, &maxBytesErr) {
		model.RespondError(w, http.StatusRequestEntityTooLarge, "BODY_TOO_LARGE", "Request body too large")
		return
	}
	model.RespondError(w, http.StatusBadRequest, "INVALID_REQUEST", "Invalid request body")
}

// PutResticRetention updates the opt-in retention policy without touching repository credentials.
func (h *BackupHandler) PutResticRetention(w http.ResponseWriter, r *http.Request) {
	var policy model.ResticRetentionPolicy
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&policy); err != nil {
		respondResticInvalidBody(w, err)
		return
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		respondResticInvalidBody(w, err)
		return
	}
	if err := h.svc.ConfigureResticRetention(policy); err != nil {
		model.RespondError(w, http.StatusBadRequest, "INVALID_RESTIC_RETENTION", "Restic retention policy was rejected")
		return
	}
	model.RespondJSON(w, http.StatusOK, policy)
}

// GetResticStatus returns persisted run outcome and live tagged repository statistics.
func (h *BackupHandler) GetResticStatus(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), resticRequestTimeout)
	defer cancel()
	status, err := h.svc.ResticStatus(ctx)
	if err != nil {
		model.RespondError(w, http.StatusBadGateway, "RESTIC_STATUS_FAILED", "Unable to read Restic repository status")
		return
	}
	model.RespondJSON(w, http.StatusOK, status)
}

// InitializeRestic explicitly initializes the configured repository.
func (h *BackupHandler) InitializeRestic(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), resticRequestTimeout)
	defer cancel()
	if err := h.svc.InitializeRestic(ctx); err != nil {
		model.RespondError(w, http.StatusBadGateway, "RESTIC_INITIALIZE_FAILED", "Restic repository initialization failed")
		return
	}
	model.RespondJSON(w, http.StatusOK, resticLifecycleResponse{Success: true, Provider: "restic"})
}

// TestResticConnection verifies that Restic can read the configured repository.
func (h *BackupHandler) TestResticConnection(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), resticRequestTimeout)
	defer cancel()
	if err := h.svc.TestResticConnection(ctx); err != nil {
		model.RespondError(w, http.StatusBadGateway, "RESTIC_TEST_FAILED", "Restic repository connection failed")
		return
	}
	model.RespondJSON(w, http.StatusOK, resticLifecycleResponse{Success: true, Provider: "restic"})
}
