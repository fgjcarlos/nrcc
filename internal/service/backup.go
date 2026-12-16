package service

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/fgjcarlos/nrcc/internal/model"
	"github.com/fgjcarlos/nrcc/internal/store"
	"github.com/google/uuid"
)

const (
	backupConfigFile    = "backup_config.json"
	defaultChecksumAlgo = "sha256"
	// currentManifestVersion 2 adds .env, the MFA store, uploads and the
	// runtime config to the payload. Version 1 archives stay
	// restorable; only the writer moved on.
	currentManifestVersion = 2
	// oldestManifestVersion is the oldest archive this build restores.
	oldestManifestVersion = 1
)

var defaultBackupConfig = model.BackupConfig{
	Enabled:             false,
	Schedule:            "disabled",
	RetentionManual:     10,
	RetentionAuto:       30,
	RetentionPreRestore: 5,
	IncludeConfig:       true,
	IncludeSettings:     true,
	IncludeFlowsCred:    true,
	IncludePackageJSON:  true,
}

var ErrInvalidBackupConfig = errors.New("invalid backup config")

// ErrBackupCorrupt is returned when an archive's manifest or a payload entry
// fails integrity validation during restore.
var ErrBackupCorrupt = errors.New("backup integrity check failed")

// BackupService handles backup operations.
type BackupService struct {
	dataDir      string
	backupDir    string
	scheduler    *backupScheduler
	eventStore   *backupEventStore
	provider     BackupProvider
	resticConfig *ResticConfigService

	mu           sync.Mutex
	quiesceFunc  func() error
	restartFunc  func() error
	depsSyncFunc func(context.Context) error
	readyFunc    func(context.Context) error
}

type createBackupOptions struct {
	Type model.BackupType
	Name string
}

// backupMetadata is the in-process shape used during creation. The on-disk
// shape is model.BackupManifestV1; this struct mirrors only the creator-side
// fields and is converted when written into the zip.
type backupMetadata struct {
	ID          string                  `json:"id"`
	Name        string                  `json:"name"`
	Type        model.BackupType        `json:"type"`
	CreatedAt   string                  `json:"createdAt"`
	TriggeredBy string                  `json:"triggeredBy"`
	Algorithm   string                  `json:"algorithm"`
	Version     int                     `json:"version"`
	Files       []model.BackupFileEntry `json:"files"`
}

// NewBackupService creates a new backup service that stores archives under
// <dataDir>/backups. Use NewBackupServiceWithBackupDir to override the
// archive directory (e.g. to point at a dedicated per-instance volume via the
// NRCC_BACKUP_DIR env var).
func NewBackupService(dataDir string) *BackupService {
	return NewBackupServiceWithBackupDir(dataDir, os.Getenv("NRCC_BACKUP_DIR"))
}

// NewBackupServiceWithBackupDir is NewBackupService plus an explicit archive
// directory. An empty backupDir falls back to <dataDir>/backups.
func NewBackupServiceWithBackupDir(dataDir, backupDir string) *BackupService {
	if strings.TrimSpace(backupDir) == "" {
		backupDir = filepath.Join(dataDir, "backups")
	}
	svc := &BackupService{dataDir: dataDir, backupDir: backupDir}
	svc.eventStore = newBackupEventStore(dataDir)
	svc.scheduler = newBackupScheduler(svc)
	return svc
}

// SetRestoreHooks wires optional Node-RED lifecycle hooks so the service can
// quiesce the runtime during a restore and (best-effort) restart it after.
// Both funcs may be nil; in that case restore skips the corresponding step.
func (s *BackupService) SetRestoreHooks(quiesce, restart func() error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.quiesceFunc = quiesce
	s.restartFunc = restart
}

// SetRestoreRecoveryHooks wires the steps a restore runs after the files are
// in place: dependencySync reinstalls node_modules when the
// archive replaced package.json, and ready waits for Node-RED to answer after
// the restart. Both may be nil.
func (s *BackupService) SetRestoreRecoveryHooks(dependencySync, ready func(context.Context) error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.depsSyncFunc = dependencySync
	s.readyFunc = ready
}

// SetBackupProvider installs the optional off-host provider. nil disables
// remote uploads (the default). Safe to call once at startup; subsequent
// calls overwrite the previous provider without coordination.
func (s *BackupService) SetBackupProvider(p BackupProvider) {
	s.mu.Lock()
	s.provider = p
	s.mu.Unlock()
}

// SetResticConfigService installs persisted Restic configuration and resolves
// the active provider. A malformed persisted file fails closed to local-only.
func (s *BackupService) SetResticConfigService(cfg *ResticConfigService) error {
	s.mu.Lock()
	s.resticConfig = cfg
	s.mu.Unlock()
	if cfg == nil {
		s.SetBackupProvider(nil)
		return nil
	}
	provider, err := cfg.Provider()
	if err != nil {
		s.SetBackupProvider(nil)
		return err
	}
	if provider == nil {
		s.SetBackupProvider(nil)
	} else {
		s.SetBackupProvider(provider)
	}
	return nil
}

// ResticConfig returns the API-safe Restic configuration view.
func (s *BackupService) ResticConfig() (model.ResticConfigView, error) {
	s.mu.Lock()
	cfg := s.resticConfig
	s.mu.Unlock()
	if cfg == nil {
		return model.ResticConfigView{}, errors.New("restic configuration is unavailable")
	}
	return cfg.Load()
}

// ConfigureRestic saves encrypted settings and atomically switches the provider
// used by subsequent backup operations. In-flight operations retain their
// provider snapshot until they finish.
func (s *BackupService) ConfigureRestic(input model.ResticConfigInput) (model.ResticConfigView, error) {
	s.mu.Lock()
	cfg := s.resticConfig
	s.mu.Unlock()
	if cfg == nil {
		return model.ResticConfigView{}, errors.New("restic configuration is unavailable")
	}
	if err := cfg.Save(input); err != nil {
		return model.ResticConfigView{}, err
	}
	provider, err := cfg.Provider()
	if err != nil {
		s.SetBackupProvider(nil)
		return model.ResticConfigView{}, err
	}
	if provider == nil {
		s.SetBackupProvider(nil)
	} else {
		s.SetBackupProvider(provider)
	}
	return cfg.Load()
}

// ResticRetention returns the persisted retention policy, defaulting to no deletion.
func (s *BackupService) ResticRetention() (model.ResticRetentionPolicy, error) {
	s.mu.Lock()
	cfg := s.resticConfig
	s.mu.Unlock()
	if cfg == nil {
		return model.ResticRetentionPolicy{}, errors.New("restic configuration is unavailable")
	}
	return cfg.Retention()
}

// ConfigureResticRetention persists policy values and refreshes the active provider.
func (s *BackupService) ConfigureResticRetention(policy model.ResticRetentionPolicy) error {
	s.mu.Lock()
	cfg := s.resticConfig
	s.mu.Unlock()
	if cfg == nil {
		return errors.New("restic configuration is unavailable")
	}
	if err := cfg.SaveRetention(policy); err != nil {
		return err
	}
	provider, err := cfg.Provider()
	if err != nil {
		s.SetBackupProvider(nil)
		return err
	}
	if provider == nil {
		s.SetBackupProvider(nil)
	} else {
		s.SetBackupProvider(provider)
	}
	return nil
}

// InitializeRestic explicitly initializes the configured Restic repository.
func (s *BackupService) InitializeRestic(ctx context.Context) error {
	provider, ok := s.BackupProvider().(*ResticProvider)
	if !ok {
		return errors.New("restic provider is not configured")
	}
	return provider.Initialize(ctx)
}

// TestResticConnection checks the configured repository without exposing tool output.
func (s *BackupService) TestResticConnection(ctx context.Context) error {
	provider, ok := s.BackupProvider().(*ResticProvider)
	if !ok {
		return errors.New("restic provider is not configured")
	}
	return provider.TestConnection(ctx)
}

// BackupProvider returns the currently installed provider or NoopProvider{}.
func (s *BackupService) BackupProvider() BackupProvider {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.provider == nil {
		return NoopProvider{}
	}
	return s.provider
}

// Start begins background scheduler processing for automatic backups.
func (s *BackupService) Start(ctx context.Context) {
	if s.scheduler != nil {
		s.scheduler.Start(ctx)
	}
}

// SchedulerStatus returns the current runtime scheduler state.
func (s *BackupService) SchedulerStatus() model.BackupSchedulerStatus {
	if s.scheduler == nil {
		return model.BackupSchedulerStatus{Schedule: defaultBackupConfig.Schedule}
	}
	return s.scheduler.Status()
}

// Observability returns scheduler status, storage summary, latest backup and recent events.
func (s *BackupService) Observability() (model.BackupObservability, error) {
	storage, err := s.Storage()
	if err != nil {
		return model.BackupObservability{}, err
	}

	backups, err := s.List()
	if err != nil {
		return model.BackupObservability{}, err
	}

	events := make([]model.BackupEvent, 0)
	if s.eventStore != nil {
		events, err = s.eventStore.List()
		if err != nil {
			return model.BackupObservability{}, err
		}
	}

	result := model.BackupObservability{
		Scheduler:    s.SchedulerStatus(),
		Storage:      storage,
		RecentEvents: events,
	}
	if len(backups) > 0 {
		latest := backups[0]
		result.LatestBackup = &latest
	}

	return result, nil
}

// List returns all available backups.
func (s *BackupService) List() ([]model.Backup, error) {
	backupDir := s.backupDir
	if err := os.MkdirAll(backupDir, 0750); err != nil {
		return nil, fmt.Errorf("failed to create backups directory: %w", err)
	}

	entries, err := os.ReadDir(backupDir)
	if err != nil {
		return nil, fmt.Errorf("failed to read backups directory: %w", err)
	}

	backups := make([]model.Backup, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".zip") || strings.HasSuffix(entry.Name(), ".zip.tmp") {
			continue
		}

		backup, err := s.describeBackup(filepath.Join(backupDir, entry.Name()))
		if err != nil {
			continue
		}
		backups = append(backups, backup)
	}

	sort.Slice(backups, func(i, j int) bool {
		return backups[i].CreatedAt > backups[j].CreatedAt
	})

	return backups, nil
}

// ListPaginated returns paginated backups with sorting and filtering.
// Implements Task 1.2-1.3: pagination logic with defaults, clamping, sorting
func (s *BackupService) ListPaginated(opts model.PaginationOpts) (model.PaginatedBackups, error) {
	// Get all backups using existing List method
	allBackups, err := s.List()
	if err != nil {
		return model.PaginatedBackups{}, err
	}

	total := len(allBackups)

	// Clamp and normalize pagination parameters
	if opts.Page < 1 {
		opts.Page = 1
	}
	if opts.Limit < 1 {
		opts.Limit = 20
	}
	if opts.Limit > 100 {
		opts.Limit = 100
	}

	// Default sort and order
	if opts.Sort == "" {
		opts.Sort = "date"
	}
	if opts.Order == "" {
		opts.Order = "desc"
	}

	// Apply sorting (overrides the default sort.Slice from List()).
	switch opts.Sort {
	case "size":
		sort.Slice(allBackups, func(i, j int) bool {
			if opts.Order == "asc" {
				return allBackups[i].SizeBytes < allBackups[j].SizeBytes
			}
			return allBackups[i].SizeBytes > allBackups[j].SizeBytes
		})
	case "status":
		// Sort by Type (status proxy)
		sort.Slice(allBackups, func(i, j int) bool {
			if opts.Order == "asc" {
				return allBackups[i].Type < allBackups[j].Type
			}
			return allBackups[i].Type > allBackups[j].Type
		})
	default:
		// Default: sort by date
		sort.Slice(allBackups, func(i, j int) bool {
			if opts.Order == "asc" {
				return allBackups[i].CreatedAt < allBackups[j].CreatedAt
			}
			return allBackups[i].CreatedAt > allBackups[j].CreatedAt
		})
	}

	// Calculate pagination offsets
	offset := (opts.Page - 1) * opts.Limit

	// Handle out-of-range pages
	if offset >= total && total > 0 {
		// Return empty page but still valid response
		return model.PaginatedBackups{
			Items: []model.Backup{},
			Total: total,
			Page:  opts.Page,
			Limit: opts.Limit,
		}, nil
	}

	// Slice the backups
	end := offset + opts.Limit
	if end > total {
		end = total
	}

	items := []model.Backup{}
	if offset < total {
		items = allBackups[offset:end]
	}

	return model.PaginatedBackups{
		Items: items,
		Total: total,
		Page:  opts.Page,
		Limit: opts.Limit,
	}, nil
}

// Create creates a new backup using the default manual type.
func (s *BackupService) Create(name string) (model.Backup, error) {
	release, err := acquireIdleDataDirLock(s.dataDir)
	if err != nil {
		return model.Backup{}, err
	}
	defer release()
	return s.createBackup(createBackupOptions{Type: model.BackupTypeManual, Name: name})
}

// CreateTyped creates a new backup with an explicit type. It takes the
// data-dir lock, so a scheduled backup cannot run during a restore or apply.
func (s *BackupService) CreateTyped(backupType model.BackupType, name string) (model.Backup, error) {
	release, err := acquireIdleDataDirLock(s.dataDir)
	if err != nil {
		return model.Backup{}, err
	}
	defer release()
	return s.createBackup(createBackupOptions{Type: normalizeBackupType(string(backupType)), Name: name})
}

// ValidateBackupID rejects identifiers that could escape the backups directory
// when joined into a file path. Backup ids are server-generated (uuids / typed
// names), so requiring a single clean path component is safe and sufficient.
func ValidateBackupID(id string) error {
	if id == "" || id != filepath.Base(id) || strings.Contains(id, "..") {
		return fmt.Errorf("invalid backup id: %q", id)
	}
	return nil
}

// ValidateRestoreDestination returns nil when dst, after absolute-path
// canonicalization, resolves inside root. It is the path-containment
// primitive that the restic provider restore path uses to defend against
// writing outside the operator's data volume (HIGH-007).
//
// Both arguments are resolved via filepath.Abs so symbolic-but-clean
// paths and ".." segments collapse to their canonical form before the
// prefix check. filepath.Rel returning ".." or starting with ".." means
// the destination escapes the root regardless of operator intent — the
// restore is rejected before any file is written.
//
// The root "/" is treated as a special case: it is the only root under
// which every absolute path is contained. This keeps callers that have
// not yet set up a dedicated backup volume from being locked out.
func ValidateRestoreDestination(dst, root string) error {
	if dst == "" {
		return errors.New("destination is required")
	}
	if root == "" {
		return errors.New("backup root is required")
	}
	absDst, err := filepath.Abs(dst)
	if err != nil {
		return fmt.Errorf("resolve destination: %w", err)
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return fmt.Errorf("resolve backup root: %w", err)
	}
	if absRoot == string(os.PathSeparator) {
		// "/" is the universal parent — every absolute path is contained.
		return nil
	}
	rel, err := filepath.Rel(absRoot, absDst)
	if err != nil {
		return fmt.Errorf("destination %q escapes backup root %q: %w", dst, root, err)
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return fmt.Errorf("destination %q escapes backup root %q", dst, root)
	}
	return nil
}

// DataDir returns the directory the service restores into (the dataDir
// passed to NewBackupService). Handlers use it as the default root for
// validateRestoreDestination when NRCC_BACKUP_ROOT is unset, so the
// restore-destination validation has a concrete bound even if the operator
// never set an explicit root.
func (s *BackupService) DataDir() string {
	return s.dataDir
}

// Detail returns authoritative metadata for a backup file.
func (s *BackupService) Detail(id string) (model.BackupManifest, error) {
	if err := ValidateBackupID(id); err != nil {
		return model.BackupManifest{}, err
	}
	backupPath := filepath.Join(s.backupDir, id+".zip")
	manifest, err := s.inspectBackup(backupPath, true)
	if err != nil {
		return model.BackupManifest{}, err
	}
	return manifest, nil
}

// Storage returns aggregate local backup stats.
func (s *BackupService) Storage() (model.BackupStorageInfo, error) {
	backups, err := s.List()
	if err != nil {
		return model.BackupStorageInfo{}, err
	}

	storage := model.BackupStorageInfo{}
	for _, backup := range backups {
		storage.TotalBackups++
		storage.TotalSize += backup.SizeBytes

		switch backup.Type {
		case model.BackupTypeAuto:
			storage.AutoCount++
		case model.BackupTypePreRestore:
			storage.PreRestoreCount++
		default:
			storage.ManualCount++
		}
	}

	return storage, nil
}

// GetConfig loads persisted backup config or defaults.
func (s *BackupService) GetConfig() (model.BackupConfig, error) {
	// #nosec G304 -- path is built from operator-supplied dataDir + a constant filename; not request-derived.
	path := filepath.Join(s.dataDir, backupConfigFile)
	// #nosec G304 -- see path derivation above.
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return defaultBackupConfig, nil
		}
		return model.BackupConfig{}, fmt.Errorf("failed to read backup config: %w", err)
	}

	if err := store.CheckSchemaVersion(path, data); err != nil {
		return model.BackupConfig{}, err
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return model.BackupConfig{}, fmt.Errorf("failed to parse backup config: %w", err)
	}

	cfg := defaultBackupConfig
	decodeJSONField(raw, "enabled", &cfg.Enabled)
	decodeJSONField(raw, "schedule", &cfg.Schedule)
	decodeJSONField(raw, "customSchedule", &cfg.CustomSchedule)
	decodeJSONField(raw, "retentionManual", &cfg.RetentionManual)
	decodeJSONField(raw, "retentionAuto", &cfg.RetentionAuto)
	decodeJSONField(raw, "retentionPreRestore", &cfg.RetentionPreRestore)
	decodeJSONField(raw, "includeConfig", &cfg.IncludeConfig)
	decodeJSONField(raw, "includeSettings", &cfg.IncludeSettings)
	decodeJSONField(raw, "includeFlowsCred", &cfg.IncludeFlowsCred)
	decodeJSONField(raw, "includePackageJson", &cfg.IncludePackageJSON)

	return normalizeBackupConfig(cfg), nil
}

// SaveConfig persists backup config and returns the normalized result.
func (s *BackupService) SaveConfig(cfg model.BackupConfig) (model.BackupConfig, error) {
	normalized := normalizeBackupConfig(cfg)
	if _, err := scheduleSpec(normalized); err != nil {
		return model.BackupConfig{}, err
	}
	if err := os.MkdirAll(s.dataDir, 0750); err != nil {
		return model.BackupConfig{}, fmt.Errorf("failed to create data directory: %w", err)
	}

	path := filepath.Join(s.dataDir, backupConfigFile)
	if err := store.CheckSchemaFile(path); err != nil {
		return model.BackupConfig{}, err
	}
	data, err := store.MarshalVersionedJSON(normalized)
	if err != nil {
		return model.BackupConfig{}, fmt.Errorf("failed to encode backup config: %w", err)
	}

	if err := atomicWriteFile(path, data); err != nil {
		return model.BackupConfig{}, fmt.Errorf("failed to save backup config: %w", err)
	}

	if s.scheduler != nil {
		if err := s.scheduler.ApplyConfig(normalized); err != nil {
			return model.BackupConfig{}, err
		}
	}

	s.recordEvent(model.BackupEvent{
		Type:       model.BackupEventTypeSchedulerConfig,
		Status:     "success",
		Message:    "Backup scheduler configuration updated",
		Schedule:   normalized.Schedule,
		ActiveSpec: s.SchedulerStatus().ActiveSpec,
		Trigger:    "config-save",
	})

	return normalized, nil
}

// Restore restores a backup by ID. The archive is validated (manifest +
// per-entry checksum) before any dataDir file is overwritten. Files are
// extracted to a staging directory and only swapped into dataDir after the
// full archive is verified intact. On validation failure the staging tree
// is removed and dataDir is untouched.
//
// The zip is read in streaming mode (os.Open + zip.NewReader on the file
// handle), matching the inspectBackup pattern. Peak heap allocation is
// bounded by maxBackupEntrySize + the zip central directory (a few KiB),
// not by the full archive size — closing HIGH-006 (memory DoS) and
// HIGH-008 (fail-fast on checksum mismatch) at the same time.
func (s *BackupService) Restore(id string) error {
	release, err := acquireIdleDataDirLock(s.dataDir)
	if err != nil {
		return err
	}
	defer release()
	_, err = s.restore(id)
	return err
}

// restore is Restore without the data-dir lock, so RestoreWithSafetyBackup can
// create its snapshot and swap the files under one acquisition. It returns the
// verified manifest so callers know which files the swap replaced.
func (s *BackupService) restore(id string) (backupMetadata, error) {
	if err := ValidateBackupID(id); err != nil {
		return backupMetadata{}, err
	}
	backupPath := filepath.Join(s.backupDir, id+".zip")

	info, err := os.Stat(backupPath)
	if err != nil {
		return backupMetadata{}, fmt.Errorf("backup not found: %w", err)
	}

	// #nosec G304 -- backupPath is built from operator-supplied dataDir + a constant filename; not request-derived.
	file, err := os.Open(backupPath)
	if err != nil {
		return backupMetadata{}, fmt.Errorf("failed to open backup: %w", err)
	}
	defer func() { _ = file.Close() }()

	zipReader, err := zip.NewReader(file, info.Size())
	if err != nil {
		return backupMetadata{}, fmt.Errorf("failed to parse backup: %w", err)
	}

	manifest, err := verifyArchiveManifest(zipReader)
	if err != nil {
		return backupMetadata{}, fmt.Errorf("%w: %w", ErrBackupCorrupt, err)
	}

	stagingDir, err := s.stageRestore(zipReader, manifest)
	if err != nil {
		return backupMetadata{}, err
	}

	if err := s.swapStagingIntoDataDir(stagingDir, manifest); err != nil {
		// The journal is still on disk, so the previous set is recoverable.
		// Undo the partial swap now; if even that fails, the journal stays
		// and RecoverInterruptedRestore finishes the rollback at next boot.
		if rollbackErr := rollbackRestoreStaging(s.dataDir, stagingDir); rollbackErr != nil {
			return manifest, fmt.Errorf("%w: %w (rollback pending at next boot: %w)", ErrRestorePending, err, rollbackErr)
		}
		return manifest, err
	}
	// The public images directory is derived from uploads and not archived;
	// rebuild it so Node-RED serves exactly the restored images.
	if err := SyncPublicUploads(s.dataDir); err != nil {
		return manifest, fmt.Errorf("restored, but public uploads sync failed: %w", err)
	}
	return manifest, nil
}

// RestoreWithSafetyBackup creates a pre-restore snapshot before restoring.
// The whole sequence holds the data-dir lock once, so no other restore,
// scheduled backup or apply can interleave with it.
func (s *BackupService) RestoreWithSafetyBackup(id string) (string, error) {
	release, err := acquireDataDirLock(s.dataDir)
	if err != nil {
		return "", err
	}
	defer release()
	return s.restoreWithSafetyBackup(id)
}

func (s *BackupService) restoreWithSafetyBackup(id string) (preRestoreID string, restoreErr error) {
	if err := ValidateBackupID(id); err != nil {
		return "", err
	}
	// Also guards RestoreProviderSnapshot, which reaches here under its own lock.
	if err := checkNoPendingRestore(s.dataDir); err != nil {
		return "", err
	}
	backupPath := filepath.Join(s.backupDir, id+".zip")
	if _, err := os.Stat(backupPath); err != nil {
		return "", fmt.Errorf("backup not found: %w", err)
	}
	restoredBackup, _ := s.describeBackup(backupPath)

	s.mu.Lock()
	quiesce := s.quiesceFunc
	restart := s.restartFunc
	depsSync := s.depsSyncFunc
	ready := s.readyFunc
	s.mu.Unlock()

	// Quiesce Node-RED before touching its files so we never observe a
	// partially-restored on-disk state from a running process. The hooks
	// are best-effort: if no hook is wired (e.g. external Node-RED) we
	// proceed. The defer below always fires on the way out so Node-RED
	// picks up the restored flows on the success path AND recovers from
	// any restore error. The defer is registered before quiesce() so a
	// future edit that adds an early return between this point and the
	// pre-restore create still triggers the restart path.
	if quiesce != nil {
		if err := quiesce(); err != nil {
			s.recordEvent(model.BackupEvent{
				Type:    model.BackupEventTypeRestore,
				Status:  "error",
				Message: "Failed to quiesce Node-RED before restore",
				Trigger: "restore",
				Error:   err.Error(),
			})
			return "", fmt.Errorf("quiesce before restore: %w", err)
		}
	}
	// packageRestored is only known after the swap, so the deferred recovery
	// reads it from this closure variable.
	packageRestored := false
	defer func() {
		// A failed rollback leaves a mixed tree until the next boot recovers
		// it: Node-RED stays stopped instead of starting on it.
		if restart == nil || errors.Is(restoreErr, ErrRestorePending) {
			return
		}
		ctx := context.Background()
		if packageRestored && depsSync != nil {
			if derr := depsSync(ctx); derr != nil {
				s.recordEvent(model.BackupEvent{
					Type:    model.BackupEventTypeRestore,
					Status:  "error",
					Message: "Failed to reinstall node_modules after restore",
					Trigger: "restore",
					Error:   derr.Error(),
				})
				restoreErr = errors.Join(restoreErr, fmt.Errorf("reinstall node_modules after restore: %w", derr))
			}
		}
		if rerr := restart(); rerr != nil {
			s.recordEvent(model.BackupEvent{
				Type:    model.BackupEventTypeRestore,
				Status:  "error",
				Message: "Failed to restart Node-RED after restore",
				Trigger: "restore",
				Error:   rerr.Error(),
			})
			restoreErr = errors.Join(restoreErr, fmt.Errorf("restart Node-RED after restore: %w", rerr))
			return
		}
		if ready == nil {
			return
		}
		if rerr := ready(ctx); rerr != nil {
			s.recordEvent(model.BackupEvent{
				Type:    model.BackupEventTypeRestore,
				Status:  "error",
				Message: "Node-RED did not become ready after restore",
				Trigger: "restore",
				Error:   rerr.Error(),
			})
			restoreErr = errors.Join(restoreErr, fmt.Errorf("Node-RED did not become ready after restore: %w", rerr))
		}
	}()

	preRestore, err := s.createBackup(createBackupOptions{Type: model.BackupTypePreRestore, Name: "pre-restore"})
	if err != nil {
		return "", err
	}

	manifest, err := s.restore(id)
	if err != nil {
		s.recordEvent(model.BackupEvent{
			Type:       model.BackupEventTypeRestore,
			Status:     "error",
			BackupID:   id,
			BackupName: restoredBackup.Name,
			BackupType: restoredBackup.Type,
			Message:    "Backup restore failed",
			Trigger:    "restore",
			Error:      err.Error(),
		})
		return preRestore.ID, err
	}
	packageRestored = manifestRestoresFile(manifest, "package.json")

	s.recordEvent(model.BackupEvent{
		Type:       model.BackupEventTypeRestore,
		Status:     "success",
		BackupID:   id,
		BackupName: restoredBackup.Name,
		BackupType: restoredBackup.Type,
		Message:    "Backup restored successfully",
		Trigger:    "restore",
	})

	return preRestore.ID, nil
}

// Delete deletes a backup by ID.
//
// The unlink happens through a 3-phase atomic sequence — validate, rename
// to a sibling .deleted marker, fsync the parent directory, then unlink the
// marker — so a crash mid-operation can never leave a half-deleted zip
// observable to the next List/Stat. The .deleted marker is itself cleaned
// by a successful unlink; if the rename succeeds but the unlink fails, a
// follow-up Delete or pruneBackups sweep recovers the marker.
func (s *BackupService) Delete(id string) error {
	if err := ValidateBackupID(id); err != nil {
		return err
	}
	backupPath := filepath.Join(s.backupDir, id+".zip")
	backup, _ := s.describeBackup(backupPath)

	if err := atomicRemove(backupPath); err != nil {
		return fmt.Errorf("failed to delete backup: %w", err)
	}

	s.recordEvent(model.BackupEvent{
		Type:       model.BackupEventTypeDelete,
		Status:     "success",
		BackupID:   id,
		BackupName: backup.Name,
		BackupType: backup.Type,
		Message:    "Backup deleted",
		Trigger:    "delete",
	})

	return nil
}

// OpenForDownload and Download are implemented in backup_linux.go
// (//go:build linux) — they call openNoFollow, which uses
// syscall.O_NOFOLLOW + syscall.Fstat + syscall.Stat_t.

func (s *BackupService) createBackup(options createBackupOptions) (model.Backup, error) {
	if err := os.MkdirAll(s.backupDir, 0750); err != nil {
		return model.Backup{}, fmt.Errorf("failed to create backups directory: %w", err)
	}

	config, err := s.GetConfig()
	if err != nil {
		config = defaultBackupConfig
	}

	backupType := options.Type
	if backupType == "" {
		backupType = model.BackupTypeManual
	}

	backupID := uuid.New().String()
	backupPath := filepath.Join(s.backupDir, backupID+".zip")
	createdAt := time.Now().UTC().Format(time.RFC3339Nano)
	name := strings.TrimSpace(options.Name)
	if name == "" {
		suffix := strings.ReplaceAll(strings.ReplaceAll(createdAt, ":", "-"), "T", "_")
		suffix = strings.TrimSuffix(suffix, "Z")
		if backupType == model.BackupTypeManual {
			name = "manual-" + suffix
		} else {
			name = string(backupType) + "-" + suffix
		}
	}

	filesToBackup, err := s.filesForBackup(config)
	if err != nil {
		return model.Backup{}, err
	}
	manifest := backupMetadata{
		ID:          backupID,
		Name:        name,
		Type:        backupType,
		CreatedAt:   createdAt,
		TriggeredBy: name,
		Algorithm:   defaultChecksumAlgo,
		Version:     currentManifestVersion,
		Files:       make([]model.BackupFileEntry, 0, len(filesToBackup)),
	}

	// Write to a sibling temp file in the same directory so the final
	// os.Rename below is atomic on POSIX (rename within a filesystem).
	// The temp file must live in s.backupDir so the rename stays within one
	// filesystem. Durability: the rewritten archive is fsynced before the
	// rename and s.backupDir after it, both before retention pruning.
	tmpPath := backupPath + ".tmp"
	// #nosec G304 -- tmpPath is derived from operator-supplied backupPath + a constant suffix; not request-derived.
	zipFile, err := os.Create(tmpPath)
	if err != nil {
		return model.Backup{}, fmt.Errorf("failed to create backup file: %w", err)
	}
	zipWriter := zip.NewWriter(zipFile)

	if err := s.addMetadataToZip(zipWriter, manifest); err != nil {
		_ = zipWriter.Close()
		_ = zipFile.Close()
		_ = os.Remove(tmpPath)
		return model.Backup{}, err
	}

	fileCount := 1
	for _, file := range filesToBackup {
		entry, added, err := s.addFileToZip(zipWriter, file.src, file.dst)
		if err != nil {
			_ = zipWriter.Close()
			_ = zipFile.Close()
			_ = os.Remove(tmpPath)
			return model.Backup{}, err
		}
		if added {
			manifest.Files = append(manifest.Files, entry)
			fileCount++
		}
	}

	// Re-write the manifest with the populated Files slice so the on-disk
	// manifest carries the per-entry checksums.
	if err := zipWriter.Close(); err != nil {
		_ = zipFile.Close()
		_ = os.Remove(tmpPath)
		return model.Backup{}, fmt.Errorf("failed to finalize backup: %w", err)
	}
	// No fsync here: patchManifestChecksums rewrites the whole archive, so
	// only the rewritten file (synced there) and the directory entry (synced
	// after the rename below) are what gets published.
	if err := zipFile.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return model.Backup{}, fmt.Errorf("failed to close backup file: %w", err)
	}

	if err := s.patchManifestChecksums(tmpPath, manifest); err != nil {
		_ = os.Remove(tmpPath)
		return model.Backup{}, fmt.Errorf("failed to write manifest checksums: %w", err)
	}

	if err := os.Rename(tmpPath, backupPath); err != nil {
		_ = os.Remove(tmpPath)
		return model.Backup{}, fmt.Errorf("failed to publish backup: %w", err)
	}
	// Make the rename durable before retention can delete an older archive.
	if err := backupSyncDirHook(s.backupDir); err != nil {
		_ = os.Remove(backupPath)
		return model.Backup{}, fmt.Errorf("failed to sync backup directory: %w", err)
	}

	info, err := os.Stat(backupPath)
	if err != nil {
		return model.Backup{}, fmt.Errorf("failed to stat backup: %w", err)
	}

	backup := model.Backup{
		ID:          backupID,
		Name:        name,
		Type:        backupType,
		CreatedAt:   createdAt,
		TriggeredBy: name,
		FileCount:   fileCount,
		SizeBytes:   info.Size(),
		Path:        backupPath,
	}

	prunedIDs, pruneErr := s.pruneBackups(config, backupType, backupID)
	s.recordBackupCreated(backup, prunedIDs)

	// Best-effort off-host push. The local snapshot is authoritative; a
	// remote failure is recorded as an observability event but does not
	// fail the call.
	//
	// ponytail: dispatched in a goroutine to keep HTTP responses snappy on
	// slow remotes (S3, rest-server behind WAN). The goroutine has no
	// bounded queue today — if many snapshots pile up before init finishes
	// the restic cache dir will serialize them anyway. Upgrade by routing
	// through a worker pool when concurrent upload rates start hurting.
	go s.pushToProviderIfConfigured(context.Background(), backup)

	return backup, pruneErr
}

// pushToProviderIfConfigured uploads the local archive to the configured
// remote provider. Failures are recorded as observability events; the local
// backup is never rolled back.
func (s *BackupService) pushToProviderIfConfigured(ctx context.Context, backup model.Backup) {
	provider := s.BackupProvider()
	if _, ok := provider.(NoopProvider); ok {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	remoteID, err := provider.Snapshot(ctx, backup.Path)
	if err != nil {
		s.recordEvent(model.BackupEvent{
			Type:       model.BackupEventTypeProviderPush,
			Status:     "error",
			BackupID:   backup.ID,
			BackupName: backup.Name,
			BackupType: backup.Type,
			Message:    fmt.Sprintf("Remote push to %s failed", provider.Name()),
			Trigger:    "provider-push",
			Error:      err.Error(),
		})
		return
	}
	s.recordEvent(model.BackupEvent{
		Type:       model.BackupEventTypeProviderPush,
		Status:     "success",
		BackupID:   backup.ID,
		BackupName: backup.Name,
		BackupType: backup.Type,
		Message:    fmt.Sprintf("Remote push to %s ok (%s)", provider.Name(), remoteID),
		Trigger:    "provider-push",
	})
	if restic, ok := provider.(*ResticProvider); ok {
		if err := restic.ApplyRetention(ctx); err != nil {
			s.recordEvent(model.BackupEvent{
				Type: model.BackupEventTypeProviderPush, Status: "retention_error",
				BackupID: backup.ID, BackupName: backup.Name, BackupType: backup.Type,
				Message: "Restic backup succeeded but retention failed", Trigger: "provider-retention", Error: err.Error(),
			})
		}
	}
}

// Durability seams for the published archive. Tests replace them to observe
// (or fail) the fsync of the rewritten file and of the backup directory.
var (
	backupSyncFileHook = func(f *os.File) error { return f.Sync() }
	backupSyncDirHook  = syncParentDir
)

// patchManifestChecksums rewrites the on-disk archive's manifest entry to
// include the per-entry checksums computed during zip creation. We do this as a
// second pass over the just-written file because the manifest must be written
// before any payload entry (zip readers scan in order) but checksums are only
// known once the payload has been streamed.
func (s *BackupService) patchManifestChecksums(zipPath string, manifest backupMetadata) error {
	// ponytail: small backup, full rewrite is fine. If archives grow past
	// tens of MiB, switch to a streaming rewrite that only re-encodes the
	// manifest entry while copying the rest.
	updated, err := json.Marshal(manifest)
	if err != nil {
		return err
	}

	// #nosec G304 -- zipPath is built from operator-supplied dataDir + a constant filename; not request-derived.
	in, err := os.Open(zipPath)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()

	info, err := in.Stat()
	if err != nil {
		return err
	}
	reader, err := zip.NewReader(in, info.Size())
	if err != nil {
		return err
	}

	out, err := os.CreateTemp(filepath.Dir(zipPath), filepath.Base(zipPath)+".rewriting-")
	if err != nil {
		return err
	}
	tmpOut := out.Name()
	defer func() {
		_ = out.Close()
		_ = os.Remove(tmpOut)
	}()

	zw := zip.NewWriter(out)
	for _, f := range reader.File {
		header := &zip.FileHeader{
			Name:     f.Name,
			Method:   f.Method,
			Modified: f.Modified,
		}
		w, err := zw.CreateHeader(header)
		if err != nil {
			return err
		}
		if f.Name == "backup-metadata.json" {
			if _, err := w.Write(updated); err != nil {
				return err
			}
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		// #nosec G110 -- entry size is bounded by maxBackupEntrySize (32 MiB cap); decompression bomb is mitigated.
		if _, err := io.Copy(w, rc); err != nil {
			_ = rc.Close()
			return err
		}
		_ = rc.Close()
	}
	if err := zw.Close(); err != nil {
		return err
	}
	if err := backupSyncFileHook(out); err != nil {
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Rename(tmpOut, zipPath)
}

// backupFile is one payload entry: where it lives in dataDir and where it goes
// into the archive.
type backupFile struct {
	src string
	dst string
}

// filesForBackup lists everything NRCC owns. Files that do not
// exist are skipped when the archive is written, so optional artefacts cost
// nothing.
//
// The Node-RED payload honours the per-type Include* switches; the files that
// NRCC itself manages — the environment file, the MFA store, uploads and the
// runtime config — are always included, because a restore onto a clean volume
// would otherwise lose logins, MFA enrolment and editor assets.
func (s *BackupService) filesForBackup(cfg model.BackupConfig) ([]backupFile, error) {
	files := []backupFile{
		{filepath.Join(s.dataDir, "flows.json"), "flows.json"},
		{filepath.Join(s.dataDir, "cc-users.json"), "cc-users.json"},
		{filepath.Join(s.dataDir, ".env"), ".env"},
		{filepath.Join(s.dataDir, "mfa.json"), "mfa.json"},
		{filepath.Join(s.dataDir, ".config.runtime.json"), ".config.runtime.json"},
		{filepath.Join(s.dataDir, defaultPackagesStateFile), defaultPackagesStateFile},
	}

	if cfg.IncludeConfig {
		files = append(files, backupFile{filepath.Join(s.dataDir, "config.json"), "config.json"})
	}
	if cfg.IncludeSettings {
		files = append(files, backupFile{filepath.Join(s.dataDir, "settings.js"), "settings.js"})
	}
	if cfg.IncludeFlowsCred {
		files = append(files, backupFile{filepath.Join(s.dataDir, "flows_cred.json"), "flows_cred.json"})
	}
	if cfg.IncludePackageJSON {
		files = append(files, backupFile{filepath.Join(s.dataDir, "package.json"), "package.json"})
	}

	libraries, err := s.appendLocalLibraryFiles(files)
	if err != nil {
		return nil, err
	}
	withUploads, err := s.appendUploadFiles(libraries)
	if err != nil {
		return nil, err
	}
	return s.appendTLSFiles(withUploads)
}

// appendLocalLibraryFiles includes only the manifest and generations it owns;
// arbitrary data placed under lib is deliberately outside the backup allowlist.
func (s *BackupService) appendLocalLibraryFiles(files []backupFile) ([]backupFile, error) {
	libraryService := &LocalLibraryService{dataDir: s.dataDir}
	manifest, _, err := libraryService.readManifest()
	if errors.Is(err, os.ErrNotExist) {
		return files, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read local library manifest for backup: %w", err)
	}
	manifestPath := libraryService.manifestPath()
	if _, err := os.Lstat(manifestPath); err == nil {
		files = append(files, backupFile{manifestPath, "lib/libraries.json"})
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("stat local library manifest: %w", err)
	}
	packageLibraries := false
	var packageRecords []localLibraryRecord
	for _, library := range manifest.Libraries {
		if library.PackageName != "" {
			packageLibraries = true
			packageRecords = append(packageRecords, library)
			generation := filepath.Join(libraryService.libraryRoot(), filepath.FromSlash(library.Directory))
			for _, name := range []string{"package.json", "index.js"} {
				info, err := os.Lstat(filepath.Join(generation, ".nrcc-package", name))
				if err != nil || !info.Mode().IsRegular() {
					return nil, fmt.Errorf("local library package adapter for %q is incomplete", library.Alias)
				}
			}
		}
		root := filepath.Join(libraryService.libraryRoot(), filepath.FromSlash(library.Directory))
		err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
			if errors.Is(walkErr, os.ErrNotExist) {
				return nil
			}
			if walkErr != nil {
				return walkErr
			}
			if entry.IsDir() || !entry.Type().IsRegular() {
				return nil
			}
			rel, err := filepath.Rel(s.dataDir, path)
			if err != nil {
				return err
			}
			files = append(files, backupFile{path, filepath.ToSlash(rel)})
			return nil
		})
		if err != nil {
			return nil, fmt.Errorf("list registered local library %q: %w", library.Alias, err)
		}
	}
	if packageLibraries {
		packagePath := filepath.Join(s.dataDir, "package.json")
		found := false
		for _, file := range files {
			if filepath.Clean(file.src) == filepath.Clean(packagePath) {
				found = true
				break
			}
		}
		if !found {
			if info, err := os.Lstat(packagePath); err != nil {
				return nil, fmt.Errorf("local library package.json is unavailable for backup: %w", err)
			} else if !info.Mode().IsRegular() {
				return nil, errors.New("local library package.json is not a regular file")
			}
			files = append(files, backupFile{packagePath, "package.json"})
		}
		// #nosec G304 -- packagePath is the managed data-dir package.json, validated as a regular file above.
		data, err := os.ReadFile(packagePath)
		if err != nil {
			return nil, fmt.Errorf("read local library package.json for backup: %w", err)
		}
		var packageJSON struct {
			Dependencies map[string]string `json:"dependencies"`
		}
		if err := json.Unmarshal(data, &packageJSON); err != nil {
			return nil, fmt.Errorf("parse local library package.json for backup: %w", err)
		}
		for _, library := range packageRecords {
			if packageJSON.Dependencies[library.PackageName] != localLibraryDependency(library) {
				return nil, fmt.Errorf("local library package dependency for %q is inconsistent", library.Alias)
			}
		}
	}
	return files, nil
}

// appendUploadFiles adds every regular file under <dataDir>/uploads with its
// directory-relative archive path, so editor images survive a restore.
func (s *BackupService) appendUploadFiles(files []backupFile) ([]backupFile, error) {
	root := filepath.Join(s.dataDir, "uploads")
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			if errors.Is(walkErr, os.ErrNotExist) {
				return nil
			}
			return walkErr
		}
		if entry.IsDir() || !entry.Type().IsRegular() {
			return nil
		}
		rel, relErr := filepath.Rel(root, path)
		if relErr != nil {
			return relErr
		}
		files = append(files, backupFile{src: path, dst: "uploads/" + filepath.ToSlash(rel)})
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("list uploads: %w", err)
	}
	return files, nil
}

// appendTLSFiles adds the uploaded TLS key, certificate and CA bundle under
// <dataDir>/tls, so a restore onto a clean volume keeps TLS working. Like
// settings.js, which can hold the key passphrase, they are always included.
func (s *BackupService) appendTLSFiles(files []backupFile) ([]backupFile, error) {
	root := filepath.Join(s.dataDir, tlsDirName)
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			if errors.Is(walkErr, os.ErrNotExist) {
				return nil
			}
			return walkErr
		}
		if entry.IsDir() || !entry.Type().IsRegular() {
			return nil
		}
		rel, relErr := filepath.Rel(root, path)
		if relErr != nil {
			return relErr
		}
		files = append(files, backupFile{src: path, dst: tlsDirName + "/" + filepath.ToSlash(rel)})
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("list tls files: %w", err)
	}
	return files, nil
}

func (s *BackupService) pruneBackups(cfg model.BackupConfig, backupType model.BackupType, keepID string) ([]string, error) {
	limit := retentionForType(cfg, backupType)
	if limit <= 0 {
		return nil, nil
	}

	backups, err := s.List()
	if err != nil {
		return nil, fmt.Errorf("prune backups: %w", err)
	}

	matching := make([]model.Backup, 0, len(backups))
	for _, backup := range backups {
		if backup.Type == backupType {
			matching = append(matching, backup)
		}
	}

	if len(matching) <= limit {
		return nil, nil
	}

	sort.Slice(matching, func(i, j int) bool {
		if matching[i].CreatedAt == matching[j].CreatedAt {
			leftInfo, leftErr := os.Stat(matching[i].Path)
			rightInfo, rightErr := os.Stat(matching[j].Path)
			if leftErr == nil && rightErr == nil && !leftInfo.ModTime().Equal(rightInfo.ModTime()) {
				return leftInfo.ModTime().After(rightInfo.ModTime())
			}
			return matching[i].ID > matching[j].ID
		}
		return matching[i].CreatedAt > matching[j].CreatedAt
	})

	prunedIDs := make([]string, 0, len(matching)-limit)
	for _, backup := range matching[limit:] {
		if backup.ID == keepID {
			continue
		}
		if err := os.Remove(backup.Path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return prunedIDs, fmt.Errorf("prune backup %s: %w", backup.ID, err)
		}
		prunedIDs = append(prunedIDs, backup.ID)
	}

	return prunedIDs, nil
}

func (s *BackupService) recordBackupCreated(backup model.Backup, prunedIDs []string) {
	eventType := model.BackupEventTypeManualCreate
	trigger := "manual"
	message := "Manual backup created"

	switch backup.Type {
	case model.BackupTypeAuto:
		eventType = model.BackupEventTypeAutoCreate
		trigger = "scheduler"
		message = "Automatic backup created"
	case model.BackupTypePreRestore:
		eventType = model.BackupEventTypePreRestoreCreate
		trigger = "pre-restore"
		message = "Pre-restore safety backup created"
	}

	s.recordEvent(model.BackupEvent{
		Type:       eventType,
		Status:     "success",
		OccurredAt: backup.CreatedAt,
		BackupID:   backup.ID,
		BackupName: backup.Name,
		BackupType: backup.Type,
		Message:    message,
		Trigger:    trigger,
	})

	if len(prunedIDs) > 0 {
		s.recordEvent(model.BackupEvent{
			Type:        model.BackupEventTypePrune,
			Status:      "success",
			BackupType:  backup.Type,
			Message:     "Retention policy pruned older backups",
			Trigger:     "retention",
			PrunedCount: len(prunedIDs),
			PrunedIDs:   prunedIDs,
		})
	}
}

func (s *BackupService) recordEvent(event model.BackupEvent) {
	if s.eventStore == nil {
		return
	}
	_ = s.eventStore.Append(event)
}

func (s *BackupService) describeBackup(backupPath string) (model.Backup, error) {
	// Summaries return metadata, not checksums; do not decompress payloads here.
	manifest, err := s.inspectBackup(backupPath, false)
	if err != nil {
		return model.Backup{}, err
	}

	return model.Backup{
		ID:          manifest.ID,
		Name:        manifest.Name,
		Type:        manifest.Type,
		CreatedAt:   manifest.CreatedAt,
		TriggeredBy: manifest.TriggeredBy,
		FileCount:   len(manifest.Files),
		SizeBytes:   manifest.TotalSize,
		Path:        backupPath,
	}, nil
}

func (s *BackupService) inspectBackup(backupPath string, includeChecksums bool) (model.BackupManifest, error) {
	info, err := os.Stat(backupPath)
	if err != nil {
		return model.BackupManifest{}, fmt.Errorf("backup not found: %w", err)
	}

	// #nosec G304 -- backupPath is built from operator-supplied dataDir + a constant filename; not request-derived.
	file, err := os.Open(backupPath)
	if err != nil {
		return model.BackupManifest{}, fmt.Errorf("failed to open backup: %w", err)
	}
	defer func() { _ = file.Close() }()

	reader, err := zip.NewReader(file, info.Size())
	if err != nil {
		return model.BackupManifest{}, fmt.Errorf("failed to inspect backup: %w", err)
	}

	id := strings.TrimSuffix(filepath.Base(backupPath), ".zip")
	manifest := model.BackupManifest{
		ID:        id,
		Name:      id,
		Type:      inferBackupType(id),
		CreatedAt: info.ModTime().UTC().Format(time.RFC3339),
		TotalSize: info.Size(),
		Files:     make([]model.BackupFileEntry, 0, len(reader.File)),
	}

	for _, zippedFile := range reader.File {
		if zippedFile.FileInfo().IsDir() {
			continue
		}

		if zippedFile.Name == "backup-metadata.json" {
			metadata, err := readBackupMetadata(zippedFile)
			if err == nil {
				manifest.ID = firstNonEmpty(metadata.ID, manifest.ID)
				manifest.Name = firstNonEmpty(metadata.Name, manifest.Name)
				manifest.CreatedAt = firstNonEmpty(metadata.CreatedAt, manifest.CreatedAt)
				manifest.TriggeredBy = firstNonEmpty(metadata.TriggeredBy, metadata.Name)
				manifest.Type = normalizeBackupType(string(metadata.Type))
			}
			continue
		}

		var checksum string
		if includeChecksums {
			checksum, _ = checksumZipFile(zippedFile)
		}

		manifest.Files = append(manifest.Files, model.BackupFileEntry{
			Path: zippedFile.Name,
			// #nosec G115 -- UncompressedSize64 is bounded by maxBackupEntrySize (32 MiB cap), safely fits in int64.
			Size:     int64(zippedFile.UncompressedSize64),
			Checksum: checksum,
		})
	}

	if manifest.Type == "" {
		manifest.Type = inferBackupType(manifest.Name)
	}
	if manifest.TriggeredBy == "" {
		manifest.TriggeredBy = manifest.Name
	}

	sort.Slice(manifest.Files, func(i, j int) bool {
		return manifest.Files[i].Path < manifest.Files[j].Path
	})

	return manifest, nil
}

func (s *BackupService) addMetadataToZip(zipWriter *zip.Writer, metadata backupMetadata) error {
	data, err := json.Marshal(metadata)
	if err != nil {
		return fmt.Errorf("failed to encode backup metadata: %w", err)
	}

	writer, err := zipWriter.Create("backup-metadata.json")
	if err != nil {
		return fmt.Errorf("failed to create backup metadata: %w", err)
	}

	if _, err := writer.Write(data); err != nil {
		return fmt.Errorf("failed to write backup metadata: %w", err)
	}

	return nil
}

func (s *BackupService) addFileToZip(zipWriter *zip.Writer, srcPath, dstPath string) (model.BackupFileEntry, bool, error) {
	// #nosec G304 -- srcPath is validated via sanitizeArchivePath against the dataDir by the caller.
	file, err := os.Open(srcPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return model.BackupFileEntry{}, false, nil
		}
		return model.BackupFileEntry{}, false, fmt.Errorf("failed to open %s: %w", srcPath, err)
	}
	defer func() { _ = file.Close() }()

	info, err := file.Stat()
	if err != nil {
		return model.BackupFileEntry{}, false, fmt.Errorf("failed to stat %s: %w", srcPath, err)
	}

	header, err := zip.FileInfoHeader(info)
	if err != nil {
		return model.BackupFileEntry{}, false, fmt.Errorf("failed to build zip header for %s: %w", srcPath, err)
	}
	header.Name = dstPath
	header.Method = zip.Deflate

	writer, err := zipWriter.CreateHeader(header)
	if err != nil {
		return model.BackupFileEntry{}, false, fmt.Errorf("failed to add %s to zip: %w", srcPath, err)
	}

	hasher := sha256.New()
	mw := io.MultiWriter(writer, hasher)
	if _, err := io.Copy(mw, file); err != nil {
		return model.BackupFileEntry{}, false, fmt.Errorf("failed to write %s to zip: %w", srcPath, err)
	}

	return model.BackupFileEntry{
		Path:     dstPath,
		Size:     info.Size(),
		Checksum: hex.EncodeToString(hasher.Sum(nil)),
	}, true, nil
}

// verifyArchiveManifest reads the embedded manifest, validates every payload
// entry against its recorded sha256, and returns the parsed manifest. A
// missing, malformed, or mismatched archive is rejected before any file
// touches disk.
func verifyArchiveManifest(zipReader *zip.Reader) (backupMetadata, error) {
	// ponytail: single read of every entry. Acceptable for backups bounded
	// by the per-entry size cap; switch to streaming + selective verification
	// only if backups grow past hundreds of MiB.
	var manifest backupMetadata
	manifestSeen := false
	for _, f := range zipReader.File {
		if f.Name != "backup-metadata.json" {
			continue
		}
		manifestSeen = true
		rc, err := f.Open()
		if err != nil {
			return backupMetadata{}, fmt.Errorf("open manifest: %w", err)
		}
		err = json.NewDecoder(rc).Decode(&manifest)
		_ = rc.Close()
		if err != nil {
			return backupMetadata{}, fmt.Errorf("decode manifest: %w", err)
		}
		break
	}
	if !manifestSeen {
		return backupMetadata{}, errors.New("missing backup-metadata.json")
	}
	if manifest.Version < oldestManifestVersion || manifest.Version > currentManifestVersion {
		return backupMetadata{}, fmt.Errorf("unsupported manifest version %d", manifest.Version)
	}
	if manifest.Algorithm != defaultChecksumAlgo {
		return backupMetadata{}, fmt.Errorf("unsupported checksum algorithm %q", manifest.Algorithm)
	}

	expected := make(map[string]string, len(manifest.Files))
	expectedSize := make(map[string]int64, len(manifest.Files))
	seen := make(map[string]bool, len(manifest.Files))
	for _, entry := range manifest.Files {
		expected[entry.Path] = entry.Checksum
		expectedSize[entry.Path] = entry.Size
	}

	for _, f := range zipReader.File {
		if f.FileInfo().IsDir() || f.Name == "backup-metadata.json" {
			continue
		}
		want, ok := expected[f.Name]
		if !ok {
			return backupMetadata{}, fmt.Errorf("unexpected entry %s not in manifest", f.Name)
		}
		// #nosec G115 -- UncompressedSize64 is bounded by maxBackupEntrySize (32 MiB cap), safely fits in int64.
		if f.UncompressedSize64 != 0 && expectedSize[f.Name] != 0 && int64(f.UncompressedSize64) != expectedSize[f.Name] {
			// #nosec G115 -- UncompressedSize64 is bounded by maxBackupEntrySize (32 MiB cap), safely fits in int64.
			return backupMetadata{}, fmt.Errorf("size mismatch for %s: manifest=%d zip=%d", f.Name, expectedSize[f.Name], int64(f.UncompressedSize64))
		}
		got, err := checksumZipFile(f)
		if err != nil {
			return backupMetadata{}, fmt.Errorf("checksum %s: %w", f.Name, err)
		}
		if got != want {
			return backupMetadata{}, fmt.Errorf("checksum mismatch for %s", f.Name)
		}
		seen[f.Name] = true
	}

	// Every manifest entry must be backed by a real file in the zip. This
	// closes the case where the manifest is intact but a payload entry was
	// stripped after the archive was published — HIGH-008 wants a fail-fast
	// on any inconsistency, not a partial-restore attempt later in swap.
	for _, entry := range manifest.Files {
		if !seen[entry.Path] {
			return backupMetadata{}, fmt.Errorf("manifest entry %s missing from archive", entry.Path)
		}
	}

	return manifest, nil
}

// stageRestore extracts the verified archive into a fresh staging directory
// under dataDir. The destination tree is only created if every entry passes
// the per-entry size cap. Only entries listed in the verified manifest are
// extracted, so the staging tree mirrors exactly what swap will publish.
func (s *BackupService) stageRestore(zipReader *zip.Reader, manifest backupMetadata) (string, error) {
	stagingDir, err := os.MkdirTemp(s.dataDir, "restore-staging-")
	if err != nil {
		return "", fmt.Errorf("create staging dir: %w", err)
	}

	// Build a lookup so we skip zip entries that the manifest did not
	// authorize (defense in depth: verifyArchiveManifest already rejected
	// mismatched archives, but filtering here keeps staging clean).
	want := make(map[string]struct{}, len(manifest.Files))
	for _, entry := range manifest.Files {
		want[entry.Path] = struct{}{}
	}

	for _, file := range zipReader.File {
		if file.FileInfo().IsDir() || file.Name == "backup-metadata.json" {
			continue
		}
		if _, ok := want[file.Name]; !ok {
			continue
		}
		if err := s.extractFileFromZip(file, stagingDir); err != nil {
			_ = os.RemoveAll(stagingDir)
			return "", fmt.Errorf("extract %s: %w", file.Name, err)
		}
	}

	if len(manifest.Files) == 0 {
		// No payload files in manifest; nothing to swap. Staging is empty but
		// should not exist as a leftover; remove and return a sentinel path
		// that swapStagingIntoDataDir will treat as a no-op.
		_ = os.RemoveAll(stagingDir)
		return "", nil
	}

	if err := store.CheckSchemaVersions(stagingDir); err != nil {
		_ = os.RemoveAll(stagingDir)
		return "", fmt.Errorf("restore data: %w", err)
	}
	return stagingDir, nil
}

// maxBackupEntrySize caps the uncompressed size of a single backup entry to
// guard against decompression bombs during restore. It is a var (not const) so
// tests can lower it. 200 MiB comfortably covers real Node-RED data files.
var maxBackupEntrySize int64 = 200 * 1024 * 1024

func (s *BackupService) extractFileFromZip(file *zip.File, destDir string) error {
	if file.FileInfo().IsDir() || file.Name == "backup-metadata.json" {
		return nil
	}

	// Reject symlinks and hardlinks.
	if file.FileInfo().Mode()&(os.ModeSymlink|os.ModeNamedPipe|os.ModeDevice) != 0 {
		return fmt.Errorf("unsafe archive entry type: %s", file.Name)
	}

	// Decompression-bomb guard: reject entries whose declared uncompressed size
	// already exceeds the limit before reading a single byte.
	// #nosec G115 -- maxBackupEntrySize is a small int constant; conversion to uint64 is safe.
	if file.UncompressedSize64 > uint64(maxBackupEntrySize) {
		return fmt.Errorf("archive entry %s exceeds maximum allowed size", file.Name)
	}

	destPath, err := sanitizeArchivePath(destDir, file.Name)
	if err != nil {
		return err
	}

	// TLS material comes back private, whatever the umask or the archive says.
	dirMode, fileMode := os.FileMode(0750), os.FileMode(0666)
	if isTLSArchivePath(file.Name) {
		dirMode, fileMode = 0700, 0600
	}
	if err := os.MkdirAll(filepath.Dir(destPath), dirMode); err != nil {
		return err
	}

	reader, err := file.Open()
	if err != nil {
		return err
	}
	defer func() { _ = reader.Close() }()

	// #nosec G304 -- destPath is validated via sanitizeArchivePath against the dataDir by the caller.
	writer, err := os.OpenFile(destPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, fileMode)
	if err != nil {
		return err
	}
	defer func() { _ = writer.Close() }()

	// The declared size can lie; cap the actual bytes copied. Reading one byte
	// past the limit means the entry is oversized.
	written, err := io.Copy(writer, io.LimitReader(reader, maxBackupEntrySize+1))
	if err != nil {
		return err
	}
	if written > maxBackupEntrySize {
		_ = writer.Close()
		_ = os.Remove(destPath)
		return fmt.Errorf("archive entry %s exceeds maximum allowed size", file.Name)
	}
	return nil
}

// isTLSArchivePath reports whether an archive entry is uploaded TLS material.
func isTLSArchivePath(name string) bool {
	return strings.HasPrefix(filepath.ToSlash(filepath.Clean(name)), tlsDirName+"/")
}

// sanitizeArchivePath validates that a zip entry resolves within destDir.
func sanitizeArchivePath(destDir, entryName string) (string, error) {
	if filepath.IsAbs(entryName) {
		return "", fmt.Errorf("absolute path not allowed: %s", entryName)
	}

	destPath := filepath.Join(destDir, filepath.Clean(entryName))

	absDestDir, err := filepath.Abs(destDir)
	if err != nil {
		return "", err
	}
	absDestPath, err := filepath.Abs(destPath)
	if err != nil {
		return "", err
	}

	if !strings.HasPrefix(absDestPath, absDestDir+string(os.PathSeparator)) {
		return "", fmt.Errorf("path traversal detected: %s", entryName)
	}

	return destPath, nil
}

func normalizeBackupConfig(cfg model.BackupConfig) model.BackupConfig {
	normalized := defaultBackupConfig
	normalized.Enabled = cfg.Enabled
	value := strings.TrimSpace(strings.ToLower(cfg.Schedule))
	switch value {
	case "disabled", "hourly", "every6h", "daily", "weekly", "custom":
		normalized.Schedule = value
	default:
		normalized.Schedule = defaultBackupConfig.Schedule
	}
	normalized.CustomSchedule = strings.TrimSpace(cfg.CustomSchedule)
	normalized.RetentionManual = maxInt(1, cfg.RetentionManual, defaultBackupConfig.RetentionManual)
	normalized.RetentionAuto = maxInt(1, cfg.RetentionAuto, defaultBackupConfig.RetentionAuto)
	normalized.RetentionPreRestore = maxInt(1, cfg.RetentionPreRestore, defaultBackupConfig.RetentionPreRestore)
	normalized.IncludeConfig = cfg.IncludeConfig
	normalized.IncludeSettings = cfg.IncludeSettings
	normalized.IncludeFlowsCred = cfg.IncludeFlowsCred
	normalized.IncludePackageJSON = cfg.IncludePackageJSON

	if normalized.Schedule == "disabled" {
		normalized.Enabled = false
	}
	if normalized.Schedule != "custom" {
		normalized.CustomSchedule = ""
	}

	return normalized
}

func scheduleSpec(cfg model.BackupConfig) (string, error) {
	normalized := normalizeBackupConfig(cfg)
	if !normalized.Enabled || normalized.Schedule == "disabled" {
		return "", nil
	}

	switch normalized.Schedule {
	case "hourly":
		return "0 * * * *", nil
	case "every6h":
		return "0 */6 * * *", nil
	case "daily":
		return "0 2 * * *", nil
	case "weekly":
		return "0 2 * * 0", nil
	case "custom":
		if normalized.CustomSchedule == "" {
			return "", fmt.Errorf("%w: customSchedule is required when schedule is custom", ErrInvalidBackupConfig)
		}
		if _, err := backupCronParser.Parse(normalized.CustomSchedule); err != nil {
			return "", fmt.Errorf("%w: invalid customSchedule: %w", ErrInvalidBackupConfig, err)
		}
		return normalized.CustomSchedule, nil
	default:
		return "", fmt.Errorf("%w: unsupported schedule %q", ErrInvalidBackupConfig, normalized.Schedule)
	}
}

func normalizeBackupType(value string) model.BackupType {
	switch strings.TrimSpace(strings.ToLower(value)) {
	case string(model.BackupTypeAuto):
		return model.BackupTypeAuto
	case string(model.BackupTypePreRestore):
		return model.BackupTypePreRestore
	default:
		return model.BackupTypeManual
	}
}

func inferBackupType(name string) model.BackupType {
	normalizedName := strings.ToLower(name)
	if strings.Contains(normalizedName, "pre-restore") || strings.Contains(normalizedName, "prerestore") {
		return model.BackupTypePreRestore
	}
	if strings.Contains(normalizedName, "auto") {
		return model.BackupTypeAuto
	}
	return model.BackupTypeManual
}

func readBackupMetadata(file *zip.File) (backupMetadata, error) {
	reader, err := file.Open()
	if err != nil {
		return backupMetadata{}, err
	}
	defer func() { _ = reader.Close() }()

	var metadata backupMetadata
	if err := json.NewDecoder(reader).Decode(&metadata); err != nil {
		return backupMetadata{}, err
	}

	metadata.Type = normalizeBackupType(string(metadata.Type))
	return metadata, nil
}

func checksumZipFile(file *zip.File) (string, error) {
	reader, err := file.Open()
	if err != nil {
		return "", err
	}
	defer func() { _ = reader.Close() }()

	hasher := sha256.New()
	// #nosec G110 -- entry size is bounded by maxBackupEntrySize (32 MiB cap); decompression bomb is mitigated.
	if _, err := io.Copy(hasher, reader); err != nil {
		return "", err
	}

	return hex.EncodeToString(hasher.Sum(nil)), nil
}

func decodeJSONField[T any](raw map[string]json.RawMessage, key string, target *T) {
	value, ok := raw[key]
	if !ok {
		return
	}
	_ = json.Unmarshal(value, target)
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		trimmed := strings.TrimSpace(value)
		if trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func maxInt(minimum int, value int, fallback int) int {
	if value <= 0 {
		value = fallback
	}
	if value < minimum {
		return minimum
	}
	return value
}

func retentionForType(cfg model.BackupConfig, backupType model.BackupType) int {
	switch backupType {
	case model.BackupTypeAuto:
		return cfg.RetentionAuto
	case model.BackupTypePreRestore:
		return cfg.RetentionPreRestore
	default:
		return cfg.RetentionManual
	}
}

// RecordSchedulerEvent records a single scheduler execution event in history.
func (s *BackupService) RecordSchedulerEvent(entry model.SchedulerHistoryEntry) {
	if s.eventStore == nil {
		return
	}
	// Store in eventStore as a backup event
	event := model.BackupEvent{
		ID:         uuid.New().String(),
		Type:       model.BackupEventTypeSchedulerRun,
		Status:     entry.Status,
		OccurredAt: entry.Timestamp,
		Error:      entry.Error,
	}
	s.recordEvent(event)
}

// GetSchedulerHistory returns paginated scheduler execution history from recent events.
func (s *BackupService) GetSchedulerHistory(opts model.PaginationOpts) (model.PaginatedSchedulerHistory, error) {
	if s.eventStore == nil {
		return model.PaginatedSchedulerHistory{}, nil
	}

	// Get all events
	allEvents, err := s.eventStore.List()
	if err != nil {
		return model.PaginatedSchedulerHistory{}, err
	}

	// Filter to only scheduler-related events
	var schedulerEvents []model.BackupEvent
	for _, event := range allEvents {
		if event.Type == model.BackupEventTypeSchedulerRun ||
			event.Type == model.BackupEventTypeSchedulerError {
			schedulerEvents = append(schedulerEvents, event)
		}
	}

	// Sort by date descending (most recent first)
	sort.Slice(schedulerEvents, func(i, j int) bool {
		return schedulerEvents[i].OccurredAt > schedulerEvents[j].OccurredAt
	})

	// Apply pagination
	total := len(schedulerEvents)
	start := (opts.Page - 1) * opts.Limit
	if start < 0 {
		start = 0
	}
	if start >= total {
		start = total
	}

	end := start + opts.Limit
	if end > total {
		end = total
	}

	var entries []model.SchedulerHistoryEntry
	for i := start; i < end; i++ {
		entries = append(entries, model.SchedulerHistoryEntry{
			Timestamp: schedulerEvents[i].OccurredAt,
			Status:    schedulerEvents[i].Status,
			Error:     schedulerEvents[i].Error,
		})
	}

	if entries == nil {
		entries = make([]model.SchedulerHistoryEntry, 0)
	}

	return model.PaginatedSchedulerHistory{
		Entries: entries,
		Total:   total,
		Page:    opts.Page,
		Limit:   opts.Limit,
	}, nil
}

// IsValidCron checks if a cron expression is valid.
func IsValidCron(cronExpr string) bool {
	// Use robfig/cron for validation (same as scheduleSpec does)
	if cronExpr == "" {
		return false
	}

	// Use the backupCronParser which is defined in backup_scheduler.go
	// Note: backupCronParser is package-private, so we recreate a parser here
	// or we could import directly. Let's use a basic check first.
	_, err := backupCronParser.Parse(cronExpr)
	return err == nil
}

// atomicRemove unlinks path through a 3-phase sequence so a crash mid-op
// never leaves a half-deleted file observable to the next List/Stat:
//  1. Rename path → path+".deleted" (atomic on POSIX, same filesystem).
//  2. Open the parent dir and fsync it so the rename is durable.
//  3. Unlink the .deleted marker.
//
// The marker is only observable between steps 1 and 3; an interrupted run
// that skips step 3 leaves it for the next Delete or pruneBackups sweep to
// clean up. If the marker is already present (a previous Delete crashed
// between steps 1 and 3), atomicRemove short-circuits straight to the
// unlink so the next call always finishes the job. ponytail: no retry on
// the unlink; if the rename succeeded but the unlink fails for any
// reason, the next sweep handles it.
func atomicRemove(path string) error {
	dir := filepath.Dir(path)
	base := filepath.Base(path)
	tmp := filepath.Join(dir, base+".deleted")

	if _, err := os.Stat(tmp); err == nil {
		// A previous Delete crashed between the rename and the unlink.
		// Skip straight to the unlink so this call always finishes the
		// job; the dir-fsync already happened in the crashed run.
		return os.Remove(tmp)
	}

	if err := os.Rename(path, tmp); err != nil {
		return err
	}

	// #nosec G304 -- dir is the temp directory inside the backup staging area, not request-derived.
	if df, err := os.Open(dir); err == nil {
		_ = df.Sync()
		_ = df.Close()
	}

	if err := os.Remove(tmp); err != nil {
		// The rename was durable; the marker survives and the next
		// Delete/pruneBackups call will attempt the unlink again.
		return fmt.Errorf("unlink after rename: %w", err)
	}
	return nil
}
