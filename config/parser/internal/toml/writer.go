package toml

import (
	"fmt"
	"io"
	"strings"

	gotoml "github.com/pelletier/go-toml/v2"

	"github.com/zakuro9715/DvorakZ/config/diag"
	"github.com/zakuro9715/DvorakZ/config/parser/internal/ast"
)

// writeDocument writes a validated document. Nodes from DVK are converted to equivalent TOML values,
// and settings that TOML cannot express are reported as errors.
func writeDocument(w io.Writer, doc ast.Document, defaultLayer string) error {
	var t tomlWriter
	raw := make(map[string]any)
	for name, entry := range doc.Layers {
		if name == ast.SrcSection || name == ast.GlobalSection || name == ast.AppSection {
			t.unsupported(entry.KeySpan, fmt.Sprintf("layer name %q is reserved in TOML", name))
		}
		t.checkName("layer", name, entry.KeySpan)
		raw[name] = t.layer(entry.Value.Entries)
	}
	if doc.Src != nil {
		node := doc.Src.Value
		if node.Kind == ast.ValueTable {
			node = node.Entries[ast.DefField].Value
		}
		raw[ast.SrcSection] = map[string]any{ast.DefField: tomlValue(node)}
	}
	if doc.Global != nil {
		raw[ast.GlobalSection] = t.layer(doc.Global.Value.Entries)
	}
	if doc.App != nil {
		raw[ast.AppSection] = plainValue(doc.App.Value)
	}
	if defaultLayer != "" && defaultLayer != ast.DefaultName {
		raw[ast.DefaultName] = defaultLayer
	}
	if len(t.issues) > 0 {
		return ast.NewValidationError(t.issues)
	}
	if err := gotoml.NewEncoder(w).Encode(raw); err != nil {
		return fmt.Errorf("write resolved config: %w", err)
	}
	return nil
}

type tomlWriter struct {
	issues []*diag.FieldError
}

func (t *tomlWriter) unsupported(sp ast.Span, message string) {
	t.issues = append(t.issues, diag.NewFieldError(sp.Location(), "", "cannot write as TOML: "+message))
}

// checkName reports a name that TOML would read as an environment condition.
func (t *tomlWriter) checkName(kind, name string, sp ast.Span) {
	if strings.HasPrefix(name, envPrefix) || strings.Contains(name, envSuffixMarker) {
		t.unsupported(sp, fmt.Sprintf("%s name %q is read as an environment condition in TOML", kind, name))
	}
}

func (t *tomlWriter) layer(fields map[string]*ast.EntryNode) map[string]any {
	table := make(map[string]any, len(fields))
	for name, entry := range fields {
		if name == ast.DefField || ast.IsShiftingDefinitionField(name) {
			table[name] = t.definition(entry.Value)
			continue
		}
		section := make(map[string]any, len(entry.Value.Entries))
		for key, item := range entry.Value.Entries {
			if name == ast.ActionsField {
				t.checkName("action", key, item.KeySpan)
			}
			section[key] = t.binding(name, item.Value)
		}
		table[name] = section
	}
	return table
}

func (t *tomlWriter) definition(node *ast.ValueNode) any {
	if node.Kind == ast.ValueScalar {
		return tomlValue(node)
	}
	return t.targets(node.Items)
}

func (t *tomlWriter) binding(section string, node *ast.ValueNode) any {
	switch {
	case node.Kind == ast.ValueTable && ast.IsTapOptionsTable(node.Entries):
		options := map[string]any{ast.TapOptionTo: t.binding(section, node.Entries[ast.TapOptionTo].Value)}
		if timeout := node.Entries[ast.TapOptionTimeout]; timeout != nil {
			options[ast.TapOptionTimeout] = timeout.Value.Scalar
		}
		return options
	case section == ast.TapDanceField:
		return t.targets(node.Items)
	case section == ast.ActionsField:
		return tomlValue(node)
	default:
		return t.target(node)
	}
}

func (t *tomlWriter) targets(items []*ast.ValueNode) []any {
	targets := make([]any, len(items))
	for i, item := range items {
		targets[i] = t.target(item)
	}
	return targets
}

// target converts a binding target. Unlike steps and named actions, TOML reads braces in
// a target as a key escape, even in an action reference.
func (t *tomlWriter) target(node *ast.ValueNode) any {
	value := tomlValue(node)
	if name, ok := value.(string); ok && strings.HasPrefix(name, "@") {
		if _, err := ast.UnescapeRemapKey(name); err != nil {
			t.unsupported(node.Span, fmt.Sprintf("action reference %q contains braces", name))
		}
	}
	return value
}

// tomlValue converts a key, action, or list.
func tomlValue(node *ast.ValueNode) any {
	switch node.Kind {
	case ast.ValueArray, ast.ValueDefBlock:
		items := make([]any, len(node.Items))
		for i, item := range node.Items {
			items[i] = tomlValue(item)
		}
		return items
	case ast.ValueTable:
		table := make(map[string]any, len(node.Entries))
		for key, entry := range node.Entries {
			table[key] = tomlValue(entry.Value)
		}
		return table
	case ast.ValueCall:
		return tomlCall(node.CmdTokens)
	case ast.ValueScalar, ast.ValueOther:
	}
	switch {
	case node.FromTOML:
		return node.Scalar
	case len(node.CmdTokens) > 1:
		return tomlCall(node.CmdTokens)
	case node.Escaped:
		return "{" + node.Scalar + "}"
	}
	return node.Scalar
}

// plainValue converts a value that contains no keys or actions.
func plainValue(node *ast.ValueNode) any {
	switch {
	case node.Bool != nil:
		return *node.Bool
	case node.Kind == ast.ValueArray:
		items := make([]any, 0, len(node.Items))
		for _, item := range node.Items {
			// Without its conditions, an unmatched element would be invalid.
			if !item.Unmatched {
				items = append(items, plainValue(item))
			}
		}
		return items
	case node.Kind == ast.ValueTable:
		table := make(map[string]any, len(node.Entries))
		for key, entry := range node.Entries {
			table[key] = plainValue(entry.Value)
		}
		return table
	default:
		return node.Scalar
	}
}

// tomlCall converts the tokens of "(...)" or of an unquoted command.
func tomlCall(tokens []ast.CommandToken) any {
	name := tokens[0].Value
	if len(tokens) == 1 {
		if ast.IsNoArgAction(name) {
			return map[string]any{name: []any{}}
		}
		if ast.IsActionWord(name) {
			return name
		}
	}
	args := tokens[1:]
	switch {
	case tokens[0].Quoted || len(args) == 0:
		name, args = ast.KeysActionName, tokens
	case name == ast.DelayActionName || name == ast.LayerSwitchActionName || name == ast.LayerToggleActionName:
		return map[string]any{name: args[0].Value}
	case name == ast.ClipboardActionName || name == ast.ClipboardSaveActionName || name == ast.ClipboardRestoreActionName || name == ast.ClipboardSwapActionName:
		if len(args) == 1 {
			return map[string]any{name: args[0].Value}
		}
	case name != ast.KeysActionName && name != ast.SendKeysActionName && name != ast.UnicodeActionName && name != ast.WheelActionName:
		name, args = ast.KeysActionName, tokens
	}
	words := make([]any, len(args))
	for i, arg := range args {
		words[i] = arg.Value
	}
	return map[string]any{name: words}
}
