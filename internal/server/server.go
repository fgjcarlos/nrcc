package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	iofs "io/fs"
	"log"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/fgjcarlos/nrcc/internal/audit"
	"github.com/fgjcarlos/nrcc/internal/config"
	"github.com/fgjcarlos/nrcc/internal/handler"
	"github.com/fgjcarlos/nrcc/internal/metrics"
	"github.com/fgjcarlos/nrcc/internal/middleware"
	"github.com/fgjcarlos/nrcc/internal/model"
	"github.com/fgjcarlos/nrcc/internal/secretenv"
	"github.com/fgjcarlos/nrcc/internal/service"
	setupstate "github.com/fgjcarlos/nrcc/internal/setup"
	"github.com/go-chi/chi/v5"
)

// Server represents the HTTP server configuration
type Server struct {
	router             *chi.Mux
	authSvc            *service.AuthService
	processManager     *service.ProcessManager
	hostSvc            *service.HostService
	envSvc             *service.EnvService
	updateSvc          *service.UpdateService
	backupSvc          *service.BackupService
	librarySvc         *service.LibraryService
	auditSvc           *audit.Service
	envHandler         *handler.EnvHandler
	dockerHandler      *handler.DockerHandler
	configHandler      *handler.ConfigHandler
	settingsHandler    *handler.SettingsHandler
	configApplyHandler *handler.ConfigApplyHandler
	flowHandler        *handler.FlowHandler
	systemHandler      *handler.SystemHandler
	metricsCollector   *metrics.MetricsCollector
	metricsBuffer      *service.MetricsBuffer
	metricsSampler     *service.MetricsSampler
	flowVersionSvc     *service.FlowVersionService
	runtimeLogsHandler *handler.RuntimeLogsHandler
	httpLogger         *slog.Logger
	ctx                context.Context
	cancel             context.CancelFunc
	shutdownCh         chan struct{}
}

func initAuditService(dataDir string, reportf func(string, ...any)) *audit.Service {
	svc, err := audit.NewService(dataDir)
	if err != nil {
		reportf("audit initialization failed: %v", err)
		return nil
	}
	return svc
}

// metricsArePublic reports whether the Prometheus /metrics endpoint should
// be served unauthenticated. Default is false — the endpoint is
// fingerprintable and the login-failure counter is a brute-force oracle.
// Set NRCC_METRICS_PUBLIC=true to restore the previous open behaviour, for
// example when the metrics port is bound to a private network.
func metricsArePublic() bool {
	return strings.EqualFold(os.Getenv("NRCC_METRICS_PUBLIC"), "true")
}

// NewServer creates and configures a new server
func NewServer(authSvc *service.AuthService) *Server {
	return NewServerWithConfig(authSvc, Config{DataDir: "./data", HTTPLogger: NewDefaultHTTPLogger()})
}

// NewServerWithConfig creates and configures a new server.
func NewServerWithConfig(authSvc *service.AuthService, cfg Config) *Server {
	if cfg.HTTPLogger == nil {
		panic("server: nil HTTP logger")
	}
	dataDir := cfg.DataDir
	r := chi.NewRouter()

	// Global middleware — Recoverer MUST be first so it wraps every downstream
	// middleware and handler. A panic inside SecurityHeaders, CORS, or Logger
	// would otherwise escape and drop the connection.
	r.Use(middleware.Recoverer)
	r.Use(middleware.RequestID)
	r.Use(middleware.Logger(cfg.HTTPLogger))
	r.Use(middleware.SecurityHeaders)
	r.Use(middleware.CORS(cfg.CORS))
	r.Use(middleware.BodyLimitMiddleware(middleware.DefaultBodyLimitConfig()))

	// Initialize handlers
	authHandler := handler.NewAuthHandler(authSvc)
	setupTokenPath := filepath.Join(dataDir, setupstate.SetupTokenFileName)
	// Unattended installs may create the first admin from the environment.
	envAdminCreated, envAdminErr := authSvc.BootstrapAdminFromEnv(os.Getenv("NRCC_ADMIN_USERNAME"), secretenv.Getenv("NRCC_ADMIN_PASSWORD"))
	if envAdminErr != nil {
		log.Printf("admin bootstrap from environment skipped: %v", envAdminErr)
	} else if envAdminCreated {
		log.Printf("created the first administrator from NRCC_ADMIN_USERNAME")
	}
	users, usersErr := authSvc.GetAllUsers()
	if usersErr != nil && !errors.Is(usersErr, iofs.ErrNotExist) {
		log.Printf("auth setup token unavailable: failed to inspect user configuration: %v", usersErr)
	} else {
		token, err := setupstate.EnsureTokenFile(setupTokenPath, len(users) > 0)
		if err != nil {
			log.Printf("auth setup token unavailable: %v", err)
		} else if len(users) == 0 && token.Raw != "" {
			// Never log the credential itself: only where to read it.
			log.Printf("auth setup token file: %s (mode 0600; read it with: docker compose exec -u node-red nrcc cat %s)", setupTokenPath, setupTokenPath)
		}
	}
	authHandler.SetSetupTokenPath(setupTokenPath)
	if window, err := setupstate.ParseWindow(os.Getenv("NRCC_SETUP_WINDOW")); err != nil {
		log.Printf("first-run setup window disabled: %v", err)
	} else if window > 0 && (usersErr == nil || errors.Is(usersErr, iofs.ErrNotExist)) && len(users) == 0 {
		end := time.Now().Add(window)
		authHandler.SetSetupWindow(end)
		log.Printf("first-run setup window open until %s: the first visitor can create the administrator without the setup token", end.Format(time.RFC3339)) //nolint:gosec // G706 formatted time.Time, not raw input.
	}
	hostSvc := service.NewHostService(dataDir)
	configSvc := service.NewConfigServiceWithHost(dataDir, hostSvc)
	// Node-RED only serves the public images directory; publish validated
	// images and retire the legacy httpStatic "uploads" that exposed every file.
	if err := configSvc.MigratePublicUploads(); err != nil {
		log.Printf("WARN: public uploads migration failed: %v", err)
	}
	configHandler := handler.NewConfigHandler(configSvc)
	settingsHandler := handler.NewSettingsHandler(configSvc)
	presetsHandler := handler.NewPresetsHandler()
	systemHandler := handler.NewSystemHandler()
	systemHandler.SetEdgeMode(config.EdgeMode())
	bootstrapHandler := handler.NewBootstrapHandler(hostSvc)

	// MFA service + handler. Wires the auth flow so enrolled users
	// get the second-factor challenge at login.
	mfaSvc := service.NewMfaService(dataDir, authSvc)
	authHandler.SetMfaService(mfaSvc)
	mfaHandler := handler.NewMfaHandler(mfaSvc, authSvc)

	// Initialize MetricsBuffer (120-entry ring buffer) and sampler (30s interval)
	metricsBuffer := service.NewMetricsBuffer(120)
	metricsSampler := service.NewMetricsSampler(metricsBuffer, 30*time.Second)
	systemHandler.SetMetricsBuffer(metricsBuffer)

	// Phase 6 handlers
	encKey := secretenv.Getenv("NRCC_ENCRYPTION_KEY")
	backupSvc := service.NewBackupService(dataDir)
	backupHandler := handler.NewBackupHandler(backupSvc)
	resticConfigSvc := service.NewResticConfigService(dataDir, encKey)
	if err := backupSvc.SetResticConfigService(resticConfigSvc); err != nil {
		// Persisted config errors are deliberately not logged: malformed data and
		// tool errors must never echo repository URLs or credentials.
		log.Printf("backup: Restic configuration unavailable; remote provider disabled")
	}
	if err := service.ValidateSecret("NRCC_ENCRYPTION_KEY", encKey); err != nil {
		log.Fatalf("Encryption key error: %v", err)
	}
	// When the operator boots the binary without an encryption key
	// but the persisted config already contains env vars flagged
	// Encrypted: true, those entries are at rest in cleartext. Surface
	// the count so the operator can either set a key and restart, or
	// rotate the key after wiping the existing entries. The new
	// fail-closed write path means new writes will be rejected, but
	// the pre-existing plaintext stays in config.json until removed.
	if encKey == "" {
		log.Printf("WARN: NRCC_ENCRYPTION_KEY is empty: MFA enrollment is refused (TOTP seeds are encrypted with it), and existing encrypted MFA seeds cannot be read until it is set")
		if cfg, cfgErr := configSvc.Get(); cfgErr == nil {
			count := countEncryptedEntries(cfg.EnvVars)
			if count > 0 {
				log.Printf("WARN: NRCC_ENCRYPTION_KEY is empty but %d encrypted entry(ies) exist in config.json — they are stored as plaintext. Set NRCC_ENCRYPTION_KEY, restart, and consider rotating the key after wiping the affected entries", count)
			}
		} else {
			log.Printf("WARN: could not load config to scan for plaintext encrypted entries: %v", cfgErr)
		}
	}
	envSvc := service.NewEnvService(configSvc, encKey)
	// One-time startup step: persist the legacy env type vocabulary and encrypt
	// legacy plaintext secrets so GET /api/env never has to write.
	if err := envSvc.MigrateStoredEnv(); err != nil {
		log.Printf("WARN: could not migrate stored environment variables: %v", err)
	}
	envHandler := handler.NewEnvHandler(envSvc, dataDir) // TAREA 2c: Pass dataDir
	// Wire the security-posture endpoint dependencies.
	systemHandler.SetEnvService(envSvc)
	systemHandler.SetDataDir(dataDir)
	systemHandler.SetAuthService(authSvc)
	systemHandler.SetMfaService(mfaSvc)
	flowSvc := service.NewFlowService(dataDir)
	flowVersionSvc := service.NewFlowVersionService(dataDir)
	flowVersionSvc.StartPolling()
	flowHandler := handler.NewFlowHandler(flowSvc)
	runtimeLogsHandler := handler.NewRuntimeLogsHandler(nil)
	flowHandler.SetVersionService(flowVersionSvc)
	flowHandler.SetDataDir(dataDir)
	dashboardHandler := handler.NewDashboardHandler(service.NewDashboardService(dataDir))
	librarySvc := service.NewLibraryService(dataDir)
	libraryHandler := handler.NewLibraryHandler(librarySvc)
	updateSvc := service.NewUpdateService(dataDir)
	// Wire the backup engine so pre-update backups are real archives, not placeholders.
	updateSvc.SetBackupCreator(backupSvc)
	updateHandler := handler.NewUpdateHandler(updateSvc)
	filesHandler := handler.NewFilesHandler(dataDir)
	tlsHandler := handler.NewTLSHandler(configSvc)
	dockerHandler := handler.NewDockerHandler()
	// DockerService powers the native-host container endpoints
	// (status, info, restart, stop) when nrcc itself runs natively.
	// The handler is the only consumer; the service is intentionally
	// stateless so a single instance is safe to share.
	dockerSvc := service.NewDockerService()
	dockerHandler.SetDockerService(dockerSvc)

	// Initialize audit service first so the apply pipeline
	// can be wired to a real audit hook instead of a
	// nil-tolerant placeholder. AuditService tolerates a degraded
	// init — when NewService returns nil the apply service still
	// runs, audit events just disappear into the void.
	auditSvc := initAuditService(dataDir, log.Printf)
	if envAdminCreated {
		auditSvc.Log(&http.Request{}, "system", "SYSTEM_SETUP", strings.ToLower(strings.TrimSpace(os.Getenv("NRCC_ADMIN_USERNAME"))), "ok", map[string]string{"method": "env"})
	}

	// Apply pipeline. The apply service runs
	// the validate → backup → atomic write → audit transaction;
	// the coordinator wraps it with single-flight concurrency
	// keyed on the live settings.js path so overlapping
	// structured + raw saves cannot race the backup stage.
	//
	// The audit.Service.Log signature returns an Outcome value;
	// the apply service's AuditHookFunc is void-returning so we
	// adapt here. Outcome is intentionally discarded — the apply
	// transaction never gates on audit success (audit is
	// observability, not a critical-path dependency).
	var applyAuditHook service.AuditHookFunc
	if auditSvc != nil {
		applyAuditHook = func(r *http.Request, actor, action, target, result string, meta map[string]string) {
			auditSvc.Log(r, actor, action, target, result, meta)
		}
	}
	applySvc := service.NewApplyService(configSvc, applyAuditHook)
	var server *Server
	applyCoordinator := service.NewRuntimeApplyCoordinator(applySvc, serverApplyResolver(hostSvc.Detect, func() *service.ProcessManager {
		if server != nil {
			return server.processManager
		}
		return nil
	}, service.NewSystemdManager(), dockerSvc))
	bootstrapHandler.SetLaunchPort(func() int {
		if server == nil || server.processManager == nil {
			return 0
		}
		return server.processManager.EffectiveRuntimePort()
	})
	if _, err := service.EditorPublicURL(); err != nil {
		log.Printf("WARN: %v; the value is ignored", err)
	}
	// Install / uninstall activate the library in settings.js through the
	// apply coordinator while the managed Node-RED runs.
	librarySvc.SetSettingsUpdater(service.LibrarySettingsUpdater(applyCoordinator, configSvc, func() bool {
		if server == nil || server.processManager == nil {
			return false
		}
		pm := server.processManager
		return pm.Status().Status == "running"
	}))
	localLibrarySvc := service.NewLocalLibraryService(dataDir, configSvc, applyCoordinator, func() bool {
		return server != nil && server.processManager != nil && server.processManager.Status().Status == "running"
	})
	localLibraryHandler := handler.NewLocalLibraryHandler(localLibrarySvc)
	dashboardHandler.SetAccessService(service.NewDashboardAccessService(service.NewDashboardService(dataDir), configSvc, applyCoordinator))
	configHandler.SetApplyCoordinator(applyCoordinator)
	settingsHandler.SetApplyCoordinator(applyCoordinator)
	configApplyHandler := handler.NewConfigApplyHandler(configSvc, applyCoordinator)

	authHandler.SetAuditService(auditSvc)
	configHandler.SetAuditService(auditSvc)
	settingsHandler.SetAuditService(auditSvc)
	configApplyHandler.SetAuditService(auditSvc)
	backupHandler.SetAuditService(auditSvc)
	envHandler.SetAuditService(auditSvc)
	updateHandler.SetAuditService(auditSvc)
	filesHandler.SetAuditService(auditSvc)
	tlsHandler.SetAuditService(auditSvc)
	flowHandler.SetAuditService(auditSvc)
	// One RateLimiter for the whole auth surface. Two instances would keep
	// independent in-memory bucket maps while persisting to the same
	// ratelimit.json, so each could overwrite the other's buckets from a
	// stale map and drop lockouts.
	rateLimiter := middleware.NewRateLimiter(dataDir)
	authHandler.SetRateLimiter(rateLimiter)
	mfaHandler.SetAuditService(auditSvc)
	// MFA verify shares the auth surface's rate limiter instance so
	// the per-IP and per-user buckets used by /api/auth/login also
	// cover /api/auth/mfa/verify. Constructed once and shared.
	mfaHandler.SetRateLimiter(rateLimiter)

	// Initialize metrics collector and wire into handlers
	metricsCollector := metrics.NewCollector()
	authHandler.SetLoginMetrics(metricsCollector)
	backupHandler.SetBackupMetrics(metricsCollector)
	libraryHandler.SetLibraryMetrics(metricsCollector)
	updateHandler.SetUpdateMetrics(metricsCollector)

	// Public routes (no auth required)
	// GetHealth replaces the old inline closure; it returns status + uptime +
	// restartCount (the durable cumulative counter, not the backoff one).
	r.Get("/api/health", systemHandler.GetHealth)
	r.Get("/healthz", healthz(func() bool {
		pm := server.processManager
		return pm != nil && pm.RestartBudgetExhausted()
	}))
	// Public image assets referenced by Node-RED's editorTheme. The handler
	// verifies content bytes and refuses to serve non-images.
	r.Get("/uploads/{name}", filesHandler.ServeImage)

	// /metrics is gated by default — it leaks login-failure counters
	// (a brute-force oracle) and Go runtime fingerprinting data. Operators
	// who run Prometheus on a private network can opt out with
	// NRCC_METRICS_PUBLIC=true. The route is therefore conditionally
	// registered in the public group or the auth group below.
	if metricsArePublic() {
		r.Get("/metrics", metricsCollector.Handler().ServeHTTP)
	}

	// Auth routes (public and protected mixed)
	r.Route("/api/auth", func(r chi.Router) {
		// Public auth endpoints
		r.Get("/status", authHandler.GetStatus)
		r.Post("/setup", authHandler.Setup)
		r.Post("/login", authHandler.Login)
		r.Post("/refresh", authHandler.Refresh)
		r.Post("/mfa/verify", mfaHandler.Verify)

		// Protected auth endpoints
		r.Group(func(r chi.Router) {
			r.Use(middleware.Auth(authSvc))
			r.Get("/me", authHandler.GetMe)
			r.Post("/logout", authHandler.Logout)
			r.With(middleware.RequireAdmin).Get("/users", authHandler.GetUsers)
			r.With(middleware.RequireAdmin).Post("/users", authHandler.CreateUser)
			r.With(middleware.RequireAdmin).Delete("/users/{id}", authHandler.DeleteUser)
			r.With(middleware.RequireAdmin).Patch("/users/{id}", authHandler.UpdateUser)
			// Self-or-admin: a user may change their own password; an admin
			// may change anyone's. The target is the path {id}; the
			// middleware extractor below pulls it from the route context.
			r.With(middleware.RequireSelfOrAdmin(changePasswordTarget)).Patch("/users/{id}/password", authHandler.ChangePassword)
			r.Post("/mfa/enroll", mfaHandler.Enroll)
			r.Post("/mfa/enroll/confirm", mfaHandler.EnrollConfirm)
			// Self-or-admin: target userId lives in the request body, so the
			// extractor peeks and restores r.Body. See mfaDisableTarget.
			r.With(middleware.RequireSelfOrAdmin(mfaDisableTarget)).Post("/mfa/disable", mfaHandler.Disable)
			r.Get("/mfa/status", mfaHandler.Status)
		})
	})

	// Protected routes (auth middleware applied)
	r.Group(func(r chi.Router) {
		r.Use(middleware.Auth(authSvc))
		// Baseline per-IP throttle for every authenticated route. A valid JWT
		// was previously enough to hammer any endpoint unthrottled.
		// Generous enough for normal dashboard polling; expensive
		// endpoints below get their own tighter caps.
		r.Use(middleware.RateLimitIP(300, time.Minute))

		// When NRCC_METRICS_PUBLIC is not set, /metrics requires
		// the same JWT as every other authenticated route. A Prometheus
		// scrape config can supply the bearer token directly.
		if !metricsArePublic() {
			r.Get("/metrics", metricsCollector.Handler().ServeHTTP)
		}

		// Config routes
		r.Route("/api/config", func(r chi.Router) {
			r.Get("/", configHandler.GetConfig)
			r.With(middleware.RequireAdmin).Post("/", configHandler.SaveConfig)
			r.Get("/default", configHandler.GetDefaultConfig)
			r.Post("/validate", configHandler.ValidateConfig)
			// Structured + raw apply
			// endpoints share the single-flight apply
			// coordinator with the existing SaveConfig +
			// SaveRaw routes so a settings.js mutation can
			// only be in flight from one place at a time.
			r.With(middleware.RequireAdmin).Post("/apply", configApplyHandler.ApplyStructured)
			r.With(middleware.RequireAdmin).Post("/apply/raw", configApplyHandler.ApplyRaw)
			// TLS key/cert/CA upload: private files under <dataDir>/tls, never uploads.
			r.With(middleware.RateLimitIP(30, time.Hour), middleware.RequireAdmin).Post("/tls/{kind}", tlsHandler.PostUpload)
		})

		r.Route("/api/settings", func(r chi.Router) {
			// MEDIUM-016: settings.js carries adminAuth hashes and secrets.
			// Both reads and writes are admin-only on the router.
			r.With(middleware.RequireAdmin).Get("/raw", settingsHandler.GetRaw)
			r.With(middleware.RequireAdmin).Post("/raw", settingsHandler.SaveRaw)
		})

		// Curated presets. Admin-only like /api/settings/raw:
		// the preview takes and returns settings.js source, and the confirmed
		// write goes through POST /api/settings/raw.
		r.Route("/api/presets", func(r chi.Router) {
			r.With(middleware.RequireAdmin).Get("/", presetsHandler.List)
			r.With(middleware.RequireAdmin).Post("/{id}/preview", func(w http.ResponseWriter, r *http.Request) {
				presetsHandler.Preview(w, r, chi.URLParam(r, "id"))
			})
		})

		r.Route("/api/bootstrap", func(r chi.Router) {
			r.Get("/status", bootstrapHandler.GetStatus)
		})

		// Raw Node-RED runtime logs contain untrusted application data and are admin-only.
		r.With(middleware.RequireAdmin).Get("/api/logs", runtimeLogsHandler.History)
		r.With(middleware.RequireAdmin).Get("/api/logs/stream", runtimeLogsHandler.Stream)

		// System routes
		r.Get("/api/system/info", systemHandler.GetSystemInfo)
		r.Get("/api/system/history", systemHandler.GetSystemHistory)
		// Dashboard restart/start/stop buttons were hitting the SPA
		// fallback (200 HTML) instead of a real handler. Wire them to the
		// SystemHandler's runtime controls (admin-only — these mutate the
		// managed Node-RED process).
		r.With(middleware.RequireAdmin).Post("/api/runtime/restart", systemHandler.RestartNodeRed)
		r.With(middleware.RequireAdmin).Post("/api/runtime/start", systemHandler.StartNodeRed)
		r.With(middleware.RequireAdmin).Post("/api/runtime/stop", systemHandler.StopNodeRed)
		r.Get("/api/runtime/history", systemHandler.GetRuntimeHistory)
		// Backs the SecurityPostureCard. Returns the four
		// boolean/count chips that surface the silent-degradation failure
		// mode (encrypted env vars written in clear when
		// NRCC_ENCRYPTION_KEY is missing).
		r.With(middleware.RequireAdmin).Get("/api/system/security-posture", systemHandler.GetSecurityPosture)

		// Backup routes — reads are open to any authenticated user; all
		// state-mutating operations require the admin role.
		r.Route("/api/backups", func(r chi.Router) {
			r.Get("/", backupHandler.GetBackups)
			r.With(middleware.RateLimitIP(10, time.Hour), middleware.RequireAdmin).Post("/", backupHandler.PostBackup)
			r.Get("/status", backupHandler.GetBackupStatus)
			r.Get("/observability", backupHandler.GetBackupObservability)
			r.Get("/storage", backupHandler.GetBackupStorage)
			r.Get("/config", backupHandler.GetBackupConfig)
			r.With(middleware.RequireAdmin).Post("/config", backupHandler.PostBackupConfig)
			r.Route("/restic", func(r chi.Router) {
				r.With(middleware.RequireAdmin).Get("/status", backupHandler.GetResticStatus)
				r.With(middleware.RequireAdmin).Put("/retention", backupHandler.PutResticRetention)
				r.With(middleware.RequireAdmin).Get("/config", backupHandler.GetResticConfig)
				r.With(middleware.RequireAdmin).Put("/config", backupHandler.PutResticConfig)
				r.With(middleware.RateLimitIP(10, time.Hour), middleware.RequireAdmin).Post("/initialize", backupHandler.InitializeRestic)
				r.With(middleware.RateLimitIP(10, time.Hour), middleware.RequireAdmin).Post("/test", backupHandler.TestResticConnection)
			})
			r.Get("/provider", backupHandler.GetBackupProvider)
			// Remote-snapshot list exposes provider name, snapshot ids,
			// timestamps, and the remote repository layout. The neighbouring
			// GetBackupProvider already treats this as fingerprintable, so the
			// same protection applies here. Admin-only.
			r.With(middleware.RequireAdmin).Get("/provider/snapshots", backupHandler.ListProviderSnapshots)
			r.With(middleware.RateLimitIP(10, time.Hour), middleware.RequireAdmin).Post("/provider/restore", backupHandler.RestoreProviderSnapshot)
			r.Get("/{id}", backupHandler.GetBackupDetail)
			r.With(middleware.RequireAdmin).Delete("/{id}", backupHandler.DeleteBackup)
			// The archive contains cc-users.json (bcrypt hashes) plus
			// flows_cred.json. A viewer must not be able to download it.
			r.With(middleware.RequireAdmin).Get("/{id}/download", backupHandler.DownloadBackup)
			r.With(middleware.RateLimitIP(10, time.Hour), middleware.RequireAdmin).Post("/{id}/restore", backupHandler.RestoreBackup)
		})

		// Scheduler routes
		r.Route("/api/scheduler", func(r chi.Router) {
			r.With(middleware.RequireAdmin).Post("/config", backupHandler.PostSchedulerConfig)
			r.Get("/history", backupHandler.GetSchedulerHistory)
		})

		// Storage routes
		r.Route("/api/storage", func(r chi.Router) {
			r.With(middleware.RequireAdmin).Patch("/retention", backupHandler.PatchStorageRetention)
		})

		// Environment variable routes
		r.Route("/api/env", func(r chi.Router) {
			r.Get("/", envHandler.GetEnv)
			r.Get("/effective", envHandler.GetEffectiveEnv)
			r.With(middleware.RequireAdmin).Post("/apply", envHandler.ApplyEnv)
			r.With(middleware.RequireAdmin).Post("/", envHandler.PostEnv)
			r.With(middleware.RequireAdmin).Post("/bulk", envHandler.BulkEnv)
			r.With(middleware.RequireAdmin).Post("/import-from-node-red", envHandler.ImportFromNodeRedEnv)
			r.With(middleware.RequireAdmin).Delete("/{key}", envHandler.DeleteEnv)
			// GET /api/env/dotenv returns the raw .env file unfiltered,
			// defeating the masking that GET /api/env applies. The endpoint
			// exists to power DotenvEditor.tsx; the same caller already
			// requires admin for the structured env surface, so require it
			// here too.
			r.With(middleware.RequireAdmin).Get("/dotenv", envHandler.GetDotenv) // TAREA 2c: Read .env file
			r.With(middleware.RequireAdmin).Put("/dotenv", envHandler.PutDotenv) // TAREA 2c: Write .env file
		})

		// Flow routes
		r.Route("/api/flows", func(r chi.Router) {
			r.Get("/", flowHandler.GetFlows)
			// The export is the raw flows.json; admin-only.
			r.With(middleware.RequireAdmin).Get("/export", flowHandler.ExportFlows)
			r.Get("/versions", flowHandler.GetVersions)
			r.With(middleware.RequireAdmin).Post("/versions", flowHandler.PostSnapshot)
			r.Get("/versions/{from}/diff/{to}", flowHandler.GetVersionDiff)
			r.With(middleware.RequireAdmin).Post("/versions/{id}/revert", flowHandler.PostRevert)
			r.Get("/{id}/metrics", flowHandler.GetFlowMetrics)
			r.Get("/{id}", flowHandler.GetFlow)
		})

		// Dashboard discovery route
		r.Get("/api/dashboards/discovery", dashboardHandler.GetDiscovery)
		r.With(middleware.RequireAdmin).Post("/api/dashboards/access", dashboardHandler.ApplyAccess)

		r.Route("/api/libraries", func(r chi.Router) {
			r.Get("/", libraryHandler.GetLibraries)
			r.Get("/defaults", libraryHandler.GetDefaultPackages)
			r.With(middleware.RequireAdmin).Get("/local", localLibraryHandler.List)
			r.With(middleware.RateLimitIP(30, time.Hour), middleware.RequireAdmin).Put("/local/{alias}", localLibraryHandler.Register)
			r.With(middleware.RequireAdmin).Delete("/local/{alias}", localLibraryHandler.Remove)
			// npm install shells out and is slow — tightest cap on the router.
			r.With(middleware.RateLimitIP(5, time.Hour), middleware.RequireAdmin).Post("/install", libraryHandler.PostInstall)
			r.With(middleware.RateLimitIP(60, time.Hour)).Post("/search", libraryHandler.PostSearch)
			r.With(middleware.RequireAdmin).Delete("/{name}", libraryHandler.DeleteLibrary)
			// Proxies the npm registry; unthrottled it is a registry enumeration oracle.
			r.With(middleware.RateLimitIP(60, time.Hour)).Get("/{name}/check", libraryHandler.GetLibraryCheck)
			// Registry and GitHub lookups are cached in the service for hours.
			r.With(middleware.RateLimitIP(120, time.Hour)).Get("/updates", libraryHandler.GetLibraryUpdates)
			r.With(middleware.RateLimitIP(120, time.Hour)).Get("/{name}/changelog", libraryHandler.GetLibraryChangelog)
			r.With(middleware.RateLimitIP(5, time.Hour), middleware.RequireAdmin).Post("/{name}/update", libraryHandler.PostLibraryUpdate)
		})

		// Update routes
		r.Route("/api/updates", func(r chi.Router) {
			r.Get("/status", updateHandler.GetStatus)
			r.Get("/check", updateHandler.GetCheck)
			r.Get("/state", updateHandler.GetState)
			r.With(middleware.RateLimitIP(5, time.Hour), middleware.RequireAdmin).Post("/apply", updateHandler.PostApply)
			r.Get("/history", updateHandler.GetHistory)
		})

		// Files routes
		r.Route("/api/files", func(r chi.Router) {
			r.Get("/", filesHandler.GetList)
			r.With(middleware.RateLimitIP(30, time.Hour), middleware.RequireAdmin).Post("/upload", filesHandler.PostUpload)
			r.Get("/{name}/download", filesHandler.DownloadFile)
			r.With(middleware.RequireAdmin).Delete("/{name}", filesHandler.DeleteFile)
		})

		// Docker routes — only the read-only /status endpoint survives;
		// the dashboard's status card consumes it. Restart, stop and
		// engine-info endpoints were removed because they were structurally
		// meaningless under the docker-first model (nrcc would kill its own
		// host).
		r.Route("/api/docker", func(r chi.Router) {
			r.Get("/status", dockerHandler.GetStatus)
		})
	})

	server = &Server{
		router:             r,
		authSvc:            authSvc,
		hostSvc:            hostSvc,
		envSvc:             envSvc,
		updateSvc:          updateSvc,
		backupSvc:          backupSvc,
		librarySvc:         librarySvc,
		auditSvc:           auditSvc,
		envHandler:         envHandler,
		dockerHandler:      dockerHandler,
		configHandler:      configHandler,
		settingsHandler:    settingsHandler,
		configApplyHandler: configApplyHandler,
		flowHandler:        flowHandler,
		systemHandler:      systemHandler,
		metricsCollector:   metricsCollector,
		metricsBuffer:      metricsBuffer,
		metricsSampler:     metricsSampler,
		flowVersionSvc:     flowVersionSvc,
		runtimeLogsHandler: runtimeLogsHandler,
		httpLogger:         cfg.HTTPLogger,
	}

	// Create a cancellable context for the server lifecycle
	server.ctx, server.cancel = context.WithCancel(context.Background())

	// Initialize shutdown channel (buffered to prevent goroutine leak)
	server.shutdownCh = make(chan struct{}, 1)

	// Start the scheduler for session maintenance and automatic backups.
	backupSvc.ScheduleRefreshSessionPruning(authSvc.PruneSessions)
	backupSvc.Start(server.ctx)

	// Start the update service polling goroutine
	server.updateSvc.Start(server.ctx)

	// Start the metrics sampler goroutine (samples CPU/mem/disk every 30s)
	go server.metricsSampler.Start(server.ctx)

	// SPA fallback (must be last)
	r.Handle("/*", SPAHandler(embedFS))

	return server
}

// Shutdown gracefully shuts down the server and its services
func (s *Server) Shutdown() {
	if s.cancel != nil {
		s.cancel()
	}
	if s.updateSvc != nil {
		_ = s.updateSvc.Shutdown(context.Background())
		s.updateSvc.Stop()
	}
	if s.flowVersionSvc != nil {
		s.flowVersionSvc.Stop()
	}
}

// GetShutdownChannel returns the shutdown channel for handler-triggered shutdown signals
func (s *Server) GetShutdownChannel() chan struct{} {
	return s.shutdownCh
}

// SetProcessManager sets the ProcessManager for runtime routes
// ReportDefaultPackages hands the boot-time outcome of the default packages
// to the Libraries page and records each attempted install in
// the audit log.
func (s *Server) ReportDefaultPackages(results []service.DefaultPackageResult) {
	if s.librarySvc != nil {
		s.librarySvc.SetDefaultPackageResults(results)
	}
	for _, r := range results {
		if !r.Attempted() {
			continue
		}
		meta := map[string]string{"spec": r.Spec}
		if r.Error != "" {
			meta["error"] = r.Error
		}
		result := "ok"
		if r.Outcome == service.DefaultPackageFailed {
			result = "fail"
		}
		s.auditSvc.Log(&http.Request{}, "system", "LIBRARY_DEFAULT_INSTALL", r.Name, result, meta)
	}
}

func (s *Server) SetProcessManager(pm *service.ProcessManager) {
	s.processManager = pm
	if s.updateSvc != nil {
		s.updateSvc.SetProcessManager(pm)
	}
	// Wire env vars into the process so they're injected on every node-red start
	pm.SetEnvService(s.envSvc)
	if s.runtimeLogsHandler != nil {
		s.runtimeLogsHandler.SetProcessManager(pm)
	}
	// Wire process manager into env handler: it reports pending restarts and
	// restarts node-red once on POST /api/env/apply
	s.envHandler.SetProcessManager(pm)
	s.envHandler.SetReadinessProbe(func(ctx context.Context) error { return probeRestoredNodeRed(ctx, pm) })
	// Wire process manager into config handler so a successful SaveConfig
	// auto-restarts Node-RED and the new settings.js is actually picked up
	// by the running process.
	if s.configHandler != nil {
		s.configHandler.SetProcessManager(pm)
	}
	if s.settingsHandler != nil {
		s.settingsHandler.SetProcessManager(pm)
	}
	if s.configApplyHandler != nil {
		s.configApplyHandler.SetProcessManager(pm)
	}
	if s.flowHandler != nil {
		s.flowHandler.SetProcessManager(pm)
	}
	// Wire process manager into metrics collector for runtime status gauges
	if s.metricsCollector != nil {
		s.metricsCollector.SetProcessManager(pm)
	}
	// Wire process manager into system handler for runtime history endpoint
	if s.systemHandler != nil {
		s.systemHandler.SetProcessManager(pm)
	}
	// Wire the lifecycle hooks into the backup service so a restore can
	// quiesce Node-RED and restart it after files are swapped into dataDir.
	// Both stops are best-effort; failure is recorded in the backup event
	// stream but does not roll back a successful restore.
	if s.backupSvc != nil {
		stop := func() error { return pm.Stop(context.Background()) }
		start := pm.Start
		s.backupSvc.SetRestoreHooks(stop, func() error {
			if err := start(); err != nil {
				return err
			}
			return nil
		})
		// A restore replaces package.json and everything NRCC owns, so
		// node_modules is rebuilt from the restored manifest and the restore
		// only reports success once Node-RED answers again.
		backupDir := s.backupSvc.DataDir()
		s.backupSvc.SetRestoreRecoveryHooks(
			func(ctx context.Context) error {
				return service.NewNpmPackageManager(backupDir).InstallDependencies(ctx)
			},
			func(ctx context.Context) error {
				return probeRestoredNodeRed(ctx, pm)
			},
		)
	}
	// Wire the library service so npm install/uninstall reloads a running
	// Node-RED process. Restart failures propagate to the caller; otherwise
	// the UI would claim the node set is active when only package.json changed.
	if s.librarySvc != nil {
		start := pm.Start
		s.librarySvc.SetNodeRedRestart(func() error {
			if pm.Status().Status != "running" {
				return nil
			}
			if err := pm.Stop(context.Background()); err != nil {
				return err
			}
			return start()
		})
	}
}

// ServeHTTP implements http.Handler
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.router.ServeHTTP(w, r)
}

// countEncryptedEntries returns the number of persisted env vars flagged
// Encrypted: true. Used at startup to surface a WARN when the binary
// boots without NRCC_ENCRYPTION_KEY but the config still contains entries
// that would be at rest in cleartext.
func countEncryptedEntries(envVars []model.EnvVar) int {
	n := 0
	for _, ev := range envVars {
		if ev.Encrypted {
			n++
		}
	}
	return n
}

// changePasswordTarget extracts the target user id from the {id} path
// parameter for PATCH /api/auth/users/{id}/password. Returned alongside
// ok so RequireSelfOrAdmin can reject requests where the path is missing
// the id entirely.
func changePasswordTarget(r *http.Request) (string, bool) {
	id := chi.URLParam(r, "id")
	return id, id != ""
}

// mfaDisableTarget extracts the target user id from the JSON body of
// POST /api/auth/mfa/disable. The body is read, decoded, and restored so
// the handler sees the same bytes; the extractor runs once at middleware
// dispatch and the handler runs once at serve time.
//
// Reading the body twice is cheap: the payload is a small JSON control
// plane message. We refuse to follow up with the service if the JSON is
// unparseable, returning ok=false so the middleware produces a clean 403
// rather than letting a malformed request reach the handler and crash.
//
// userId is optional in the API: without it the target is the caller.
func mfaDisableTarget(r *http.Request) (string, bool) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return "", false
	}
	r.Body = io.NopCloser(bytes.NewReader(body))

	var req struct {
		UserID string `json:"userId"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		return "", false
	}
	if claims := middleware.ClaimsFromContext(r); req.UserID == "" && claims != nil {
		return claims.UserID, true // the handler defaults to the caller too
	}
	return req.UserID, true
}

// healthz answers the container health check: 503 once a managed Node-RED
// has exhausted its automatic restarts, 200 otherwise.
func healthz(restartsExhausted func() bool) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		if restartsExhausted() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	}
}
