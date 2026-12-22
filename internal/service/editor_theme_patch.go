package service

import (
	"fmt"
	"maps"
	"strconv"
	"strings"

	"github.com/dop251/goja/ast"
	"github.com/dop251/goja/parser"

	"github.com/fgjcarlos/nrcc/internal/model"
)

// themeKey describes one editorTheme option NRCC manages: a section with its
// own options, or a leaf with the function that renders its value.
type themeKey struct {
	name    string
	keys    []themeKey
	literal func(value any) (string, bool)
}

// editorThemeKeys lists the managed options in the order they are rendered.
// Every other option belongs to the operator and is never changed.
var editorThemeKeys = []themeKey{
	{name: "theme", literal: setStringLiteral},
	{name: "page", keys: []themeKey{
		{name: "title", literal: stringLiteral},
		{name: "favicon", literal: stringLiteral},
		{name: "css", literal: stringListLiteral},
	}},
	{name: "header", keys: []themeKey{
		{name: "title", literal: stringLiteral},
		{name: "image", literal: stringLiteral},
		{name: "url", literal: stringLiteral},
	}},
	{name: "deployButton", keys: []themeKey{
		{name: "type", literal: stringLiteral},
		{name: "label", literal: stringLiteral},
		{name: "icon", literal: stringLiteral},
	}},
	{name: "login", keys: []themeKey{{name: "image", literal: setStringLiteral}}},
	{name: "logout", keys: []themeKey{{name: "redirect", literal: setStringLiteral}}},
	{name: "palette", keys: []themeKey{
		{name: "editable", literal: boolLiteral},
		{name: "catalogues", literal: stringListLiteral},
	}},
	{name: "projects", keys: []themeKey{{name: "enabled", literal: boolLiteral}}},
	{name: "codeEditor", keys: []themeKey{
		{name: "lib", literal: stringLiteral},
		{name: "options", keys: []themeKey{
			{name: "theme", literal: stringLiteral},
			{name: "fontSize", literal: intLiteral},
		}},
	}},
	{name: "userMenu", literal: boolLiteral},
	{name: "tours", literal: boolLiteral},
}

func stringLiteral(value any) (string, bool) {
	s, ok := value.(string)
	return strconv.Quote(s), ok
}

// setStringLiteral treats an empty string as an option that is not set.
func setStringLiteral(value any) (string, bool) {
	literal, ok := stringLiteral(value)
	return literal, ok && value != ""
}

// stringListLiteral accepts the string and the array form Node-RED accepts.
func stringListLiteral(value any) (string, bool) {
	items, ok := value.([]any)
	if !ok {
		return setStringLiteral(value)
	}
	var quoted []string
	for _, item := range items {
		if literal, ok := stringLiteral(item); ok {
			quoted = append(quoted, literal)
		}
	}
	return "[" + strings.Join(quoted, ", ") + "]", len(quoted) > 0
}

func boolLiteral(value any) (string, bool) {
	b, ok := value.(bool)
	return strconv.FormatBool(b), ok
}

func intLiteral(value any) (string, bool) {
	switch n := value.(type) {
	case int:
		return strconv.Itoa(n), true
	case int64:
		return strconv.FormatInt(n, 10), true
	case float64:
		return strconv.Itoa(int(n)), true
	}
	return "", false
}

// render returns the JavaScript value of the option, or false when values
// holds nothing to write for it.
func (k themeKey) render(value any) (string, bool) {
	if k.literal != nil {
		return k.literal(value)
	}
	section, _ := value.(map[string]any)
	var parts []string
	for _, key := range k.keys {
		if literal, ok := key.render(section[key.name]); ok {
			parts = append(parts, key.name+": "+literal)
		}
	}
	return "{ " + strings.Join(parts, ", ") + " }", len(parts) > 0
}

// editorThemeValues returns the theme to write. `projects.enabled` is always
// set: configurations without it carry the flag in ProjectsEnabled.
func editorThemeValues(cfg model.NodeRedConfig) map[string]any {
	values := map[string]any{}
	theme, _ := cfg.EditorTheme.(map[string]any)
	for name, value := range theme {
		values[name] = value
	}
	projects, _ := values["projects"].(map[string]any)
	if _, ok := projects["enabled"].(bool); !ok {
		values["projects"] = map[string]any{"enabled": cfg.ProjectsEnabled}
	}
	return values
}

// renderEditorThemeBlock renders a new editorTheme entry. Values of the wrong
// type are skipped, so they cannot make settings.js invalid.
func renderEditorThemeBlock(cfg model.NodeRedConfig) string {
	values := editorThemeValues(cfg)
	var builder strings.Builder
	builder.WriteString("  editorTheme: {\n")
	for _, key := range editorThemeKeys {
		if literal, ok := key.render(values[key.name]); ok {
			fmt.Fprintf(&builder, "    %s: %s,\n", key.name, literal)
		}
	}
	builder.WriteString("  },")
	return builder.String()
}

// patchEditorTheme writes the managed options into the editorTheme entry of a
// settings.js source. Everything else in the entry stays byte for byte.
//
// A managed option the configuration does not set is removed, because that is
// how the UI clears it. It stays when the source computes it (NRCC never read
// it) or when the configuration carries no theme at all.
func patchEditorTheme(content string, cfg model.NodeRedConfig) string {
	start, end, ok := findTopLevelBlock(content, "editorTheme")
	if !ok {
		return replaceBlockKey(content, "editorTheme", renderEditorThemeBlock(cfg))
	}
	entry := content[start:end]
	code := blankJSComments(entry)
	open := strings.IndexByte(code, ':') + 1
	for open < len(code) && isJSSpace(code[open]) {
		open++
	}
	theme, _ := cfg.EditorTheme.(map[string]any)
	closing := -1
	if open < len(code) && code[open] == '{' {
		closing, _ = findMatchingBrace(code, open)
	}
	if closing < 0 {
		if len(theme) == 0 {
			return content // `editorTheme: someVariable` and nothing to set
		}
		return replaceBlockKey(content, "editorTheme", renderEditorThemeBlock(cfg))
	}
	body := patchThemeBody(entry[open+1:closing], editorThemeKeys, editorThemeValues(cfg), len(theme) > 0)
	return content[:start] + withTrailingComma(entry[:open+1]+body+entry[closing:]) + content[end:]
}

// patchThemeBody edits the managed options in the text between the braces of
// one object literal.
func patchThemeBody(body string, keys []themeKey, values map[string]any, remove bool) string {
	code := blankJSComments(body)
	entries := scanJSObjectEntries(code)
	byName := make(map[string]jsObjectEntry, len(entries))
	for _, entry := range entries {
		byName[entry.key] = entry // the last one wins, as in JavaScript
	}

	var edits []jsEdit
	var missing []string
	removedLast := false
	drop := func(entry jsObjectEntry) {
		edits = append(edits, removalEdit(body, entry))
		removedLast = removedLast || entry == entries[len(entries)-1]
	}
	for _, key := range keys {
		literal, set := key.render(values[key.name])
		entry, found := byName[key.name]
		if !found {
			if set {
				missing = append(missing, key.name+": "+literal)
			}
			continue
		}
		current := body[entry.valueStart:entry.valueEnd]
		if key.keys != nil {
			if !strings.HasPrefix(current, "{") {
				if set {
					edits = append(edits, jsEdit{entry.valueStart, entry.valueEnd, literal})
				}
				continue
			}
			section, _ := values[key.name].(map[string]any)
			inner := current[1 : len(current)-1]
			patched := patchThemeBody(inner, key.keys, section, remove)
			switch {
			case patched == inner:
			case strings.TrimSpace(patched) == "":
				drop(entry)
			default:
				edits = append(edits, jsEdit{entry.valueStart, entry.valueEnd, "{" + patched + "}"})
			}
			continue
		}
		source, readable := readJSLiteral(current)
		if !set {
			if remove && readable {
				drop(entry)
			}
			continue
		}
		if written, ok := key.literal(source); !readable || !ok || written != literal {
			edits = append(edits, jsEdit{entry.valueStart, entry.valueEnd, literal})
		}
	}
	if len(missing) > 0 {
		edits = append(edits, insertionEdit(body, code, entries, missing))
		if n := len(entries); n > 0 && !removedLast && entries[n-1].commaEnd == entries[n-1].valueEnd {
			// Listed after the insertion, so it is written before it when both
			// share the offset.
			edits = append(edits, jsEdit{entries[n-1].valueEnd, entries[n-1].valueEnd, ","})
		}
	}
	patched, _ := applyJSEdits(body, edits)
	return patched
}

// removalEdit removes an entry and, when nothing else is on it, its line.
func removalEdit(body string, entry jsObjectEntry) jsEdit {
	start, end := entry.start, entry.commaEnd
	lineStart := strings.LastIndexByte(body[:start], '\n') + 1
	rest := strings.IndexByte(body[end:], '\n')
	if lineStart > 0 && rest >= 0 && strings.TrimSpace(body[lineStart:start]) == "" && strings.TrimSpace(body[end:end+rest]) == "" {
		return jsEdit{lineStart, end + rest + 1, ""}
	}
	return jsEdit{start, end, ""}
}

// insertionEdit adds the rendered options at the end of an object literal: on
// their own lines before the closing brace, or inline when it shares its line
// with other code.
func insertionEdit(body, code string, entries []jsObjectEntry, options []string) jsEdit {
	closingLine := strings.LastIndexByte(body, '\n') + 1
	if closingLine == 0 || strings.TrimSpace(body[closingLine:]) != "" {
		at := len(strings.TrimRight(body, " \t\r\n"))
		return jsEdit{at, len(body), " " + strings.Join(options, ", ") + " "}
	}
	indent := body[closingLine:] + "  "
	if len(entries) > 0 {
		if own := jsLineIndent(code, entries[len(entries)-1].start); own != "" {
			indent = own
		}
	}
	return jsEdit{closingLine, closingLine, indent + strings.Join(options, ",\n"+indent) + ",\n"}
}

// readJSLiteral evaluates the text of a constant JavaScript value.
func readJSLiteral(text string) (any, bool) {
	program, err := parser.ParseFile(nil, "", "("+text+")", 0, parser.WithDisableSourceMaps)
	if err != nil || len(program.Body) != 1 {
		return nil, false
	}
	statement, ok := program.Body[0].(*ast.ExpressionStatement)
	if !ok {
		return nil, false
	}
	return literalValue(statement.Expression)
}

// literalValue converts a constant expression to its JSON representation.
// Object properties that are not constant are left out; an array needs every
// item, because its length is part of its meaning.
func literalValue(expr ast.Expression) (any, bool) {
	switch value := expr.(type) {
	case *ast.StringLiteral:
		return value.Value.String(), true
	case *ast.BooleanLiteral:
		return value.Value, true
	case *ast.NumberLiteral:
		switch n := value.Value.(type) {
		case int64:
			return float64(n), true
		case float64:
			return n, true
		}
	case *ast.ArrayLiteral:
		items := make([]any, 0, len(value.Value))
		for _, element := range value.Value {
			item, ok := literalValue(element)
			if !ok {
				return nil, false
			}
			items = append(items, item)
		}
		return items, true
	case *ast.ObjectLiteral:
		object := map[string]any{}
		for _, property := range value.Value {
			keyed, ok := property.(*ast.PropertyKeyed)
			if !ok || keyed.Computed {
				continue
			}
			if item, ok := literalValue(keyed.Value); ok {
				object[literalKey(keyed.Key)] = item
			} else {
				delete(object, literalKey(keyed.Key))
			}
		}
		return object, true
	}
	return nil, false
}

// editorTheme returns the constant options of the editorTheme entry, or nil
// when the source declares none NRCC can read.
func (s settingsSource) editorTheme() any {
	if object, ok := s.property("editorTheme").(*ast.ObjectLiteral); ok {
		theme, _ := literalValue(object)
		return theme
	}
	return nil
}

// unsentThemeOptions are the editorTheme options the configuration form leaves
// out of a full save: it does not show page.css, and it sends the code editor
// options only when the operator changed them.
var unsentThemeOptions = [][]string{
	{"page", "css"},
	{"codeEditor", "lib"},
	{"codeEditor", "options", "theme"},
	{"codeEditor", "options", "fontSize"},
}

// preserveUnsentThemeOptions keeps the loaded value of the options above when
// a payload omits them; an explicit null or empty value replaces it.
func preserveUnsentThemeOptions(existing, candidate *model.NodeRedConfig) {
	loaded, _ := existing.EditorTheme.(map[string]any)
	theme, ok := candidate.EditorTheme.(map[string]any)
	if !ok {
		return
	}
	for _, path := range unsentThemeOptions {
		theme = keepThemeOption(loaded, theme, path)
	}
	candidate.EditorTheme = theme
}

// keepThemeOption returns theme with the option at path taken from loaded when
// theme does not have it. The input maps are never mutated.
func keepThemeOption(loaded, theme map[string]any, path []string) map[string]any {
	name := path[0]
	value, exists := loaded[name]
	current, sent := theme[name]
	if !exists {
		return theme
	}
	if len(path) > 1 {
		section, isSection := current.(map[string]any)
		if sent && !isSection {
			return theme
		}
		loadedSection, _ := value.(map[string]any)
		kept := keepThemeOption(loadedSection, section, path[1:])
		if len(kept) == 0 {
			return theme
		}
		value = kept
	} else if sent {
		return theme
	}
	result := make(map[string]any, len(theme)+1)
	maps.Copy(result, theme)
	result[name] = value
	return result
}
