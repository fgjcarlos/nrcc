package handler

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"sync"

	"github.com/fgjcarlos/nrcc/internal/audit"
	"github.com/fgjcarlos/nrcc/internal/middleware"
	"github.com/fgjcarlos/nrcc/internal/model"
	"github.com/fgjcarlos/nrcc/internal/service"
	"github.com/go-chi/chi/v5"
)

// EnvHandler handles environment variable endpoints
type EnvHandler struct {
	svc     *service.EnvService
	pm      *service.ProcessManager
	audit   *audit.Service
	dataDir string
	mu      sync.Mutex
	managed bool
	ready   func(context.Context) error
}

// NewEnvHandler creates a new environment handler
func NewEnvHandler(svc *service.EnvService, dataDir string) *EnvHandler {
	return &EnvHandler{
		svc:     svc,
		dataDir: dataDir,
		managed: true,
	}
}

// SetManagedRuntime declares whether NRCC owns the Node-RED process lifecycle.
func (h *EnvHandler) SetManagedRuntime(enabled bool) { h.managed = enabled }

// SetProcessManager wires the ProcessManager that reports whether Node-RED
// runs, whether env changes are pending, and restarts it on apply.
func (h *EnvHandler) SetProcessManager(pm *service.ProcessManager) { h.pm = pm }

// SetReadinessProbe wires the check that Node-RED answers again after an apply.
func (h *EnvHandler) SetReadinessProbe(ready func(context.Context) error) { h.ready = ready }

// SetAuditService injects the audit logger.
func (h *EnvHandler) SetAuditService(a *audit.Service) { h.audit = a }

// GetEnv lists all environment variables
// GET /api/env
func (h *EnvHandler) GetEnv(w http.ResponseWriter, r *http.Request) {
	envVars, err := h.svc.List()
	if err != nil {
		model.RespondError(w, http.StatusInternalServerError, "ENV_ERROR", err.Error())
		return
	}

	// Mask plain values for non-admins, as GET /api/config does.
	// Missing claims fail closed. Encrypted values are already blank.
	if claims := middleware.ClaimsFromContext(r); claims == nil || claims.Role != model.RoleAdmin {
		for i := range envVars {
			if !envVars[i].Encrypted {
				envVars[i].Value = "********"
			}
		}
	}

	model.RespondJSON(w, http.StatusOK, envVars)
}

// PostEnv stages an environment variable in NRCC's store; it never restarts Node-RED
// POST /api/env
func (h *EnvHandler) PostEnv(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Key         string `json:"key"`
		Value       string `json:"value"`
		Type        string `json:"type,omitempty"`
		Description string `json:"description,omitempty"`
		Encrypted   bool   `json:"encrypted,omitempty"`
	}

	if !DecodeJSON(w, r, &req) {
		return
	}

	if err := service.ValidateEnvKey(req.Key); err != nil {
		model.RespondError(w, http.StatusBadRequest, "INVALID_REQUEST", err.Error())
		return
	}

	// Default type to "string" if not provided
	if req.Type == "" {
		req.Type = "string"
	}

	// Phase 2.2: Validate value for the given type
	if err := service.ValidateValue(req.Value, req.Type); err != nil {
		model.RespondError(w, http.StatusBadRequest, "INVALID_VALUE", err.Error())
		return
	}

	// Phase 2.2: Normalize value to canonical form
	normalizedValue, err := service.NormalizeValue(req.Value, req.Type)
	if err != nil {
		model.RespondError(w, http.StatusBadRequest, "INVALID_VALUE", err.Error())
		return
	}

	// Derive Encrypted flag from type (secret → encrypted=true)
	encrypted := (req.Type == "secret")

	pending, err := h.stage(func() error {
		return h.svc.Set(req.Key, normalizedValue, req.Type, req.Description, encrypted)
	})
	if err != nil {
		// NRCC_ENCRYPTION_KEY is a server-side misconfiguration.
		// 503 signals "service unavailable due to configuration" and
		// the explicit code lets the UI surface the actionable hint
		// instead of a generic ENV_ERROR toast.
		if errors.Is(err, service.ErrEncryptionKeyRequired) {
			model.RespondError(w, http.StatusServiceUnavailable, "ENCRYPTION_KEY_REQUIRED", err.Error())
			return
		}
		model.RespondError(w, http.StatusInternalServerError, "ENV_ERROR", err.Error())
		return
	}

	h.audit.Log(r, "", "ENV_SET", req.Key, "ok", map[string]string{"type": req.Type})
	model.RespondJSON(w, http.StatusOK, map[string]interface{}{
		"message":        "Environment variable set",
		"restarted":      false,
		"pendingRestart": pending,
	})
}

// DeleteEnv stages the removal of an environment variable; it never restarts Node-RED
// DELETE /api/env/{key}
func (h *EnvHandler) DeleteEnv(w http.ResponseWriter, r *http.Request) {
	key := chi.URLParam(r, "key")

	pending, err := h.stage(func() error { return h.svc.Delete(key) })
	if err != nil {
		model.RespondError(w, http.StatusInternalServerError, "ENV_ERROR", err.Error())
		return
	}

	h.audit.Log(r, "", "ENV_DELETE", key, "ok", nil)
	model.RespondJSON(w, http.StatusOK, map[string]interface{}{
		"message":        "Environment variable deleted",
		"restarted":      false,
		"pendingRestart": pending,
	})
}

// nodeRedRunning reports whether the managed Node-RED process is up.
func (h *EnvHandler) nodeRedRunning() bool {
	return h.managed && h.pm != nil && h.pm.Status().Status == "running"
}

// runtimeState is "unmanaged" when NRCC does not own the Node-RED process.
func (h *EnvHandler) runtimeState() string {
	switch {
	case !h.managed || h.pm == nil:
		return "unmanaged"
	case h.nodeRedRunning():
		return "running"
	}
	return "stopped"
}

func (h *EnvHandler) pendingRestart() bool {
	return h.runtimeState() == "running" && h.pm.EnvRestartPending()
}

// stage commits an environment change to NRCC's store (or the dotenv file)
// without touching the Node-RED process: it never stops, starts or restarts
// it, and never writes flows.json while it runs. While Node-RED is stopped the
// env mirror is reconciled right away; otherwise the next launch does it. The
// result reports whether a restart is needed to deliver the change.
func (h *EnvHandler) stage(change func() error) (bool, error) {
	h.mu.Lock()
	defer h.mu.Unlock()

	if !h.managed {
		return false, fmt.Errorf("cannot synchronize environment variables when Node-RED management is disabled")
	}
	if err := change(); err != nil {
		return false, err
	}
	h.reconcileIfStopped()
	return h.pendingRestart(), nil
}

// reconcileIfStopped refreshes the flows.json env mirror while Node-RED is
// stopped. The store is already committed and every launch reconciles again,
// so a failure is logged instead of failing the request.
func (h *EnvHandler) reconcileIfStopped() {
	if h.runtimeState() != "stopped" {
		return
	}
	if err := h.svc.ReconcileMirror(); err != nil {
		log.Printf("env: cannot reconcile the Node-RED env mirror: %v", err)
	}
}

// GetEffectiveEnv lists every variable Node-RED receives with its source and
// the layers it shadows. Read-only: no writes and no process spawns.
// GET /api/env/effective
func (h *EnvHandler) GetEffectiveEnv(w http.ResponseWriter, r *http.Request) {
	claims := middleware.ClaimsFromContext(r)
	effective, err := h.svc.Effective(claims != nil && claims.Role == model.RoleAdmin)
	if err != nil {
		model.RespondError(w, http.StatusInternalServerError, "ENV_ERROR", err.Error())
		return
	}
	model.RespondJSON(w, http.StatusOK, map[string]interface{}{
		"variables":      effective.Variables,
		"unmanaged":      effective.Unmanaged,
		"pendingRestart": h.pendingRestart(),
		"runtime":        h.runtimeState(),
	})
}

// ApplyEnv delivers staged changes: one Node-RED restart when it runs (the
// launch reconciles the env mirror), or an immediate reconcile when stopped. An
// environment Node-RED does not start with is rolled back.
// POST /api/env/apply
func (h *EnvHandler) ApplyEnv(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	defer h.mu.Unlock()

	if h.runtimeState() == "unmanaged" {
		model.RespondError(w, http.StatusServiceUnavailable, "NODE_RED_SYNC_UNAVAILABLE", "Node-RED environment synchronization is unavailable for externally managed runtimes")
		return
	}
	restarted := false
	err := h.svc.WithDataDirLock(func() error {
		if h.nodeRedRunning() {
			restarted = true
			// A closed browser tab must not interrupt a rollback.
			return h.svc.ApplyToRuntime(context.WithoutCancel(r.Context()), h.pm, h.ready)
		}
		return h.svc.ReconcileMirror()
	})
	if errors.Is(err, service.ErrDataDirBusy) {
		model.RespondError(w, http.StatusConflict, "APPLY_IN_FLIGHT", err.Error())
		return
	}
	if errors.Is(err, service.ErrRestorePending) {
		model.RespondError(w, http.StatusConflict, "RESTORE_PENDING", err.Error())
		return
	}
	if errors.Is(err, service.ErrEnvRolledBack) {
		h.audit.Log(r, "", "ENV_APPLY", "", "rolled_back", map[string]string{"error": err.Error()})
		model.RespondError(w, http.StatusUnprocessableEntity, "ENV_APPLY_ROLLED_BACK", err.Error())
		return
	}
	if err != nil {
		h.audit.Log(r, "", "ENV_APPLY", "", "error", map[string]string{"error": err.Error()})
		model.RespondError(w, http.StatusInternalServerError, "ENV_ERROR", err.Error())
		return
	}

	h.audit.Log(r, "", "ENV_APPLY", "", "ok", map[string]string{"restarted": fmt.Sprintf("%t", restarted)})
	message := "Environment applied"
	if restarted {
		message = "Environment applied; Node-RED restarted"
	}
	model.RespondJSON(w, http.StatusOK, map[string]interface{}{
		"message":        message,
		"restarted":      restarted,
		"pendingRestart": false,
	})
}

// BulkEnv validates and imports a Dokploy-style payload.
// POST /api/env/bulk  body: { content: "K=V\nK=V#type", commit: false }
// commit=false returns a dry-run report (200). commit=true applies the
// payload and returns the same report on success. Validation errors
// always return 400 with the report so the UI can highlight each line.
func (h *EnvHandler) BulkEnv(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Content string `json:"content"`
		Commit  bool   `json:"commit"`
	}
	if !DecodeJSON(w, r, &req) {
		return
	}

	limits, err := service.BulkLimitsFromEnv()
	if err != nil {
		model.RespondJSON(w, http.StatusBadRequest, service.BulkEnvResult{
			Issues:  []service.BulkEnvIssue{{Reason: err.Error()}},
			Valid:   false,
			Summary: "invalid bulk import limits",
		})
		return
	}
	parsed, err := service.ParseBulkEnvWithLimits(req.Content, limits)
	if err != nil {
		model.RespondJSON(w, http.StatusBadRequest, service.BulkEnvResult{
			Issues:  []service.BulkEnvIssue{{Reason: err.Error()}},
			Valid:   false,
			Summary: "invalid bulk import limits",
		})
		return
	}
	if !parsed.Valid {
		model.RespondJSON(w, http.StatusBadRequest, parsed)
		return
	}
	if !req.Commit {
		model.RespondJSON(w, http.StatusOK, parsed)
		return
	}

	// Pass nil so ApplyBulkEnv commits the whole payload directly; staging
	// never restarts Node-RED. See ApplyBulkEnv doc.
	pending, err := h.stage(func() error {
		_, applyErr := h.svc.ApplyBulkEnv(parsed, nil)
		return applyErr
	})
	if err != nil {
		// Same fail-closed path as PostEnv — a secret line in a bulk
		// payload would otherwise land in config.json as plaintext.
		if errors.Is(err, service.ErrEncryptionKeyRequired) {
			model.RespondError(w, http.StatusServiceUnavailable, "ENCRYPTION_KEY_REQUIRED", err.Error())
			return
		}
		model.RespondError(w, http.StatusInternalServerError, "BULK_IMPORT_FAILED", err.Error())
		return
	}
	h.audit.Log(r, "", "ENV_BULK_IMPORT", "", "ok", map[string]string{"lines": fmt.Sprintf("%d", len(parsed.Lines))})
	model.RespondJSON(w, http.StatusOK, stagedResult{parsed, false, pending})
}

// stagedResult adds the staging outcome to a bulk or import commit report.
type stagedResult struct {
	service.BulkEnvResult
	Restarted      bool `json:"restarted"`
	PendingRestart bool `json:"pendingRestart"`
}

// ImportFromNodeRedEnv mirrors Node-RED 5 global-config env entries back
// into NRCC. commit=false runs a dry run; commit=true stages every new key in
// NRCC's store (adopt) without restarting Node-RED.
// POST /api/env/import-from-node-red  body: { commit: false }
func (h *EnvHandler) ImportFromNodeRedEnv(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Commit bool `json:"commit"`
	}
	if !DecodeJSONOptional(w, r, &req) {
		return
	}
	if !h.managed {
		model.RespondError(w, http.StatusServiceUnavailable, "NODE_RED_SYNC_UNAVAILABLE", "Node-RED environment synchronization is unavailable for externally managed runtimes")
		return
	}

	var result service.BulkEnvResult
	var pending bool
	var err error
	if req.Commit {
		pending, err = h.stage(func() error {
			var importErr error
			result, importErr = h.svc.ImportFromNodeRed(true, nil)
			return importErr
		})
	} else {
		result, err = h.svc.ImportFromNodeRed(false, nil)
	}
	if err != nil {
		model.RespondError(w, http.StatusInternalServerError, "IMPORT_FAILED", err.Error())
		return
	}
	h.audit.Log(r, "", "ENV_IMPORT_FROM_NODE_RED", "", "ok", map[string]string{"lines": fmt.Sprintf("%d", len(result.Lines))})
	if !req.Commit {
		model.RespondJSON(w, http.StatusOK, result)
		return
	}
	model.RespondJSON(w, http.StatusOK, stagedResult{result, false, pending})
}

// GetDotenv returns the content of data/.env
// GET /api/env/dotenv
func (h *EnvHandler) GetDotenv(w http.ResponseWriter, r *http.Request) {
	content, err := service.ReadDotenv(h.dataDir)
	if err != nil {
		model.RespondError(w, http.StatusInternalServerError, "DOTENV_ERROR", err.Error())
		return
	}

	model.RespondJSON(w, http.StatusOK, map[string]string{
		"content": content,
	})
}

// PutDotenv saves the .env file content
// PUT /api/env/dotenv
func (h *EnvHandler) PutDotenv(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Content string `json:"content"`
	}

	if !DecodeJSON(w, r, &req) {
		return
	}

	// Same lock as the other mutations, but writing .env never needs NRCC to
	// own the Node-RED process.
	h.mu.Lock()
	err := service.WriteDotenv(h.dataDir, req.Content)
	var pending bool
	if err == nil {
		h.reconcileIfStopped()
		pending = h.pendingRestart()
	}
	h.mu.Unlock()
	if err != nil {
		model.RespondError(w, http.StatusInternalServerError, "DOTENV_ERROR", err.Error())
		return
	}

	h.audit.Log(r, "", "DOTENV_UPDATE", "", "ok", nil)
	model.RespondJSON(w, http.StatusOK, map[string]interface{}{
		"message":        ".env file saved",
		"restarted":      false,
		"pendingRestart": pending,
	})
}
