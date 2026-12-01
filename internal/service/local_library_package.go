package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var localLibraryPackageVersion = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-[0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*)?(\+[0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*)?$`)

type localLibraryPackageAdapter struct {
	DependencySpec string
}

// writeLocalLibraryPackageAdapter creates an owned package view of a staged
// entry. Uploaded package metadata remains untouched and is never executed.
func writeLocalLibraryPackageAdapter(generationDir, generationRelative, packageName, version, entryPoint string) (localLibraryPackageAdapter, error) {
	if err := ValidatePackageName(packageName); err != nil || strings.LastIndexByte(packageName, '@') > 0 {
		return localLibraryPackageAdapter{}, fmt.Errorf("invalid local library package name: %w", ErrInvalidPackageName)
	}
	if !localLibraryPackageVersion.MatchString(version) {
		return localLibraryPackageAdapter{}, errors.New("invalid local library package version")
	}
	if err := validateLibraryPathOnly(generationRelative); err != nil {
		return localLibraryPackageAdapter{}, fmt.Errorf("invalid local library generation path: %w", err)
	}
	if err := validateLibraryPath(entryPoint); err != nil || !isJavaScriptLibraryEntry(entryPoint) {
		return localLibraryPackageAdapter{}, errors.New("invalid local library package entry point")
	}
	entryPointRelative := filepath.FromSlash(entryPoint)
	if !filepath.IsLocal(entryPointRelative) || filepath.Clean(entryPointRelative) == "." {
		return localLibraryPackageAdapter{}, fmt.Errorf("%w: %q", errLocalLibraryEscape, entryPoint)
	}
	entry := filepath.Join(generationDir, entryPointRelative)
	if contained, err := filepath.Rel(generationDir, entry); err != nil || !filepath.IsLocal(contained) || contained == "." {
		return localLibraryPackageAdapter{}, fmt.Errorf("%w: %q", errLocalLibraryEscape, entryPoint)
	}
	root, err := os.OpenRoot(generationDir)
	if err != nil {
		return localLibraryPackageAdapter{}, fmt.Errorf("inspect local library package entry: %w", err)
	}
	defer func() { _ = root.Close() }()
	info, err := root.Lstat(entryPointRelative)
	if err != nil {
		return localLibraryPackageAdapter{}, fmt.Errorf("inspect local library package entry: %w", err)
	}
	if !info.Mode().IsRegular() {
		return localLibraryPackageAdapter{}, errors.New("local library package entry is not a regular file")
	}

	adapterRelative := ".nrcc-package"
	if !filepath.IsLocal(adapterRelative) || filepath.Clean(adapterRelative) == "." {
		return localLibraryPackageAdapter{}, errLocalLibraryEscape
	}
	adapterDir := filepath.Join(generationDir, adapterRelative)
	if contained, err := filepath.Rel(generationDir, adapterDir); err != nil || !filepath.IsLocal(contained) || contained == "." {
		return localLibraryPackageAdapter{}, errLocalLibraryEscape
	}
	relativeEntry, err := filepath.Rel(adapterDir, entry)
	if err != nil || filepath.IsAbs(relativeEntry) || strings.HasPrefix(relativeEntry, ".."+string(filepath.Separator)+"..") {
		return localLibraryPackageAdapter{}, errors.New("local library package entry escapes generation")
	}
	bridgeTarget := filepath.ToSlash(relativeEntry)
	if !strings.HasPrefix(bridgeTarget, "../") {
		bridgeTarget = "./" + bridgeTarget
	}
	bridgeTargetJSON, err := json.Marshal(bridgeTarget)
	if err != nil {
		return localLibraryPackageAdapter{}, err
	}
	bridge := append([]byte("module.exports = require("), bridgeTargetJSON...)
	bridge = append(bridge, ");\n"...)
	manifest, err := json.Marshal(struct {
		Name    string `json:"name"`
		Version string `json:"version"`
		Main    string `json:"main"`
	}{packageName, version, "index.js"})
	if err != nil {
		return localLibraryPackageAdapter{}, err
	}
	if err := root.Mkdir(adapterRelative, 0o700); err != nil {
		return localLibraryPackageAdapter{}, fmt.Errorf("create local library package adapter: %w", err)
	}
	if err := root.WriteFile(filepath.Join(adapterRelative, "package.json"), manifest, 0o600); err != nil {
		return localLibraryPackageAdapter{}, fmt.Errorf("write local library package manifest: %w", err)
	}
	if err := root.WriteFile(filepath.Join(adapterRelative, "index.js"), bridge, 0o600); err != nil {
		return localLibraryPackageAdapter{}, fmt.Errorf("write local library package bridge: %w", err)
	}
	return localLibraryPackageAdapter{DependencySpec: "file:" + filepath.ToSlash(filepath.Join(generationRelative, ".nrcc-package"))}, nil
}

func readLocalLibraryPackageMetadata(generation string) (string, string, error) {
	root, err := os.OpenRoot(generation)
	if err != nil {
		return "", "", fmt.Errorf("read local library package.json: %w", err)
	}
	defer func() { _ = root.Close() }()
	data, err := root.ReadFile("package.json")
	if err != nil {
		return "", "", fmt.Errorf("read local library package.json: %w", err)
	}
	var metadata struct {
		Name    string `json:"name"`
		Version string `json:"version"`
	}
	if err := json.Unmarshal(data, &metadata); err != nil {
		return "", "", fmt.Errorf("invalid local library package.json: %w", err)
	}
	if err := ValidatePackageName(metadata.Name); err != nil || strings.LastIndexByte(metadata.Name, '@') > 0 {
		return "", "", fmt.Errorf("invalid local library package name: %w", ErrInvalidPackageName)
	}
	if !localLibraryPackageVersion.MatchString(metadata.Version) {
		return "", "", errors.New("invalid local library package version")
	}
	if isNodeBuiltinPackage(metadata.Name) {
		return "", "", fmt.Errorf("local library package name %q is a Node.js builtin", metadata.Name)
	}
	return metadata.Name, metadata.Version, nil
}

func isNodeBuiltinPackage(name string) bool {
	name = strings.TrimPrefix(name, "node:")
	_, ok := nodeBuiltinPackages[name]
	return ok
}

var nodeBuiltinPackages = map[string]struct{}{
	"_http_agent": {}, "_http_client": {}, "_http_common": {}, "_http_incoming": {}, "_http_outgoing": {}, "_http_server": {},
	"_stream_duplex": {}, "_stream_passthrough": {}, "_stream_readable": {}, "_stream_transform": {}, "_stream_wrap": {}, "_stream_writable": {},
	"_tls_common": {}, "_tls_wrap": {}, "_util": {}, "_util_assert": {}, "_util_debuglog": {},
	"assert": {}, "assert/strict": {}, "async_hooks": {}, "buffer": {}, "child_process": {}, "cluster": {},
	"console": {}, "constants": {}, "crypto": {}, "dgram": {}, "diagnostics_channel": {}, "dns": {},
	"dns/promises": {}, "domain": {}, "events": {}, "fs": {}, "fs/promises": {}, "http": {}, "http2": {},
	"https": {}, "module": {}, "net": {}, "os": {}, "path": {}, "path/posix": {}, "path/win32": {},
	"perf_hooks": {}, "process": {}, "punycode": {}, "querystring": {}, "readline": {}, "readline/promises": {},
	"repl": {}, "test": {}, "test/reporters": {}, "stream": {}, "stream/consumers": {}, "stream/promises": {}, "stream/web": {}, "string_decoder": {},
	"sys": {}, "timers": {}, "timers/promises": {}, "tls": {}, "trace_events": {}, "tty": {}, "url": {},
	"util": {}, "util/types": {}, "v8": {}, "vm": {}, "wasi": {}, "worker_threads": {}, "zlib": {},
}

type localLibraryPackageState struct {
	root           string
	original       []byte
	originalExists bool
	candidate      []byte
	oldName        string
	oldTarget      string
	oldLinkExists  bool
	newName        string
	newTarget      string
	restored       bool
}

// switchLocalLibraryPackage atomically changes the root dependency manifest
// and owned node_modules link. Its returned hook restores both before runtime
// recovery restarts Node-RED.
func switchLocalLibraryPackage(root, alias string, old localLibraryRecord, oldExists bool, next localLibraryRecord) (func(context.Context) error, error) {
	if (!oldExists || old.PackageName == "") && next.PackageName == "" {
		return nil, nil
	}
	state := &localLibraryPackageState{root: root, oldName: old.PackageName, newName: next.PackageName}
	manifestPath := filepath.Join(root, "package.json")
	original, err := readUserDirPackageJSON(root)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("read userDir package.json: %w", err)
	}
	state.originalExists = err == nil
	state.original = original
	var packageJSON map[string]json.RawMessage
	if state.originalExists {
		if err := json.Unmarshal(original, &packageJSON); err != nil || packageJSON == nil {
			return nil, errors.New("userDir package.json is invalid")
		}
	} else {
		packageJSON = map[string]json.RawMessage{}
	}
	dependencies := map[string]json.RawMessage{}
	if encoded, ok := packageJSON["dependencies"]; ok {
		if err := json.Unmarshal(encoded, &dependencies); err != nil || dependencies == nil {
			return nil, errors.New("userDir package.json dependencies are invalid")
		}
	}

	var oldDependency string
	if oldExists && old.PackageName != "" {
		oldDependency = localLibraryDependency(old)
		var actual string
		if err := json.Unmarshal(dependencies[old.PackageName], &actual); err != nil || actual != oldDependency {
			return nil, fmt.Errorf("local library package ownership for alias %q does not match package.json", alias)
		}
		state.oldTarget = localLibraryModuleTarget(root, old.PackageName, old.Directory)
		if err := checkLocalLibraryModuleParent(root, old.PackageName); err != nil {
			return nil, fmt.Errorf("local library module parent is unsafe: %w", err)
		}
		linkPath := localLibraryModulePath(root, old.PackageName)
		target, err := os.Readlink(linkPath)
		if err != nil || target != state.oldTarget {
			return nil, fmt.Errorf("local library package ownership for alias %q does not match node_modules", alias)
		}
		state.oldLinkExists = true
		delete(dependencies, old.PackageName)
	}
	if next.PackageName != "" {
		if err := ValidatePackageName(next.PackageName); err != nil || strings.LastIndexByte(next.PackageName, '@') > 0 || isNodeBuiltinPackage(next.PackageName) {
			return nil, fmt.Errorf("invalid or reserved local library package name %q", next.PackageName)
		}
		if value, exists := dependencies[next.PackageName]; exists {
			var actual string
			if err := json.Unmarshal(value, &actual); err != nil || next.PackageName != old.PackageName || actual != oldDependency {
				return nil, fmt.Errorf("local library package name %q conflicts with userDir dependencies", next.PackageName)
			}
		}
		if err := checkLocalLibraryModuleParent(root, next.PackageName); err != nil {
			return nil, fmt.Errorf("local library module parent is unsafe: %w", err)
		}
		linkPath := localLibraryModulePath(root, next.PackageName)
		if next.PackageName != old.PackageName {
			if _, err := os.Lstat(linkPath); err == nil || !errors.Is(err, os.ErrNotExist) {
				return nil, fmt.Errorf("local library package name %q conflicts with an existing node_modules entry", next.PackageName)
			}
		}
		state.newTarget = localLibraryModuleTarget(root, next.PackageName, next.Directory)
		dependencies[next.PackageName], _ = json.Marshal(localLibraryDependency(next))
	}
	encodedDependencies, err := json.Marshal(dependencies)
	if err != nil {
		return nil, err
	}
	packageJSON["dependencies"] = encodedDependencies
	state.candidate, err = json.Marshal(packageJSON)
	if err != nil {
		return nil, err
	}
	if err := atomicWriteFile(manifestPath, state.candidate); err != nil {
		return rollbackLocalLibraryPackageState(state, fmt.Errorf("write userDir package.json: %w", err))
	}
	if state.oldLinkExists && state.oldName != state.newName {
		if err := os.Remove(localLibraryModulePath(root, state.oldName)); err != nil {
			return rollbackLocalLibraryPackageState(state, fmt.Errorf("remove previous local library module link: %w", err))
		}
	}
	if state.newName != "" {
		if err := atomicLocalLibrarySymlink(root, state.newName, state.newTarget); err != nil {
			return rollbackLocalLibraryPackageState(state, fmt.Errorf("write local library module link: %w", err))
		}
	}
	return func(context.Context) error { return restoreLocalLibraryPackageState(state) }, nil
}

// readUserDirPackageJSON reads userDir/package.json through an os.Root so the
// runtime enforces that the read stays inside the operator-supplied dataDir.
func readUserDirPackageJSON(root string) ([]byte, error) {
	handle, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer func() { _ = handle.Close() }()
	return handle.ReadFile("package.json")
}

func localLibraryDependency(record localLibraryRecord) string {
	return "file:" + filepath.ToSlash(filepath.Join("lib", filepath.FromSlash(record.Directory), ".nrcc-package"))
}

func localLibraryModulePath(root, name string) string {
	return filepath.Join(root, "node_modules", filepath.FromSlash(name))
}

func localLibraryModuleTarget(root, name, generation string) string {
	adapter := filepath.Join(root, "lib", filepath.FromSlash(generation), ".nrcc-package")
	target, _ := filepath.Rel(filepath.Dir(localLibraryModulePath(root, name)), adapter)
	return target
}

func rollbackLocalLibraryPackageState(state *localLibraryPackageState, cause error) (func(context.Context) error, error) {
	if err := restoreLocalLibraryPackageState(state); err == nil {
		return nil, cause
	} else {
		return func(context.Context) error { return restoreLocalLibraryPackageState(state) }, errors.Join(cause, fmt.Errorf("restore package state after switch failure: %w", err))
	}
}

func restoreLocalLibraryPackageState(state *localLibraryPackageState) error {
	if state.restored {
		return nil
	}
	manifestPath := filepath.Join(state.root, "package.json")
	current, err := readUserDirPackageJSON(state.root)
	if state.originalExists && err == nil && string(current) == string(state.original) {
		state.restored = true
		return nil
	}
	if !state.originalExists && errors.Is(err, os.ErrNotExist) {
		state.restored = true
		return nil
	}
	if err != nil || string(current) != string(state.candidate) {
		return errors.Join(errors.New("userDir package.json changed during local library apply"), err)
	}
	if state.newName != "" {
		linkPath := localLibraryModulePath(state.root, state.newName)
		if state.newName == state.oldName && state.oldLinkExists {
			if err := atomicLocalLibrarySymlink(state.root, state.newName, state.oldTarget); err != nil {
				return err
			}
		} else {
			if target, err := os.Readlink(linkPath); err == nil {
				if target != state.newTarget {
					return errors.New("local library module link changed during apply")
				}
				if err := os.Remove(linkPath); err != nil {
					return err
				}
			} else if !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
	}
	if state.oldLinkExists && state.oldName != state.newName {
		oldPath := localLibraryModulePath(state.root, state.oldName)
		if _, err := os.Lstat(oldPath); errors.Is(err, os.ErrNotExist) {
			if err := atomicLocalLibrarySymlink(state.root, state.oldName, state.oldTarget); err != nil {
				return err
			}
		} else if err != nil {
			return err
		} else if target, err := os.Readlink(oldPath); err != nil || target != state.oldTarget {
			return errors.New("previous local library module link changed during apply")
		}
	}
	if state.originalExists {
		if err := atomicWriteFile(manifestPath, state.original); err != nil {
			return err
		}
	} else if err := os.Remove(manifestPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	state.restored = true
	return nil
}

func checkLocalLibraryModuleParent(root, name string) error {
	nodeModules := filepath.Join(root, "node_modules")
	info, err := os.Lstat(nodeModules)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return errors.New("node_modules is not a real directory")
	}
	if strings.HasPrefix(name, "@") {
		scope := filepath.Join(nodeModules, strings.SplitN(name, "/", 2)[0])
		info, err := os.Lstat(scope)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return errors.New("scoped node_modules parent is not a real directory")
		}
	}
	return nil
}

func ensureLocalLibraryModuleParent(root, name string) error {
	if err := checkLocalLibraryModuleParent(root, name); err != nil {
		return err
	}
	nodeModules := filepath.Join(root, "node_modules")
	if err := os.Mkdir(nodeModules, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	if strings.HasPrefix(name, "@") {
		scope := filepath.Join(nodeModules, strings.SplitN(name, "/", 2)[0])
		if err := os.Mkdir(scope, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
			return err
		}
	}
	return checkLocalLibraryModuleParent(root, name)
}

func atomicLocalLibrarySymlink(root, name, target string) error {
	if err := ensureLocalLibraryModuleParent(root, name); err != nil {
		return err
	}
	token, err := randomHex(settingsSnapshotTokenBytes)
	if err != nil {
		return err
	}
	// userDir is opened as an os.Root so the link, its temporary sibling and the
	// rename all stay inside node_modules, with the rename atomic in one directory.
	handle, err := os.OpenRoot(root)
	if err != nil {
		return err
	}
	defer func() { _ = handle.Close() }()
	path := filepath.Join("node_modules", filepath.FromSlash(name))
	tmp := filepath.Join(filepath.Dir(path), ".nrcc-local-library-"+token)
	if err := handle.Symlink(target, tmp); err != nil {
		return err
	}
	if err := handle.Rename(tmp, path); err != nil {
		_ = handle.Remove(tmp)
		return err
	}
	return nil
}
