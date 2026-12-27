package parser

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/config/ast"
	"github.com/zakuro9715/DvorakZ/keys"
)

const tomlBindingTypes = "string, table, or array"

func (v *validator) resolve(doc ast.Document) config.Config {
	loaded := config.NewConfig("", config.NewLayer(nil, nil, nil, nil, nil), nil)
	v.layers = validLayerNames(doc)
	if doc.Src != nil || hasDefinition(doc) {
		v.source = v.parseSource(doc.Src)
	}

	if doc.Global != nil {
		if table := v.layerTable(doc.Global.Value, ast.GlobalSection, true, ast.LayerFields...); table != nil {
			loaded.Global = v.parseLayer(table, ast.GlobalSection, nil)
		}
	}

	for _, name := range slices.Sorted(maps.Keys(doc.Layers)) {
		entry := doc.Layers[name]
		path := ast.JoinPath("", name)
		if table := v.layerTable(entry.Value, path, true, ast.LayerFields...); table != nil {
			loaded.Layers[name] = v.parseLayer(table, path, loaded.Global.Actions)
		}
	}

	loaded.DefaultLayer = v.defaultLayer(doc.Startup, loaded.Layers, doc.App != nil)
	loaded.Apps = v.apps(doc.App, loaded.Layers)
	return loaded
}

func validLayerNames(doc ast.Document) map[string]bool {
	layers := make(map[string]bool, len(doc.Layers))
	for name, entry := range doc.Layers {
		if entry != nil && entry.Value != nil && entry.Value.Kind == ast.ValueTable {
			layers[name] = true
		}
	}
	return layers
}

func hasDefinition(doc ast.Document) bool {
	if doc.Global != nil && tableHasDefinition(doc.Global.Value) {
		return true
	}
	for _, entry := range doc.Layers {
		if entry != nil && tableHasDefinition(entry.Value) {
			return true
		}
	}
	return false
}

func tableHasDefinition(node *ast.ValueNode) bool {
	if node == nil || node.Kind != ast.ValueTable {
		return false
	}
	for field := range node.Entries {
		if field == ast.DefField || ast.IsShiftingDefinitionField(field) {
			return true
		}
	}
	return false
}

func (v *validator) layerTable(node *ast.ValueNode, path string, allowShiftingDef bool, allowed ...string) map[string]*ast.EntryNode {
	if node == nil || node.Kind != ast.ValueTable {
		sp := ast.Span{Source: v.rootSource, Offset: 0, Length: 1}
		if node != nil && node.Span.Valid() {
			sp = node.Span
		}
		v.addError(path, sp, path+" must be a "+node.SyntaxTerm("table", "block"))
		return nil
	}
	for _, field := range slices.Sorted(maps.Keys(node.Entries)) {
		if !slices.Contains(allowed, field) && (!allowShiftingDef || !ast.IsShiftingDefinitionField(field)) {
			v.addError(ast.JoinPath(path, field), node.Entries[field].KeySpan, fmt.Sprintf("unsupported %s field %q", path, field))
		}
	}
	return node.Entries
}

func (v *validator) sectionTable(entry *ast.EntryNode, path string) map[string]*ast.EntryNode {
	if entry == nil {
		return nil
	}
	if entry.Value.Kind != ast.ValueTable {
		v.addError(path, entry.Value.Span, path+" must be a "+entry.Value.SyntaxTerm("table", "block"))
		return nil
	}
	return entry.Value.Entries
}

func (v *validator) parseLayer(table map[string]*ast.EntryNode, path string, globalActions config.Actions) config.Layer {
	actions := v.parseActions(table[ast.ActionsField], path+".actions", globalActions)
	v.scope = config.NewActionScope(actions, globalActions)
	var definition config.Bindings
	defEntry := table[ast.DefField]
	if path != ast.GlobalSection || defEntry != nil {
		var defNode *ast.ValueNode
		if defEntry != nil {
			defNode = defEntry.Value
		}
		definition = v.layerDefinition(defNode, path+".def")
	}
	remaps := v.remaps(table[ast.RemapsField], path+".remaps")
	taps, tapPrefixes := v.taps(table[ast.TapsField], path+".taps")
	tapDances := v.tapDances(table[ast.TapDanceField], path+".tap-dance", tapPrefixes)
	layer := config.NewLayer(actions, definition, remaps, taps, tapDances)
	layer.ShiftedDefinitions = v.shiftedDefinitions(table, path)
	return layer
}

func (v *validator) shiftedDefinitions(table map[string]*ast.EntryNode, path string) config.ShiftedDefinitions {
	var shifted config.ShiftedDefinitions
	seen := make(map[keys.Chord]bool)
	for _, field := range slices.Sorted(maps.Keys(table)) {
		if !ast.IsShiftingDefinitionField(field) {
			continue
		}
		entry := table[field]
		entryPath := ast.JoinPath(path, field)
		cond, err := keys.ParseShift(field[4:])
		if err != nil {
			if errors.Is(err, keys.ErrDuplicateModifier) {
				v.addError(entryPath, entry.KeySpan, fmt.Sprintf("duplicate modifier in shifting definition key %q", field))
			} else {
				v.addError(entryPath, entry.KeySpan, fmt.Sprintf("unsupported shifting definition key %q", field))
			}
			continue
		}
		if !v.standalone && seen[cond] {
			v.addError(entryPath, entry.KeySpan, fmt.Sprintf("duplicate shifting definition key %q", field))
			continue
		}
		seen[cond] = true
		if bindings := v.layerDefinition(entry.Value, entryPath); bindings != nil {
			if shifted == nil {
				shifted = make(config.ShiftedDefinitions)
			}
			shifted[cond] = bindings
		}
	}
	return shifted
}

func (v *validator) defaultLayer(entry *ast.EntryNode, layers map[string]config.Layer, hasApps bool) string {
	if _, ok := layers[ast.DefaultName]; ok {
		return ast.DefaultName
	}
	if entry == nil {
		if len(layers) > 1 {
			v.addRequiredError(ast.DefaultName, ast.Span{Source: v.rootSource, Offset: 0, Length: 1}, "default is required when multiple layers are defined")
			return ""
		}
		if len(layers) == 1 && hasApps {
			v.addRequiredError(ast.DefaultName, ast.Span{Source: v.rootSource, Offset: 0, Length: 1}, "default is required when app is defined")
			return ""
		}
		for name := range layers {
			return name
		}
		return ""
	}
	name := entry.Value.Scalar
	if entry.Value.Kind != ast.ValueScalar || name == "" {
		v.addError(ast.DefaultName, entry.Value.ContentSpan(), "default must be a non-empty string layer name")
		return ""
	}
	if _, ok := layers[name]; !ok && !v.standalone {
		v.addError(ast.DefaultName, entry.Value.ContentSpan(), fmt.Sprintf("default references undefined layer %q", name))
		return ""
	}
	return name
}

func (v *validator) parseSource(srcEntry *ast.EntryNode) []keys.Key {
	if srcEntry == nil {
		v.addRequiredError(ast.SrcSection, ast.Span{Source: v.rootSource, Offset: 0, Length: 1}, "layer definition requires src")
		return nil
	}
	var tokens []ast.DefToken
	switch srcEntry.Value.Kind {
	case ast.ValueDefBlock:
		tokens = v.definitionTokens(srcEntry.Value, "src.def")
	case ast.ValueTable:
		table := v.layerTable(srcEntry.Value, ast.SrcSection, false, ast.DefField)
		defEntry, ok := table[ast.DefField]
		if !ok {
			v.addRequiredError("src.def", srcEntry.KeySpan, "src.def is required")
			return nil
		}
		tokens = v.definitionTokens(defEntry.Value, "src.def")
	case ast.ValueScalar, ast.ValueArray, ast.ValueCall, ast.ValueOther:
		v.addError(ast.SrcSection, srcEntry.Value.Span, "src must be a "+srcEntry.Value.SyntaxTerm("table", "definition block"))
		return nil
	}
	if tokens == nil {
		return nil
	}
	source := make([]keys.Key, len(tokens))
	seen := make(map[keys.Key]bool, len(tokens))
	valid := true
	for i, tok := range tokens {
		itemPath := ast.IndexPath("src.def", i)
		key, ok := keys.Lookup(tok.Value)
		switch {
		case !ok:
			v.addError(itemPath, tok.Span, fmt.Sprintf("unsupported source layer key %q", tok.Value))
			valid = false
		case seen[key]:
			v.addError(itemPath, tok.Span, fmt.Sprintf("duplicate source layer key %q", tok.Value))
			valid = false
		default:
			source[i] = key
			seen[key] = true
		}
	}
	if !valid {
		return nil
	}
	return source
}

func (v *validator) layerDefinition(node *ast.ValueNode, path string) config.Bindings {
	bindings := make(config.Bindings)
	if node == nil {
		for _, key := range v.source {
			bindings[key] = config.NewKeyBinding(key)
		}
		return bindings
	}
	if node.Kind == ast.ValueScalar && node.FromTOML {
		tokens := v.definitionTokens(node, path)
		if tokens == nil {
			return nil
		}
		aligned := v.checkDefinitionLength(path, node.Span, len(tokens))
		for i, tok := range tokens {
			if !tok.Escaped && tok.Value == "_" {
				continue
			}
			if binding, ok := v.parseTokenBinding(tok, ast.IndexPath(path, i), "layer", false, false); ok && aligned {
				bindings[v.source[i]] = binding
			}
		}
		return bindings
	}
	if node.Kind != ast.ValueDefBlock && node.Kind != ast.ValueArray {
		v.addError(path, node.Span, path+" must be a "+node.SyntaxTerm("string or array", "definition block"))
		return nil
	}
	if len(node.Items) == 0 {
		v.addError(path, node.Span, path+" must contain at least one key")
		return nil
	}
	aligned := v.checkDefinitionLength(path, node.Span, len(node.Items))
	for i, item := range node.Items {
		if binding, ok := v.defEntryBinding(item, ast.IndexPath(path, i)); ok && aligned {
			bindings[v.source[i]] = binding
		}
	}
	return bindings
}

func (v *validator) checkDefinitionLength(path string, sp ast.Span, count int) bool {
	aligned := v.source != nil && len(v.source) == count
	if v.source != nil && !aligned && !v.standalone {
		v.addError(path, sp, fmt.Sprintf("source and layer definitions have different lengths: %d and %d", len(v.source), count))
	}
	return aligned
}

func (v *validator) defEntryBinding(item *ast.ValueNode, itemPath string) (config.Binding, bool) {
	if binding, ok, matched := v.parseCompositeAction(item, itemPath, itemPath); matched {
		return binding, ok
	}
	if item.Kind != ast.ValueScalar {
		v.addError(itemPath, item.Span, itemPath+" must be a "+item.SyntaxTerm(tomlBindingTypes, "key, action, or multi-action"))
		return config.Binding{}, false
	}
	if item.Escaped {
		return v.parseTokenBinding(ast.DefToken{Value: item.Scalar, Escaped: true, Span: item.Span}, itemPath, "layer", false, false)
	}
	if !item.Quoted && item.Scalar == "_" {
		return config.Binding{}, false
	}
	if item.Quoted && !item.FromTOML {
		if item.Scalar == "_" {
			return config.Binding{}, false
		}
		return v.parseTokenBinding(ast.DefToken{Value: item.Scalar, Span: item.ContentSpan()}, itemPath, "layer", true, false)
	}
	if item.FromTOML && (item.Scalar == "{" || item.Scalar == "}") {
		return v.parseTokenBinding(ast.DefToken{Value: item.Scalar, Span: item.Span}, itemPath, "layer", false, false)
	}
	tok, ok := v.literalToken(item.Scalar, item.Span, itemPath)
	if !ok || (!tok.Escaped && tok.Value == "_") {
		return config.Binding{}, false
	}
	return v.parseTokenBinding(tok, itemPath, "layer", !item.FromTOML, item.FromTOML)
}

func (v *validator) remaps(entry *ast.EntryNode, path string) config.Remaps {
	bindings := make(config.Remaps)
	table := v.sectionTable(entry, path)
	if table == nil {
		return bindings
	}

	seen := make(map[keys.Chord]bool, len(table))
	for _, name := range slices.Sorted(maps.Keys(table)) {
		item := table[name]
		itemPath := ast.JoinPath(path, name)
		chord, ok := v.remapSource(item, itemPath)
		if !ok {
			continue
		}
		if !v.standalone && seen[chord] {
			v.addError(itemPath, item.KeySpan, fmt.Sprintf("duplicate remap source key %q", name))
			continue
		}
		seen[chord] = true
		if binding, ok := v.parseTargetBinding(item.Value, itemPath, name, "invalid remap destination"); ok {
			bindings[chord] = binding
		}
	}
	return bindings
}

func (v *validator) remapSource(item *ast.EntryNode, path string) (keys.Chord, bool) {
	tok := ast.DefToken{Value: item.Key, Span: item.KeySpan}
	switch {
	case item.Value.FromTOML:
		name, err := ast.UnescapeRemapKey(item.Key)
		if err != nil {
			v.addError(path, item.KeySpan, err.Error())
			return keys.Chord{}, false
		}
		tok.Value, tok.Escaped = name, name != item.Key
	case !item.KeyQuoted:
		var ok bool
		if tok, ok = v.literalToken(item.Key, item.KeySpan, path); !ok {
			return keys.Chord{}, false
		}
	}
	return v.parseChordToken(tok, path, "remap source", true)
}

func (v *validator) parseCompositeAction(node *ast.ValueNode, path, name string) (config.Binding, bool, bool) {
	switch node.Kind {
	case ast.ValueTable:
		act, ok := v.parseActionTableNode(node, path, name)
		return config.NewInlineActionBinding(act), ok, true
	case ast.ValueCall:
		if step, ok := singleTokenStep(node); ok {
			return v.parseSingleStepBinding(step, path, name)
		}
		act, ok := v.parseCallAction(node, path, name)
		return config.NewInlineActionBinding(act), ok, true
	case ast.ValueArray:
		act, ok := v.resolveInlineMultiAction(node, path, name)
		return config.NewInlineActionBinding(act), ok, true
	case ast.ValueScalar, ast.ValueDefBlock, ast.ValueOther:
	}
	return config.Binding{}, false, false
}

func (v *validator) parseSingleStepBinding(node *ast.ValueNode, path, name string) (config.Binding, bool, bool) {
	step, ok, matched := v.parseActionStep(node, path, name)
	if !ok || step.ref == "" {
		return config.NewInlineActionBinding(step.action), ok, matched
	}
	if _, found := v.scope.Lookup(step.ref); !found && !v.standalone {
		v.addError(path, step.refSpan, fmt.Sprintf("undefined action %q", step.ref))
		return config.Binding{}, false, true
	}
	return config.NewActionBinding(step.ref), true, true
}

func (v *validator) parseTargetBinding(node *ast.ValueNode, path, name, errPrefix string) (config.Binding, bool) {
	if binding, ok, matched := v.parseCompositeAction(node, path, name); matched {
		return binding, ok
	}
	if node.Kind != ast.ValueScalar {
		v.addError(path, node.Span, fmt.Sprintf("%s: expected %s, got %s", errPrefix, node.SyntaxTerm(tomlBindingTypes, "key, action, or multi-action"), node.DescribeType()))
		return config.Binding{}, false
	}
	if act, matched, ok := v.parseCommandAction(node, path); matched {
		return config.NewInlineActionBinding(act), ok
	}
	if !node.Quoted && len(node.CmdTokens) > 1 {
		act, _, ok := v.parseStringAction(node.Scalar, node.Span, path, false, node.FromTOML)
		return config.NewInlineActionBinding(act), ok
	}
	if node.Quoted && !node.FromTOML {
		tok := ast.DefToken{Value: node.Scalar, Span: node.ContentSpan()}
		return v.parseTokenBinding(tok, path, "remap destination", true, false)
	}
	var keyName string
	var err error
	if node.FromTOML {
		keyName, err = ast.UnescapeRemapKey(node.Scalar)
	} else {
		keyName, err = ast.UnescapeKeyName(node.Scalar)
	}
	if err != nil {
		v.addError(path, node.ContentSpan(), err.Error())
		return config.Binding{}, false
	}
	tok := ast.DefToken{Value: keyName, Escaped: keyName != node.Scalar, Span: node.ContentSpan()}
	return v.parseTokenBinding(tok, path, "remap destination", true, node.FromTOML)
}

func (v *validator) parseTokenBinding(tok ast.DefToken, path, context string, allowChord, allowMultiKey bool) (config.Binding, bool) {
	if tok.Escaped {
		chord, ok := v.parseChordToken(tok, path, context, allowChord)
		return config.NewChordBinding(chord), ok
	}
	if name, isRef := strings.CutPrefix(tok.Value, "@"); isRef && tok.Value != "@" {
		if _, ok := v.scope.Lookup(name); name == "" || (!ok && !v.standalone) {
			v.addError(path, tok.Span, fmt.Sprintf("undefined action %q", name))
			return config.Binding{}, false
		}
		return config.NewActionBinding(name), true
	}
	if act, matched, ok := v.parseStringAction(tok.Value, tok.Span, path, false, allowMultiKey); matched {
		return config.NewInlineActionBinding(act), ok
	}
	chord, ok := v.parseChordToken(tok, path, context, allowChord)
	return config.NewChordBinding(chord), ok
}

func (v *validator) parseChordToken(tok ast.DefToken, path, context string, allowChord bool) (keys.Chord, bool) {
	label := strings.TrimSpace(context + " key")
	if tok.Escaped || !allowChord {
		if chord, ok := keys.LookupShiftedChord(tok.Value); ok {
			return chord, true
		}
		chord, ok := keys.LookupChord(tok.Value)
		if !ok {
			v.addError(path, tok.Span, fmt.Sprintf("unsupported %s %q", label, tok.Value))
			return keys.Chord{}, false
		}
		return chord, true
	}
	chord, err := keys.ParseChord(tok.Value)
	if err != nil {
		switch {
		case errors.Is(err, keys.ErrDuplicateModifier):
			v.addError(path, tok.Span, fmt.Sprintf("duplicate modifier in %s %q", label, tok.Value))
		case errors.Is(err, keys.ErrSelfModifyingChord):
			v.addError(path, tok.Span, fmt.Sprintf("%s %q cannot modify itself", label, tok.Value))
		default:
			v.addError(path, tok.Span, fmt.Sprintf("unsupported %s %q", label, tok.Value))
		}
		return keys.Chord{}, false
	}
	return chord, true
}
