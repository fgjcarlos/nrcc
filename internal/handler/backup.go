package handler

import (
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/fgjcarlos/nrcc/internal/audit"
	"github.com/fgjcarlos/nrcc/internal/middleware"
	"github.com/fgjcarlos/nrcc/internal/model"
	"github.com/fgjcarlos/nrcc/internal/service"
	"github.com/go-chi/chi/v5"
)

// backupMetricsRecorder is the narrow interface for recording backup/restore metrics.
// Using an interface instead of *metrics.MetricsCollector keeps BackupHandler
// testable with simple stubs and avoids a direct dependency on the metrics package.
type backupMetricsRecorder interface {
	RecordBackupCreated(backupType string)
	RecordRestoreAttempt(success bool)
}

// BackupHandler handles backup endpoints
type BackupHandler struct {
	svc           *service.BackupService
	audit         *audit.Service
	backupMetrics backupMetricsRecorder
}

// GetBackupStatus returns runtime scheduler status.
// GET /api/backups/status
func (h *BackupHandler) GetBackupStatus(w http.ResponseWriter, r *http.Request) {
	model.RespondJSON(w, http.StatusOK, h.svc.SchedulerStatus())
}

// GetBackupObservability returns recent backup/scheduler observability details.
// GET /api/backups/observability
func (h *BackupHandler) GetBackupObservability(w http.ResponseWriter, r *http.Request) {
	observability, err := h.svc.Observability()
	if err != nil {
		model.RespondError(w, http.StatusInternalServerError, "BACKUP_ERROR", err.Error())
		return
	}

	model.RespondJSON(w, http.StatusOK, observability)
}

// NewBackupHandler creates a new backup handler
func NewBackupHandler(svc *service.BackupService) *BackupHandler {
	return &BackupHandler{svc: svc}
}

// SetAuditService injects the audit logger.
func (h *BackupHandler) SetAuditService(a *audit.Service) { h.audit = a }

// SetBackupMetrics injects the metrics recorder for backup/restore operations.
func (h *BackupHandler) SetBackupMetrics(m backupMetricsRecorder) { h.backupMetrics = m }

// GetBackups lists all backups with optional pagination, sorting, and filtering
// GET /api/backups?page=1&limit=20&sort=date|size|status&order=asc|desc
func (h *BackupHandler) GetBackups(w http.ResponseWriter, r *http.Request) {
	// Parse pagination query parameters
	page := 1
	if p := r.URL.Query().Get("page"); p != "" {
		if parsed, err := strconv.Atoi(p); err == nil && parsed > 0 {
			page = parsed
		}
	}

	limit := 20
	if l := r.URL.Query().Get("limit"); l != "" {
		if parsed, err := strconv.Atoi(l); err == nil && parsed > 0 {
			limit = parsed
		}
	}

	sort := r.URL.Query().Get("sort")
	if sort == "" {
		sort = "date"
	}

	order := r.URL.Query().Get("order")
	if order == "" {
		order = "desc"
	}

	// Call ListPaginated service method (Task 1.5: Refactor to use ListPaginated)
	opts := model.PaginationOpts{
		Page:  page,
		Limit: limit,
		Sort:  sort,
		Order: order,
	}

	result, err := h.svc.ListPaginated(opts)
	if err != nil {
		model.RespondError(w, http.StatusInternalServerError, "BACKUP_ERROR", err.Error())
		return
	}

	model.RespondJSON(w, http.StatusOK, result)
}

// PostBackup creates a new backup
// POST /api/backups
func (h *BackupHandler) PostBackup(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name string `json:"name,omitempty"`
		Type string `json:"type,omitempty"`
	}

	// Try to parse JSON body if present
	if r.ContentLength > 0 {
		if !DecodeJSONBestEffort(w, r, &req) {
			return
		}
	}

	backup, err := h.svc.CreateTyped(model.BackupType(req.Type), req.Name)
	if err != nil {
		if errors.Is(err, service.ErrRestorePending) {
			model.RespondError(w, http.StatusConflict, "RESTORE_PENDING", err.Error())
			return
		}
		model.RespondError(w, http.StatusInternalServerError, "BACKUP_ERROR", err.Error())
		return
	}

	if h.backupMetrics != nil {
		h.backupMetrics.RecordBackupCreated(string(backup.Type))
	}
	h.audit.Log(r, "", "BACKUP_CREATE", backup.ID, "ok", map[string]string{"type": req.Type})
	model.RespondJSON(w, http.StatusCreated, backup)
}

// GetBackupDetail returns metadata for a specific backup.
// GET /api/backups/{id}
func (h *BackupHandler) GetBackupDetail(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")

	manifest, err := h.svc.Detail(id)
	if err != nil {
		model.RespondError(w, http.StatusInternalServerError, "BACKUP_ERROR", err.Error())
		return
	}

	model.RespondJSON(w, http.StatusOK, manifest)
}

// DeleteBackup deletes a backup
// DELETE /api/backups/{id}
func (h *BackupHandler) DeleteBackup(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")

	err := h.svc.Delete(id)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			model.RespondError(w, http.StatusNotFound, "BACKUP_NOT_FOUND", "Backup not found")
			return
		}
		model.RespondError(w, http.StatusInternalServerError, "BACKUP_ERROR", err.Error())
		return
	}

	h.audit.Log(r, "", "BACKUP_DELETE", id, "ok", nil)
	w.WriteHeader(http.StatusNoContent)
}

// DownloadBackup downloads a backup
// GET /api/backups/{id}/download
//
// If a passphrase is supplied, the zip bytes are wrapped with AES-256-GCM
// using the operator's passphrase; the client must decrypt with the same
// passphrase to recover the original archive. Without a passphrase the
// raw zip is streamed unchanged for back-compat with existing callers.
//
// The passphrase is read only from the `X-Backup-Password` request header.
// The `?password=` query form (deprecated in #670, removed in #1126) is
// rejected with 400 rather than ignored: an ignored parameter would leave the
// passphrase empty and silently stream the unencrypted zip.
func (h *BackupHandler) DownloadBackup(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	// r.URL.Query() silently drops undecodable pairs, which would fall through
	// to the raw zip; ParseQuery reports them so a malformed query is rejected too.
	if q, err := url.ParseQuery(r.URL.RawQuery); err != nil || q.Has("password") {
		h.audit.Log(r, "", "BACKUP_DOWNLOAD_PASSWORD_QUERY_REJECTED", id, "fail", nil)
		model.RespondError(w, http.StatusBadRequest, "PASSWORD_QUERY_UNSUPPORTED",
			"The password query parameter is no longer supported; send the passphrase in the X-Backup-Password header")
		return
	}
	password := r.Header.Get("X-Backup-Password")

	// Validate before writing any headers so a malicious id never reaches the
	// Content-Disposition filename and never resolves to a path outside backups.
	if err := service.ValidateBackupID(id); err != nil {
		model.RespondError(w, http.StatusBadRequest, "INVALID_ID", "Invalid backup id")
		return
	}

	// Open and confirm the file exists BEFORE writing any headers, so a missing
	// or unreadable backup returns a clean error status instead of a truncated
	// zip served with HTTP 200.
	rc, size, err := h.svc.OpenForDownload(id)
	if err != nil {
		status := http.StatusInternalServerError
		code := "BACKUP_ERROR"
		if errors.Is(err, os.ErrNotExist) {
			status = http.StatusNotFound
			code = "BACKUP_NOT_FOUND"
		}
		model.RespondError(w, status, code, "Backup not found")
		return
	}
	defer func() { _ = rc.Close() }()

	// Raw path keeps Content-Length so a client can detect a truncated
	// stream. The encrypted path streams in 64 KiB chunks via the
	// service's EncryptStream helper; without an up-front ciphertext
	// size we drop Content-Length and rely on HTTP chunked transfer.
	if password == "" {
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Disposition", "attachment; filename=\"backup-"+id+".zip\"")
		w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
		_, _ = io.Copy(w, rc)
		return
	}

	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", "attachment; filename=\"backup-"+id+".zip.enc\"")
	w.WriteHeader(http.StatusOK)
	if err := h.svc.Download(id, w, password); err != nil {
		// Headers already sent; the client will see a truncated stream
		// under HTTP 200 — same property as the legacy path.
		return
	}
}

// RestoreBackup restores a backup
// POST /api/backups/{id}/restore
func (h *BackupHandler) RestoreBackup(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")

	preRestoreID, err := h.svc.RestoreWithSafetyBackup(id)
	if err != nil {
		if h.backupMetrics != nil {
			h.backupMetrics.RecordRestoreAttempt(false)
		}
		h.audit.Log(r, "", "BACKUP_RESTORE", id, "fail", map[string]string{"error": err.Error()})
		if errors.Is(err, service.ErrRestorePending) {
			model.RespondError(w, http.StatusConflict, "RESTORE_PENDING", err.Error())
			return
		}
		model.RespondError(w, http.StatusInternalServerError, "BACKUP_ERROR", err.Error())
		return
	}

	if h.backupMetrics != nil {
		h.backupMetrics.RecordRestoreAttempt(true)
	}
	h.audit.Log(r, "", "BACKUP_RESTORE", id, "ok", map[string]string{"pre_restore_id": preRestoreID})
	model.RespondJSON(w, http.StatusOK, map[string]interface{}{
		"success":      true,
		"message":      "Backup restored successfully",
		"preRestoreId": preRestoreID,
	})
}

// GetBackupStorage returns aggregate backup storage stats.
// GET /api/backups/storage
func (h *BackupHandler) GetBackupStorage(w http.ResponseWriter, r *http.Request) {
	storage, err := h.svc.Storage()
	if err != nil {
		model.RespondError(w, http.StatusInternalServerError, "BACKUP_ERROR", err.Error())
		return
	}

	model.RespondJSON(w, http.StatusOK, storage)
}

// GetBackupConfig gets persisted backup configuration.
// GET /api/backups/config
func (h *BackupHandler) GetBackupConfig(w http.ResponseWriter, r *http.Request) {
	config, err := h.svc.GetConfig()
	if err != nil {
		model.RespondError(w, http.StatusInternalServerError, "BACKUP_ERROR", err.Error())
		return
	}

	model.RespondJSON(w, http.StatusOK, config)
}

// PostBackupConfig saves backup configuration.
// POST /api/backups/config
func (h *BackupHandler) PostBackupConfig(w http.ResponseWriter, r *http.Request) {
	var req model.BackupConfig
	if !DecodeJSON(w, r, &req) {
		return
	}

	config, err := h.svc.SaveConfig(req)
	if err != nil {
		if errors.Is(err, service.ErrInvalidBackupConfig) {
			model.RespondError(w, http.StatusBadRequest, "INVALID_REQUEST", err.Error())
			return
		}
		model.RespondError(w, http.StatusInternalServerError, "BACKUP_ERROR", err.Error())
		return
	}

	model.RespondJSON(w, http.StatusOK, config)
}

// PostSchedulerConfig saves scheduler configuration with cron validation.
// POST /api/scheduler/config
func (h *BackupHandler) PostSchedulerConfig(w http.ResponseWriter, r *http.Request) {
	var req model.SchedulerConfigRequest
	if !DecodeJSON(w, r, &req) {
		return
	}

	// Validate cron expression
	if !service.IsValidCron(req.Cron) {
		model.RespondError(w, http.StatusBadRequest, "INVALID_CRON", "Invalid cron expression: "+req.Cron)
		return
	}

	// Update config with new cron
	config, err := h.svc.GetConfig()
	if err != nil {
		model.RespondError(w, http.StatusInternalServerError, "BACKUP_ERROR", err.Error())
		return
	}

	config.Schedule = "custom"
	config.CustomSchedule = req.Cron

	if _, err := h.svc.SaveConfig(config); err != nil {
		model.RespondError(w, http.StatusInternalServerError, "BACKUP_ERROR", err.Error())
		return
	}

	response := model.SchedulerConfigResponse{
		Cron:  req.Cron,
		Valid: true,
	}

	model.RespondJSON(w, http.StatusOK, response)
}

// GetSchedulerHistory returns paginated scheduler execution history.
// GET /api/scheduler/history?page=1&limit=10
func (h *BackupHandler) GetSchedulerHistory(w http.ResponseWriter, r *http.Request) {
	// Parse pagination query parameters
	page := 1
	if p := r.URL.Query().Get("page"); p != "" {
		if parsed, err := strconv.Atoi(p); err == nil && parsed > 0 {
			page = parsed
		}
	}

	limit := 10
	if l := r.URL.Query().Get("limit"); l != "" {
		if parsed, err := strconv.Atoi(l); err == nil && parsed > 0 && parsed <= 50 {
			limit = parsed
		}
	}

	opts := model.PaginationOpts{
		Page:  page,
		Limit: limit,
	}

	result, err := h.svc.GetSchedulerHistory(opts)
	if err != nil {
		model.RespondError(w, http.StatusInternalServerError, "BACKUP_ERROR", err.Error())
		return
	}

	model.RespondJSON(w, http.StatusOK, result)
}

// PatchStorageRetention updates retention configuration.
// PATCH /api/storage/retention
func (h *BackupHandler) PatchStorageRetention(w http.ResponseWriter, r *http.Request) {
	var req model.RetentionConfigRequest
	if !DecodeJSON(w, r, &req) {
		return
	}

	// Validate retention days
	if req.RetentionDays < 1 || req.RetentionDays > 3650 {
		model.RespondError(w, http.StatusBadRequest, "INVALID_REQUEST", "Retention days must be between 1 and 3650")
		return
	}

	// Get current config
	config, err := h.svc.GetConfig()
	if err != nil {
		model.RespondError(w, http.StatusInternalServerError, "BACKUP_ERROR", err.Error())
		return
	}

	// Update retention settings
	config.RetentionManual = req.RetentionDays
	config.RetentionAuto = req.RetentionDays
	config.RetentionPreRestore = req.RetentionDays

	if _, err := h.svc.SaveConfig(config); err != nil {
		model.RespondError(w, http.StatusInternalServerError, "BACKUP_ERROR", err.Error())
		return
	}

	response := model.RetentionConfigResponse(req)

	model.RespondJSON(w, http.StatusOK, response)
}

// GetBackupProvider returns the currently configured backup provider name.
// GET /api/backups/provider
func (h *BackupHandler) GetBackupProvider(w http.ResponseWriter, r *http.Request) {
	claims := middleware.ClaimsFromContext(r)
	if claims == nil {
		model.RespondError(w, http.StatusUnauthorized, "UNAUTHORIZED", "Authentication required")
		return
	}
	// MEDIUM-017: do not reveal to a non-admin whether a remote provider is
	// configured; the existence of "restic" can fingerprint deployments and
	// expose backup endpoints. Use *string so the JSON response carries an
	// explicit null (distinct from any future "unknown" sentinel).
	if claims.Role != model.RoleAdmin {
		model.RespondJSON(w, http.StatusOK, map[string]*string{
			"provider": nil,
		})
		return
	}

	provider := h.svc.BackupProvider()
	model.RespondJSON(w, http.StatusOK, map[string]string{
		"provider": provider.Name(),
	})
}

// ListProviderSnapshots returns the remote provider's snapshots.
// GET /api/backups/provider/snapshots
func (h *BackupHandler) ListProviderSnapshots(w http.ResponseWriter, r *http.Request) {
	provider := h.svc.BackupProvider()
	if _, ok := provider.(service.NoopProvider); ok {
		model.RespondError(w, http.StatusServiceUnavailable, "PROVIDER_DISABLED", "No remote backup provider is configured")
		return
	}
	snaps, err := provider.List(r.Context())
	if err != nil {
		model.RespondError(w, http.StatusBadGateway, "PROVIDER_ERROR", err.Error())
		return
	}
	model.RespondJSON(w, http.StatusOK, map[string]interface{}{
		"provider":  provider.Name(),
		"snapshots": snaps,
	})
}

// RestoreProviderSnapshot restores a remote NRCC archive through #1024's
// validated, safety-backed atomic restore path. The legacy destination field
// is validated when supplied, but is never used as a provider write target.
func (h *BackupHandler) RestoreProviderSnapshot(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID          string `json:"id"`
		Destination string `json:"destination"`
	}
	if !DecodeJSON(w, r, &req) {
		return
	}
	if req.ID == "" {
		model.RespondError(w, http.StatusBadRequest, "INVALID_REQUEST", "id is required")
		return
	}
	if req.Destination != "" {
		if !isSafeAbsoluteDestination(req.Destination) {
			model.RespondError(w, http.StatusBadRequest, "INVALID_REQUEST", "destination must be an absolute path with no '..' segments")
			return
		}
		root := os.Getenv("NRCC_BACKUP_ROOT")
		if root == "" {
			root = h.svc.DataDir()
		}
		if err := service.ValidateRestoreDestination(req.Destination, root); err != nil {
			model.RespondError(w, http.StatusBadRequest, "INVALID_REQUEST", err.Error())
			return
		}
	}
	provider := h.svc.BackupProvider()
	if _, ok := provider.(service.NoopProvider); ok {
		model.RespondError(w, http.StatusServiceUnavailable, "PROVIDER_DISABLED", "No remote backup provider is configured")
		return
	}
	preRestoreID, err := h.svc.RestoreProviderSnapshot(r.Context(), req.ID)
	if err != nil {
		if h.backupMetrics != nil {
			h.backupMetrics.RecordRestoreAttempt(false)
		}
		h.audit.Log(r, "", "BACKUP_RESTORE", req.ID, "fail", map[string]string{"error": err.Error()})
		if errors.Is(err, service.ErrRestorePending) {
			model.RespondError(w, http.StatusConflict, "RESTORE_PENDING", err.Error())
			return
		}
		model.RespondError(w, http.StatusBadGateway, "PROVIDER_ERROR", err.Error())
		return
	}
	if h.backupMetrics != nil {
		h.backupMetrics.RecordRestoreAttempt(true)
	}
	h.audit.Log(r, "", "BACKUP_RESTORE", req.ID, "ok", map[string]string{"pre_restore_id": preRestoreID, "provider": provider.Name()})
	model.RespondJSON(w, http.StatusOK, map[string]string{
		"provider":     provider.Name(),
		"id":           req.ID,
		"destination":  req.Destination,
		"preRestoreId": preRestoreID,
	})
}

// isSafeAbsoluteDestination returns true when dest is an absolute path
// without parent-directory traversal segments. Symlinks are not resolved
// here; the provider layer uses the path verbatim and the operator is
// trusted to point at a safe location on the host.
func isSafeAbsoluteDestination(dest string) bool {
	if dest == "" {
		return false
	}
	if !filepath.IsAbs(dest) {
		return false
	}
	cleaned := filepath.Clean(dest)
	if cleaned != dest {
		return false
	}
	for _, seg := range strings.Split(cleaned, string(filepath.Separator)) {
		if seg == ".." {
			return false
		}
	}
	return true
}

// Helper functions
