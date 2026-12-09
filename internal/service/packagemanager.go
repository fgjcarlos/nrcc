package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Bounded timeouts for npm subprocess invocations. The constants are exported
// (within the package) so tests can override them in short mode if needed.
// installTimeout / uninstallTimeout are deliberately generous because a fresh
// npm install on a slow registry can legitimately take minutes; the value is
// bounded so a stalled child cannot pin the handler goroutine forever
// (regression for HIGH-004).
const (
	installTimeout   = 5 * time.Minute
	uninstallTimeout = 5 * time.Minute
	checkTimeout     = 10 * time.Second
)

// PackageManager defines operations for package management.
// All methods accept a context so the caller can cancel the underlying
// subprocess (client disconnect, server shutdown, or hard deadline).
type PackageManager interface {
	Install(ctx context.Context, pkg string) error
	Uninstall(ctx context.Context, pkg string) error
}

// NpmPackageManager implements PackageManager using npm
type NpmPackageManager struct {
	WorkDir string
	Bin     string
	// SaveExact declares installs with their exact version instead of npm's
	// default "^" range; default packages need it so a restore keeps the pin.
	SaveExact bool
}

// NewNpmPackageManager creates a new NpmPackageManager, resolving the npm binary path.
func NewNpmPackageManager(workDir string) *NpmPackageManager {
	return &NpmPackageManager{
		WorkDir: workDir,
		Bin:     resolveNpmBin(),
	}
}

// ensureNpm runs bin --version to verify that npm is available and executable.
// If the binary cannot be executed, it returns a descriptive error.
func ensureNpm(bin string) error {
	if err := exec.Command(bin, "--version").Run(); err != nil {
		return fmt.Errorf("npm is required but was not found or could not run at %q: %w", bin, err)
	}
	return nil
}

// resolveNpmBin returns the path to the npm binary using the following precedence:
//  1. NPM_BIN environment variable (set by /etc/nrcc/nrcc.env via issue #257)
//  2. npm on PATH via exec.LookPath
//  3. Known installation candidate paths (nvm, system, Homebrew)
//  4. Bare "npm" (falls back to PATH resolution at exec time)
func resolveNpmBin() string {
	if bin := os.Getenv("NPM_BIN"); bin != "" {
		return bin
	}

	if bin, err := exec.LookPath("npm"); err == nil {
		return bin
	}

	var candidates []string
	if home, err := os.UserHomeDir(); err == nil {
		if matches, err := filepath.Glob(filepath.Join(home, ".nvm", "versions", "node", "*", "bin", "npm")); err == nil {
			candidates = append(candidates, matches...)
		}
	}

	candidates = append(candidates,
		"/usr/local/bin/npm",
		"/usr/bin/npm",
		"/opt/homebrew/bin/npm",
	)

	for _, candidate := range candidates {
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() && info.Mode()&0111 != 0 {
			return candidate
		}
	}

	return "npm"
}

var (
	ErrInvalidPackageName = errors.New("invalid package name")

	// Match registry names with optional tags or version ranges, not aliases, paths, or repositories.
	validPackageRe = regexp.MustCompile(`^(@[a-z0-9][\w.\-]*/)?[a-z0-9][\w.\-]*(@[[:alnum:]~^*<>=][[:alnum:]_.~^*<>=+-]*)?$`)
	archiveSpecRe  = regexp.MustCompile(`(?i)\.(?:tar(?:\.gz)?|tgz)$`)
)

// ValidatePackageName checks that a string is a safe npm package specifier.
func ValidatePackageName(pkg string) error {
	if pkg == "" {
		return fmt.Errorf("%w: empty name", ErrInvalidPackageName)
	}
	if len(pkg) > 214 {
		return fmt.Errorf("%w: exceeds max length", ErrInvalidPackageName)
	}
	if strings.ContainsAny(pkg, ";|&$`(){}!'\"\\") {
		return fmt.Errorf("%w: contains shell metacharacters", ErrInvalidPackageName)
	}
	if strings.Contains(pkg, "..") || strings.HasPrefix(pkg, "/") || strings.HasPrefix(pkg, ".") {
		return fmt.Errorf("%w: path-like specifier not allowed", ErrInvalidPackageName)
	}
	if strings.Contains(pkg, "://") {
		return fmt.Errorf("%w: URL specifier not allowed", ErrInvalidPackageName)
	}
	if strings.ContainsAny(pkg, " \t\n\r") {
		return fmt.Errorf("%w: contains whitespace", ErrInvalidPackageName)
	}
	// npm treats archive suffixes as local files, except on bare scoped names.
	if strings.LastIndexByte(pkg, '@') != 0 && archiveSpecRe.MatchString(pkg) {
		return fmt.Errorf("%w: archive specifier not allowed", ErrInvalidPackageName)
	}
	if !validPackageRe.MatchString(pkg) {
		return fmt.Errorf("%w: %q does not match npm naming rules", ErrInvalidPackageName, pkg)
	}
	return nil
}

// Install installs a package using npm install. The call is bounded by the
// package-level installTimeout (regression for HIGH-004: a child process must
// not outlive its request context). If ctx is canceled before npm finishes,
// the child is killed and Install returns a non-nil error.
func (p *NpmPackageManager) Install(ctx context.Context, pkg string) error {
	if err := ValidatePackageName(pkg); err != nil {
		return err
	}
	if err := ensureNpm(p.Bin); err != nil {
		return err
	}

	runCtx, cancel := context.WithTimeout(ctx, installTimeout)
	defer cancel()

	args := []string{"install", "--no-fund", "--no-audit"}
	if p.SaveExact {
		args = append(args, "--save-exact")
	}
	// #nosec G204 -- p.Bin is operator-supplied via configuration; pkg comes from a managed registry catalog.
	cmd := exec.CommandContext(runCtx, p.Bin, append(args, pkg)...)
	cmd.Dir = p.WorkDir
	cmd.Stdout = os.Stdout
	// Keep npm's own message for the caller (issue #1167) while still logging it.
	var stderr bytes.Buffer
	cmd.Stderr = io.MultiWriter(os.Stderr, &stderr)

	if err := cmd.Run(); err != nil {
		if msg := npmStderrTail(stderr.Bytes()); msg != "" {
			return fmt.Errorf("failed to install package with npm (%s): %w: %s", p.Bin, err, msg)
		}
		return fmt.Errorf("failed to install package with npm (%s): %w", p.Bin, err)
	}

	return nil
}

// npmStderrTail keeps the last 1 KiB of npm's stderr, trimmed, for an error.
func npmStderrTail(b []byte) string {
	const maxTail = 1024
	if len(b) > maxTail {
		b = b[len(b)-maxTail:]
	}
	return strings.TrimSpace(string(b))
}

// InstallDependencies reinstalls the modules package.json declares. A restore
// replaces package.json, so node_modules must be rebuilt from the restored
// manifest before Node-RED loads it (issue #1024).
func (p *NpmPackageManager) InstallDependencies(ctx context.Context) error {
	if err := ensureNpm(p.Bin); err != nil {
		return err
	}

	runCtx, cancel := context.WithTimeout(ctx, installTimeout)
	defer cancel()

	// #nosec G204 -- p.Bin is operator-supplied via configuration; the arguments are constant.
	cmd := exec.CommandContext(runCtx, p.Bin, "install", "--no-fund", "--no-audit")
	cmd.Dir = p.WorkDir
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	if err := cmd.Run(); err != nil {
		return fmt.Errorf("failed to install dependencies with npm (%s): %w", p.Bin, err)
	}
	return nil
}

// Uninstall uninstalls a package using npm uninstall. Mirror of Install —
// bounded by uninstallTimeout and respects the caller's context cancellation.
func (p *NpmPackageManager) Uninstall(ctx context.Context, pkg string) error {
	if err := ValidatePackageName(pkg); err != nil {
		return err
	}
	if err := ensureNpm(p.Bin); err != nil {
		return err
	}

	runCtx, cancel := context.WithTimeout(ctx, uninstallTimeout)
	defer cancel()

	// #nosec G204 -- p.Bin is operator-supplied via configuration; pkg comes from a managed registry catalog.
	cmd := exec.CommandContext(runCtx, p.Bin, "uninstall", "--no-fund", "--no-audit", pkg)
	cmd.Dir = p.WorkDir
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	if err := cmd.Run(); err != nil {
		return fmt.Errorf("failed to uninstall package with npm (%s): %w", p.Bin, err)
	}

	return nil
}
