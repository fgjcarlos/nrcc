package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/fgjcarlos/nrcc/internal/secretenv"
)

// ResticProvider shells out to the restic binary. All configuration is
// passed via env vars (RESTIC_REPOSITORY, RESTIC_PASSWORD) so credentials
// never appear in process argv.
//
// ponytail: per-call exec spawn is fine for the local-provider scale (one
// snapshot per scheduler tick + manual triggers). If providers are called
// concurrently the underlying binary invocation is read-only on the
// repository, but the local cache directory can race — document that the
// NRCC instance owns one restic cache dir (NRCC_RESTIC_CACHE_DIR or
// derived from temp).
type ResticProvider struct {
	// Binary is the absolute path or PATH-relative name for restic.
	Binary string
	// Repo is the RESTIC_REPOSITORY value (path, s3:bucket, etc.).
	Repo string
	// Password is the RESTIC_PASSWORD value. Either Password or
	// PasswordFile must be set.
	Password string
	// PasswordFile is the path to the RESTIC_PASSWORD_FILE.
	PasswordFile string
	// CacheDir is the RESTIC_CACHE_DIR. If empty, os.TempDir() is used.
	CacheDir    string
	KeepDaily   int
	KeepWeekly  int
	KeepMonthly int
	// extraEnv holds backend credentials passed only in the child environment.
	extraEnv      []string
	SSHPrivateKey string
	SSHKnownHosts string
	RESTUsername  string
	RESTPassword  string
	initMu        sync.Mutex
	initialized   bool
}

// ResticConfig captures the operator-facing knobs for the ResticProvider.
// Empty fields fall back to environment variables or safe defaults.
type ResticConfig struct {
	Binary        string
	Repo          string
	Password      string
	PasswordFile  string
	CacheDir      string
	ExtraEnv      []string
	SSHPrivateKey string
	SSHKnownHosts string
	RESTUsername  string
	RESTPassword  string
	KeepDaily     int
	KeepWeekly    int
	KeepMonthly   int
}

// NewResticProvider builds a provider from a config struct. The repo must
// be non-empty; everything else is optional.
func NewResticProvider(cfg ResticConfig) (*ResticProvider, error) {
	if strings.TrimSpace(cfg.Repo) == "" {
		return nil, fmt.Errorf("restic provider requires a non-empty Repo")
	}
	if strings.TrimSpace(cfg.Password) == "" && strings.TrimSpace(cfg.PasswordFile) == "" {
		return nil, fmt.Errorf("restic provider requires either Password or PasswordFile")
	}
	if cfg.KeepDaily < 0 || cfg.KeepWeekly < 0 || cfg.KeepMonthly < 0 {
		return nil, errors.New("restic retention counts must be non-negative")
	}
	if (cfg.RESTUsername == "") != (cfg.RESTPassword == "") {
		return nil, errors.New("restic REST basic authentication requires username and password")
	}
	binary := strings.TrimSpace(cfg.Binary)
	if binary == "" {
		binary = "restic"
	}
	return &ResticProvider{
		Binary:        binary,
		Repo:          cfg.Repo,
		Password:      cfg.Password,
		PasswordFile:  cfg.PasswordFile,
		CacheDir:      cfg.CacheDir,
		SSHPrivateKey: cfg.SSHPrivateKey,
		SSHKnownHosts: cfg.SSHKnownHosts,
		RESTUsername:  cfg.RESTUsername,
		RESTPassword:  cfg.RESTPassword,
		KeepDaily:     cfg.KeepDaily,
		KeepWeekly:    cfg.KeepWeekly,
		KeepMonthly:   cfg.KeepMonthly,
		extraEnv:      cfg.ExtraEnv,
	}, nil
}

// NewResticProviderFromEnv builds a provider from NRCC_RESTIC_* environment
// variables. Returns nil + nil error if NRCC_RESTIC_REPO is unset (caller
// should keep NoopProvider). Returns a non-nil error only when the env is
// set but misconfigured.
func NewResticProviderFromEnv() (*ResticProvider, error) {
	repo := secretenv.Getenv("NRCC_RESTIC_REPO")
	if strings.TrimSpace(repo) == "" {
		return nil, nil
	}
	cfg := ResticConfig{
		Binary:       os.Getenv("NRCC_RESTIC_BINARY"),
		Repo:         repo,
		Password:     secretenv.Getenv("NRCC_RESTIC_PASSWORD"),
		PasswordFile: os.Getenv("NRCC_RESTIC_PASSWORD_FILE"),
		CacheDir:     os.Getenv("NRCC_RESTIC_CACHE_DIR"),
		RESTUsername: secretenv.Getenv("RESTIC_REST_USERNAME"),
		RESTPassword: secretenv.Getenv("RESTIC_REST_PASSWORD"),
	}
	return NewResticProvider(cfg)
}

func (p *ResticProvider) Name() string { return "restic" }

// Initialize creates a repository explicitly; unlike backup's lazy init,
// already-initialized repositories are reported as an error to the caller.
func (p *ResticProvider) Initialize(ctx context.Context) error {
	_, err := p.run(ctx, "init")
	return err
}

// TestConnection verifies repository access without returning Restic output.
func (p *ResticProvider) TestConnection(ctx context.Context) error {
	_, err := p.run(ctx, "snapshots", "--json", "--tag", "nrcc")
	return err
}

// env returns the env entries required for every restic invocation. Does not
// include OS env; callers pass the result as cmd.Env.
func (p *ResticProvider) env() []string {
	env := []string{
		"RESTIC_REPOSITORY=" + p.Repo,
	}
	if p.Password != "" {
		env = append(env, "RESTIC_PASSWORD="+p.Password)
	}
	if p.PasswordFile != "" {
		env = append(env, "RESTIC_PASSWORD_FILE="+p.PasswordFile)
	}
	if p.RESTUsername != "" {
		env = append(env, "RESTIC_REST_USERNAME="+p.RESTUsername, "RESTIC_REST_PASSWORD="+p.RESTPassword)
	}
	if strings.HasPrefix(p.Repo, "sftp:") {
		env = append(env, "PATH=/usr/bin:/bin")
		if p.SSHPrivateKey == "" {
			for _, key := range []string{"HOME", "SSH_AUTH_SOCK"} {
				if value := os.Getenv(key); value != "" {
					env = append(env, key+"="+value)
				}
			}
		}
	}
	cache := p.CacheDir
	if cache == "" {
		cache = filepath.Join(os.TempDir(), "nrcc-restic-cache")
	}
	env = append(env, "RESTIC_CACHE_DIR="+cache)
	env = append(env, p.extraEnv...)
	return env
}

// run executes restic and reports only a bounded diagnostic code. stdout and
// stderr are untrusted tool output and may contain credentials or repository URLs.
func (p *ResticProvider) run(ctx context.Context, args ...string) ([]byte, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithTimeout(ctx, resticCommandTimeout)
	defer cancel()
	sshArgs, cleanup, err := p.prepareSFTPArgs()
	if err != nil {
		return nil, err
	}
	defer cleanup()
	if sshArgs != "" {
		args = append([]string{"-o", "sftp.args=" + sshArgs}, args...)
	}
	// #nosec G204 -- p.Binary is operator-supplied via configuration; args are validated by the restic provider.
	cmd := exec.CommandContext(ctx, p.Binary, args...)
	cmd.Env = p.env()
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("restic %s failed (%s)", cmdName(args), resticDiagnosticCode(stderr.String()))
	}
	return stdout.Bytes(), nil
}

// cmdName returns a short stable label for a restic invocation. Used in
// error messages so we never echo the raw argv back to the caller.
func cmdName(args []string) string {
	if len(args) == 0 {
		return "command"
	}
	return args[0]
}

func resticDiagnosticCode(stderr string) string {
	message := strings.ToLower(stderr)
	switch {
	case strings.Contains(message, "already initialized"), strings.Contains(message, "config file already exists"):
		return "repository_already_initialized"
	case strings.Contains(message, "wrong password"), strings.Contains(message, "wrong key"):
		return "authentication_failed"
	case strings.Contains(message, "repository does not exist"), strings.Contains(message, "unable to open config file"):
		return "repository_unavailable"
	case strings.Contains(message, "unable to create lock"), strings.Contains(message, "repository is already locked"):
		return "repository_locked"
	default:
		return "command_failed"
	}
}

// Snapshot uploads the file at srcPath. The repository is created on first
// call (restic's `backup` command fails if the repo is uninitialized; we
// try `init` first and ignore "already exists" errors).
func (p *ResticProvider) Snapshot(ctx context.Context, srcPath string) (string, error) {
	if _, err := os.Stat(srcPath); err != nil {
		return "", fmt.Errorf("snapshot source missing: %w", err)
	}
	if err := p.initRepoIfNeeded(ctx); err != nil {
		return "", err
	}

	// restic `backup` tags the file with its host path; we pass the
	// absolute path so the snapshot IDs are reproducible.
	stdout, err := p.run(ctx, "backup", "--json", "--tag", "nrcc", srcPath)
	if err != nil {
		return "", err
	}
	// stdout contains one JSON line per progress event. The final line has
	// message_type == "summary" and a snapshot id.
	id, perr := parseResticSnapshotID(stdout)
	if perr != nil {
		return "", perr
	}
	if err := validateResticSnapshotID(id); err != nil {
		return "", errors.New("restic backup completed but no valid snapshot id was reported")
	}
	return id, nil
}

// initRepoIfNeeded runs `restic init` and treats "already initialized" as a
// no-op (restic exits non-zero with a clear message in that case). The first
// concurrent caller wins; the rest piggyback on its result.
func (p *ResticProvider) initRepoIfNeeded(ctx context.Context) error {
	p.initMu.Lock()
	defer p.initMu.Unlock()
	if p.initialized {
		return nil
	}
	if _, err := p.run(ctx, "init"); err != nil && !strings.Contains(err.Error(), "repository_already_initialized") {
		return err
	}
	p.initialized = true
	return nil
}

func (p *ResticProvider) List(ctx context.Context) ([]RemoteBackup, error) {
	stdout, err := p.run(ctx, "snapshots", "--json", "--tag", "nrcc")
	if err != nil {
		return nil, err
	}
	var raw []struct {
		ID   string    `json:"id"`
		Time time.Time `json:"time"`
	}
	if err := json.Unmarshal(stdout, &raw); err != nil {
		return nil, errors.New("parse restic snapshots: invalid tool response")
	}
	out := make([]RemoteBackup, 0, len(raw))
	for _, r := range raw {
		if err := validateResticSnapshotID(r.ID); err != nil {
			return nil, errors.New("parse restic snapshots: invalid snapshot id")
		}
		out = append(out, RemoteBackup{ID: r.ID, Time: r.Time})
	}
	return out, nil
}

func (p *ResticProvider) Restore(ctx context.Context, remoteID, dstPath, root string) error {
	if err := validateResticSnapshotID(remoteID); err != nil {
		return err
	}
	// HIGH-007: refuse to hand restic a destination that escapes the
	// operator's data volume. validateRestoreDestination canonicalizes via
	// filepath.Abs + filepath.Rel so "../" segments and absolute siblings
	// are both caught. No file is created and no subprocess is run if the
	// check fails.
	if err := ValidateRestoreDestination(dstPath, root); err != nil {
		return err
	}
	if err := os.MkdirAll(dstPath, 0o750); err != nil {
		return err
	}
	if _, err := p.run(ctx, "restore", remoteID, "--target", dstPath); err != nil {
		return err
	}
	return nil
}

// validateResticSnapshotID rejects anything that is not a hex restic
// snapshot id (typically 8–64 lowercase hex chars). Admin-only callers
// still get validation so a typo or hostile admin tool cannot smuggle
// argv flags via the id field.
func validateResticSnapshotID(id string) error {
	if id == "" {
		return errors.New("remote id required")
	}
	if len(id) < 8 || len(id) > 64 {
		return errors.New("remote id has invalid length")
	}
	for _, r := range id {
		isDigit := r >= '0' && r <= '9'
		isHexLetter := r >= 'a' && r <= 'f'
		if !isDigit && !isHexLetter {
			return errors.New("remote id must be lowercase hex")
		}
	}
	return nil
}

// parseResticSnapshotID scans the `restic backup --json` output for the
// final "summary" event and returns its `snapshot_id`. restic emits one
// JSON object per line in non-deterministic order.
func parseResticSnapshotID(out []byte) (string, error) {
	var snapshotID string
	scanner := bytes.Split(out, []byte("\n"))
	for _, line := range scanner {
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}
		var ev struct {
			MessageType string `json:"message_type"`
			SnapshotID  string `json:"snapshot_id"`
		}
		if err := json.Unmarshal(line, &ev); err != nil {
			// Non-fatal: restic can print non-JSON banners on some
			// versions; skip them and keep scanning.
			continue
		}
		if ev.MessageType == "summary" && ev.SnapshotID != "" {
			snapshotID = ev.SnapshotID
		}
	}
	return snapshotID, nil
}
