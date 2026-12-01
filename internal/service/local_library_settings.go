package service

import (
	"errors"
	"fmt"
	"strings"

	"github.com/dop251/goja/ast"
	"github.com/dop251/goja/parser"
	"github.com/dop251/goja/token"
)

var errLocalLibrarySettingsUnprovable = errors.New("functionGlobalContext is dynamic; local library ownership cannot be proven")

type localLibraryProperty struct {
	name       string
	node       *ast.PropertyKeyed
	start, end int
}

// updateLocalLibrarySettings edits only the requested alias. Other manifest
// entries are verified in place and left byte-for-byte unchanged.
func updateLocalLibrarySettings(content, alias, requirePath string, owned map[string]string) (string, error) {
	globals, present, err := parseLocalLibraryGlobals(content)
	if err != nil {
		return "", err
	}
	if !present {
		if requirePath == "" {
			return "", fmt.Errorf("local library alias %q is not registered", alias)
		}
		if _, collision := localLibraryPrototypeKeys[alias]; collision {
			return "", fmt.Errorf("local library alias %q collides with JavaScript object prototype", alias)
		}
		block := "  functionGlobalContext: {\n    " + localLibrarySettingsEntry(alias, requirePath) + "\n  },\n"
		updated := appendPropertyBeforeClosingBrace(content, block)
		if updated == content {
			return "", errLocalLibrarySettingsUnprovable
		}
		return updated, nil
	}

	byName := make(map[string]localLibraryProperty, len(globals.properties))
	for _, property := range globals.properties {
		if _, duplicate := byName[property.name]; duplicate {
			return "", errLocalLibrarySettingsUnprovable
		}
		byName[property.name] = property
	}
	for name, path := range owned {
		property, ok := byName[name]
		if !ok || !localLibraryOwnedProperty(content, property, path, globals) {
			return "", fmt.Errorf("local library ownership for alias %q does not match settings.js", name)
		}
	}

	if _, collision := localLibraryPrototypeKeys[alias]; collision && requirePath != "" {
		return "", fmt.Errorf("local library alias %q collides with JavaScript object prototype", alias)
	}
	property, exists := byName[alias]
	if exists {
		if _, isOwned := owned[alias]; !isOwned {
			return "", fmt.Errorf("local library alias %q collides with functionGlobalContext", alias)
		}
		if requirePath == "" {
			return removeLocalLibraryProperty(content, property, globals)
		}
		start, end := property.start, property.end
		updated := fmt.Sprintf("%s: require(%s)", jsString(alias), jsString(requirePath))
		return content[:start] + updated + content[end:], nil
	}
	if requirePath == "" {
		return "", fmt.Errorf("local library alias %q is not registered", alias)
	}
	return insertLocalLibraryProperty(content, globals, localLibrarySettingsEntry(alias, requirePath)), nil
}

var localLibraryPrototypeKeys = map[string]struct{}{
	"__proto__": {}, "constructor": {}, "hasOwnProperty": {}, "isPrototypeOf": {},
	"propertyIsEnumerable": {}, "toLocaleString": {}, "toString": {}, "valueOf": {},
	"__defineGetter__": {}, "__defineSetter__": {}, "__lookupGetter__": {}, "__lookupSetter__": {},
}

func localLibrarySettingsEntry(alias, requirePath string) string {
	return fmt.Sprintf("%s: require(%s) /* nrcc:local-library %s */", jsString(alias), jsString(requirePath), jsString(alias))
}

type localLibraryGlobals struct {
	object     *ast.ObjectLiteral
	properties []localLibraryProperty
}

func parseLocalLibraryGlobals(content string) (*localLibraryGlobals, bool, error) {
	program, err := parser.ParseFile(nil, "settings.js", content, 0)
	if err != nil || len(program.Body) != 1 {
		return nil, false, errLocalLibrarySettingsUnprovable
	}
	statement, ok := program.Body[0].(*ast.ExpressionStatement)
	if !ok {
		return nil, false, errLocalLibrarySettingsUnprovable
	}
	assignment, ok := statement.Expression.(*ast.AssignExpression)
	if !ok || assignment.Operator != token.ASSIGN {
		return nil, false, errLocalLibrarySettingsUnprovable
	}
	left, validExport := assignment.Left.(*ast.DotExpression)
	if !validExport {
		return nil, false, errLocalLibrarySettingsUnprovable
	}
	module, isModule := left.Left.(*ast.Identifier)
	if !isModule || module.Name.String() != "module" || left.Identifier.Name.String() != "exports" {
		return nil, false, errLocalLibrarySettingsUnprovable
	}
	object, ok := assignment.Right.(*ast.ObjectLiteral)
	if !ok {
		return nil, false, errLocalLibrarySettingsUnprovable
	}
	var globals ast.Expression
	found := false
	for _, property := range object.Value {
		keyed, ok := property.(*ast.PropertyKeyed)
		if !ok || keyed.Computed {
			return nil, false, errLocalLibrarySettingsUnprovable
		}
		if localLibraryPropertyName(keyed.Key) == "functionGlobalContext" {
			if found || keyed.Kind != ast.PropertyKindValue {
				return nil, false, errLocalLibrarySettingsUnprovable
			}
			found = true
			globals = keyed.Value
		}
	}
	if !found {
		return nil, false, nil
	}
	fgc, ok := globals.(*ast.ObjectLiteral)
	if !ok {
		return nil, true, errLocalLibrarySettingsUnprovable
	}
	properties := make([]localLibraryProperty, 0, len(fgc.Value))
	for _, property := range fgc.Value {
		keyed, ok := property.(*ast.PropertyKeyed)
		if !ok || keyed.Computed {
			return nil, true, errLocalLibrarySettingsUnprovable
		}
		name := localLibraryPropertyName(keyed.Key)
		start, end := int(keyed.Idx0())-1, int(keyed.Idx1())-1
		if name == "" || start < 0 || end < start || end > len(content) {
			return nil, true, errLocalLibrarySettingsUnprovable
		}
		properties = append(properties, localLibraryProperty{name: name, node: keyed, start: start, end: end})
	}
	return &localLibraryGlobals{object: fgc, properties: properties}, true, nil
}

func localLibraryOwnedProperty(content string, property localLibraryProperty, requirePath string, globals *localLibraryGlobals) bool {
	call, ok := property.node.Value.(*ast.CallExpression)
	if !ok {
		return false
	}
	callee, ok := call.Callee.(*ast.Identifier)
	if !ok || callee.Name.String() != "require" || len(call.ArgumentList) != 1 {
		return false
	}
	argument, ok := call.ArgumentList[0].(*ast.StringLiteral)
	if !ok || argument.Value.String() != requirePath {
		return false
	}
	end := int(globals.object.Idx1()) - 1
	for _, next := range globals.properties {
		if next.start > property.start && next.start < end {
			end = next.start
		}
	}
	if property.end > end {
		return false
	}
	trailing := content[property.end:end]
	return strings.Contains(trailing, "nrcc:local-library "+jsString(property.name))
}

func insertLocalLibraryProperty(content string, globals *localLibraryGlobals, entry string) string {
	closingBrace := int(globals.object.Idx1()) - 2
	if closingBrace < 0 || closingBrace >= len(content) || content[closingBrace] != '}' {
		return content
	}
	separator := ""
	if len(globals.properties) > 0 {
		last := globals.properties[len(globals.properties)-1]
		tail := content[last.end:closingBrace]
		if !localLibraryHasTrailingComma(tail) {
			separator = ", "
		}
	}
	return content[:closingBrace] + separator + entry + content[closingBrace:]
}

// The text after the final AST property contains only trivia and an optional
// comma, so checking its first non-trivia token is sufficient.
func localLibraryHasTrailingComma(trivia string) bool {
	for i := 0; i < len(trivia); {
		switch {
		case trivia[i] == ' ' || trivia[i] == '\t' || trivia[i] == '\r' || trivia[i] == '\n':
			i++
		case i+1 < len(trivia) && trivia[i:i+2] == "//":
			if newline := strings.IndexByte(trivia[i+2:], '\n'); newline >= 0 {
				i += newline + 3
			} else {
				return false
			}
		case i+1 < len(trivia) && trivia[i:i+2] == "/*":
			end := strings.Index(trivia[i+2:], "*/")
			if end < 0 {
				return false
			}
			i += end + 4
		case trivia[i] == ',':
			return true
		default:
			return false
		}
	}
	return false
}

func removeLocalLibraryProperty(content string, property localLibraryProperty, globals *localLibraryGlobals) (string, error) {
	end := int(globals.object.Idx1()) - 2
	for _, next := range globals.properties {
		if next.start > property.start && next.start < end {
			end = next.start
		}
	}
	trailing := content[property.end:end]
	comma := -1
	for i := 0; i < len(trailing); {
		switch {
		case trailing[i] == ' ' || trailing[i] == '\t' || trailing[i] == '\r' || trailing[i] == '\n':
			i++
		case i+1 < len(trailing) && trailing[i:i+2] == "//":
			if newline := strings.IndexByte(trailing[i+2:], '\n'); newline >= 0 {
				i += newline + 3
			} else {
				i = len(trailing)
			}
		case i+1 < len(trailing) && trailing[i:i+2] == "/*":
			commentEnd := strings.Index(trailing[i+2:], "*/")
			if commentEnd < 0 {
				return "", errLocalLibrarySettingsUnprovable
			}
			i += commentEnd + 4
		case trailing[i] == ',':
			comma = property.end + i
			i = len(trailing)
		default:
			return "", errLocalLibrarySettingsUnprovable
		}
	}
	if comma < 0 {
		isLast := true
		for _, next := range globals.properties {
			if next.start > property.start {
				isLast = false
				break
			}
		}
		if !isLast {
			return "", fmt.Errorf("%w: owned alias %q has no property separator", errLocalLibrarySettingsUnprovable, property.name)
		}
	}
	marker := "nrcc:local-library " + jsString(property.name)
	markerStart := strings.Index(trailing, marker)
	if markerStart < 0 {
		return "", fmt.Errorf("%w: ownership marker for alias %q is missing", errLocalLibrarySettingsUnprovable, property.name)
	}
	markerStart += property.end
	commentStart := markerStart
	for commentStart > property.end && content[commentStart-1] != '/' && content[commentStart-1] != '*' {
		commentStart--
	}
	if commentStart == property.end {
		return "", errLocalLibrarySettingsUnprovable
	}
	commentEnd := markerStart + len(marker)
	switch {
	case commentStart >= 2 && content[commentStart-2:commentStart] == "/*":
		endComment := strings.Index(content[commentEnd:], "*/")
		if endComment < 0 {
			return "", errLocalLibrarySettingsUnprovable
		}
		commentEnd += endComment + 2
	case commentStart >= 2 && content[commentStart-2:commentStart] == "//":
		// Keep the line ending and any following property text intact.
	default:
		return "", errLocalLibrarySettingsUnprovable
	}
	patches := [][2]int{{property.start, property.end}, {commentStart - 2, commentEnd}}
	if comma >= 0 {
		patches = append(patches, [2]int{comma, comma + 1})
	}
	for i := 0; i < len(patches); i++ {
		for j := i + 1; j < len(patches); j++ {
			if patches[j][0] > patches[i][0] {
				patches[i], patches[j] = patches[j], patches[i]
			}
		}
	}
	for _, patch := range patches {
		content = content[:patch[0]] + content[patch[1]:]
	}
	return content, nil
}

func localLibraryPropertyName(expression ast.Expression) string {
	switch key := expression.(type) {
	case *ast.Identifier:
		return key.Name.String()
	case *ast.StringLiteral:
		return key.Value.String()
	default:
		return ""
	}
}
