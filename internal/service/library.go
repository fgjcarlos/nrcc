package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"

	"github.com/fgjcarlos/nrcc/internal/model"
)

// searchHTTPTimeout bounds the wait for a response from the npm registry.
// Regression for HIGH-013: the previous implementation used `http.Get(...)`
// with no timeout, so a stalled upstream could pin a handler goroutine
// indefinitely. Tests may swap the client via WithHTTPClient.
const searchHTTPTimeout = 30 * time.Second

// LibraryService handles package library operations with npm.
type LibraryService struct {
	dataDir string
	pm      PackageManager
	// httpClient is the timeout-bounded HTTP client used by Search. It is
	// a struct field (not a package var) so tests can swap it via
	// WithHTTPClient without leaking across test cases.
	httpClient *http.Client
	// restart is an optional Node-RED restart hook fired after Install /
	// Uninstall so the new set of nodes is picked up by the running
	// process. nil disables the restart (external-Node-RED setups or
	// tests). ponytail: full Stop+Start on every install — fine while
	// installs are operator-initiated and infrequent; switch to a
	// debounced signal if installs become background-driven.
	restart func() error
	// updateSettings is an optional hook that applies a transform to the
	// live settings.js. Install / Uninstall use it to activate the library;
	// nil disables it (tests); the production hook skips read-only configuration.
	// It reports restarted=true when it already restarted Node-RED itself
	// (see LibrarySettingsUpdater).
	updateSettings func(ctx context.Context, transform func(string) string) (restarted bool, err error)
	// defaultResults holds the boot-time outcomes of EnsureDefaultPackages.
	defaultMu      sync.Mutex
	defaultResults []DefaultPackageResult
	// Update checks: registry and GitHub API bases ("" = production) and
	// the in-memory caches behind Updates and Changelog.
	registryBase  string
	githubAPIBase string
	updatesMu     sync.Mutex
	latestCache   map[string]cachedManifest
	notesCache    map[string]cachedNotes
	now           func() time.Time
}

// NewLibraryService creates a new library service with default npm package manager
// and a bounded HTTP client for registry searches.
func NewLibraryService(dataDir string) *LibraryService {
	return NewLibraryServiceWithPackageManager(dataDir, NewNpmPackageManager(dataDir))
}

// NewLibraryServiceWithPackageManager creates a new library service with a custom package manager
func NewLibraryServiceWithPackageManager(dataDir string, pm PackageManager) *LibraryService {
	return &LibraryService{
		dataDir:    dataDir,
		pm:         pm,
		httpClient: &http.Client{Timeout: searchHTTPTimeout},
	}
}

// WithHTTPClient replaces the HTTP client used by Search. Pass nil to restore
// the production default (timeout-bounded client). Returns the receiver for
// fluent chaining. Intended for tests; production code must not override it.
func (s *LibraryService) WithHTTPClient(c *http.Client) *LibraryService {
	if s == nil {
		return s
	}
	if c == nil {
		s.httpClient = &http.Client{Timeout: searchHTTPTimeout}
		return s
	}
	s.httpClient = c
	return s
}

// SetNodeRedRestart wires an optional Node-RED restart hook. Call this once
// during startup with the ProcessManager's restart closure so Install /
// Uninstall can pick up new nodes without restarting the container.
func (s *LibraryService) SetNodeRedRestart(restart func() error) {
	s.restart = restart
}

// SetSettingsUpdater wires the hook that applies a transform to the live
// settings.js. Call it once during startup.
func (s *LibraryService) SetSettingsUpdater(update func(ctx context.Context, transform func(string) string) (bool, error)) {
	s.updateSettings = update
}

// Install installs a package using npm install, activates it in settings.js
// (functionExternalModules plus a functionGlobalContext entry named alias;
// an empty alias defaults to the module name) and restarts Node-RED so the
// running editor picks up the change. The caller's ctx is forwarded to the
// package manager so client cancellation aborts npm.
func (s *LibraryService) Install(ctx context.Context, pkg, alias string) error {
	alias, err := resolveLibraryAlias(pkg, alias)
	if err != nil {
		return err
	}
	if err := s.pm.Install(ctx, pkg); err != nil {
		return err
	}
	// An explicit install of a default package withdraws its opt-out.
	if name := libraryModuleName(pkg); isDefaultPackage(name) {
		if err := setDefaultPackageOptOut(s.dataDir, name, false); err != nil {
			return fmt.Errorf("package installed, but clearing the default-package opt-out failed: %w", err)
		}
	}
	expose := !isNodeRedNodePackage(s.dataDir, libraryModuleName(pkg))
	restarted, settingsErr := s.applySettings(ctx, func(content string) string {
		return activateLibraryInSettings(content, pkg, alias, expose)
	})
	if settingsErr != nil {
		settingsErr = fmt.Errorf("package installed, but settings.js update failed: %w", settingsErr)
	}
	if restarted {
		return nil
	}
	// Restart even when settings.js failed: a new Node-RED node still loads.
	if err := s.fireRestart(); err != nil {
		return errors.Join(settingsErr, fmt.Errorf("package installed, but Node-RED restart failed: %w", err))
	}
	return settingsErr
}

// applySettings runs the settings.js hook when one is wired.
func (s *LibraryService) applySettings(ctx context.Context, transform func(string) string) (bool, error) {
	if s.updateSettings == nil {
		return false, nil
	}
	return s.updateSettings(ctx, transform)
}

// Uninstall uninstalls a package using npm uninstall and reloads a running
// Node-RED process. Mirror of Install — respects the caller's ctx.
func (s *LibraryService) Uninstall(ctx context.Context, pkg string) error {
	if err := s.pm.Uninstall(ctx, pkg); err != nil {
		return err
	}
	// Uninstalling a default package is a deliberate opt-out: NRCC must not
	// reinstall it on the next boot.
	if isDefaultPackage(pkg) {
		if err := setDefaultPackageOptOut(s.dataDir, pkg, true); err != nil {
			return fmt.Errorf("package uninstalled, but recording the opt-out failed: %w", err)
		}
	}
	restarted, settingsErr := s.applySettings(ctx, func(content string) string {
		return deactivateLibraryInSettings(content, pkg)
	})
	if settingsErr != nil {
		settingsErr = fmt.Errorf("package uninstalled, but settings.js update failed: %w", settingsErr)
	}
	if restarted {
		return nil
	}
	if err := s.fireRestart(); err != nil {
		return errors.Join(settingsErr, fmt.Errorf("package uninstalled, but Node-RED restart failed: %w", err))
	}
	return settingsErr
}

// fireRestart invokes the configured restart hook. A missing hook is valid for
// external Node-RED deployments; a configured hook must report failures so the
// UI never claims that new nodes are active when the runtime did not reload.
func (s *LibraryService) fireRestart() error {
	if s.restart == nil {
		return nil
	}
	return s.restart()
}

// List returns installed npm packages with metadata from node_modules
func (s *LibraryService) List() ([]model.LibraryInfo, error) {
	pkgPath := filepath.Join(s.dataDir, "package.json")

	// #nosec G304 -- pkgPath is built from operator-supplied dataDir + a constant filename; not request-derived.
	data, err := os.ReadFile(pkgPath)
	if err != nil {
		if os.IsNotExist(err) {
			return []model.LibraryInfo{}, nil
		}
		return nil, fmt.Errorf("failed to read package.json: %w", err)
	}

	var pkg map[string]interface{}
	if err := json.Unmarshal(data, &pkg); err != nil {
		return nil, fmt.Errorf("failed to parse package.json: %w", err)
	}

	deps, ok := pkg["dependencies"].(map[string]interface{})
	if !ok {
		return []model.LibraryInfo{}, nil
	}

	var libraries []model.LibraryInfo
	for name, version := range deps {
		if verStr, ok := version.(string); ok {
			lib := model.LibraryInfo{
				Name:    name,
				Version: verStr,
			}

			// Enrich with metadata from node_modules; ignore errors because
			// metadata is optional and the caller already has the package
			// name and version from the directory listing.
			_ = s.enrichLibraryMetadata(&lib)

			libraries = append(libraries, lib)
		}
	}

	return libraries, nil
}

// enrichLibraryMetadata reads package.json from node_modules to extract metadata
func (s *LibraryService) enrichLibraryMetadata(lib *model.LibraryInfo) error {
	pkgJSONPath := filepath.Join(s.dataDir, "node_modules", lib.Name, "package.json")

	// #nosec G304 -- pkgJSONPath is built from operator-supplied dataDir + lib.Name from the catalog; not request-derived.
	data, err := os.ReadFile(pkgJSONPath)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			// Not all packages have package.json or may not be installed yet
			return nil
		}
		return fmt.Errorf("read package.json for %s: %w", lib.Name, err)
	}

	var pkg struct {
		Description string      `json:"description"`
		Keywords    []string    `json:"keywords"`
		Category    string      `json:"category"`
		Homepage    string      `json:"homepage"`
		Repository  interface{} `json:"repository"` // Can be string or object
		Author      interface{} `json:"author"`     // Can be string or object
		License     string      `json:"license"`
	}

	if err := json.Unmarshal(data, &pkg); err != nil {
		return fmt.Errorf("parse package.json for %s: %w", lib.Name, err)
	}

	lib.Description = pkg.Description
	lib.Keywords = pkg.Keywords
	lib.Category = pkg.Category
	lib.Homepage = pkg.Homepage
	if name, ok := pkg.Author.(string); ok {
		lib.Author = name
	} else if obj, ok := pkg.Author.(map[string]interface{}); ok {
		if n, ok := obj["name"].(string); ok {
			lib.Author = n
		}
	}
	lib.License = pkg.License

	// Handle repository field — can be string or object with "url" property
	if url, ok := pkg.Repository.(string); ok {
		lib.Repository = url
	} else if obj, ok := pkg.Repository.(map[string]interface{}); ok {
		if u, ok := obj["url"].(string); ok {
			lib.Repository = u
		}
	}

	return nil
}

// searchRegistry represents the npm registry search response structure
type searchRegistry struct {
	Objects []struct {
		Downloads struct {
			Weekly int `json:"weekly"`
		} `json:"downloads"`
		Package struct {
			Name        string   `json:"name"`
			Version     string   `json:"version"`
			Description string   `json:"description"`
			Date        string   `json:"date"`
			Keywords    []string `json:"keywords"`
			Links       struct {
				NPM        string `json:"npm"`
				Homepage   string `json:"homepage"`
				Repository string `json:"repository"`
			} `json:"links"`
		} `json:"package"`
	} `json:"objects"`
}

// Search searches npm registry for packages via HTTP API. The call is bounded
// by both the caller's ctx (cancellation propagates into the request via
// http.NewRequestWithContext) and the service-level httpClient.Timeout
// (regression for HIGH-013).
func (s *LibraryService) Search(ctx context.Context, query string) ([]model.LibraryInfo, error) {
	// Build registry URL with query parameters
	registryURL := "https://registry.npmjs.org/-/v1/search"
	params := url.Values{}
	params.Set("text", query)
	params.Set("size", "10")

	fullURL := registryURL + "?" + params.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fullURL, nil)
	if err != nil {
		return []model.LibraryInfo{}, nil
	}

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return []model.LibraryInfo{}, nil
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return []model.LibraryInfo{}, nil
	}

	// Read and parse response
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read registry response: %w", err)
	}

	var result searchRegistry
	if err := json.Unmarshal(body, &result); err != nil {
		// Return empty result on parse error
		return []model.LibraryInfo{}, nil
	}

	limit := len(result.Objects)
	if limit > 10 {
		limit = 10
	}

	results := make([]model.LibraryInfo, 0, limit)
	for _, obj := range result.Objects[:limit] {
		results = append(results, model.LibraryInfo{
			Name:        obj.Package.Name,
			Version:     obj.Package.Version,
			Description: obj.Package.Description,
			Keywords:    obj.Package.Keywords,
			Homepage:    obj.Package.Links.Homepage,
			Repository:  obj.Package.Links.Repository,
			NPM:         obj.Package.Links.NPM,
			Downloads:   obj.Downloads.Weekly,
			Date:        obj.Package.Date,
		})
	}

	return results, nil
}

// Check reports whether a package is available in the npm registry using
// `npm view`. It returns (false, err) only when npm itself cannot run. A
// non-zero `npm view` exit — whether the package does not exist OR the
// registry is unreachable — is reported as (false, nil); these two cases
// are not currently distinguished.
func (s *LibraryService) Check(ctx context.Context, pkg string) (bool, error) {
	// Validate before invoking npm: `npm view` would otherwise resolve local
	// paths (file:...), URLs and git refs from the raw URL parameter.
	if err := ValidatePackageName(pkg); err != nil {
		return false, err
	}

	bin := "npm"
	if pm, ok := s.pm.(*NpmPackageManager); ok {
		bin = pm.Bin
	}
	if err := ensureNpm(bin); err != nil {
		return false, err
	}

	runCtx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()

	// #nosec G204 -- bin is operator-supplied via configuration (npm/npx); pkg is from a managed registry catalog.
	cmd := exec.CommandContext(runCtx, bin, "view", pkg)
	cmd.Dir = s.dataDir
	cmd.Stdout = nil
	cmd.Stderr = nil

	if err := cmd.Run(); err != nil {
		return false, nil // Package not found in registry
	}

	return true, nil
}
