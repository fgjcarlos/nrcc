package service

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fgjcarlos/nrcc/internal/model"
)

func TestResticConfigServicePersistsEncryptedSecretsAndReturnsSafeView(t *testing.T) {
	dir := t.TempDir()
	svc := NewResticConfigService(dir, "synthetic-encryption-key")
	input := model.ResticConfigInput{
		Enabled: true, RepositoryType: "s3", Endpoint: "https://objects.example.test", Bucket: "nrcc-test",
		AccessKey: "synthetic-access", SecretKey: "synthetic-secret", Password: "synthetic-password",
	}
	if err := svc.Save(input); err != nil {
		t.Fatalf("Save: %v", err)
	}

	view, err := svc.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	encoded, err := json.Marshal(view)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{input.AccessKey, input.SecretKey, input.Password} {
		if strings.Contains(string(encoded), secret) {
			t.Fatalf("safe view exposed a credential: %s", encoded)
		}
	}
	if !view.AccessKeyConfigured || !view.SecretKeyConfigured || !view.PasswordConfigured {
		t.Fatalf("credential configured flags missing: %+v", view)
	}

	// #nosec G304 -- dir is an isolated t.TempDir() fixture.
	data, err := os.ReadFile(filepath.Join(dir, resticConfigFile))
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{input.AccessKey, input.SecretKey, input.Password} {
		if strings.Contains(string(data), secret) {
			t.Fatalf("persisted config contains plaintext credential %q", secret)
		}
	}
}

func TestResticConfigServicePersistsRESTAndSFTPSecretsEncrypted(t *testing.T) {
	for _, input := range []model.ResticConfigInput{
		{Enabled: true, RepositoryType: "rest", Repository: "https://backup.example.test/repo", Username: "synthetic-rest-user", BackendPassword: "synthetic-rest-password", Password: "synthetic-repository-password"},
		{Enabled: true, RepositoryType: "sftp", Repository: "sftp://backup.example.test/srv/restic", Username: "synthetic-ssh-user", SSHPrivateKey: "synthetic-private-key", SSHKnownHosts: "backup.example.test ssh-ed25519 c3ludGhldGljLWhvc3Qta2V5", Password: "synthetic-repository-password"},
	} {
		dir := t.TempDir()
		svc := NewResticConfigService(dir, "synthetic-encryption-key")
		if err := svc.Save(input); err != nil {
			t.Fatalf("Save(%s): %v", input.RepositoryType, err)
		}
		// #nosec G304 -- dir is an isolated t.TempDir() fixture.
		data, err := os.ReadFile(filepath.Join(dir, resticConfigFile))
		if err != nil {
			t.Fatal(err)
		}
		for _, secret := range []string{input.Username, input.BackendPassword, input.SSHPrivateKey, input.SSHKnownHosts, input.Password} {
			if secret != "" && strings.Contains(string(data), secret) {
				t.Fatalf("%s config persisted plaintext secret %q", input.RepositoryType, secret)
			}
		}
		providerConfig, err := svc.ProviderConfig()
		if err != nil {
			t.Fatal(err)
		}
		if input.RepositoryType == "rest" && (providerConfig.RESTUsername != input.Username || providerConfig.RESTPassword != input.BackendPassword || providerConfig.Repo != "rest:"+input.Repository) {
			t.Fatalf("REST provider credentials/repository mismatch: %+v", providerConfig)
		}
		if input.RepositoryType == "sftp" && (providerConfig.Repo != "sftp:"+input.Username+"@backup.example.test:/srv/restic" || providerConfig.SSHPrivateKey != input.SSHPrivateKey || providerConfig.SSHKnownHosts != input.SSHKnownHosts) {
			t.Fatalf("SFTP provider identity/repository mismatch: %+v", providerConfig)
		}
		view, err := svc.Load()
		if err != nil {
			t.Fatal(err)
		}
		encoded, _ := json.Marshal(view)
		for _, secret := range []string{input.Username, input.BackendPassword, input.SSHPrivateKey, input.SSHKnownHosts, input.Password} {
			if secret != "" && strings.Contains(string(encoded), secret) {
				t.Fatalf("%s safe view exposed %q", input.RepositoryType, secret)
			}
		}
		if input.RepositoryType == "rest" && (!view.UsernameConfigured || !view.BackendPasswordConfigured) {
			t.Fatalf("REST credential flags missing: %+v", view)
		}
		if input.RepositoryType == "sftp" && (!view.UsernameConfigured || !view.SSHPrivateKeyConfigured || !view.SSHKnownHostsConfigured) {
			t.Fatalf("SFTP credential flags missing: %+v", view)
		}
	}
}

func TestLegacyResticProviderConfigPreservesPasswordFileAndRESTCredentials(t *testing.T) {
	passwordFile := filepath.Join(t.TempDir(), "synthetic-restic-password")
	t.Setenv("NRCC_RESTIC_REPO", "rest:https://backup.example.test/repo")
	t.Setenv("NRCC_RESTIC_PASSWORD", "")
	t.Setenv("NRCC_RESTIC_PASSWORD_FILE", passwordFile)
	t.Setenv("RESTIC_REST_USERNAME", "synthetic-rest-user")
	t.Setenv("RESTIC_REST_PASSWORD", "synthetic-rest-password")

	cfg, err := legacyResticProviderConfig()
	if err != nil {
		t.Fatalf("legacyResticProviderConfig: %v", err)
	}
	if cfg.PasswordFile != passwordFile || cfg.RESTUsername != "synthetic-rest-user" || cfg.RESTPassword != "synthetic-rest-password" {
		t.Fatal("legacy provider conversion dropped password-file or REST backend configuration")
	}
	provider, err := NewResticProvider(cfg)
	if err != nil {
		t.Fatalf("NewResticProvider: %v", err)
	}
	joined := strings.Join(provider.env(), "\n")
	if !strings.Contains(joined, "RESTIC_PASSWORD_FILE="+passwordFile) || !strings.Contains(joined, "RESTIC_REST_USERNAME=synthetic-rest-user") || !strings.Contains(joined, "RESTIC_REST_PASSWORD=synthetic-rest-password") {
		t.Fatal("legacy provider environment omitted password-file or REST backend configuration")
	}
}

func TestResticConfigServiceUsesEnvironmentOnlyWithoutPersistedConfig(t *testing.T) {
	t.Setenv("NRCC_RESTIC_REPO", "/tmp/synthetic-restic-repo")
	t.Setenv("NRCC_RESTIC_PASSWORD", "synthetic-bootstrap-password")
	svc := NewResticConfigService(t.TempDir(), "synthetic-encryption-key")
	cfg, err := svc.ProviderConfig()
	if err != nil {
		t.Fatalf("ProviderConfig: %v", err)
	}
	if cfg.Repo != "/tmp/synthetic-restic-repo" || cfg.Password != "synthetic-bootstrap-password" {
		t.Fatalf("bootstrap config = %#v", cfg)
	}
}

func TestResticConfigServicePersistedConfigWinsOverEnvironment(t *testing.T) {
	t.Setenv("NRCC_RESTIC_REPO", "/tmp/environment-repo")
	t.Setenv("NRCC_RESTIC_PASSWORD", "synthetic-env-password")
	svc := NewResticConfigService(t.TempDir(), "synthetic-encryption-key")
	if err := svc.Save(model.ResticConfigInput{
		Enabled: true, RepositoryType: "local", Repository: "/tmp/persisted-repo", Password: "synthetic-persisted-password",
	}); err != nil {
		t.Fatal(err)
	}
	cfg, err := svc.ProviderConfig()
	if err != nil {
		t.Fatalf("ProviderConfig: %v", err)
	}
	if cfg.Repo != "/tmp/persisted-repo" || cfg.Password != "synthetic-persisted-password" {
		t.Fatalf("persisted config did not win: %#v", cfg)
	}
}

func TestResticConfigServiceDoesNotUseEnvironmentWhenPersistedConfigUnreadable(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("NRCC_RESTIC_REPO", "/tmp/environment-repo")
	t.Setenv("NRCC_RESTIC_PASSWORD", "synthetic-env-password")
	if err := os.WriteFile(filepath.Join(dir, resticConfigFile), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := NewResticConfigService(dir, "synthetic-encryption-key").ProviderConfig()
	if err == nil {
		t.Fatal("expected malformed persisted config error")
	}
}

func TestResticConfigServiceRejectsUnsupportedRepositoryFormsWithoutWriting(t *testing.T) {
	dir := t.TempDir()
	svc := NewResticConfigService(dir, "synthetic-encryption-key")
	for _, input := range []model.ResticConfigInput{
		{Enabled: true, RepositoryType: "shell", Repository: "$(touch /tmp/not-run)", Password: "synthetic-password"},
		{Enabled: true, RepositoryType: "s3", Endpoint: "file:///tmp/endpoint", Bucket: "bucket", AccessKey: "synthetic-access", SecretKey: "synthetic-secret", Password: "synthetic-password"},
	} {
		if err := svc.Save(input); err == nil {
			t.Fatalf("Save(%+v) unexpectedly succeeded", input)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, resticConfigFile)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("rejected config changed persistence: stat error = %v", err)
	}
}

func TestResticConfigServiceRejectsPlaintextPersistedCredentials(t *testing.T) {
	dir := t.TempDir()
	data := `{"enabled":true,"repositoryType":"local","repository":"/tmp/synthetic-repo","password":"synthetic-plaintext"}`
	if err := os.WriteFile(filepath.Join(dir, resticConfigFile), []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := NewResticConfigService(dir, "synthetic-encryption-key").ProviderConfig()
	if err == nil {
		t.Fatal("expected plaintext persisted credential to fail closed")
	}
}

func TestBackupServiceConfiguresResticWithoutExposingSecrets(t *testing.T) {
	t.Setenv("NRCC_RESTIC_REPO", "")
	svc := NewBackupService(t.TempDir())
	if err := svc.SetResticConfigService(NewResticConfigService(t.TempDir(), "synthetic-encryption-key")); err != nil {
		t.Fatal(err)
	}
	view, err := svc.ConfigureRestic(model.ResticConfigInput{
		Enabled: true, RepositoryType: "local", Repository: "/tmp/synthetic-restic-repo", Password: "synthetic-password",
	})
	if err != nil {
		t.Fatalf("ConfigureRestic: %v", err)
	}
	if view.PasswordConfigured != true || svc.BackupProvider().Name() != "restic" {
		t.Fatalf("configuration did not update safe view/provider: view=%+v provider=%s", view, svc.BackupProvider().Name())
	}
	view, err = svc.ConfigureRestic(model.ResticConfigInput{})
	if err != nil {
		t.Fatalf("disable Restic: %v", err)
	}
	if view.PasswordConfigured || svc.BackupProvider().Name() != "local" {
		t.Fatalf("disabled config retained active credentials/provider: view=%+v provider=%s", view, svc.BackupProvider().Name())
	}
}

func TestResticConfigPersistsRetentionWithoutDefaultDeletion(t *testing.T) {
	dir := t.TempDir()
	svc := NewResticConfigService(dir, "synthetic-encryption-key")
	if err := svc.Save(model.ResticConfigInput{Enabled: true, RepositoryType: "local", Repository: "/tmp/synthetic-restic-repo", Password: "synthetic-password"}); err != nil {
		t.Fatalf("Save: %v", err)
	}
	policy := model.ResticRetentionPolicy{KeepDaily: 3, KeepWeekly: 2, KeepMonthly: 1}
	if err := svc.SaveRetention(policy); err != nil {
		t.Fatalf("SaveRetention: %v", err)
	}
	cfg, err := svc.ProviderConfig()
	if err != nil {
		t.Fatalf("ProviderConfig: %v", err)
	}
	if cfg.KeepDaily != 3 || cfg.KeepWeekly != 2 || cfg.KeepMonthly != 1 {
		t.Fatalf("provider retention = %+v", cfg)
	}
}

func TestResticConfigRejectsNegativeRetentionWithoutChangingStoredConfig(t *testing.T) {
	dir := t.TempDir()
	svc := NewResticConfigService(dir, "synthetic-encryption-key")
	policy := model.ResticRetentionPolicy{KeepDaily: 2}
	if err := svc.SaveRetention(policy); err != nil {
		t.Fatal(err)
	}
	// #nosec G304 -- dir is an isolated t.TempDir() fixture.
	before, err := os.ReadFile(filepath.Join(dir, "restic_retention.json"))
	if err != nil {
		t.Fatal(err)
	}
	policy.KeepWeekly = -1
	if err := svc.SaveRetention(policy); err == nil {
		t.Fatal("expected negative retention to be rejected")
	}
	// #nosec G304 -- dir is an isolated t.TempDir() fixture.
	after, err := os.ReadFile(filepath.Join(dir, "restic_retention.json"))
	if err != nil || string(after) != string(before) {
		t.Fatalf("rejected retention changed stored config: err=%v", err)
	}
}

func TestResticConfigServiceRejectsIncompleteSFTPIdentityWithoutWriting(t *testing.T) {
	dir := t.TempDir()
	svc := NewResticConfigService(dir, "synthetic-encryption-key")
	for _, input := range []model.ResticConfigInput{
		{Enabled: true, RepositoryType: "sftp", Repository: "sftp://backup.example.test/srv/restic", Password: "synthetic-repository-password", Username: "synthetic-user"},
		{Enabled: true, RepositoryType: "sftp", Repository: "sftp://backup.example.test/srv/restic", Password: "synthetic-repository-password", SSHPrivateKey: "synthetic-key"},
		{Enabled: true, RepositoryType: "sftp", Repository: "sftp://backup.example.test/srv/restic", Password: "synthetic-repository-password", Username: "synthetic-user;touch", SSHPrivateKey: "synthetic-key", SSHKnownHosts: "backup.example.test ssh-ed25519 c3ludGhldGljLWhvc3Qta2V5"},
		{Enabled: true, RepositoryType: "rest", Repository: "https://backup.example.test/repo", Password: "synthetic-repository-password", Username: "synthetic-rest-user"},
	} {
		if err := svc.Save(input); err == nil {
			t.Fatalf("incomplete SFTP credentials accepted: %+v", input)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, resticConfigFile)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("rejected SFTP config changed persistence: %v", err)
	}
}

func TestResticConfigServiceRequiresEncryptionKeyForCredentials(t *testing.T) {
	svc := NewResticConfigService(t.TempDir(), "")
	err := svc.Save(model.ResticConfigInput{
		Enabled: true, RepositoryType: "local", Repository: "/tmp/synthetic-repo", Password: "synthetic-password",
	})
	if !errors.Is(err, ErrResticEncryptionKeyRequired) {
		t.Fatalf("Save error = %v, want ErrResticEncryptionKeyRequired", err)
	}
}
