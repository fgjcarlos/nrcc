package service

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fgjcarlos/nrcc/internal/model"
)

func TestResticProviderUsesEphemeralStrictSFTPIdentity(t *testing.T) {
	t.Setenv("HOME", "/tmp/synthetic-operator-home")
	t.Setenv("SSH_AUTH_SOCK", "/tmp/synthetic-ssh-agent")
	tmp := t.TempDir()
	binary := filepath.Join(tmp, "restic")
	argsFile := filepath.Join(tmp, "args")
	script := "#!/bin/sh\nprintf '%s\\n' \"$*\" > \"$ARGS_FILE\"\n"
	if err := os.WriteFile(binary, []byte(script), 0o600); err != nil {
		t.Fatal(err)
	}
	// #nosec G302 -- this synthetic script must be executable for provider invocation.
	if err := os.Chmod(binary, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ARGS_FILE", argsFile)
	p, err := NewResticProvider(ResticConfig{
		Binary: binary, Repo: "sftp:synthetic-user@backup.example.test:/srv/restic", Password: "synthetic-repository-password",
		SSHPrivateKey: "synthetic-private-key", SSHKnownHosts: "backup.example.test ssh-ed25519 c3ludGhldGljLWhvc3Qta2V5",
		ExtraEnv: []string{"ARGS_FILE=" + argsFile},
	})
	if err != nil {
		t.Fatal(err)
	}
	env := strings.Join(p.env(), "\n")
	if strings.Contains(env, "HOME=") || strings.Contains(env, "SSH_AUTH_SOCK=") {
		t.Fatalf("configured SFTP inherited operator SSH settings: %q", env)
	}
	if _, err := p.run(context.Background(), "snapshots"); err != nil {
		t.Fatal(err)
	}
	// #nosec G304 -- argsFile is built inside this test's t.TempDir().
	args, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatal(err)
	}
	got := string(args)
	for _, required := range []string{"-o", "sftp.args=", "-F /dev/null", "StrictHostKeyChecking=yes", "BatchMode=yes", "IdentitiesOnly=yes", "GlobalKnownHostsFile=/dev/null", "UserKnownHostsFile=", "-i"} {
		if !strings.Contains(got, required) {
			t.Errorf("argv %q missing %q", got, required)
		}
	}
	for _, secret := range []string{"synthetic-private-key", "c3ludGhldGljLWhvc3Qta2V5", "synthetic-repository-password", "synthetic-user"} {
		if strings.Contains(got, secret) {
			t.Errorf("argv exposed credential %q", secret)
		}
	}
	if strings.Contains(got, "/tmp/") {
		t.Fatalf("private identity was not placed in memory-backed storage: %q", got)
	}
	fields := strings.Fields(got)
	var identity string
	for _, field := range fields {
		if strings.HasPrefix(field, "/dev/shm/nrcc-restic-") && strings.HasSuffix(field, "/identity") {
			identity = field
		}
	}
	if identity == "" || !filepath.IsAbs(identity) || !strings.HasPrefix(identity, "/dev/shm/nrcc-restic-") || !strings.HasSuffix(identity, "/identity") {
		t.Fatalf("identity path missing or outside expected ephemeral location: %q", got)
	}
	// #nosec G703 -- identity is extracted from this test's argv and constrained to the provider's /dev/shm identity path above.
	if _, err := os.Stat(identity); !os.IsNotExist(err) {
		t.Fatalf("ephemeral identity still exists after command: %s (%v)", identity, err)
	}
}

func TestResticCredentialFreeSFTPRemainsCompatible(t *testing.T) {
	t.Setenv("HOME", "/tmp/synthetic-operator-home")
	t.Setenv("SSH_AUTH_SOCK", "/tmp/synthetic-ssh-agent")
	svc := NewResticConfigService(t.TempDir(), "synthetic-encryption-key")
	if err := svc.Save(model.ResticConfigInput{Enabled: true, RepositoryType: "sftp", Repository: "sftp://backup.example.test/srv/restic", Password: "synthetic-repository-password"}); err != nil {
		t.Fatalf("Save existing SSH-configured SFTP target: %v", err)
	}
	cfg, err := svc.ProviderConfig()
	if err != nil {
		t.Fatalf("ProviderConfig: %v", err)
	}
	if cfg.Repo != "sftp:backup.example.test:/srv/restic" || cfg.SSHPrivateKey != "" || cfg.SSHKnownHosts != "" {
		t.Fatalf("credential-free SFTP config changed: %+v", cfg)
	}
	provider, err := NewResticProvider(cfg)
	if err != nil {
		t.Fatal(err)
	}
	args, cleanup, err := provider.prepareSFTPArgs()
	cleanup()
	if err != nil || args != "" {
		t.Fatalf("existing SSH setup unexpectedly requires configured identity: args=%q err=%v", args, err)
	}
	joined := strings.Join(provider.env(), "\n")
	if !strings.Contains(joined, "HOME=/tmp/synthetic-operator-home") || !strings.Contains(joined, "SSH_AUTH_SOCK=/tmp/synthetic-ssh-agent") {
		t.Fatalf("credential-free SFTP lost operator SSH environment: %q", joined)
	}
}

func TestResticProviderLoadsRESTBackendEnvironment(t *testing.T) {
	t.Setenv("NRCC_RESTIC_REPO", "rest:https://backup.example.test/repo")
	t.Setenv("NRCC_RESTIC_PASSWORD", "synthetic-repository-password")
	t.Setenv("RESTIC_REST_USERNAME", "synthetic-rest-user")
	t.Setenv("RESTIC_REST_PASSWORD", "synthetic-rest-password")
	p, err := NewResticProviderFromEnv()
	if err != nil || p == nil {
		t.Fatalf("NewResticProviderFromEnv: provider=%v err=%v", p, err)
	}
	joined := strings.Join(p.env(), "\n")
	if !strings.Contains(joined, "RESTIC_REST_USERNAME=synthetic-rest-user") || !strings.Contains(joined, "RESTIC_REST_PASSWORD=synthetic-rest-password") {
		t.Fatalf("REST backend environment not preserved: %q", joined)
	}
}

func TestResticRESTCredentialsUseBackendEnvironment(t *testing.T) {
	p, err := NewResticProvider(ResticConfig{
		Repo: "rest:https://backup.example.test/repo", Password: "synthetic-repository-password",
		RESTUsername: "synthetic-rest-user", RESTPassword: "synthetic-rest-password",
	})
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(p.env(), "\n")
	if !strings.Contains(joined, "RESTIC_REST_USERNAME=synthetic-rest-user") || !strings.Contains(joined, "RESTIC_REST_PASSWORD=synthetic-rest-password") {
		t.Fatalf("REST backend env missing credentials: %q", joined)
	}
}
