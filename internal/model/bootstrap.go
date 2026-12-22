package model

// InstallationMode describes how Node-RED is installed or expected to run.
type InstallationMode string

const (
	InstallationModeNone    InstallationMode = "none"
	InstallationModeNative  InstallationMode = "native"
	InstallationModeDocker  InstallationMode = "docker"
	InstallationModeUnknown InstallationMode = "unknown"
)

// DependencyStatus describes the presence of a host dependency.
type DependencyStatus struct {
	Name      string `json:"name"`
	Installed bool   `json:"installed"`
	Version   string `json:"version,omitempty"`
	Command   string `json:"command,omitempty"`
	Details   string `json:"details,omitempty"`
}

// NodeRedEnvironment describes the detected Node-RED installation.
type NodeRedEnvironment struct {
	Detected       bool             `json:"detected"`
	Mode           InstallationMode `json:"mode"`
	ManagedByNRCC  bool             `json:"managedByNrcc"`
	Running        bool             `json:"running"`
	Version        string           `json:"version,omitempty"`
	Executable     string           `json:"executable,omitempty"`
	ContainerName  string           `json:"containerName,omitempty"`
	ContainerID    string           `json:"containerId,omitempty"`
	ComposeProject string           `json:"composeProject,omitempty"`
	ReadinessURL   string           `json:"readinessUrl,omitempty"`
	Ambiguous      bool             `json:"ambiguous,omitempty"`
	UserDir        string           `json:"userDir,omitempty"`
	SettingsPath   string           `json:"settingsPath,omitempty"`
	Editor         *EditorAccess    `json:"editor,omitempty"`
}

// EditorAccess describes how a browser reaches the Node-RED editor. Without a
// URL the client combines its own hostname with the other fields.
type EditorAccess struct {
	URL         string `json:"url,omitempty"`
	Port        int    `json:"port"`
	ListenPort  int    `json:"listenPort"`
	PortManaged bool   `json:"portManaged"`
	HTTPS       bool   `json:"https"`
	Path        string `json:"path"`
}

// SettingsDocument describes the active settings.js file and backup metadata.
type SettingsDocument struct {
	Path       string         `json:"path"`
	Source     string         `json:"source"`
	Writable   bool           `json:"writable"`
	BackupPath string         `json:"backupPath,omitempty"`
	Content    string         `json:"content,omitempty"`
	Revision   SourceRevision `json:"revision"`
}

// SourceRevision identifies a specific byte-state of the active settings.js
// file. The backend computes a fingerprint whenever the source is read so a
// subsequent save can refuse stale edits instead of silently overwriting an
// external change. CapturedAt is informational; equality is determined by
// (Algorithm, Fingerprint) only so callers do not have to keep timestamps in
// sync.
type SourceRevision struct {
	Fingerprint string `json:"fingerprint"`
	Algorithm   string `json:"algorithm"`
	CapturedAt  string `json:"capturedAt,omitempty"`
}

// ConfigurationCapabilities describes whether NRCC can safely edit the
// detected Node-RED settings.js contract.
type ConfigurationCapabilities struct {
	RuntimeVersion string `json:"runtimeVersion"`
	Adapter        string `json:"adapter"`
	CatalogVersion string `json:"catalogVersion"`
	Source         string `json:"source"`
	Mode           string `json:"mode"`
	Editable       bool   `json:"editable"`
	Reason         string `json:"reason,omitempty"`
}

// Stable recommendation codes. Clients localize these; the human string in
// HostStatus.Recommendations is kept only for existing consumers.
const (
	RecommendationSettingsNotWritable = "settings_not_writable"
)

// HostStatus summarizes the detected host and runtime environment.
// RecommendationCodes[i] identifies Recommendations[i]; both have the same
// length and order.
type HostStatus struct {
	Platform            string                    `json:"platform"`
	Ready               bool                      `json:"ready"`
	Interactive         bool                      `json:"interactive"`
	NodeJS              DependencyStatus          `json:"nodejs"`
	NPM                 DependencyStatus          `json:"npm"`
	NodeRedBinary       DependencyStatus          `json:"nodeRedBinary"`
	Docker              DependencyStatus          `json:"docker"`
	DockerCompose       DependencyStatus          `json:"dockerCompose"`
	NodeRed             NodeRedEnvironment        `json:"nodeRed"`
	Settings            SettingsDocument          `json:"settings"`
	Configuration       ConfigurationCapabilities `json:"configuration"`
	Recommendations     []string                  `json:"recommendations,omitempty"`
	RecommendationCodes []string                  `json:"recommendationCodes,omitempty"`
}
