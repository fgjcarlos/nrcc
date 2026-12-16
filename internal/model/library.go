package model

// LibraryInfo represents an npm package library
type LibraryInfo struct {
	Name        string   `json:"name"`
	Version     string   `json:"version"`
	Description string   `json:"description,omitempty"`
	Keywords    []string `json:"keywords,omitempty"`
	Category    string   `json:"category,omitempty"`
	Author      string   `json:"author,omitempty"`
	License     string   `json:"license,omitempty"`
	Homepage    string   `json:"homepage,omitempty"`
	Repository  string   `json:"repository,omitempty"`
	NPM         string   `json:"npm,omitempty"`
	Downloads   int      `json:"downloads,omitempty"`
	Date        string   `json:"date,omitempty"`
}

// DefaultPackageInfo describes an npm package NRCC installs by default:
// the version NRCC pins, the version installed in the user dir
// ("" when absent), the operator's opt-out and the last boot-time outcome.
type DefaultPackageInfo struct {
	Name             string `json:"name"`
	PinnedVersion    string `json:"pinnedVersion"`
	InstalledVersion string `json:"installedVersion"`
	OptedOut         bool   `json:"optedOut"`
	LastOutcome      string `json:"lastOutcome,omitempty"`
	LastError        string `json:"lastError,omitempty"`
}

// DockerStatus represents Docker information
type DockerStatus struct {
	Available bool   `json:"available"`
	Message   string `json:"message"`
}

// FlowNode represents a Node-RED flow node
type FlowNode struct {
	ID       string                 `json:"id"`
	Type     string                 `json:"type"`
	Label    string                 `json:"label,omitempty"`
	Position []int                  `json:"pos,omitempty"`
	Size     []int                  `json:"size,omitempty"`
	Props    map[string]interface{} `json:"props,omitempty"`
}

// Flow represents a Node-RED flow
type Flow struct {
	ID    string     `json:"id"`
	Label string     `json:"label,omitempty"`
	Nodes []FlowNode `json:"nodes,omitempty"`
}

// LibraryUpdate compares an installed package with the latest release on the
// npm registry. Latest is "" when the registry could not be reached.
type LibraryUpdate struct {
	Name            string `json:"name"`
	Installed       string `json:"installed"`
	Latest          string `json:"latest"`
	UpdateAvailable bool   `json:"updateAvailable"`
	Homepage        string `json:"homepage,omitempty"`
	Repository      string `json:"repository,omitempty"`
}

// ReleaseNote is one published release between the installed and the latest
// version. Body is plain text (Markdown source), trimmed.
type ReleaseNote struct {
	Version     string `json:"version"`
	Title       string `json:"title,omitempty"`
	PublishedAt string `json:"publishedAt,omitempty"`
	URL         string `json:"url"`
	Body        string `json:"body,omitempty"`
	Truncated   bool   `json:"truncated,omitempty"`
}

// LibraryChangelog lists what changed since the installed version. Notes is
// empty when the package publishes no GitHub releases; ChangelogURL then
// points at the best page to read instead.
type LibraryChangelog struct {
	Name         string        `json:"name"`
	Installed    string        `json:"installed"`
	Latest       string        `json:"latest"`
	Notes        []ReleaseNote `json:"notes"`
	ChangelogURL string        `json:"changelogUrl"`
}
