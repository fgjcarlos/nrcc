package handler

import (
	"errors"
	"net/http"
	"strings"

	"github.com/fgjcarlos/nrcc/internal/audit"
	"github.com/fgjcarlos/nrcc/internal/middleware"
	"github.com/fgjcarlos/nrcc/internal/model"
	"github.com/fgjcarlos/nrcc/internal/service"
)

// TailscaleHandler serves the admin-only Access / VPN endpoints (#1080).
// The auth key is write-only: no response or audit entry carries it.
type TailscaleHandler struct {
	svc   *service.TailscaleService
	audit *audit.Service
}

func NewTailscaleHandler(svc *service.TailscaleService) *TailscaleHandler {
	return &TailscaleHandler{svc: svc}
}

// SetAuditService injects the audit logger.
func (h *TailscaleHandler) SetAuditService(a *audit.Service) { h.audit = a }

// GetStatus handles GET /api/access/tailscale.
func (h *TailscaleHandler) GetStatus(w http.ResponseWriter, r *http.Request) {
	h.respondStatus(w, r)
}

// PostConnect handles POST /api/access/tailscale/connect.
func (h *TailscaleHandler) PostConnect(w http.ResponseWriter, r *http.Request) {
	var in service.TailscaleConnectInput
	if !DecodeJSON(w, r, &in) {
		return
	}
	err := h.svc.Connect(r.Context(), in)
	meta := map[string]string{"newAuthKey": boolString(strings.TrimSpace(in.AuthKey) != "")}
	// Only validated values are audited: a key pasted into the wrong field
	// must never reach the audit log.
	if err == nil {
		meta["hostname"] = strings.TrimSpace(in.Hostname)
		meta["tags"] = strings.Join(in.Tags, ",")
	}
	h.logAction(r, "TAILSCALE_CONNECT", err, meta)
	if err != nil {
		respondTailscaleError(w, err)
		return
	}
	h.respondStatus(w, r)
}

// PostDisconnect handles POST /api/access/tailscale/disconnect.
func (h *TailscaleHandler) PostDisconnect(w http.ResponseWriter, r *http.Request) {
	err := h.svc.Disconnect(r.Context())
	h.logAction(r, "TAILSCALE_DISCONNECT", err, nil)
	if err != nil {
		respondTailscaleError(w, err)
		return
	}
	h.respondStatus(w, r)
}

// PostLogout handles POST /api/access/tailscale/logout.
func (h *TailscaleHandler) PostLogout(w http.ResponseWriter, r *http.Request) {
	err := h.svc.Logout(r.Context())
	h.logAction(r, "TAILSCALE_LOGOUT", err, nil)
	if err != nil {
		respondTailscaleError(w, err)
		return
	}
	h.respondStatus(w, r)
}

func (h *TailscaleHandler) respondStatus(w http.ResponseWriter, r *http.Request) {
	st, err := h.svc.Status(r.Context())
	if err != nil {
		respondTailscaleError(w, err)
		return
	}
	model.RespondJSON(w, http.StatusOK, st)
}

func (h *TailscaleHandler) logAction(r *http.Request, action string, err error, meta map[string]string) {
	actor := ""
	if claims := middleware.ClaimsFromContext(r); claims != nil {
		actor = claims.Username
	}
	result := "ok"
	if err != nil {
		result = "failed"
	}
	h.audit.Log(r, actor, action, "tailscale", result, meta)
}

func boolString(v bool) string {
	if v {
		return "true"
	}
	return "false"
}

func respondTailscaleError(w http.ResponseWriter, err error) {
	status, code, message := http.StatusInternalServerError, "TAILSCALE_CONFIG_ERROR", "Tailscale configuration could not be read or saved"
	switch {
	case errors.Is(err, service.ErrTailscaleInvalidAuthKey):
		status, code, message = http.StatusBadRequest, "TAILSCALE_INVALID_AUTH_KEY", err.Error()
	case errors.Is(err, service.ErrTailscaleAuthKeyRequired):
		status, code, message = http.StatusBadRequest, "TAILSCALE_AUTH_KEY_REQUIRED", err.Error()
	case errors.Is(err, service.ErrTailscaleInvalidHostname):
		status, code, message = http.StatusBadRequest, "TAILSCALE_INVALID_HOSTNAME", err.Error()
	case errors.Is(err, service.ErrTailscaleInvalidTag):
		status, code, message = http.StatusBadRequest, "TAILSCALE_INVALID_TAG", err.Error()
	case errors.Is(err, service.ErrTailscaleEncryptionKeyRequired):
		status, code, message = http.StatusServiceUnavailable, "TAILSCALE_ENCRYPTION_KEY_REQUIRED", err.Error()
	case errors.Is(err, service.ErrTailscaleUnavailable):
		status, code, message = http.StatusServiceUnavailable, "TAILSCALE_UNAVAILABLE", "Tailscale sidecar is not reachable; enable the tailscale compose profile"
	case errors.Is(err, service.ErrTailscaleLocalAPI):
		// The service already redacted the auth key from this message.
		status, code, message = http.StatusBadGateway, "TAILSCALE_ERROR", err.Error()
	}
	model.RespondError(w, status, code, message)
}
