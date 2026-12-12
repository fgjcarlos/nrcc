package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/fgjcarlos/nrcc/internal/model"
)

// errLocalLibraryEscape rejects any path that resolves outside the directory
// owning it, so each filesystem sink stays provably contained.
var errLocalLibraryEscape = errors.New("local library path escapes its directory")

const localLibraryManifestName = "libraries.json"

// LocalLibraryInfo is the metadata returned to an HTTP layer for T3/T4.
type LocalLibraryInfo struct {
	Alias       string    `json:"alias"`
	EntryPoint  string    `json:"entryPoint"`
	Size        int64     `json:"size"`
	UpdatedAt   time.Time `json:"updatedAt"`
	PackageName string    `json:"packageName,omitempty"`
}

type localLibraryRecord struct {
	Alias          string    `json:"alias"`
	EntryPoint     string    `json:"entryPoint"`
	Directory      string    `json:"directory"`
	Size           int64     `json:"size"`
	UpdatedAt      time.Time `json:"updatedAt"`
	PackageName    string    `json:"packageName,omitempty"`
	PackageVersion string    `json:"packageVersion,omitempty"`
}

type localLibraryManifest struct {
	Libraries map[string]localLibraryRecord `json:"libraries"`
}

// LocalLibraryService manages immutable local-library generations and their
// global aliases. Register replaces an existing alias; Remove unregisters it.
// LocalLibraryOptions enables optional Modules-tab package exposure.
type LocalLibraryOptions struct {
	ExposePackage bool
}

type LocalLibraryService struct {
	dataDir     string
	config      *ConfigService
	coordinator *ApplyCoordinator
	running     func() bool
}

func NewLocalLibraryService(dataDir string, config *ConfigService, coordinator *ApplyCoordinator, running func() bool) *LocalLibraryService {
	return &LocalLibraryService{dataDir: dataDir, config: config, coordinator: coordinator, running: running}
}

// Register stages and syntax-checks source without executing it, then adds or
// replaces its global alias through the settings apply transaction.
func (s *LocalLibraryService) Register(ctx context.Context, alias, sourcePath, entryPoint string) error {
	return s.RegisterWithOptions(ctx, alias, sourcePath, entryPoint, LocalLibraryOptions{})
}

// RegisterWithOptions optionally exposes a validated package.json name through
// the userDir dependency manifest and an NRCC-owned node_modules link.
func (s *LocalLibraryService) RegisterWithOptions(ctx context.Context, alias, sourcePath, entryPoint string, options LocalLibraryOptions) error {
	if s == nil || s.config == nil || s.dataDir == "" {
		return errors.New("local library service is not configured")
	}
	tmp, err := os.MkdirTemp("", "nrcc-local-library-")
	if err != nil {
		return fmt.Errorf("create local library staging directory: %w", err)
	}
	// Staging cleanup is best-effort; the operation's own error is the reported cause.
	defer func() { _ = os.RemoveAll(tmp) }()
	stage, err := StageLocalLibrary(LocalLibraryInput{Alias: alias, SourcePath: sourcePath, EntryPoint: entryPoint}, tmp)
	if err != nil {
		return err
	}
	return s.change(ctx, alias, stage, options)
}

// Remove unregisters an owned alias and deletes its immutable generation only
// after settings apply succeeds.
func (s *LocalLibraryService) Remove(ctx context.Context, alias string) error {
	if !isLocalLibraryIdentifier(alias) {
		return fmt.Errorf("%w: %q", ErrInvalidLibraryAlias, alias)
	}
	return s.change(ctx, alias, nil, LocalLibraryOptions{})
}

// List returns registered libraries in stable alias order.
func (s *LocalLibraryService) List() ([]LocalLibraryInfo, error) {
	release, err := acquireDataDirLock(s.dataDir)
	if err != nil {
		return nil, err
	}
	defer release()
	manifest, _, err := s.readManifest()
	if err != nil {
		return nil, err
	}
	items := make([]LocalLibraryInfo, 0, len(manifest.Libraries))
	for _, item := range manifest.Libraries {
		items = append(items, LocalLibraryInfo{Alias: item.Alias, EntryPoint: item.EntryPoint, Size: item.Size, UpdatedAt: item.UpdatedAt, PackageName: item.PackageName})
	}
	sortLocalLibraries(items)
	return items, nil
}

func (s *LocalLibraryService) change(ctx context.Context, alias string, stage *LocalLibraryStage, options LocalLibraryOptions) error {
	if s == nil || s.config == nil || s.dataDir == "" {
		return errors.New("local library service is not configured")
	}
	if !isLocalLibraryIdentifier(alias) {
		return fmt.Errorf("%w: %q", ErrInvalidLibraryAlias, alias)
	}
	if s.config == nil || !s.config.ConfigurationCapabilities().Editable {
		return errors.New("active settings.js is not editable")
	}
	live, err := s.config.GetRawSettings()
	if err != nil {
		return err
	}
	baseRequest := ApplyRequest{Path: live.Path, Expected: live.Revision, BackupDir: filepath.Join(s.dataDir, "backups", "settings"), Capabilities: s.config.ConfigurationCapabilities()}

	var restorePackageState func(context.Context) error
	prepare := func(doc model.SettingsDocument) (string, func(error) error, func() error, error) {
		manifest, original, err := s.readManifest()
		if err != nil {
			return "", nil, nil, err
		}
		owned := make(map[string]string, len(manifest.Libraries))
		for name, item := range manifest.Libraries {
			owned[name] = filepath.Join(s.libraryRoot(), filepath.FromSlash(item.Directory), filepath.FromSlash(item.EntryPoint))
		}
		old, existed := manifest.Libraries[alias]
		if stage == nil && !existed {
			return "", nil, nil, os.ErrNotExist
		}
		newDir, newPath := "", ""
		if stage != nil {
			newDir = filepath.ToSlash(filepath.Join(alias, fmt.Sprintf("gen-%d", time.Now().UTC().UnixNano())))
			if !filepath.IsLocal(filepath.FromSlash(newDir)) {
				return "", nil, nil, errLocalLibraryEscape
			}
			newPath = filepath.Join(s.libraryRoot(), filepath.FromSlash(newDir), filepath.FromSlash(stage.EntryPoint))
		}
		updated, err := updateLocalLibrarySettings(doc.Content, alias, newPath, owned)
		if err != nil {
			return "", nil, nil, err
		}
		if updated == doc.Content {
			return updated, func(err error) error { return err }, func() error { return nil }, nil
		}
		var previousPackageState func(context.Context) error
		if stage != nil {
			generationPath := filepath.Join(s.libraryRoot(), filepath.FromSlash(newDir))
			if err := s.copyGeneration(stage.Directory, generationPath); err != nil {
				_ = removeCandidateGeneration(s.libraryRoot(), newDir) // Best-effort: the copy failure above is the reported cause.
				return "", nil, nil, err
			}
			newRecord := localLibraryRecord{Alias: alias, EntryPoint: stage.EntryPoint, Directory: newDir, Size: stage.TotalBytes, UpdatedAt: time.Now().UTC()}
			if options.ExposePackage {
				name, version, err := readLocalLibraryPackageMetadata(generationPath)
				if err != nil {
					_ = removeCandidateGeneration(s.libraryRoot(), newDir) // Best-effort: the metadata failure above is the reported cause.
					return "", nil, nil, err
				}
				for otherAlias, item := range manifest.Libraries {
					if otherAlias != alias && item.PackageName == name {
						_ = removeCandidateGeneration(s.libraryRoot(), newDir) // Best-effort: the ownership conflict above is the reported cause.
						return "", nil, nil, fmt.Errorf("local library package name %q is already owned by alias %q", name, otherAlias)
					}
				}
				if _, err := writeLocalLibraryPackageAdapter(generationPath, filepath.ToSlash(filepath.Join("lib", newDir)), name, version, stage.EntryPoint); err != nil {
					_ = removeCandidateGeneration(s.libraryRoot(), newDir) // Best-effort: the adapter failure above is the reported cause.
					return "", nil, nil, err
				}
				newRecord.PackageName, newRecord.PackageVersion = name, version
			}
			previousPackageState, err = switchLocalLibraryPackage(s.dataDir, alias, old, existed, newRecord)
			if err != nil {
				if previousPackageState != nil {
					if restoreErr := previousPackageState(context.Background()); restoreErr != nil {
						return "", nil, nil, errors.Join(err, fmt.Errorf("restore partial package exposure: %w", restoreErr))
					}
				}
				_ = removeCandidateGeneration(s.libraryRoot(), newDir) // Best-effort: the switch failure above is the reported cause.
				return "", nil, nil, err
			}
			manifest.Libraries[alias] = newRecord
		} else {
			previousPackageState, err = switchLocalLibraryPackage(s.dataDir, alias, old, existed, localLibraryRecord{})
			if err != nil {
				return "", nil, nil, err
			}
			delete(manifest.Libraries, alias)
		}
		restorePackageState = previousPackageState
		if err := s.writeManifest(manifest); err != nil {
			packageRestored := previousPackageState == nil
			if previousPackageState != nil {
				if restoreErr := previousPackageState(context.Background()); restoreErr != nil {
					err = errors.Join(err, fmt.Errorf("restore package exposure: %w", restoreErr))
				} else {
					packageRestored = true
				}
			}
			if newDir != "" && packageRestored {
				_ = removeCandidateGeneration(s.libraryRoot(), newDir) // Best-effort: the manifest failure above is the reported cause.
			}
			return "", nil, nil, err
		}
		rollback := func(cause error) error {
			current, readErr := os.ReadFile(doc.Path)
			if readErr != nil || string(current) != doc.Content {
				if readErr == nil && string(current) == updated {
					return errors.Join(cause, errors.New("candidate settings remain on disk; preserving package state and generation"))
				}
				return errors.Join(cause, errors.New("settings state is uncertain; preserving package state and generation"), readErr)
			}
			if previousPackageState != nil {
				if err := previousPackageState(context.Background()); err != nil {
					return errors.Join(cause, fmt.Errorf("restore package exposure: %w", err))
				}
			}
			if err := s.restoreManifest(original); err != nil {
				cause = errors.Join(cause, fmt.Errorf("restore local library manifest: %w", err))
			}
			if newDir != "" {
				if err := removeCandidateGeneration(s.libraryRoot(), newDir); err != nil {
					cause = errors.Join(cause, fmt.Errorf("remove failed generation: %w", err))
				}
			}
			return cause
		}
		cleanup := func() error {
			if !existed {
				return nil
			}
			// The generation directory comes from the manifest, so removal goes
			// through an os.Root instead of an absolute joined path.
			root, err := os.OpenRoot(s.libraryRoot())
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			if err != nil {
				return err
			}
			defer func() { _ = root.Close() }()
			return root.RemoveAll(filepath.FromSlash(old.Directory))
		}
		return updated, rollback, cleanup, nil
	}

	if s.running != nil && s.running() && s.coordinator != nil {
		_, err := s.coordinator.ApplyWithTransaction(ctx, baseRequest, func(apply func(ApplyRequest) (ApplyResult, error)) (ApplyResult, error) {
			doc, err := s.config.GetRawSettings()
			if err != nil {
				return ApplyResult{}, err
			}
			if !RevisionMatches(baseRequest.Expected, doc.Revision) {
				return ApplyResult{}, ErrSourceRevisionMismatch
			}
			updated, rollback, cleanup, err := prepare(doc)
			if err != nil {
				return ApplyResult{}, err
			}
			if updated == doc.Content {
				return ApplyResult{}, nil
			}
			request := baseRequest
			request.Content, request.Expected = updated, doc.Revision
			request.rollbackStateHook = func(ctx context.Context) error {
				if restorePackageState != nil {
					return restorePackageState(ctx)
				}
				return nil
			}
			result, err := apply(request)
			if errors.Is(err, ErrUnsupportedAdapter) {
				var transformErr error
				err = s.config.TransformRawSettings(func(current string) string {
					if current != doc.Content {
						transformErr = ErrSourceRevisionMismatch
						return current
					}
					return updated
				})
				err = errors.Join(err, transformErr)
				if err == nil {
					if cleanupErr := cleanup(); cleanupErr != nil {
						return result, fmt.Errorf("settings applied but remove previous local library generation: %w", cleanupErr)
					}
					return result, nil
				}
			}
			if err != nil {
				return result, rollback(err)
			}
			if err := cleanup(); err != nil {
				return result, fmt.Errorf("settings applied but remove previous local library generation: %w", err)
			}
			return result, nil
		})
		return err
	}

	release, err := acquireIdleDataDirLock(s.dataDir)
	if err != nil {
		return err
	}
	defer release()
	doc, err := s.config.GetRawSettings()
	if err != nil {
		return err
	}
	updated, rollback, cleanup, err := prepare(doc)
	if err != nil {
		return err
	}
	if updated == doc.Content {
		return nil
	}
	var transformErr error
	if err := s.config.TransformRawSettings(func(current string) string {
		if current != doc.Content {
			transformErr = ErrSourceRevisionMismatch
			return current
		}
		return updated
	}); err != nil {
		return rollback(errors.Join(err, transformErr))
	}
	if transformErr != nil {
		return rollback(transformErr)
	}
	if err := cleanup(); err != nil {
		return fmt.Errorf("settings applied but remove previous local library generation: %w", err)
	}
	return nil
}

func (s *LocalLibraryService) libraryRoot() string { return filepath.Join(s.dataDir, "lib") }

func (s *LocalLibraryService) manifestPath() string {
	return filepath.Join(s.libraryRoot(), localLibraryManifestName)
}

func (s *LocalLibraryService) readManifest() (localLibraryManifest, []byte, error) {
	manifest := localLibraryManifest{Libraries: map[string]localLibraryRecord{}}
	data, err := os.ReadFile(s.manifestPath())
	if errors.Is(err, fs.ErrNotExist) {
		return manifest, nil, nil
	}
	if err != nil {
		return manifest, nil, err
	}
	if err := json.Unmarshal(data, &manifest); err != nil || manifest.Libraries == nil {
		return manifest, nil, errors.New("local library manifest is invalid")
	}
	for alias, item := range manifest.Libraries {
		clean := filepath.Clean(filepath.FromSlash(item.Directory))
		if alias != item.Alias || !isLocalLibraryIdentifier(alias) || filepath.IsAbs(clean) || clean == "." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) || filepath.Base(filepath.Dir(clean)) != alias || filepath.Dir(clean) != alias || !strings.HasPrefix(filepath.Base(clean), "gen-") || validateLibraryPath(item.EntryPoint) != nil || !isJavaScriptLibraryEntry(item.EntryPoint) || (item.PackageName == "") != (item.PackageVersion == "") || (item.PackageName != "" && (ValidatePackageName(item.PackageName) != nil || strings.LastIndexByte(item.PackageName, '@') > 0 || !localLibraryPackageVersion.MatchString(item.PackageVersion) || isNodeBuiltinPackage(item.PackageName))) {
			return manifest, nil, errors.New("local library manifest contains an unsafe entry")
		}
	}
	return manifest, data, nil
}

func (s *LocalLibraryService) writeManifest(manifest localLibraryManifest) error {
	if err := os.MkdirAll(s.libraryRoot(), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return err
	}
	return atomicWriteFile(s.manifestPath(), data)
}

func (s *LocalLibraryService) restoreManifest(original []byte) error {
	relative := localLibraryManifestName
	if !filepath.IsLocal(relative) || filepath.Clean(relative) == "." {
		return errLocalLibraryEscape
	}
	path := filepath.Join(s.libraryRoot(), relative)
	if contained, err := filepath.Rel(s.libraryRoot(), path); err != nil || !filepath.IsLocal(contained) || contained == "." {
		return errLocalLibraryEscape
	}
	if original == nil {
		root, err := os.OpenRoot(s.libraryRoot())
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		defer func() { _ = root.Close() }()
		if err := root.Remove(relative); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	return atomicWriteFile(path, original)
}

func (s *LocalLibraryService) copyGeneration(source, destination string) error {
	rootPath := s.libraryRoot()
	destinationRelative, err := filepath.Rel(rootPath, destination)
	if err != nil || !filepath.IsLocal(destinationRelative) || filepath.Clean(destinationRelative) == "." {
		return errLocalLibraryEscape
	}
	if err := os.MkdirAll(rootPath, 0o700); err != nil {
		return err
	}
	// Both directories are opened as os.Root handles so the runtime itself
	// rejects every copy target outside them.
	root, err := os.OpenRoot(rootPath)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	if err := root.MkdirAll(filepath.Dir(destinationRelative), 0o700); err != nil {
		return err
	}
	if err := root.Mkdir(destinationRelative, 0o700); err != nil {
		return err
	}
	sourceRoot, err := os.OpenRoot(source)
	if err != nil {
		return err
	}
	defer func() { _ = sourceRoot.Close() }()
	return filepath.WalkDir(source, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path == source {
			return nil
		}
		relative, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		if !filepath.IsLocal(relative) || filepath.Clean(relative) == "." {
			return errLocalLibraryEscape
		}
		target := filepath.Join(destination, relative)
		if contained, err := filepath.Rel(destination, target); err != nil || !filepath.IsLocal(contained) || contained == "." {
			return errLocalLibraryEscape
		}
		targetRelative := filepath.Join(destinationRelative, relative)
		if entry.IsDir() {
			return root.MkdirAll(targetRelative, 0o700)
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return errors.New("staged library unexpectedly contains symlink")
		}
		in, err := sourceRoot.Open(relative)
		if err != nil {
			return err
		}
		out, err := root.OpenFile(targetRelative, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			_ = in.Close()
			return err
		}
		_, copyErr := io.Copy(out, in)
		return errors.Join(copyErr, out.Close(), in.Close())
	})
}

func removeCandidateGeneration(root, relative string) error {
	relative = filepath.FromSlash(filepath.ToSlash(relative))
	if !filepath.IsLocal(relative) || filepath.Clean(relative) == "." {
		return errLocalLibraryEscape
	}
	path := filepath.Join(root, relative)
	if contained, err := filepath.Rel(root, path); err != nil || !filepath.IsLocal(contained) || contained == "." {
		return errLocalLibraryEscape
	}
	handle, err := os.OpenRoot(root)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer func() { _ = handle.Close() }()
	if err := handle.RemoveAll(relative); err != nil {
		return err
	}
	if parent := filepath.Dir(relative); parent != "." {
		_ = handle.Remove(parent)
	}
	return nil
}

func sortLocalLibraries(items []LocalLibraryInfo) {
	for i := 1; i < len(items); i++ {
		for j := i; j > 0 && items[j].Alias < items[j-1].Alias; j-- {
			items[j], items[j-1] = items[j-1], items[j]
		}
	}
}
