package parser

import (
	"fmt"
	"io"
	"strings"

	"github.com/pelletier/go-toml/v2"

	"github.com/zakuro9715/DvorakZ/config/diag"
	"github.com/zakuro9715/DvorakZ/keys"
)

// writeTOML writes a validated document. Nodes from DVK are converted to equivalent TOML values,
// and settings that TOML cannot express are reported as errors.
func (doc document) writeTOML(w io.Writer, defaultLayer string) error {
	var t tomlWriter
	raw := make(map[string]any)
	for name, entry := range doc.layers {
		if name == metaSection || name == srcSection || name == globalSection {
			t.unsupported(entry.keySpan, fmt.Sprintf("layer name %q is reserved in TOML", name))
		}
		raw[name] = t.layer(entry.value.entries)
	}
	if doc.src != nil {
		node := doc.src.value
		if node.kind == valueTable {
			node = node.entries[defField].value
		}
		raw[srcSection] = map[string]any{defField: t.value(node, true)}
	}
	if doc.global != nil {
		raw[globalSection] = t.layer(doc.global.value.entries)
	}
	if defaultLayer != "" {
		raw[metaSection] = map[string]any{"default": defaultLayer}
	}
	if len(t.issues) > 0 {
		return newValidationError(t.issues)
	}
	if err := toml.NewEncoder(w).Encode(raw); err != nil {
		return fmt.Errorf("write resolved config: %w", err)
	}
	return nil
}

type tomlWriter struct {
	issues []*diag.FieldError
}

func (t *tomlWriter) unsupported(sp span, message string) {
	t.issues = append(t.issues, diag.NewFieldError(sp.location(), "", "cannot write as TOML: "+message))
}

func (t *tomlWriter) layer(fields map[string]*entryNode) map[string]any {
	table := make(map[string]any, len(fields))
	for name, entry := range fields {
		if name == defField || isShiftingDefinitionField(name) {
			table[name] = t.value(entry.value, false)
			continue
		}
		section := make(map[string]any, len(entry.value.entries))
		for key, item := range entry.value.entries {
			section[key] = t.binding(name, item.value)
		}
		table[name] = section
	}
	return table
}

func (t *tomlWriter) binding(section string, node *valueNode) any {
	allowChord := section != actionsField
	switch {
	case node.kind == valueTable && isTapOptionsTable(node.entries):
		options := map[string]any{tapOptionTo: t.binding(section, node.entries[tapOptionTo].value)}
		if timeout := node.entries[tapOptionTimeout]; timeout != nil {
			options[tapOptionTimeout] = timeout.value.scalar
		}
		return options
	case section == tapDanceLabel:
		targets := make([]any, len(node.items))
		for i, item := range node.items {
			targets[i] = t.value(item, allowChord)
		}
		return targets
	default:
		return t.value(node, allowChord)
	}
}

// value converts a key, action, or list. allowChord reports whether TOML accepts a modifier chord as a sole key here.
func (t *tomlWriter) value(node *valueNode, allowChord bool) any {
	switch node.kind {
	case valueArray, valueDefBlock:
		items := make([]any, len(node.items))
		for i, item := range node.items {
			items[i] = t.value(item, false)
		}
		return items
	case valueTable:
		table := make(map[string]any, len(node.entries))
		for key, entry := range node.entries {
			table[key] = t.value(entry.value, false)
		}
		return table
	case valueCall:
		return t.call(node.cmdTokens)
	case valueScalar, valueOther:
	}
	switch {
	case node.fromTOML:
		return node.scalar
	case len(node.cmdTokens) > 1:
		return t.call(node.cmdTokens)
	case node.escaped:
		return "{" + node.scalar + "}"
	}
	if !allowChord && !isActionWord(node.scalar) {
		t.checkKey(node.scalar, node.span)
	}
	return node.scalar
}

func isActionWord(word string) bool {
	_, noArg := noArgActions[word]
	return noArg || isDelayShorthand(word) || (strings.HasPrefix(word, "@") && word != "@")
}

// call converts the tokens of "(...)" or of an unquoted command.
func (t *tomlWriter) call(tokens []commandToken) any {
	name := tokens[0].value
	if len(tokens) == 1 {
		if _, ok := noArgActions[name]; ok {
			return map[string]any{name: []any{}}
		}
		if isActionWord(name) {
			return name
		}
	}
	args := tokens[1:]
	switch {
	case tokens[0].quoted || len(args) == 0:
		name, args = keysActionName, tokens
	case name == delayActionName || name == layerSwitchActionName || name == layerToggleActionName:
		return map[string]any{name: args[0].value}
	case name != keysActionName && name != sendKeysActionName:
		name, args = keysActionName, tokens
	}
	words := make([]any, len(args))
	for i, arg := range args {
		t.checkKey(arg.value, arg.span)
		words[i] = arg.value
	}
	return map[string]any{name: words}
}

func (t *tomlWriter) checkKey(word string, sp span) {
	name, err := unescapeKeyName(word)
	if err != nil {
		name = word
	}
	if _, ok := keys.LookupShiftedChord(name); ok {
		return
	}
	if _, ok := keys.LookupChord(name); !ok {
		t.unsupported(sp, fmt.Sprintf("modifier chord %q is not supported in TOML definitions and actions", word))
	}
}
