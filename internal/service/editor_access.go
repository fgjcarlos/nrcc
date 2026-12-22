package service

import (
	"fmt"
	"net/url"
	"os"
	"path"
	"strconv"
	"strings"

	"github.com/fgjcarlos/nrcc/internal/model"
)

// EditorPublicURL returns NRCC_EDITOR_URL, the address browsers use to reach
// the Node-RED editor behind a reverse proxy, or "" when it is not set.
func EditorPublicURL() (string, error) {
	raw := strings.TrimSpace(os.Getenv("NRCC_EDITOR_URL"))
	if raw == "" {
		return "", nil
	}
	parsed, err := url.Parse(raw)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Hostname() == "" || parsed.User != nil {
		return "", fmt.Errorf("NRCC_EDITOR_URL must be an http or https URL without credentials")
	}
	return raw, nil
}

// ResolveEditorAccess describes how a browser reaches the Node-RED editor.
//
// launchPort is the --port NRCC starts Node-RED with; it overrides uiPort. It
// is 0 when NRCC does not start Node-RED, and uiPort then decides. The port
// Compose publishes on the host, when known, replaces both for the browser.
func ResolveEditorAccess(settingsPath string, launchPort int) *model.EditorAccess {
	// #nosec G304 -- settingsPath is the detected settings.js path; not request-derived.
	data, _ := os.ReadFile(settingsPath) // an unreadable file leaves Node-RED's defaults
	content := string(data)

	access := &model.EditorAccess{
		ListenPort:  launchPort,
		PortManaged: launchPort > 0,
		HTTPS:       SettingsDefineHTTPS(content),
		Path:        "/",
	}
	if launchPort <= 0 {
		access.ListenPort = newSettingsSource(content).intValue("uiPort", 1880)
	}
	access.Port = access.ListenPort
	if published, err := strconv.Atoi(strings.TrimSpace(os.Getenv("NODE_RED_HOST_PORT"))); err == nil && published >= 1 && published <= 65535 {
		access.Port = published
	}
	if settings, err := AdminSettingsPath(content); err == nil {
		access.Path = path.Dir(settings)
	}
	access.URL, _ = EditorPublicURL() // the server reports an invalid value at startup
	return access
}
