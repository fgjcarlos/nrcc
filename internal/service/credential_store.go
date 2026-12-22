package service

import (
	"encoding/json"
	"errors"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/dop251/goja/ast"
	"github.com/dop251/goja/parser"
	"github.com/dop251/goja/token"
	"github.com/fgjcarlos/nrcc/internal/model"
)

// Credential encryption states reported by CredentialStoreStatus.
const (
	CredentialStateConfigured = "configured" // credentialSecret is set in settings.js
	CredentialStateGenerated  = "generated"  // key auto-generated in .config.runtime.json
	CredentialStatePlaintext  = "plaintext"  // credentialSecret: false
	CredentialStatePending    = "pending"    // encryption is on, but the file is still plain text
	CredentialStateNone       = "none"       // no credentials file yet
	CredentialStateUnknown    = "unknown"    // none of the above could be established
)

var errCredentialSettingsUnprovable = errors.New("settings.js does not assign a static module.exports object")

// CredentialStoreStatus reports where Node-RED keeps its credentials file and
// how it is encrypted. It only inspects settings.js statically, whether the
// files exist, whether the credentials file is encrypted and whether
// .config.runtime.json holds a generated key: no secret or credential value is
// ever returned.
//
// Native installs use the launch userDir: NRCC starts Node-RED with
// `--userDir`, which overrides any userDir in settings.js, so settings.js
// userDir is never read. An unmanaged install falls back to the settings.js
// directory.
func (s *ConfigService) CredentialStoreStatus() (model.CredentialStoreStatus, error) {
	doc, err := s.GetRawSettings()
	if err != nil {
		return model.CredentialStoreStatus{}, err
	}
	props, ok := settingsExports(doc.Content)
	if !ok {
		return model.CredentialStoreStatus{}, errCredentialSettingsUnprovable
	}
	env := s.nodeRedEnvironment()

	join, isAbs, dir := filepath.Join, filepath.IsAbs, filepath.Dir
	userDir := filepath.Dir(doc.Path)
	docker := env.Mode == model.InstallationModeDocker
	if docker {
		// Node-RED sees the data directory as /data whatever settings.js says.
		join, isAbs, dir = path.Join, path.IsAbs, path.Dir
		userDir = dockerDataMount
	} else if env.ManagedByNRCC {
		if launch, ok := s.launchUserDir(); ok {
			userDir = launch
		}
	}

	status := model.CredentialStoreStatus{}
	if flowFile, known := flowFileName(props, docker); known {
		status.Path = credentialsPath(flowFile, userDir, join, isAbs, dir)
		if isAbs(status.Path) {
			// Node-RED prefers a credentials file already present in userDir.
			name := path.Base(filepath.ToSlash(status.Path))
			if legacy := join(userDir, name); legacy != status.Path && fileExists(env, legacy) == fileFound {
				status.Path = legacy
			}
			if fileExists(env, status.Path) == fileMissing {
				status.State = CredentialStateNone
				return status, nil
			}
		}
	}

	switch secret := props["credentialSecret"]; {
	case secret == nil || isUnsetLiteral(secret):
		if hasGeneratedCredentialKey(env, join(userDir, ".config.runtime.json")) {
			status.State = CredentialStateGenerated
		} else {
			status.State = CredentialStateUnknown
		}
	case isFalseLiteral(secret):
		status.State = CredentialStatePlaintext
	default:
		status.State = CredentialStateConfigured
	}
	// Turning encryption on does not rewrite an existing file: Node-RED does
	// that when a credential value next changes.
	if (status.State == CredentialStateConfigured || status.State == CredentialStateGenerated) &&
		holdsPlaintextCredentials(env, status.Path) {
		status.State = CredentialStatePending
	}
	return status, nil
}

// launchUserDir is the --userDir ProcessManager launches Node-RED with, built
// from the same env layers (OS, NRCC variables, .env) and the same resolution.
func (s *ConfigService) launchUserDir() (string, bool) {
	stored := map[string]string{}
	if cfg, err := s.readStored(); err == nil {
		for _, ev := range cfg.EnvVars {
			if !ev.Encrypted {
				stored[ev.Key] = ev.Value
			}
		}
	}
	dotenv, _ := parseEnvFile(filepath.Join(s.dataDir, ".env"))
	rt, err := resolveNodeRedRuntime(mergeEnvLayers(os.Environ(), stored, dotenv), s.dataDir)
	if err != nil {
		return "", false
	}
	return rt.UserDir, true
}

// flowFileName is the flow file Node-RED runs with. Unset, Node-RED names it
// after the host (flows_<hostname>.json); NRCC passes no flows argument. The
// official Docker image passes FLOWS=flows.json instead. known is false when
// settings.js computes the value.
func flowFileName(props map[string]ast.Expression, docker bool) (name string, known bool) {
	value, set := props["flowFile"]
	if set && !isUnsetLiteral(value) {
		literal, isString := value.(*ast.StringLiteral)
		if !isString {
			return "", false
		}
		return literal.Value.String(), true
	}
	if docker {
		return "flows.json", true
	}
	host, err := os.Hostname()
	if err != nil || host == "" {
		return "", false
	}
	return "flows_" + host + ".json", true
}

// credentialsPath is where Node-RED keeps the credentials for flowFile:
// `<basename>_cred<ext>` next to the flows file. A relative flowFile with a
// directory part resolves against Node-RED's working directory, which is not
// known here, so the path is returned as given (relative).
func credentialsPath(flowFile, userDir string, join func(...string) string, isAbs func(string) bool, dir func(string) string) string {
	ext := path.Ext(flowFile)
	name := strings.TrimSuffix(path.Base(filepath.ToSlash(flowFile)), ext) + "_cred" + ext
	switch {
	case isAbs(flowFile):
		return join(dir(flowFile), name)
	case strings.Contains(flowFile, "/"):
		return join(dir(flowFile), name)
	default:
		return join(userDir, name)
	}
}

// settingsExports returns the top-level properties of the module.exports
// object literal, parsed statically: comments and nested objects never count
// and no settings.js code is evaluated. A property declared twice keeps its
// last value, as in JavaScript; a shorthand property is kept as its
// identifier. ok is false when no such object literal exists.
func settingsExports(content string) (props map[string]ast.Expression, ok bool) {
	program, err := parser.ParseFile(nil, "settings.js", content, 0)
	if err != nil {
		return nil, false
	}
	for _, statement := range program.Body {
		expression, isExpression := statement.(*ast.ExpressionStatement)
		if !isExpression {
			continue
		}
		assignment, isAssign := expression.Expression.(*ast.AssignExpression)
		if !isAssign || assignment.Operator != token.ASSIGN {
			continue
		}
		left, isDot := assignment.Left.(*ast.DotExpression)
		object, isObject := assignment.Right.(*ast.ObjectLiteral)
		if !isDot || !isObject || identifierText(left.Left) != "module" || left.Identifier.Name.String() != "exports" {
			continue
		}
		props, ok = map[string]ast.Expression{}, true
		for _, property := range object.Value {
			switch p := property.(type) {
			case *ast.PropertyKeyed:
				if name := localLibraryPropertyName(p.Key); name != "" && !p.Computed && p.Kind == ast.PropertyKindValue {
					props[name] = p.Value
				}
			case *ast.PropertyShort:
				props[p.Name.Name.String()] = &p.Name
			}
		}
	}
	return props, ok
}

func identifierText(expression ast.Expression) string {
	if id, ok := expression.(*ast.Identifier); ok {
		return id.Name.String()
	}
	return ""
}

// isUnsetLiteral reports the values Node-RED treats as "not set": undefined,
// null or an empty string.
func isUnsetLiteral(expression ast.Expression) bool {
	switch v := expression.(type) {
	case *ast.Identifier:
		return v.Name.String() == "undefined"
	case *ast.NullLiteral:
		return true
	case *ast.StringLiteral:
		return v.Value.String() == ""
	}
	return false
}

func isFalseLiteral(expression ast.Expression) bool {
	b, ok := expression.(*ast.BooleanLiteral)
	return ok && !b.Value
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

// holdsPlaintextCredentials reports whether the credentials file has entries
// that are not encrypted. Node-RED keeps encrypted content under the single key
// "$" and plain-text content under node ids. Only the keys are looked at. A
// file that cannot be read or parsed is not claimed to be plain text.
func holdsPlaintextCredentials(env model.NodeRedEnvironment, nodeRedPath string) bool {
	hostPath, ok := hostPathFor(env, nodeRedPath)
	if !ok || !filepath.IsAbs(hostPath) {
		return false
	}
	// #nosec G304 -- the path comes from settings.js in the data directory, not from a request.
	data, err := os.ReadFile(hostPath)
	if err != nil {
		return false
	}
	var entries map[string]json.RawMessage
	if json.Unmarshal(data, &entries) != nil {
		return false
	}
	_, encrypted := entries["$"]
	return len(entries) > 0 && !encrypted
}

// hasGeneratedCredentialKey reports whether .config.runtime.json carries a
// non-empty _credentialSecret. The value is decoded only to test that it is a
// non-empty string and is dropped immediately.
func hasGeneratedCredentialKey(env model.NodeRedEnvironment, nodeRedPath string) bool {
	hostPath, ok := hostPathFor(env, nodeRedPath)
	if !ok {
		return false
	}
	// #nosec G304 -- the path is derived from the data directory, not from a request.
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
