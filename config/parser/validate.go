package parser

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/keys"
)

const (
	metaSection    = "meta"
	srcSection     = "src"
	globalSection  = "global"
	includeSection = "include"
	defField       = "def"
	actionsField   = "actions"
	remapsField    = "remaps"
	tapsField      = "taps"
	layerKeyword   = "layer"

	tomlBindingTypes = "string, table, or array"
)

var layerFields = []string{defField, actionsField, remapsField, tapsField, tapDanceLabel}

func (v *validator) resolve(doc document) config.Config {
	loaded := config.NewConfig("", config.NewLayer(nil, nil, nil, nil, nil), nil)
	v.layers = validLayerNames(doc)
	if doc.src != nil || hasDefinition(doc) {
		v.source = v.parseSource(doc.src)
	}

	if doc.global != nil {
		if table := v.layerTable(doc.global.value, globalSection, true, layerFields...); table != nil {
			loaded.Global = v.parseLayer(table, globalSection, nil)
		}
	}

	for _, name := range slices.Sorted(maps.Keys(doc.layers)) {
		entry := doc.layers[name]
		path := joinPath("", name)
		if table := v.layerTable(entry.value, path, true, layerFields...); table != nil {
			loaded.Layers[name] = v.parseLayer(table, path, loaded.Global.Actions)
		}
	}

	loaded.DefaultLayer = v.defaultLayer(doc.meta, loaded.Layers)
	return loaded
}

func validLayerNames(doc document) map[string]bool {
	layers := make(map[string]bool, len(doc.layers))
	for name, entry := range doc.layers {
		if entry != nil && entry.value != nil && entry.value.kind == valueTable {
			layers[name] = true
		}
	}
	return layers
}

func hasDefinition(doc document) bool {
	if doc.global != nil && tableHasDefinition(doc.global.value) {
		return true
	}
	for _, entry := range doc.layers {
		if entry != nil && tableHasDefinition(entry.value) {
			return true
		}
	}
	return false
}

func tableHasDefinition(node *valueNode) bool {
	if node == nil || node.kind != valueTable {
		return false
	}
	for field := range node.entries {
		if field == defField || isShiftingDefinitionField(field) {
			return true
		}
	}
	return false
}

func isShiftingDefinitionField(name string) bool {
	return strings.HasPrefix(name, "def-") || strings.HasPrefix(name, "def:")
}

func (v *validator) layerTable(node *valueNode, path string, allowShiftingDef bool, allowed ...string) map[string]*entryNode {
	if node == nil || node.kind != valueTable {
		sp := span{source: v.rootSource, offset: 0, length: 1}
		if node != nil && node.span.valid() {
			sp = node.span
		}
		v.addError(path, sp, path+" must be a "+node.syntaxTerm("table", "block"))
		return nil
	}
	for _, field := range slices.Sorted(maps.Keys(node.entries)) {
		if !slices.Contains(allowed, field) && (!allowShiftingDef || !isShiftingDefinitionField(field)) {
			v.addError(joinPath(path, field), node.entries[field].keySpan, fmt.Sprintf("unsupported %s field %q", path, field))
		}
	}
	return node.entries
}

func (v *validator) sectionTable(entry *entryNode, path string) map[string]*entryNode {
	if entry == nil {
		return nil
	}
	if entry.value.kind != valueTable {
		v.addError(path, entry.value.span, path+" must be a "+entry.value.syntaxTerm("table", "block"))
		return nil
	}
	return entry.value.entries
}

func (v *validator) parseLayer(table map[string]*entryNode, path string, globalActions config.Actions) config.Layer {
	actions := v.parseActions(table[actionsField], path+".actions", globalActions)
	v.scope = config.NewActionScope(actions, globalActions)
	var definition config.Bindings
	defEntry := table[defField]
	if path != globalSection || defEntry != nil {
		var defNode *valueNode
		if defEntry != nil {
			defNode = defEntry.value
		}
		definition = v.layerDefinition(defNode, path+".def")
	}
	remaps := v.remaps(table[remapsField], path+".remaps")
	taps, tapPrefixes := v.taps(table[tapsField], path+".taps")
	tapDances := v.tapDances(table["tap-dance"], path+".tap-dance", tapPrefixes)
	layer := config.NewLayer(actions, definition, remaps, taps, tapDances)
	layer.ShiftedDefinitions = v.shiftedDefinitions(table, path)
	return layer
}

func (v *validator) shiftedDefinitions(table map[string]*entryNode, path string) config.ShiftedDefinitions {
	var shifted config.ShiftedDefinitions
	seen := make(map[keys.Chord]bool)
	for _, field := range slices.Sorted(maps.Keys(table)) {
		if !isShiftingDefinitionField(field) {
			continue
		}
		entry := table[field]
		entryPath := joinPath(path, field)
		cond, err := keys.ParseShift(field[4:])
		if err != nil {
			if errors.Is(err, keys.ErrDuplicateModifier) {
				v.addError(entryPath, entry.keySpan, fmt.Sprintf("duplicate modifier in shifting definition key %q", field))
			} else {
				v.addError(entryPath, entry.keySpan, fmt.Sprintf("unsupported shifting definition key %q", field))
			}
			continue
		}
		if seen[cond] {
			v.addError(entryPath, entry.keySpan, fmt.Sprintf("duplicate shifting definition key %q", field))
			continue
		}
		seen[cond] = true
		if bindings := v.layerDefinition(entry.value, entryPath); bindings != nil {
			if shifted == nil {
				shifted = make(config.ShiftedDefinitions)
			}
			shifted[cond] = bindings
		}
	}
	return shifted
}

func (v *validator) defaultLayer(metaEntry *entryNode, layers map[string]config.Layer) string {
	var meta map[string]*entryNode
	if metaEntry != nil {
		meta = v.layerTable(metaEntry.value, metaSection, false, "default")
		if meta == nil {
			return ""
		}
	}
	defEntry, exists := meta["default"]
	if !exists {
		if len(layers) > 1 {
			sp := span{source: v.rootSource, offset: 0, length: 1}
			if metaEntry != nil {
				sp = metaEntry.keySpan
			}
			v.addError("meta.default", sp, "meta.default is required when multiple layers are defined")
			return ""
		}
		for name := range layers {
			return name
		}
		return ""
	}
	if defEntry.value.kind != valueScalar || defEntry.value.scalar == "" {
		v.addError("meta.default", defEntry.value.contentSpan(), "meta.default must be a non-empty string layer name")
		return ""
	}
	name := defEntry.value.scalar
	if _, ok := layers[name]; !ok {
		v.addError("meta.default", defEntry.value.contentSpan(), fmt.Sprintf("meta.default references undefined layer %q", name))
		return ""
	}
	return name
}

func (v *validator) parseSource(srcEntry *entryNode) []keys.Key {
	if srcEntry == nil {
		v.addError(srcSection, span{source: v.rootSource, offset: 0, length: 1}, "layer definition requires src")
		return nil
	}
	var tokens []defToken
	switch srcEntry.value.kind {
	case valueDefBlock:
		tokens = v.definitionTokens(srcEntry.value, "src.def")
	case valueTable:
		table := v.layerTable(srcEntry.value, srcSection, false, defField)
		defEntry, ok := table[defField]
		if !ok {
			v.addError("src.def", srcEntry.keySpan, "src.def is required")
			return nil
		}
		tokens = v.definitionTokens(defEntry.value, "src.def")
	case valueScalar, valueArray, valueCall, valueOther:
		v.addError(srcSection, srcEntry.value.span, "src must be a "+srcEntry.value.syntaxTerm("table", "definition block"))
		return nil
	}
	if tokens == nil {
		return nil
	}
	source := make([]keys.Key, len(tokens))
	seen := make(map[keys.Key]bool, len(tokens))
	valid := true
	for i, tok := range tokens {
		itemPath := indexPath("src.def", i)
		key, ok := keys.Lookup(tok.value)
		switch {
		case !ok:
			v.addError(itemPath, tok.span, fmt.Sprintf("unsupported source layer key %q", tok.value))
			valid = false
		case seen[key]:
			v.addError(itemPath, tok.span, fmt.Sprintf("duplicate source layer key %q", tok.value))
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

func (v *validator) layerDefinition(node *valueNode, path string) config.Bindings {
	bindings := make(config.Bindings)
	if node == nil {
		for _, key := range v.source {
			bindings[key] = config.NewKeyBinding(key)
		}
		return bindings
	}
	if node.kind == valueScalar && node.fromTOML {
		tokens := v.definitionTokens(node, path)
		if tokens == nil {
			return nil
		}
		aligned := v.checkDefinitionLength(path, node.span, len(tokens))
		for i, tok := range tokens {
			if !tok.escaped && tok.value == "_" {
				continue
			}
			if binding, ok := v.parseTokenBinding(tok, indexPath(path, i), "layer", false, false); ok && aligned {
				bindings[v.source[i]] = binding
			}
		}
		return bindings
	}
	if node.kind != valueDefBlock && node.kind != valueArray {
		v.addError(path, node.span, path+" must be a "+node.syntaxTerm("string or array", "definition block"))
		return nil
	}
	if len(node.items) == 0 {
		v.addError(path, node.span, path+" must contain at least one key")
		return nil
	}
	aligned := v.checkDefinitionLength(path, node.span, len(node.items))
	for i, item := range node.items {
		if binding, ok := v.defEntryBinding(item, indexPath(path, i)); ok && aligned {
			bindings[v.source[i]] = binding
		}
	}
	return bindings
}

func (v *validator) checkDefinitionLength(path string, sp span, count int) bool {
	aligned := v.source != nil && len(v.source) == count
	if v.source != nil && !aligned {
		v.addError(path, sp, fmt.Sprintf("source and layer definitions have different lengths: %d and %d", len(v.source), count))
	}
	return aligned
}

func (v *validator) defEntryBinding(item *valueNode, itemPath string) (config.Binding, bool) {
	if binding, ok, matched := v.parseCompositeAction(item, itemPath, itemPath); matched {
		return binding, ok
	}
	if item.kind != valueScalar {
		v.addError(itemPath, item.span, itemPath+" must be a "+item.syntaxTerm(tomlBindingTypes, "key, action, or multi-action"))
		return config.Binding{}, false
	}
	if item.escaped {
		return v.parseTokenBinding(defToken{value: item.scalar, escaped: true, span: item.span}, itemPath, "layer", false, false)
	}
	if !item.quoted && item.scalar == "_" {
		return config.Binding{}, false
	}
	if item.quoted && !item.fromTOML {
		if item.scalar == "_" {
			return config.Binding{}, false
		}
		return v.parseTokenBinding(defToken{value: item.scalar, span: item.contentSpan()}, itemPath, "layer", true, false)
	}
	if item.fromTOML && (item.scalar == "{" || item.scalar == "}") {
		return v.parseTokenBinding(defToken{value: item.scalar, span: item.span}, itemPath, "layer", false, false)
	}
	tok, ok := v.literalToken(item.scalar, item.span, itemPath)
	if !ok || (!tok.escaped && tok.value == "_") {
		return config.Binding{}, false
	}
	return v.parseTokenBinding(tok, itemPath, "layer", !item.fromTOML, item.fromTOML)
}

func (v *validator) remaps(entry *entryNode, path string) config.Remaps {
	bindings := make(config.Remaps)
	table := v.sectionTable(entry, path)
	if table == nil {
		return bindings
	}

	seen := make(map[keys.Chord]bool, len(table))
	for _, name := range slices.Sorted(maps.Keys(table)) {
		item := table[name]
		itemPath := joinPath(path, name)
		chord, ok := v.remapSource(item, itemPath)
		if !ok {
			continue
		}
		if seen[chord] {
			v.addError(itemPath, item.keySpan, fmt.Sprintf("duplicate remap source key %q", name))
			continue
		}
		seen[chord] = true
		if binding, ok := v.parseTargetBinding(item.value, itemPath, name, "invalid remap destination"); ok {
			bindings[chord] = binding
		}
	}
	return bindings
}

func (v *validator) remapSource(item *entryNode, path string) (keys.Chord, bool) {
	tok := defToken{value: item.key, span: item.keySpan}
	switch {
	case item.value.fromTOML:
		name, err := unescapeRemapKey(item.key)
		if err != nil {
			v.addError(path, item.keySpan, err.Error())
			return keys.Chord{}, false
		}
		tok.value, tok.escaped = name, name != item.key
	case !item.keyQuoted:
		var ok bool
		if tok, ok = v.literalToken(item.key, item.keySpan, path); !ok {
			return keys.Chord{}, false
		}
	}
	return v.parseChordToken(tok, path, "remap source", true)
}

func (v *validator) parseCompositeAction(node *valueNode, path, name string) (config.Binding, bool, bool) {
	switch node.kind {
	case valueTable:
		act, ok := v.parseActionTableNode(node, path, name)
		return config.NewInlineActionBinding(act), ok, true
	case valueCall:
		if step, ok := singleTokenStep(node); ok {
			return v.parseSingleStepBinding(step, path, name)
		}
		act, ok := v.parseCallAction(node, path, name)
		return config.NewInlineActionBinding(act), ok, true
	case valueArray:
		act, ok := v.resolveInlineMultiAction(node, path, name)
		return config.NewInlineActionBinding(act), ok, true
	case valueScalar, valueDefBlock, valueOther:
	}
	return config.Binding{}, false, false
}

func (v *validator) parseSingleStepBinding(node *valueNode, path, name string) (config.Binding, bool, bool) {
	step, ok, matched := v.parseActionStep(node, path, name)
	if !ok || step.ref == "" {
		return config.NewInlineActionBinding(step.action), ok, matched
	}
	if _, found := v.scope.Lookup(step.ref); !found {
		v.addError(path, step.refSpan, fmt.Sprintf("undefined action %q", step.ref))
		return config.Binding{}, false, true
	}
	return config.NewActionBinding(step.ref), true, true
}

func (v *validator) parseTargetBinding(node *valueNode, path, name, errPrefix string) (config.Binding, bool) {
	if binding, ok, matched := v.parseCompositeAction(node, path, name); matched {
		return binding, ok
	}
	if node.kind != valueScalar {
		v.addError(path, node.span, fmt.Sprintf("%s: expected %s, got %s", errPrefix, node.syntaxTerm(tomlBindingTypes, "key, action, or multi-action"), node.describeType()))
		return config.Binding{}, false
	}
	if act, matched, ok := v.parseCommandAction(node, path); matched {
		return config.NewInlineActionBinding(act), ok
	}
	if !node.quoted && len(node.cmdTokens) > 1 {
		act, _, ok := v.parseStringAction(node.scalar, node.span, path, false, node.fromTOML)
		return config.NewInlineActionBinding(act), ok
	}
	if node.quoted && !node.fromTOML {
		tok := defToken{value: node.scalar, span: node.contentSpan()}
		return v.parseTokenBinding(tok, path, "remap destination", true, false)
	}
	var keyName string
	var err error
	if node.fromTOML {
		keyName, err = unescapeRemapKey(node.scalar)
	} else {
		keyName, err = unescapeKeyName(node.scalar)
	}
	if err != nil {
		v.addError(path, node.contentSpan(), err.Error())
		return config.Binding{}, false
	}
	tok := defToken{value: keyName, escaped: keyName != node.scalar, span: node.contentSpan()}
	return v.parseTokenBinding(tok, path, "remap destination", true, node.fromTOML)
}

func (v *validator) parseTokenBinding(tok defToken, path, context string, allowChord, allowMultiKey bool) (config.Binding, bool) {
	if tok.escaped {
		chord, ok := v.parseChordToken(tok, path, context, allowChord)
		return config.NewChordBinding(chord), ok
	}
	if name, isRef := strings.CutPrefix(tok.value, "@"); isRef && tok.value != "@" {
		if _, ok := v.scope.Lookup(name); !ok || name == "" {
			v.addError(path, tok.span, fmt.Sprintf("undefined action %q", name))
			return config.Binding{}, false
		}
		return config.NewActionBinding(name), true
	}
	if act, matched, ok := v.parseStringAction(tok.value, tok.span, path, false, allowMultiKey); matched {
		return config.NewInlineActionBinding(act), ok
	}
	chord, ok := v.parseChordToken(tok, path, context, allowChord)
	return config.NewChordBinding(chord), ok
}

func (v *validator) parseChordToken(tok defToken, path, context string, allowChord bool) (keys.Chord, bool) {
	label := strings.TrimSpace(context + " key")
	if tok.escaped || !allowChord {
		if chord, ok := keys.LookupShiftedChord(tok.value); ok {
			return chord, true
		}
		chord, ok := keys.LookupChord(tok.value)
		if !ok {
			v.addError(path, tok.span, fmt.Sprintf("unsupported %s %q", label, tok.value))
			return keys.Chord{}, false
		}
		return chord, true
	}
	chord, err := keys.ParseChord(tok.value)
	if err != nil {
		switch {
		case errors.Is(err, keys.ErrDuplicateModifier):
			v.addError(path, tok.span, fmt.Sprintf("duplicate modifier in %s %q", label, tok.value))
		case errors.Is(err, keys.ErrSelfModifyingChord):
			v.addError(path, tok.span, fmt.Sprintf("%s %q cannot modify itself", label, tok.value))
		default:
			v.addError(path, tok.span, fmt.Sprintf("unsupported %s %q", label, tok.value))
		}
		return keys.Chord{}, false
	}
	return chord, true
}
