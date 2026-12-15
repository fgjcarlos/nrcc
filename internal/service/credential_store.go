package service

import (
	"encoding/json"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/fgjcarlos/nrcc/internal/model"
)

// Credential encryption states reported by CredentialStoreStatus.
const (
	CredentialStateConfigured = "configured" // credentialSecret is set in settings.js
	CredentialStateGenerated  = "generated"  // key auto-generated in .config.runtime.json
	CredentialStatePlaintext  = "plaintext"  // credentialSecret: false
	CredentialStateNone       = "none"       // no credentials file yet
	CredentialStateUnknown    = "unknown"    // none of the above could be established
)

// credentialSecretValueRe captures the raw token after `credentialSecret:`.
// The anchor skips commented-out lines.
var credentialSecretValueRe = regexp.MustCompile(`(?m)(?:^|[{,])\s*credentialSecret\s*:\s*([^\s,}]+)`)

// CredentialStoreStatus reports where Node-RED keeps its credentials file and
// how it is encrypted. It only inspects settings.js, whether the files exist
// and whether .config.runtime.json holds a generated key: no secret or
// credential value is ever returned.
//
// shortcut: an unset flowFile is assumed to be flows.json (the NRCC default),
// while Node-RED itself falls back to flows_<hostname>.json.
func (s *ConfigService) CredentialStoreStatus() (model.CredentialStoreStatus, error) {
	doc, err := s.GetRawSettings()
	if err != nil {
		return model.CredentialStoreStatus{}, err
	}
	env := s.nodeRedEnvironment()
	join, isAbs, dir := filepath.Join, filepath.IsAbs, filepath.Dir
	userDir := filepath.Dir(doc.Path)
	if env.Mode == model.InstallationModeDocker {
		// Node-RED sees the data directory as /data whatever settings.js says.
		join, isAbs, dir = path.Join, path.IsAbs, path.Dir
		userDir = dockerDataMount
	} else if custom := parseStringFromJS(doc.Content, "userDir", ""); custom != "" {
		userDir = custom
		if !filepath.IsAbs(custom) {
			userDir = filepath.Join(filepath.Dir(doc.Path), custom)
		}
	}

	flowFile := parseStringFromJS(doc.Content, "flowFile", "flows.json")
	flowsPath := flowFile
	if !isAbs(flowFile) {
		flowsPath = join(userDir, flowFile)
	}
	ext := filepath.Ext(flowFile)
	name := strings.TrimSuffix(filepath.Base(flowFile), ext) + "_cred" + ext
	credPath := join(dir(flowsPath), name)
	// Node-RED prefers a credentials file already present in userDir.
	if legacy := join(userDir, name); legacy != credPath && fileExists(env, legacy) == fileFound {
		credPath = legacy
	}
	status := model.CredentialStoreStatus{Path: credPath}

	if fileExists(env, credPath) == fileMissing {
		status.State = CredentialStateNone
		return status, nil
	}
	switch value, set := credentialSecretValue(doc.Content); {
	case set && value == "false":
		status.State = CredentialStatePlaintext
	case set:
		status.State = CredentialStateConfigured
	case hasGeneratedCredentialKey(env, join(userDir, ".config.runtime.json")):
		status.State = CredentialStateGenerated
	default:
		status.State = CredentialStateUnknown
	}
	return status, nil
}

// credentialSecretValue reports whether settings.js sets credentialSecret to
// something other than an unset value. The raw token is returned only so the
// caller can tell `false` from the rest; it is never exposed.
func credentialSecretValue(content string) (value string, set bool) {
	m := credentialSecretValueRe.FindStringSubmatch(content)
	if m == nil {
		return "", false
	}
	switch m[1] {
	case "undefined", "null", `""`, `''`:
		return "", false
	}
	return m[1], true
}

type fileState int

const (
	fileUnknown fileState = iota // not reachable from the host (Docker without a shared mount)
	fileFound
	fileMissing
)

func fileExists(env model.NodeRedEnvironment, nodeRedPath string) fileState {
	hostPath, ok := hostPathFor(env, nodeRedPath)
	if !ok {
		return fileUnknown
	}
	if _, err := os.Stat(hostPath); err != nil {
		if os.IsNotExist(err) {
			return fileMissing
		}
		return fileUnknown
	}
	return fileFound
}

// hasGeneratedCredentialKey reports whether .config.runtime.json carries a
// non-empty _credentialSecret. The value is decoded only to test that it is a
// non-empty string and is dropped immediately.
func hasGeneratedCredentialKey(env model.NodeRedEnvironment, nodeRedPath string) bool {
	hostPath, ok := hostPathFor(env, nodeRedPath)
	if !ok {
		return false
	}
	// #nosec G304 -- the path is derived from settings.js and the data directory, not from a request.
	data, err := os.ReadFile(hostPath)
	if err != nil {
		return false
	}
	var runtime struct {
		Key any `json:"_credentialSecret"`
	}
	if json.Unmarshal(data, &runtime) != nil {
		return false
	}
	key, isString := runtime.Key.(string)
	return isString && key != ""
}
