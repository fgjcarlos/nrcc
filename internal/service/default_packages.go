package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/fgjcarlos/nrcc/internal/model"
)

// Default packages are npm packages NRCC installs into the Node-RED user dir
// itself (issue #1167). The version is pinned here so adopting a new release
// is a reviewed NRCC change, never a floating "latest".
const (
	tesseraPackageName    = "@fgjcarlos/node-red-tessera"
	tesseraPackageVersion = "0.9.0"
	tesseraPackageSpec    = tesseraPackageName + "@" + tesseraPackageVersion

	// defaultPackagesStateFile records the operator's opt-outs. It lives in the
	// data dir so it travels with backups and restores.
	defaultPackagesStateFile = "nrcc-default-packages.json"

	// DefaultPackagesBootTimeout bounds the boot-time install so a stalled
	// registry cannot hold Node-RED back for the full npm install timeout.
	DefaultPackagesBootTimeout = 3 * time.Minute
)

type defaultPackage struct{ name, version string }

var defaultPackages = []defaultPackage{{tesseraPackageName, tesseraPackageVersion}}

// DefaultPackageOutcome is what the boot-time check did with one package.
type DefaultPackageOutcome string

const (
	DefaultPackageInstalled DefaultPackageOutcome = "installed"
	DefaultPackagePresent   DefaultPackageOutcome = "present"
	DefaultPackageOptedOut  DefaultPackageOutcome = "opted-out"
	DefaultPackageFailed    DefaultPackageOutcome = "failed"
)

// DefaultPackageResult reports the boot-time outcome for one default package.
type DefaultPackageResult struct {
	Name    string
	Spec    string
	Outcome DefaultPackageOutcome
	Error   string
}

// Attempted reports whether NRCC tried to change the user dir, which is what
// the audit log records.
func (r DefaultPackageResult) Attempted() bool {
	return r.Outcome == DefaultPackageInstalled || r.Outcome == DefaultPackageFailed
}

type defaultPackagesState struct {
	OptedOut []string `json:"optedOut"`
}

func isDefaultPackage(name string) bool {
	return slices.ContainsFunc(defaultPackages, func(p defaultPackage) bool { return p.name == name })
}

func readDefaultPackagesState(dataDir string) (defaultPackagesState, error) {
	var state defaultPackagesState
	// #nosec G304 -- constant file name under the managed data dir.
	data, err := os.ReadFile(filepath.Join(dataDir, defaultPackagesStateFile))
	if errors.Is(err, os.ErrNotExist) {
		return state, nil
	}
	if err != nil {
		return state, fmt.Errorf("read %s: %w", defaultPackagesStateFile, err)
	}
	if err := json.Unmarshal(data, &state); err != nil {
		return state, fmt.Errorf("parse %s: %w", defaultPackagesStateFile, err)
	}
	return state, nil
}

func setDefaultPackageOptOut(dataDir, name string, optOut bool) error {
	state, err := readDefaultPackagesState(dataDir)
	if err != nil {
		return err
	}
	has := slices.Contains(state.OptedOut, name)
	if has == optOut {
		return nil
	}
	if optOut {
		state.OptedOut = append(state.OptedOut, name)
	} else {
		state.OptedOut = slices.DeleteFunc(state.OptedOut, func(n string) bool { return n == name })
	}
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	return atomicWriteFile(filepath.Join(dataDir, defaultPackagesStateFile), append(data, '\n'))
}

// installedModuleVersion returns the version in node_modules/<name>, or "".
func installedModuleVersion(dataDir, name string) string {
	// #nosec G304 -- name comes from the constant default package list.
	data, err := os.ReadFile(filepath.Join(dataDir, "node_modules", filepath.FromSlash(name), "package.json"))
	if err != nil {
		return ""
	}
	var pkg struct {
		Version string `json:"version"`
	}
	if json.Unmarshal(data, &pkg) != nil {
		return ""
	}
	return pkg.Version
}

// EnsureDefaultPackages installs every default package that is missing from
// the Node-RED user dir and not opted out. It runs at boot, before Node-RED
// starts, so no restart is needed. It never fails boot: errors are returned
// per package for the Libraries page and the audit log.
func EnsureDefaultPackages(ctx context.Context, dataDir string, install func(context.Context, string) error) []DefaultPackageResult {
	results := make([]DefaultPackageResult, 0, len(defaultPackages))
	fail := func(err error) []DefaultPackageResult {
		for _, p := range defaultPackages {
			results = append(results, DefaultPackageResult{Name: p.name, Spec: p.name + "@" + p.version, Outcome: DefaultPackageFailed, Error: err.Error()})
		}
		return results
	}
	release, err := acquireIdleDataDirLock(dataDir)
	if err != nil {
		return fail(err)
	}
	defer release()
	state, err := readDefaultPackagesState(dataDir)
	if err != nil {
		return fail(err)
	}
	for _, p := range defaultPackages {
		r := DefaultPackageResult{Name: p.name, Spec: p.name + "@" + p.version}
		switch {
		case slices.Contains(state.OptedOut, p.name):
			r.Outcome = DefaultPackageOptedOut
		case installedModuleVersion(dataDir, p.name) != "":
			// Any installed version wins: an operator upgrade is not undone.
			r.Outcome = DefaultPackagePresent
		default:
			if err := install(ctx, r.Spec); err != nil {
				r.Outcome, r.Error = DefaultPackageFailed, err.Error()
			} else {
				r.Outcome = DefaultPackageInstalled
			}
		}
		results = append(results, r)
	}
	return results
}

// SetDefaultPackageResults stores the boot-time outcomes for the Libraries page.
func (s *LibraryService) SetDefaultPackageResults(results []DefaultPackageResult) {
	s.defaultMu.Lock()
	defer s.defaultMu.Unlock()
	s.defaultResults = slices.Clone(results)
}

// DefaultPackages reports each default package with its pinned and installed
// version, the opt-out flag and the last boot-time outcome.
func (s *LibraryService) DefaultPackages() ([]model.DefaultPackageInfo, error) {
	state, err := readDefaultPackagesState(s.dataDir)
	if err != nil {
		return nil, err
	}
	s.defaultMu.Lock()
	results := slices.Clone(s.defaultResults)
	s.defaultMu.Unlock()
	out := make([]model.DefaultPackageInfo, 0, len(defaultPackages))
	for _, p := range defaultPackages {
		info := model.DefaultPackageInfo{
			Name:             p.name,
			PinnedVersion:    p.version,
			InstalledVersion: installedModuleVersion(s.dataDir, p.name),
			OptedOut:         slices.Contains(state.OptedOut, p.name),
		}
		for _, r := range results {
			if r.Name == p.name {
				info.LastOutcome, info.LastError = string(r.Outcome), r.Error
			}
		}
		out = append(out, info)
	}
	return out, nil
}
