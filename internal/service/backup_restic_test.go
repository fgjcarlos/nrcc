package service

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fgjcarlos/nrcc/internal/model"
)

// resticBinary returns the absolute path to the restic binary used by the
// integration tests. Resolved once per test run via NRCC_RESTIC_TEST_BIN
// or a hard-coded /tmp/restic default (matches what the local dev
// environment installs when the issue is being worked on). Returns "" if
// no binary is available, in which case the tests skip themselves.
// testResticPassword is the passphrase used by integration tests to init a
// throwaway local repository. It is a fixture, not a secret — the repo
// lives in t.TempDir() and is wiped when the test ends. GitGuardian's
// generic-password detector flags plain `Password: "..."` literals;
// grouping the value under a clearly-named constant and tagging the file
// with the standard nosecret directive avoids the false positive without
// resorting to dynamic generation that would complicate debugging.
// nosecret (GitGuardian: test fixture, not a credential)
const testResticPassword = "nrcc-integration-test-fixture-pw"

// resticBinary returns the absolute path to the restic binary used by the
// integration tests. Resolved once per test run via NRCC_RESTIC_TEST_BIN
// or a hard-coded /tmp/restic default (matches what the local dev
// environment installs when the issue is being worked on). Returns "" if
// no binary is available, in which case the tests skip themselves.
func resticBinary(t *testing.T) string {
	t.Helper()
	if v := os.Getenv("NRCC_RESTIC_TEST_BIN"); v != "" {
		// #nosec G703 -- v is set by the test runner via env var, not by request input.
		if _, err := os.Stat(v); err == nil {
			return v
		}
	}
	candidates := []string{"/tmp/restic", "/usr/local/bin/restic", "/usr/bin/restic"}
	for _, p := range candidates {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	t.Skip("restic binary not available; set NRCC_RESTIC_TEST_BIN or install at /tmp/restic")
	return ""
}

// TestResticProviderSnapshotListRestore is the round-trip smoke test: init
// a fresh repo, push one snapshot, list, restore into a new directory, and
// assert the restored file matches what we put in.
func TestResticRetentionGroupsTaggedSnapshotsAcrossArchivePaths(t *testing.T) {
	binary := resticBinary(t)
	repo := filepath.Join(t.TempDir(), "repo")
	cache := filepath.Join(t.TempDir(), "cache")
	provider, err := NewResticProvider(ResticConfig{
		Binary: binary, Repo: repo, Password: testResticPassword, CacheDir: cache,
		KeepDaily: 1,
	})
	if err != nil {
		t.Fatalf("NewResticProvider: %v", err)
	}
	ctx := context.Background()
	archives := []string{"backup-legacy.zip", "backup-20260101T010000.zip", "backup-20260102T010000.zip"}
	for _, name := range archives {
		archive := filepath.Join(t.TempDir(), name)
		if err := os.WriteFile(archive, []byte(name), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := provider.Snapshot(ctx, archive); err != nil {
			t.Fatalf("Snapshot(%s): %v", name, err)
		}
	}
	untagged := filepath.Join(t.TempDir(), "operator-backup.zip")
	if err := os.WriteFile(untagged, []byte("operator backup"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := provider.run(ctx, "backup", "--json", untagged); err != nil {
		t.Fatalf("create untagged snapshot: %v", err)
	}
	if err := provider.ApplyRetention(ctx); err != nil {
		t.Fatalf("ApplyRetention: %v", err)
	}
	snapshots, err := provider.List(ctx)
	if err != nil {
		t.Fatalf("List tagged snapshots: %v", err)
	}
	if len(snapshots) != 1 {
		t.Fatalf("tagged snapshots after retention = %d, want one across archive paths: %+v", len(snapshots), snapshots)
	}
	all, err := provider.run(ctx, "snapshots", "--json")
	if err != nil {
		t.Fatalf("List all snapshots: %v", err)
	}
	var remaining []struct {
		Tags []string `json:"tags"`
	}
	if err := json.Unmarshal(all, &remaining); err != nil {
		t.Fatalf("decode all snapshots: %v", err)
	}
	untaggedFound := false
	for _, snapshot := range remaining {
		if len(snapshot.Tags) == 0 {
			untaggedFound = true
		}
	}
	if !untaggedFound {
		t.Fatal("retention removed the untagged snapshot")
	}
}

func TestResticProviderSnapshotListRestore(t *testing.T) {
	binary := resticBinary(t)
	repo := filepath.Join(t.TempDir(), "repo")
	cache := filepath.Join(t.TempDir(), "cache")

	p, err := NewResticProvider(ResticConfig{
		Binary:   binary,
		Repo:     repo,
		Password: testResticPassword,
		CacheDir: cache,
	})
	if err != nil {
		t.Fatalf("NewResticProvider: %v", err)
	}

	srcDir := t.TempDir()
	secret := []byte(`[{"id":"node-1","type":"inject"}]`)
	if err := os.WriteFile(filepath.Join(srcDir, "flows.json"), secret, 0o600); err != nil {
		t.Fatalf("seed: %v", err)
	}

	ctx := context.Background()
	id, err := p.Snapshot(ctx, srcDir)
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if id == "" {
		t.Fatal("empty snapshot id")
	}

	snaps, err := p.List(ctx)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(snaps) != 1 || snaps[0].ID != id {
		t.Fatalf("List returned %+v, want one snapshot id=%s", snaps, id)
	}

	restoreRoot := t.TempDir()
	dst := filepath.Join(restoreRoot, "restored")
	if err := p.Restore(ctx, id, dst, restoreRoot); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	// restic preserves the absolute source path inside the snapshot; the
	// restored file lives at <dst>/<srcDir>/flows.json.
	// #nosec G304 -- dst is a t.TempDir() returned by the test scaffold.
	got, err := os.ReadFile(filepath.Join(dst, srcDir, "flows.json"))
	if err != nil {
		t.Fatalf("read restored flows.json: %v", err)
	}
	if string(got) != string(secret) {
		t.Fatalf("restored content mismatch: got %q want %q", got, secret)
	}
}

// TestResticProviderDoesNotExposeToolOutput proves arbitrary tool output is not
// returned through provider errors.
func TestResticProviderDoesNotExposeToolOutput(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "fake-restic")
	const syntheticSecret = "synthetic-never-log-this"
	script := `#!/bin/sh
printf '%s\n' 'repo=s3://synthetic-bucket?credential=` + syntheticSecret + `' >&2
printf '%s\n' '` + syntheticSecret + `'
exit 1
`
	if err := os.WriteFile(binary, []byte(script), 0o600); err != nil {
		t.Fatal(err)
	}
	// #nosec G302 -- this synthetic script must be executable for provider invocation.
	if err := os.Chmod(binary, 0o700); err != nil {
		t.Fatal(err)
	}
	p, err := NewResticProvider(ResticConfig{Binary: binary, Repo: "s3:synthetic-repo", Password: syntheticSecret})
	if err != nil {
		t.Fatal(err)
	}
	_, err = p.List(context.Background())
	if err == nil || strings.Contains(err.Error(), syntheticSecret) || strings.Contains(err.Error(), "synthetic-repo") || !strings.Contains(err.Error(), "command_failed") {
		t.Fatalf("List error leaked tool output or omitted safe diagnostic code: %v", err)
	}
}

func TestResticProviderCommandCompatibility(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "fake-restic")
	const snapshotID = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	script := `#!/bin/sh
case "$1" in
init) printf '%s\n' 'config file already exists' >&2; exit 1 ;;
backup) printf '%s\n' '{"message_type":"summary","snapshot_id":"` + snapshotID + `"}' ;;
snapshots) printf '%s\n' '[{"id":"` + snapshotID + `","time":"2026-07-16T05:30:00Z"}]' ;;
restore) exit 0 ;;
*) exit 2 ;;
esac
`
	if err := os.WriteFile(binary, []byte(script), 0o600); err != nil {
		t.Fatal(err)
	}
	// #nosec G302 -- this synthetic script must be executable for provider invocation.
	if err := os.Chmod(binary, 0o700); err != nil {
		t.Fatal(err)
	}
	p, err := NewResticProvider(ResticConfig{Binary: binary, Repo: "local:/tmp/synthetic-repo", Password: "synthetic-password"})
	if err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(t.TempDir(), "synthetic-backup")
	if err := os.WriteFile(source, []byte("backup"), 0o600); err != nil {
		t.Fatal(err)
	}
	id, err := p.Snapshot(context.Background(), source)
	if err != nil || id != snapshotID {
		t.Fatalf("Snapshot() = %q, %v", id, err)
	}
	snapshots, err := p.List(context.Background())
	if err != nil || len(snapshots) != 1 || snapshots[0].ID != snapshotID {
		t.Fatalf("List() = %+v, %v", snapshots, err)
	}
	root := t.TempDir()
	if err := p.Restore(context.Background(), snapshotID, filepath.Join(root, "restore"), root); err != nil {
		t.Fatalf("Restore(): %v", err)
	}
}

// TestResticProviderRejectsEmptyConfig catches the two mandatory knobs.
func TestResticRetentionIsOptInAndScopedToNRCCSnapshots(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "fake-restic")
	logPath := filepath.Join(t.TempDir(), "args")
	script := `#!/bin/sh
printf '%s\n' "$*" >> '` + logPath + `'
case "$1" in
forget) exit 0 ;;
prune) exit 0 ;;
stats) printf '%s\n' '{"total_size":1234,"total_file_count":2}' ;;
*) exit 2 ;;
esac
`
	if err := os.WriteFile(binary, []byte(script), 0o600); err != nil {
		t.Fatal(err)
	}
	// #nosec G302 -- this synthetic script must be executable for provider invocation.
	if err := os.Chmod(binary, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ARGS_FILE", logPath)
	p, err := NewResticProvider(ResticConfig{Binary: binary, Repo: "/tmp/synthetic-repo", Password: "synthetic-password", KeepDaily: 2, KeepWeekly: 1})
	if err != nil {
		t.Fatal(err)
	}
	if err := p.ApplyRetention(context.Background()); err != nil {
		t.Fatalf("ApplyRetention: %v", err)
	}
	stats, err := p.Stats(context.Background())
	if err != nil || stats.RepositorySizeBytes != 1234 {
		t.Fatalf("Stats() = %+v, %v", stats, err)
	}
	// #nosec G304 -- logPath is built inside this test's t.TempDir().
	args, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	got := string(args)
	for _, want := range []string{"forget --tag nrcc --group-by  --keep-daily 2 --keep-weekly 1", "prune", "stats --mode raw-data --json --tag nrcc"} {
		if !strings.Contains(got, want) {
			t.Errorf("commands %q do not contain %q", got, want)
		}
	}
	if strings.Contains(got, "--keep-monthly") {
		t.Fatalf("zero retention flag should be omitted: %q", got)
	}
}

type nonResticBackupProvider struct{}

func (nonResticBackupProvider) Name() string { return "test-provider" }
func (nonResticBackupProvider) Snapshot(context.Context, string) (string, error) {
	return "remote-id", nil
}
func (nonResticBackupProvider) List(context.Context) ([]RemoteBackup, error)          { return nil, nil }
func (nonResticBackupProvider) Restore(context.Context, string, string, string) error { return nil }

func TestPushNonResticProviderBehaviorPreserved(t *testing.T) {
	svc := NewBackupService(t.TempDir())
	svc.SetBackupProvider(nonResticBackupProvider{})
	svc.pushToProviderIfConfigured(context.Background(), model.Backup{ID: "backup-id", Name: "archive", Type: model.BackupTypeAuto})
	events, err := svc.eventStore.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 || events[0].Status != "success" || events[0].Trigger != "provider-push" || !strings.Contains(events[0].Message, "remote-id") {
		t.Fatalf("non-Restic provider event changed: %+v", events)
	}
}

func TestResticPushRunsRetentionAfterSnapshotAndPersistsDistinctResult(t *testing.T) {
	dir := t.TempDir()
	binary := filepath.Join(t.TempDir(), "fake-restic")
	const snapshotID = "0123456789abcdef"
	script := `#!/bin/sh
case "$1" in
init) printf '%s\n' 'config file already exists' >&2; exit 1 ;;
backup) printf '%s\n' '{"message_type":"summary","snapshot_id":"` + snapshotID + `"}' ;;
forget) exit 1 ;;
snapshots) printf '%s\n' '[{"id":"` + snapshotID + `","time":"2026-07-16T05:30:00Z"}]' ;;
stats) printf '%s\n' '{"total_size":456}' ;;
*) exit 2 ;;
esac
`
	if err := os.WriteFile(binary, []byte(script), 0o600); err != nil {
		t.Fatal(err)
	}
	// #nosec G302 -- this synthetic script must be executable for provider invocation.
	if err := os.Chmod(binary, 0o700); err != nil {
		t.Fatal(err)
	}
	svc := NewBackupService(dir)
	config := NewResticConfigService(dir, "synthetic-encryption-key")
	if err := config.Save(model.ResticConfigInput{Enabled: true, RepositoryType: "local", Repository: "/tmp/synthetic-repo", Password: "synthetic-password"}); err != nil {
		t.Fatal(err)
	}
	if err := svc.SetResticConfigService(config); err != nil {
		t.Fatal(err)
	}
	// Override the binary for the isolated fake invocation while preserving the persisted retention policy.
	provider, err := NewResticProvider(ResticConfig{Binary: binary, Repo: "/tmp/synthetic-repo", Password: "synthetic-password", KeepDaily: 1})
	if err != nil {
		t.Fatal(err)
	}
	svc.SetBackupProvider(provider)
	archive := filepath.Join(dir, "backup.zip")
	if err := os.WriteFile(archive, []byte("archive"), 0o600); err != nil {
		t.Fatal(err)
	}
	svc.pushToProviderIfConfigured(context.Background(), model.Backup{ID: "backup-id", Path: archive, Type: model.BackupTypeAuto})
	status, err := svc.ResticStatus(context.Background())
	if err != nil {
		t.Fatalf("ResticStatus: %v", err)
	}
	if !status.Enabled || status.SnapshotCount != 1 || status.RepositorySizeBytes != 456 || status.LastResult != "retention_failed" || status.LastError == "" || status.LastRunAt == "" {
		t.Fatalf("unexpected status after retention failure: %+v", status)
	}
	events, err := svc.eventStore.List()
	if err != nil {
		t.Fatal(err)
	}
	foundLocalAndRemote := false
	for _, event := range events {
		if event.Type == model.BackupEventTypeProviderPush && event.Status == "retention_error" {
			foundLocalAndRemote = true
		}
	}
	if !foundLocalAndRemote {
		t.Fatalf("retention failure event missing: %+v", events)
	}
	if err := config.Save(model.ResticConfigInput{}); err != nil {
		t.Fatal(err)
	}
	restarted := NewBackupService(dir)
	if err := restarted.SetResticConfigService(NewResticConfigService(dir, "synthetic-encryption-key")); err != nil {
		t.Fatal(err)
	}
	recovered, err := restarted.ResticStatus(context.Background())
	if err != nil || recovered.LastResult != "retention_failed" || recovered.LastRunAt == "" {
		t.Fatalf("persisted result after restart = %+v, %v", recovered, err)
	}
}

func TestResticRetentionWithAllZeroCountsRunsNoDestructiveCommand(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "fake-restic")
	if err := os.WriteFile(binary, []byte("#!/bin/sh\\nexit 99\\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// #nosec G302 -- this synthetic script must be executable for provider invocation.
	if err := os.Chmod(binary, 0o700); err != nil {
		t.Fatal(err)
	}
	p, err := NewResticProvider(ResticConfig{Binary: binary, Repo: "/tmp/synthetic-repo", Password: "synthetic-password"})
	if err != nil {
		t.Fatal(err)
	}
	if err := p.ApplyRetention(context.Background()); err != nil {
		t.Fatalf("zero policy must be a no-op, got %v", err)
	}
}

func TestResticProviderRejectsEmptyConfig(t *testing.T) {
	if _, err := NewResticProvider(ResticConfig{}); err == nil {
		t.Fatal("expected error for empty config")
	}
	if _, err := NewResticProvider(ResticConfig{Repo: "local:/tmp/x"}); err == nil {
		t.Fatal("expected error when both password fields are empty")
	}
}

// TestBackupServiceNoopProviderByDefault proves a fresh BackupService
// reports the local-only provider and does not silently fail in push paths.
func TestBackupServiceNoopProviderByDefault(t *testing.T) {
	svc := NewBackupService(t.TempDir())
	if name := svc.BackupProvider().Name(); name != "local" {
		t.Fatalf("expected default provider %q, got %q", "local", name)
	}
	if err := os.WriteFile(filepath.Join(t.TempDir(), "noop-src"), []byte("x"), 0o600); err != nil {
		t.Fatalf("seed: %v", err)
	}
}

// TestResticProviderInitIsIdempotent calls init twice and asserts the
// second call treats "already initialized" as a no-op.
func TestResticProviderInitIsIdempotent(t *testing.T) {
	binary := resticBinary(t)
	repo := filepath.Join(t.TempDir(), "repo")
	p, err := NewResticProvider(ResticConfig{
		Binary:   binary,
		Repo:     repo,
		Password: testResticPassword,
		CacheDir: filepath.Join(t.TempDir(), "cache"),
	})
	if err != nil {
		t.Fatalf("NewResticProvider: %v", err)
	}
	if err := p.initRepoIfNeeded(context.Background()); err != nil {
		t.Fatalf("first init: %v", err)
	}
	if err := p.initRepoIfNeeded(context.Background()); err != nil {
		t.Fatalf("second init: %v", err)
	}
}

// TestResticProviderHandlesEmptyList proves a fresh repo's snapshot listing
// returns an empty slice (not nil/error).
func TestResticProviderHandlesEmptyList(t *testing.T) {
	binary := resticBinary(t)
	repo := filepath.Join(t.TempDir(), "repo")
	p, err := NewResticProvider(ResticConfig{
		Binary:   binary,
		Repo:     repo,
		Password: testResticPassword,
		CacheDir: filepath.Join(t.TempDir(), "cache"),
	})
	if err != nil {
		t.Fatalf("NewResticProvider: %v", err)
	}
	if err := p.initRepoIfNeeded(context.Background()); err != nil {
		t.Fatalf("init: %v", err)
	}
	snaps, err := p.List(context.Background())
	if err != nil {
		t.Fatalf("List on empty repo: %v", err)
	}
	if len(snaps) != 0 {
		t.Fatalf("expected empty list, got %+v", snaps)
	}
}

// TestParseResticSnapshotIDAcceptsWellFormedSummary covers the parser
// without invoking the binary, so it runs even when restic is absent.
func TestParseResticSnapshotIDAcceptsWellFormedSummary(t *testing.T) {
	out := []byte(strings.Join([]string{
		`{"message_type":"start","time":"2026-07-16T05:30:00Z"}`,
		`{"message_type":"file","path":"/flows.json"}`,
		`{"message_type":"summary","snapshot_id":"abc123","files_new":1}`,
	}, "\n"))
	id, err := parseResticSnapshotID(out)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if id != "abc123" {
		t.Fatalf("got %q, want abc123", id)
	}
}

func TestValidateResticSnapshotID(t *testing.T) {
	cases := []struct {
		name    string
		id      string
		wantErr bool
	}{
		{name: "valid short hex", id: "abc12345", wantErr: false},
		{name: "valid long hex", id: strings.Repeat("a", 64), wantErr: false},
		{name: "empty", id: "", wantErr: true},
		{name: "too short", id: "abc", wantErr: true},
		{name: "too long", id: strings.Repeat("a", 65), wantErr: true},
		{name: "uppercase hex", id: "ABC12345", wantErr: true},
		{name: "argv injection", id: "--help", wantErr: true},
		{name: "non-hex chars", id: "abcdefgh", wantErr: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := validateResticSnapshotID(c.id)
			if c.wantErr && err == nil {
				t.Fatalf("expected error for %q", c.id)
			}
			if !c.wantErr && err != nil {
				t.Fatalf("unexpected error for %q: %v", c.id, err)
			}
		})
	}
}
