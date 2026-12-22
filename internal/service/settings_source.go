package service

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/dop251/goja/ast"
	"github.com/dop251/goja/token"
)

// settingsSource reads the scalar settings a settings.js source declares.
//
// The parser is authoritative: it sees only the top-level entries of
// module.exports, so a commented example or a nested key with the same name is
// never read as a setting. A source the parser cannot resolve (a syntax it does
// not know, or an export through a variable) falls back to pattern matching on
// the source without its comments.
type settingsSource struct {
	object *ast.ObjectLiteral // nil when the parser cannot resolve the export
	code   string             // the source with every comment blanked
}

func newSettingsSource(content string) settingsSource {
	object, _ := parseModuleExports(content)
	return settingsSource{object: object, code: blankJSComments(content)}
}

// property returns the value of a top-level entry. The last one wins, as in
// JavaScript.
func (s settingsSource) property(key string) ast.Expression {
	return objectProperty(s.object, key)
}

func objectProperty(object *ast.ObjectLiteral, key string) ast.Expression {
	if object == nil {
		return nil
	}
	for i := len(object.Value) - 1; i >= 0; i-- {
		if keyed, ok := object.Value[i].(*ast.PropertyKeyed); ok && !keyed.Computed && literalKey(keyed.Key) == key {
			return keyed.Value
		}
	}
	return nil
}

// match runs the fallback pattern `key: <value>` and returns its first group.
func (s settingsSource) match(key, value string) (string, bool) {
	groups := regexp.MustCompile(`\b` + regexp.QuoteMeta(key) + `\s*:\s*` + value).FindStringSubmatch(s.code)
	if groups == nil {
		return "", false
	}
	return groups[1], true
}

// declaredDefault resolves `process.env.X || <default>` to the default the
// source declares; any other expression is returned as is.
func declaredDefault(expr ast.Expression) ast.Expression {
	if binary, ok := expr.(*ast.BinaryExpression); ok && binary.Operator == token.LOGICAL_OR {
		return binary.Right
	}
	return expr
}

func (s settingsSource) stringValue(key, fallback string) string {
	if s.object != nil {
		if literal, ok := declaredDefault(s.property(key)).(*ast.StringLiteral); ok && literal.Value != "" {
			return literal.Value.String()
		}
		return fallback
	}
	if value, ok := s.match(key, `['"]([^'"]+)['"]`); ok {
		return value
	}
	return fallback
}

func (s settingsSource) intValue(key string, fallback int) int {
	var text string
	var ok bool
	if s.object != nil {
		var literal *ast.NumberLiteral
		if literal, ok = declaredDefault(s.property(key)).(*ast.NumberLiteral); ok {
			text = literal.Literal
		}
	} else {
		text, ok = s.match(key, `(?:[^\n,]+?\|\|\s*)?(\d+)\b`)
	}
	if !ok {
		return fallback
	}
	value, err := strconv.Atoi(text)
	if err != nil {
		return fallback
	}
	return value
}

func (s settingsSource) boolValue(key string, fallback bool) bool {
	if s.object != nil {
		if literal, ok := s.property(key).(*ast.BooleanLiteral); ok {
			return literal.Value
		}
		return fallback
	}
	if value, ok := s.match(key, `(true|false)\b`); ok {
		return value == "true"
	}
	return fallback
}

// projectsEnabled reads the standalone `projectsEnabled` key, then Node-RED's
// own `editorTheme.projects.enabled`.
func (s settingsSource) projectsEnabled(fallback bool) bool {
	if s.object == nil {
		if value, ok := s.match("projectsEnabled", `(true|false)\b`); ok {
			return value == "true"
		}
		if value, ok := s.match("editorTheme", `\{[^}]*projects\s*:\s*\{[^}]*enabled\s*:\s*(true|false)`); ok {
			return value == "true"
		}
		return fallback
	}
	if literal, ok := s.property("projectsEnabled").(*ast.BooleanLiteral); ok {
		return literal.Value
	}
	theme, _ := s.property("editorTheme").(*ast.ObjectLiteral)
	projects, _ := objectProperty(theme, "projects").(*ast.ObjectLiteral)
	if literal, ok := objectProperty(projects, "enabled").(*ast.BooleanLiteral); ok {
		return literal.Value
	}
	return fallback
}

// credentialSecret returns the operator's passphrase, "false" when encryption
// is disabled, or "" for anything else so the UI does not show a stale value.
// The default of `process.env.X || "..."` is not reported: the next save would
// write it over the expression and lock the operator out of the credentials.
func (s settingsSource) credentialSecret() string {
	if s.object != nil {
		switch literal := s.property("credentialSecret").(type) {
		case *ast.StringLiteral:
			return literal.Value.String()
		case *ast.BooleanLiteral:
			if !literal.Value {
				return "false"
			}
		}
		return ""
	}
	for _, pattern := range []string{`'([^']*)'`, `"([^"]*)"`, `(false)\b`} {
		if value, ok := s.match("credentialSecret", pattern); ok {
			return value
		}
	}
	return ""
}

// declaredKeys returns the keys the source declares: the exact top-level keys
// when the parser resolved the export, every `key:` in the code otherwise.
func (s settingsSource) declaredKeys() map[string]bool {
	declared := map[string]bool{}
	if s.object != nil {
		for _, property := range s.object.Value {
			switch entry := property.(type) {
			case *ast.PropertyKeyed:
				if !entry.Computed {
					declared[literalKey(entry.Key)] = true
				}
			case *ast.PropertyShort:
				declared[entry.Name.Name.String()] = true
			}
		}
		return declared
	}
	for _, match := range sourceKeyPattern.FindAllStringSubmatch(s.code, -1) {
		declared[match[1]] = true
	}
	return declared
}

// blankJSComments replaces every comment byte except newlines with a space, so
// offsets in the result are offsets in content. String, template and regular
// expression literals are kept: they can contain `//`.
func blankJSComments(content string) string {
	out := []byte(content)
	last := byte(0) // last significant byte, to tell a regex from a division
	for i := 0; i < len(content); {
		c := content[i]
		end := i + 1
		switch {
		case strings.HasPrefix(content[i:], "//"), strings.HasPrefix(content[i:], "/*"):
			terminator, keep := "\n", 0
			if content[i+1] == '*' {
				terminator, keep = "*/", 2
			}
			end = len(content)
			if at := strings.Index(content[i+2:], terminator); at >= 0 {
				end = i + 2 + at + keep
			}
			for j := i; j < end; j++ {
				if out[j] != '\n' && out[j] != '\r' {
					out[j] = ' '
				}
			}
			i = end
			continue
		case c == '\'' || c == '"' || c == '`':
			end = literalEnd(content, i, c)
		case c == '/' && strings.IndexByte("\x00(,=:[!&|?{};+-*%~^<>", last) >= 0:
			end = literalEnd(content, i, '/')
		}
		if !isJSSpace(c) {
			last = c
		}
		i = end
	}
	return string(out)
}

// literalEnd returns the offset just past the literal that opens at start. A
// quoted string or a regex ends at the newline at the latest, so a wrong guess
// never hides the rest of the source.
func literalEnd(content string, start int, quote byte) int {
	inClass := false
	for i := start + 1; i < len(content); i++ {
		switch c := content[i]; {
		case c == '\\':
			i++
		case c == '\n' && quote != '`':
			return i
		case quote == '/' && c == '[':
			inClass = true
		case quote == '/' && c == ']':
			inClass = false
		case c == quote && !inClass:
			return i + 1
		}
	}
	return len(content)
}
