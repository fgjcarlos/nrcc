package model

// ResticConfigInput is the administrative write shape for an off-host
// repository. Secret fields are accepted only by service methods and are
// deliberately absent from ResticConfigView.
type ResticConfigInput struct {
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

// ResticConfigView is safe for API responses: credential values are never
// represented, only whether each is configured.
type ResticConfigView struct {
	Enabled                   bool   `json:"enabled"`
	RepositoryType            string `json:"repositoryType,omitempty"`
	Repository                string `json:"repository,omitempty"`
	Endpoint                  string `json:"endpoint,omitempty"`
	Bucket                    string `json:"bucket,omitempty"`
	AccessKeyConfigured       bool   `json:"accessKeyConfigured"`
	SecretKeyConfigured       bool   `json:"secretKeyConfigured"`
	AccountIDConfigured       bool   `json:"accountIdConfigured"`
	ApplicationKeyConfigured  bool   `json:"applicationKeyConfigured"`
	PasswordConfigured        bool   `json:"passwordConfigured"`
	UsernameConfigured        bool   `json:"usernameConfigured"`
	BackendPasswordConfigured bool   `json:"backendPasswordConfigured"`
	SSHPrivateKeyConfigured   bool   `json:"sshPrivateKeyConfigured"`
	SSHKnownHostsConfigured   bool   `json:"sshKnownHostsConfigured"`
}

// ResticRetentionPolicy contains explicitly selected retention counts.
type ResticRetentionPolicy struct {
	KeepDaily   int `json:"keepDaily"`
	KeepWeekly  int `json:"keepWeekly"`
	KeepMonthly int `json:"keepMonthly"`
}

// ResticStatus reports the latest persisted remote-backup result and live repository statistics.
type ResticStatus struct {
	Enabled             bool   `json:"enabled"`
	LastRunAt           string `json:"lastRunAt,omitempty"`
	LastResult          string `json:"lastResult,omitempty"`
	LastError           string `json:"lastError,omitempty"`
	SnapshotCount       int    `json:"snapshotCount"`
	RepositorySizeBytes int64  `json:"repositorySizeBytes"`
	KeepDaily           int    `json:"keepDaily"`
	KeepWeekly          int    `json:"keepWeekly"`
	KeepMonthly         int    `json:"keepMonthly"`
}
