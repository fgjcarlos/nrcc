package service

import (
	"errors"
	"fmt"
	"path"

	"github.com/dop251/goja/ast"
	"github.com/dop251/goja/parser"
	"github.com/dop251/goja/token"
)

// ErrAdminAPIDisabled reports `httpAdminRoot: false`: Node-RED then serves no
// admin API, so no readiness endpoint exists to probe.
var ErrAdminAPIDisabled = errors.New("settings httpAdminRoot is false: the Node-RED admin API is disabled, readiness cannot be probed")

// AdminSettingsPath returns the admin `/settings` path under the httpAdminRoot
// declared by settings.js content ("/" when absent). Node-RED serves the whole
// admin API under httpAdminRoot, so every readiness probe must use this path.
// Parsing never evaluates the script and ignores comments.
func AdminSettingsPath(content string) (string, error) {
	program, err := parser.ParseFile(nil, "settings.js", content, 0)
	if err != nil {
		return "", fmt.Errorf("settings httpAdminRoot: syntax error: %w", err)
	}
	root, found := "/", 0
	for _, statement := range program.Body {
		object := moduleExportsObject(statement)
		if object == nil {
			continue
		}
		for _, property := range object.Value {
			keyed, ok := property.(*ast.PropertyKeyed)
			if !ok || keyed.Computed || literalKey(keyed.Key) != "httpAdminRoot" {
				continue
			}
			found++
			value, err := adminRootValue(keyed.Value)
			if err != nil {
				return "", err
			}
			root = value
		}
	}
	if found > 1 {
		return "", errors.New("settings must define at most one httpAdminRoot")
	}
	return AdminSettingsPathForRoot(root), nil
}

// SettingsDefineHTTPS reports whether settings.js defines a Node-RED `https`
// listener: a top-level module.exports `https` property whose value is not
// `false`, `null` or `undefined` (a block, a require() call or a function all
// count). Node-RED then serves HTTPS on uiPort, so probes must use https.
// Unparseable content reports false; AdminSettingsPath already surfaces that.
func SettingsDefineHTTPS(content string) bool {
	program, err := parser.ParseFile(nil, "settings.js", content, 0)
	if err != nil {
		return false
	}
	defined := false
	for _, statement := range program.Body {
		object := moduleExportsObject(statement)
		if object == nil {
			continue
		}
		for _, property := range object.Value {
			if keyed, ok := property.(*ast.PropertyKeyed); ok && !keyed.Computed && literalKey(keyed.Key) == "https" {
				defined = httpsValueEnabled(keyed.Value) // the last definition wins, as in JS
			}
		}
	}
	return defined
}

func httpsValueEnabled(expr ast.Expression) bool {
	switch value := expr.(type) {
	case *ast.BooleanLiteral:
		return value.Value
	case *ast.NullLiteral:
		return false
	case *ast.Identifier:
		return value.Name.String() != "undefined"
	}
	return true
}

// AdminReadinessURL is the loopback admin `/settings` probe URL for the
// given settings.js content: https when it defines a TLS listener, http
// otherwise, under the declared httpAdminRoot.
func AdminReadinessURL(port int, content string) (string, error) {
	adminPath, err := AdminSettingsPath(content)
	if err != nil {
		return "", err
	}
	return ReadinessURL(SettingsDefineHTTPS(content), port, adminPath), nil
}

// ReadinessURL builds the loopback probe URL for an admin settings path.
func ReadinessURL(https bool, port int, adminPath string) string {
	scheme := "http"
	if https {
		scheme = "https"
	}
	return fmt.Sprintf("%s://127.0.0.1:%d%s", scheme, port, adminPath)
}

// AdminSettingsPathForRoot joins an httpAdminRoot value with the admin
// `/settings` endpoint, normalizing slashes the way Node-RED does.
func AdminSettingsPathForRoot(root string) string {
	return path.Join("/", root, "settings")
}

func adminRootValue(expr ast.Expression) (string, error) {
	switch value := expr.(type) {
	case *ast.StringLiteral:
		return value.Value.String(), nil
	case *ast.BooleanLiteral:
		if !value.Value {
			return "", ErrAdminAPIDisabled
		}
	case *ast.BinaryExpression:
		// Same rule as the uiPort fallback: `process.env.X || '/admin'` probes
		// the declared literal.
		if literal, ok := value.Right.(*ast.StringLiteral); ok && value.Operator == token.LOGICAL_OR {
			return literal.Value.String(), nil
		}
	}
	return "", errors.New("settings httpAdminRoot is not a static string literal")
}

func moduleExportsObject(statement ast.Statement) *ast.ObjectLiteral {
	expression, ok := statement.(*ast.ExpressionStatement)
	if !ok {
		return nil
	}
	assignment, ok := expression.Expression.(*ast.AssignExpression)
	if !ok || assignment.Operator != token.ASSIGN {
		return nil
	}
	left, ok := assignment.Left.(*ast.DotExpression)
	if !ok || left.Identifier.Name.String() != "exports" {
		return nil
	}
	if module, ok := left.Left.(*ast.Identifier); !ok || module.Name.String() != "module" {
		return nil
	}
	object, _ := assignment.Right.(*ast.ObjectLiteral)
	return object
}

func literalKey(expr ast.Expression) string {
	switch key := expr.(type) {
	case *ast.Identifier:
		return key.Name.String()
	case *ast.StringLiteral:
		return key.Value.String()
	}
	return ""
}
