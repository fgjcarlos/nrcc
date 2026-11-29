package service

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/fgjcarlos/nrcc/internal/model"
	"github.com/fgjcarlos/nrcc/internal/store"
)

const resticConfigFile = "restic_config.json"

var ErrResticEncryptionKeyRequired = errors.New("NRCC_ENCRYPTION_KEY is not configured; cannot store Restic credentials")
var resticBucketPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.-]{1,61}[A-Za-z0-9]$`)
var resticSSHUsernamePattern = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)

type persistedResticConfig struct {
	Enabled         bool   `json:"enabled"`
	RepositoryType  string `json:"repositoryType"`
	Repository      string `json:"repository,omitempty"`
	Endpoint        string `json:"endpoint,omitempty"`
	Bucket          string `json:"bucket,omitempty"`
	AccessKey       string `json:"accessKey,omitempty"`
	SecretKey       string `json:"secretKey,omitempty"`
	AccountID       string `json:"accountId,omitempty"`
	ApplicationKey  string `json:"applicationKey,omitempty"`
	Password        string `json:"password,omitempty"`
	Username        string `json:"username,omitempty"`
	BackendPassword string `json:"backendPassword,omitempty"`
	SSHPrivateKey   string `json:"sshPrivateKey,omitempty"`
	SSHKnownHosts   string `json:"sshKnownHosts,omitempty"`
}

type ResticConfigService struct {
	store          *store.JSONStore[persistedResticConfig]
	retentionStore *store.JSONStore[model.ResticRetentionPolicy]
	encryptionKey  string
}

func NewResticConfigService(dataDir, encryptionKey string) *ResticConfigService {
	return &ResticConfigService{
		store:          store.NewJSONStore[persistedResticConfig](filepath.Join(dataDir, resticConfigFile)),
		retentionStore: store.NewJSONStore[model.ResticRetentionPolicy](filepath.Join(dataDir, "restic_retention.json")),
		encryptionKey:  encryptionKey,
	}
}

// Save validates and atomically stores Restic settings. Empty secret fields
// preserve existing secrets only when the repository target is unchanged.
func (s *ResticConfigService) Save(input model.ResticConfigInput) error {
	input.RepositoryType = strings.ToLower(strings.TrimSpace(input.RepositoryType))
	input.Repository = strings.TrimSpace(input.Repository)
	input.Endpoint = strings.TrimSpace(input.Endpoint)
	input.Bucket = strings.TrimSpace(input.Bucket)
	return s.store.Update(func(current *persistedResticConfig) error {
		secrets := map[string]string{}
		sameTarget := current.RepositoryType == input.RepositoryType && current.Repository == input.Repository && current.Endpoint == input.Endpoint && current.Bucket == input.Bucket
		if err := validateResticConfig(withExistingResticSecrets(input, *current, sameTarget)); err != nil {
			return err
		}
		if hasResticCredentials(input) && s.encryptionKey == "" {
			return ErrResticEncryptionKeyRequired
		}
		if sameTarget {
			secrets["accessKey"], secrets["secretKey"] = current.AccessKey, current.SecretKey
			secrets["accountId"], secrets["applicationKey"] = current.AccountID, current.ApplicationKey
			secrets["password"] = current.Password
			secrets["username"], secrets["backendPassword"] = current.Username, current.BackendPassword
			secrets["sshPrivateKey"], secrets["sshKnownHosts"] = current.SSHPrivateKey, current.SSHKnownHosts
		}
		for key, value := range map[string]string{
			"accessKey": input.AccessKey, "secretKey": input.SecretKey,
			"accountId": input.AccountID, "applicationKey": input.ApplicationKey,
			"password": input.Password, "username": input.Username, "backendPassword": input.BackendPassword,
			"sshPrivateKey": input.SSHPrivateKey, "sshKnownHosts": input.SSHKnownHosts,
		} {
			if value != "" {
				if s.encryptionKey == "" {
					return ErrResticEncryptionKeyRequired
				}
				ciphertext, err := Encrypt(value, s.encryptionKey)
				if err != nil {
					return errors.New("failed to encrypt Restic credentials")
				}
				secrets[key] = ciphertext
			}
		}
		*current = persistedResticConfig{
			Enabled: input.Enabled, RepositoryType: input.RepositoryType, Repository: input.Repository,
			Endpoint: input.Endpoint, Bucket: input.Bucket,
			AccessKey: secrets["accessKey"], SecretKey: secrets["secretKey"],
			AccountID: secrets["accountId"], ApplicationKey: secrets["applicationKey"], Password: secrets["password"],
			Username: secrets["username"], BackendPassword: secrets["backendPassword"],
			SSHPrivateKey: secrets["sshPrivateKey"], SSHKnownHosts: secrets["sshKnownHosts"],
		}
		return nil
	})
}

// SaveRetention stores an explicit policy separately from repository credentials.
func (s *ResticConfigService) SaveRetention(policy model.ResticRetentionPolicy) error {
	if policy.KeepDaily < 0 || policy.KeepWeekly < 0 || policy.KeepMonthly < 0 {
		return errors.New("restic retention counts must be non-negative")
	}
	return s.retentionStore.Update(func(current *model.ResticRetentionPolicy) error {
		*current = policy
		return nil
	})
}

// Retention returns the configured policy, defaulting to no deletion.
func (s *ResticConfigService) Retention() (model.ResticRetentionPolicy, error) {
	policy, err := s.retentionStore.Read()
	if errors.Is(err, os.ErrNotExist) {
		return model.ResticRetentionPolicy{}, nil
	}
	if err != nil {
		return model.ResticRetentionPolicy{}, errors.New("read Restic retention policy")
	}
	if policy.KeepDaily < 0 || policy.KeepWeekly < 0 || policy.KeepMonthly < 0 {
		return model.ResticRetentionPolicy{}, errors.New("invalid Restic retention policy")
	}
	return policy, nil
}

// Load returns only the API-safe configuration view. With no persisted file,
// it reports bootstrap settings without persisting them.
func (s *ResticConfigService) Load() (model.ResticConfigView, error) {
	persisted, err := s.store.Read()
	if errors.Is(err, os.ErrNotExist) {
		input, err := resticBootstrapInput()
		if err != nil {
			return model.ResticConfigView{}, err
		}
		return resticView(input), nil
	}
	if err != nil {
		return model.ResticConfigView{}, errors.New("read Restic configuration")
	}
	return resticView(model.ResticConfigInput{Enabled: persisted.Enabled, RepositoryType: persisted.RepositoryType,
		Repository: persisted.Repository, Endpoint: persisted.Endpoint, Bucket: persisted.Bucket,
		AccessKey: persisted.AccessKey, SecretKey: persisted.SecretKey, AccountID: persisted.AccountID,
		ApplicationKey: persisted.ApplicationKey, Password: persisted.Password,
		Username: persisted.Username, BackendPassword: persisted.BackendPassword,
		SSHPrivateKey: persisted.SSHPrivateKey, SSHKnownHosts: persisted.SSHKnownHosts}), nil
}

// ProviderConfig resolves persisted credentials first. Environment bootstrap
// is consulted only when the persisted file does not exist.
func (s *ResticConfigService) Provider() (*ResticProvider, error) {
	cfg, err := s.ProviderConfig()
	if err != nil || cfg.Repo == "" {
		return nil, err
	}
	return NewResticProvider(cfg)
}

func (s *ResticConfigService) ProviderConfig() (ResticConfig, error) {
	persisted, err := s.store.Read()
	if errors.Is(err, os.ErrNotExist) {
		cfg, err := legacyResticProviderConfig()
		if err != nil {
			return ResticConfig{}, err
		}
		policy, err := s.Retention()
		if err != nil {
			return ResticConfig{}, err
		}
		cfg.KeepDaily, cfg.KeepWeekly, cfg.KeepMonthly = policy.KeepDaily, policy.KeepWeekly, policy.KeepMonthly
		return cfg, nil
	}
	if err != nil {
		return ResticConfig{}, errors.New("read Restic configuration")
	}
	if !persisted.Enabled {
		return ResticConfig{}, nil
	}
	decrypt := func(value string) (string, error) {
		if value == "" {
			return "", nil
		}
		if s.encryptionKey == "" {
			return "", ErrResticEncryptionKeyRequired
		}
		if !IsEncrypted(value) {
			return "", errors.New("decrypt Restic credentials")
		}
		plain, err := Decrypt(value, s.encryptionKey)
		if err != nil {
			return "", errors.New("decrypt Restic credentials")
		}
		return plain, nil
	}
	access, err := decrypt(persisted.AccessKey)
	if err != nil {
		return ResticConfig{}, err
	}
	secret, err := decrypt(persisted.SecretKey)
	if err != nil {
		return ResticConfig{}, err
	}
	account, err := decrypt(persisted.AccountID)
	if err != nil {
		return ResticConfig{}, err
	}
	application, err := decrypt(persisted.ApplicationKey)
	if err != nil {
		return ResticConfig{}, err
	}
	password, err := decrypt(persisted.Password)
	if err != nil {
		return ResticConfig{}, err
	}
	username, err := decrypt(persisted.Username)
	if err != nil {
		return ResticConfig{}, err
	}
	backendPassword, err := decrypt(persisted.BackendPassword)
	if err != nil {
		return ResticConfig{}, err
	}
	privateKey, err := decrypt(persisted.SSHPrivateKey)
	if err != nil {
		return ResticConfig{}, err
	}
	knownHosts, err := decrypt(persisted.SSHKnownHosts)
	if err != nil {
		return ResticConfig{}, err
	}
	repo, err := resticRepository(model.ResticConfigInput{Enabled: persisted.Enabled, RepositoryType: persisted.RepositoryType,
		Repository: persisted.Repository, Endpoint: persisted.Endpoint, Bucket: persisted.Bucket,
		AccessKey: access, SecretKey: secret, AccountID: account, ApplicationKey: application, Password: password,
		Username: username, BackendPassword: backendPassword, SSHPrivateKey: privateKey, SSHKnownHosts: knownHosts})
	if err != nil {
		return ResticConfig{}, err
	}
	cfg := ResticConfig{Repo: repo, Password: password, SSHPrivateKey: privateKey, SSHKnownHosts: knownHosts}
	policy, err := s.Retention()
	if err != nil {
		return ResticConfig{}, err
	}
	cfg.KeepDaily, cfg.KeepWeekly, cfg.KeepMonthly = policy.KeepDaily, policy.KeepWeekly, policy.KeepMonthly
	switch persisted.RepositoryType {
	case "s3":
		cfg.ExtraEnv = []string{"AWS_ACCESS_KEY_ID=" + access, "AWS_SECRET_ACCESS_KEY=" + secret}
	case "b2":
		cfg.ExtraEnv = []string{"B2_ACCOUNT_ID=" + account, "B2_ACCOUNT_KEY=" + application}
	case "rest":
		cfg.RESTUsername, cfg.RESTPassword = username, backendPassword
	}
	return cfg, nil
}

func resticBootstrapInput() (model.ResticConfigInput, error) {
	provider, err := NewResticProviderFromEnv()
	if err != nil || provider == nil {
		return model.ResticConfigInput{}, err
	}
	passwordConfigured := provider.Password != "" || provider.PasswordFile != ""
	password := ""
	if passwordConfigured {
		password = "configured"
	}
	return model.ResticConfigInput{Enabled: true, RepositoryType: "bootstrap", Password: password}, nil
}

func legacyResticProviderConfig() (ResticConfig, error) {
	provider, err := NewResticProviderFromEnv()
	if err != nil || provider == nil {
		return ResticConfig{}, err
	}
	return ResticConfig{Binary: provider.Binary, Repo: provider.Repo, Password: provider.Password,
		PasswordFile: provider.PasswordFile, CacheDir: provider.CacheDir, RESTUsername: provider.RESTUsername,
		RESTPassword: provider.RESTPassword, ExtraEnv: provider.extraEnv}, nil
}

func validateResticConfig(cfg model.ResticConfigInput) error {
	if !cfg.Enabled {
		return nil
	}
	switch cfg.RepositoryType {
	case "local":
		if !filepath.IsAbs(cfg.Repository) || cfg.Endpoint != "" || cfg.Bucket != "" {
			return errors.New("invalid local Restic repository")
		}
	case "sftp":
		u, err := url.Parse(cfg.Repository)
		if err != nil || u.Scheme != "sftp" || !validResticSFTPHost(u) || u.User != nil || u.RawQuery != "" || u.Fragment != "" || !strings.HasPrefix(u.Path, "/") || cfg.Endpoint != "" || cfg.Bucket != "" {
			return errors.New("invalid SFTP Restic repository")
		}
		configured := cfg.Username != "" || cfg.SSHPrivateKey != "" || cfg.SSHKnownHosts != ""
		if configured && (!resticSSHUsernamePattern.MatchString(cfg.Username) || len(cfg.SSHPrivateKey) > 64*1024 || cfg.SSHPrivateKey == "" || (cfg.SSHKnownHosts != "configured" && !validResticKnownHosts(cfg.SSHKnownHosts))) {
			return errors.New("invalid SFTP SSH identity")
		}
		if cfg.BackendPassword != "" {
			return errors.New("invalid SFTP Restic credentials")
		}
	case "s3":
		endpoint, err := url.Parse(cfg.Endpoint)
		if err != nil || endpoint.Scheme != "https" || endpoint.Host == "" || endpoint.User != nil || endpoint.RawQuery != "" || endpoint.Fragment != "" || cfg.Repository != "" || !resticBucketPattern.MatchString(cfg.Bucket) || cfg.AccessKey == "" || cfg.SecretKey == "" {
			return errors.New("invalid S3 Restic repository")
		}
	case "b2":
		if cfg.Repository != "" || !resticBucketPattern.MatchString(cfg.Bucket) || cfg.AccountID == "" || cfg.ApplicationKey == "" || cfg.Endpoint != "" {
			return errors.New("invalid B2 Restic repository")
		}
	case "rest":
		u, err := url.Parse(cfg.Repository)
		if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || cfg.Endpoint != "" || cfg.Bucket != "" || cfg.SSHPrivateKey != "" || cfg.SSHKnownHosts != "" || (cfg.Username == "") != (cfg.BackendPassword == "") {
			return errors.New("invalid REST Restic repository")
		}
	default:
		return errors.New("unsupported Restic repository type")
	}
	if cfg.Password == "" {
		return errors.New("restic repository password is required")
	}
	return nil
}

func resticRepository(cfg model.ResticConfigInput) (string, error) {
	if err := validateResticConfig(cfg); err != nil {
		return "", err
	}
	switch cfg.RepositoryType {
	case "local":
		return cfg.Repository, nil
	case "sftp":
		u, _ := url.Parse(cfg.Repository)
		userHost := u.Host
		if cfg.Username != "" {
			userHost = cfg.Username + "@" + userHost
		}
		return "sftp:" + userHost + ":" + u.Path, nil
	case "s3":
		return "s3:" + strings.TrimSuffix(cfg.Endpoint, "/") + "/" + cfg.Bucket, nil
	case "b2":
		return "b2:" + cfg.Bucket, nil
	case "rest":
		return "rest:" + cfg.Repository, nil
	default:
		return "", fmt.Errorf("unsupported Restic repository type")
	}
}

func withExistingResticSecrets(input model.ResticConfigInput, current persistedResticConfig, sameTarget bool) model.ResticConfigInput {
	if sameTarget {
		if input.AccessKey == "" && current.AccessKey != "" {
			input.AccessKey = "configured"
		}
		if input.SecretKey == "" && current.SecretKey != "" {
			input.SecretKey = "configured"
		}
		if input.AccountID == "" && current.AccountID != "" {
			input.AccountID = "configured"
		}
		if input.ApplicationKey == "" && current.ApplicationKey != "" {
			input.ApplicationKey = "configured"
		}
		if input.Password == "" && current.Password != "" {
			input.Password = "configured"
		}
		if input.Username == "" && current.Username != "" {
			input.Username = "configured"
		}
		if input.BackendPassword == "" && current.BackendPassword != "" {
			input.BackendPassword = "configured"
		}
		if input.SSHPrivateKey == "" && current.SSHPrivateKey != "" {
			input.SSHPrivateKey = "configured"
		}
		if input.SSHKnownHosts == "" && current.SSHKnownHosts != "" {
			input.SSHKnownHosts = "configured"
		}
	}
	return input
}

func hasResticCredentials(cfg model.ResticConfigInput) bool {
	return cfg.AccessKey != "" || cfg.SecretKey != "" || cfg.AccountID != "" || cfg.ApplicationKey != "" || cfg.Password != "" || cfg.Username != "" || cfg.BackendPassword != "" || cfg.SSHPrivateKey != "" || cfg.SSHKnownHosts != ""
}

func validResticSFTPHost(u *url.URL) bool {
	if u == nil || u.Hostname() == "" {
		return false
	}
	host := u.Hostname()
	if net.ParseIP(host) == nil && !regexp.MustCompile(`^[A-Za-z0-9.-]+$`).MatchString(host) {
		return false
	}
	if port := u.Port(); port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return false
		}
	}
	return true
}

func validResticKnownHosts(data string) bool {
	lines := strings.Split(strings.TrimSpace(data), "\n")
	if len(lines) == 0 || strings.TrimSpace(data) == "" {
		return false
	}
	for _, line := range lines {
		fields := strings.Fields(line)
		if len(fields) < 3 || strings.HasPrefix(fields[0], "@") || (!strings.HasPrefix(fields[1], "ssh-") && !strings.HasPrefix(fields[1], "ecdsa-") && !strings.HasPrefix(fields[1], "sk-")) {
			return false
		}
		if _, err := base64.StdEncoding.DecodeString(fields[2]); err != nil {
			return false
		}
	}
	return true
}

func resticView(cfg model.ResticConfigInput) model.ResticConfigView {
	return model.ResticConfigView{
		Enabled: cfg.Enabled, RepositoryType: cfg.RepositoryType, Repository: cfg.Repository,
		Endpoint: cfg.Endpoint, Bucket: cfg.Bucket,
		AccessKeyConfigured: cfg.AccessKey != "", SecretKeyConfigured: cfg.SecretKey != "",
		AccountIDConfigured: cfg.AccountID != "", ApplicationKeyConfigured: cfg.ApplicationKey != "",
		PasswordConfigured: cfg.Password != "", UsernameConfigured: cfg.Username != "",
		BackendPasswordConfigured: cfg.BackendPassword != "", SSHPrivateKeyConfigured: cfg.SSHPrivateKey != "",
		SSHKnownHostsConfigured: cfg.SSHKnownHosts != "",
	}
}
