package handler

import (
	"context"
	"net/http"

	"github.com/fgjcarlos/nrcc/internal/audit"
	"github.com/fgjcarlos/nrcc/internal/middleware"
	"github.com/fgjcarlos/nrcc/internal/model"
	"github.com/fgjcarlos/nrcc/internal/service"
	"github.com/go-chi/chi/v5"
)

// FlowHandler handles flow endpoints
type FlowHandler struct {
	svc            *service.FlowService
	versionSvc     *service.FlowVersionService
	processManager *service.ProcessManager
	audit          *audit.Service
	dataDir        string
}

// NewFlowHandler creates a new flow handler
func NewFlowHandler(svc *service.FlowService) *FlowHandler {
	return &FlowHandler{svc: svc}
}

// SetVersionService injects the flow version service.
func (h *FlowHandler) SetVersionService(vs *service.FlowVersionService) { h.versionSvc = vs }

// SetProcessManager lets version reverts quiesce Node-RED before replacing
// flows.json and start it again so the reverted flow is actually active.
func (h *FlowHandler) SetProcessManager(pm *service.ProcessManager) { h.processManager = pm }

// SetDataDir lets version reverts refuse while a failed restore rollback is
// pending in dir (#1128).
func (h *FlowHandler) SetDataDir(dir string) { h.dataDir = dir }

// SetAuditService injects the audit logger.
func (h *FlowHandler) SetAuditService(a *audit.Service) { h.audit = a }

// GetFlows lists all flows
// GET /api/flows
func (h *FlowHandler) GetFlows(w http.ResponseWriter, r *http.Request) {
	flows, err := h.svc.GetFlows()
	if err != nil {
		model.RespondError(w, http.StatusInternalServerError, "FLOW_ERROR", err.Error())
		return
	}

	model.RespondJSON(w, http.StatusOK, flows)
}

// GetFlow gets a single flow by ID
// GET /api/flows/{id}
func (h *FlowHandler) GetFlow(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")

	flow, err := h.svc.GetFlow(id)
	if err != nil {
		model.RespondError(w, http.StatusNotFound, "FLOW_NOT_FOUND", "Flow not found")
		return
	}

	model.RespondJSON(w, http.StatusOK, flow)
}

// GetFlowMetrics returns structural metrics for a single flow tab.
// GET /api/flows/{id}/metrics
func (h *FlowHandler) GetFlowMetrics(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	metrics, err := h.svc.GetFlowMetrics(id)
	if err != nil {
		model.RespondError(w, http.StatusNotFound, "FLOW_NOT_FOUND", "Flow not found")
		return
	}
	model.RespondJSON(w, http.StatusOK, metrics)
}

// ExportFlows exports all flows
// GET /api/flows/export
func (h *FlowHandler) ExportFlows(w http.ResponseWriter, r *http.Request) {
	flowsData, err := h.svc.ExportFlows()
	if err != nil {
		model.RespondError(w, http.StatusInternalServerError, "FLOW_ERROR", err.Error())
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Disposition", "attachment; filename=\"flows.json\"")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(flowsData)
}

// GetVersions lists flow versions
// GET /api/flows/versions
func (h *FlowHandler) GetVersions(w http.ResponseWriter, r *http.Request) {
	if h.versionSvc == nil {
		model.RespondJSON(w, http.StatusOK, []interface{}{})
		return
	}

	versions, err := h.versionSvc.ListVersions()
	if err != nil {
		model.RespondError(w, http.StatusInternalServerError, "VERSION_ERROR", err.Error())
		return
	}

	model.RespondJSON(w, http.StatusOK, versions)
}

// GetVersionDiff computes diff between two flow versions
// GET /api/flows/versions/{from}/diff/{to}
func (h *FlowHandler) GetVersionDiff(w http.ResponseWriter, r *http.Request) {
	if h.versionSvc == nil {
		model.RespondError(w, http.StatusServiceUnavailable, "VERSION_ERROR", "Versioning not available")
		return
	}

	fromID := chi.URLParam(r, "from")
	toID := chi.URLParam(r, "to")

	diff, err := h.versionSvc.DiffVersions(fromID, toID)
	if err != nil {
		model.RespondError(w, http.StatusNotFound, "VERSION_ERROR", err.Error())
		return
	}

	model.RespondJSON(w, http.StatusOK, diff)
}

// PostRevert reverts flows to a specific version
// POST /api/flows/versions/{id}/revert
func (h *FlowHandler) PostRevert(w http.ResponseWriter, r *http.Request) {
	if h.versionSvc == nil {
		model.RespondError(w, http.StatusServiceUnavailable, "VERSION_ERROR", "Versioning not available")
		return
	}

	if err := service.RestorePending(h.dataDir); err != nil {
		model.RespondError(w, http.StatusConflict, "RESTORE_PENDING", err.Error())
		return
	}
	versionID := chi.URLParam(r, "id")
	wasRunning := h.processManager != nil && h.processManager.Status().Status == "running"
	if wasRunning {
		if err := h.processManager.Stop(context.WithoutCancel(r.Context())); err != nil {
			model.RespondError(w, http.StatusInternalServerError, "RUNTIME_QUIESCE_ERROR", "Failed to stop Node-RED before reverting flows: "+err.Error())
			return
		}
	}
	restartAfterFailure := func() {
		if wasRunning {
			_ = h.processManager.Start()
		}
	}

	if err := h.versionSvc.CaptureNow(); err != nil {
		restartAfterFailure()
		model.RespondError(w, http.StatusInternalServerError, "VERSION_ERROR", "Failed to snapshot current state")
		return
	}

	if err := h.versionSvc.Revert(versionID); err != nil {
		restartAfterFailure()
		model.RespondError(w, http.StatusInternalServerError, "VERSION_ERROR", err.Error())
		return
	}
	if wasRunning {
		if err := h.processManager.Start(); err != nil {
			model.RespondError(w, http.StatusInternalServerError, "FLOW_REVERTED_RESTART_FAILED", "Flows were reverted, but Node-RED could not restart: "+err.Error())
			return
		}
	}

	actor := ""
	if claims := middleware.ClaimsFromContext(r); claims != nil {
		actor = claims.Username
	}
	h.audit.Log(r, actor, "FLOW_REVERT", versionID, "ok", nil)

	model.RespondJSON(w, http.StatusOK, map[string]interface{}{
		"message":   "Flows reverted",
		"versionId": versionID,
	})
}

// PostSnapshot captures a manual flow snapshot
// POST /api/flows/versions
func (h *FlowHandler) PostSnapshot(w http.ResponseWriter, r *http.Request) {
	if h.versionSvc == nil {
		model.RespondError(w, http.StatusServiceUnavailable, "VERSION_ERROR", "Versioning not available")
		return
	}

	if err := h.versionSvc.CaptureNow(); err != nil {
		model.RespondError(w, http.StatusInternalServerError, "VERSION_ERROR", err.Error())
		return
	}

	model.RespondJSON(w, http.StatusCreated, map[string]string{"message": "Snapshot captured"})
}
