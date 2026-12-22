package handler

import (
	"net/http"

	"github.com/fgjcarlos/nrcc/internal/model"
	"github.com/fgjcarlos/nrcc/internal/service"
)

// BootstrapHandler exposes host/bootstrap status to the UI.
type BootstrapHandler struct {
	hostSvc    *service.HostService
	launchPort func() int
}

// SetLaunchPort wires the port NRCC starts Node-RED with. It returns 0 when
// NRCC does not manage the process.
func (h *BootstrapHandler) SetLaunchPort(launchPort func() int) {
	h.launchPort = launchPort
}

// NewBootstrapHandler creates a bootstrap handler.
func NewBootstrapHandler(hostSvc *service.HostService) *BootstrapHandler {
	return &BootstrapHandler{hostSvc: hostSvc}
}

// GetStatus handles GET /api/bootstrap/status.
func (h *BootstrapHandler) GetStatus(w http.ResponseWriter, r *http.Request) {
	status := h.hostSvc.Detect()
	port := 0
	if h.launchPort != nil {
		port = h.launchPort()
	}
	status.NodeRed.Editor = service.ResolveEditorAccess(status.Settings.Path, port)
	model.RespondJSON(w, http.StatusOK, status)
}
