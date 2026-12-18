package parser

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/pelletier/go-toml/v2"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/keys"
)

func (p *validator) resolve(raw map[string]any) config.Config {
	loaded := config.NewConfig("", config.NewLayer(nil, nil, nil, nil, nil), nil)
	definedLayers := layerNames(raw)
	var source []keys.Key
	if raw["src"] != nil || hasDefinition(raw) {
		source = p.source(raw)
	}

	if value, ok := raw["global"]; ok {
		if table := p.table(value, "global", true, "def", "actions", "remaps", "taps", "tap-dance"); table != nil {
			loaded.Global = p.parseLayer(table, "global", source, definedLayers, nil)
		}
	}

	for _, name := range slices.Sorted(maps.Keys(raw)) {
		if isReservedSection(name) {
			continue
		}
		path := joinPath("", name)
		if table := p.table(raw[name], path, true, "def", "actions", "remaps", "taps", "tap-dance"); table != nil {
			loaded.Layers[name] = p.parseLayer(table, path, source, definedLayers, loaded.Global.Actions)
		}
	}

	loaded.DefaultLayer = p.defaultLayer(raw["meta"], loaded.Layers)
	return loaded
}

func (p *validator) parseLayer(
	table map[string]any,
	path string,
	source []keys.Key,
	definedLayers map[string]bool,
	globalActions config.Actions,
) config.Layer {
	actions := p.parseActions(table["actions"], path+".actions", definedLayers, globalActions)
	scope := config.NewActionScope(actions, globalActions)
	var definition config.Bindings
	if path != "global" || table["def"] != nil {
		definition = p.layerDefinition(table["def"], path+".def", scope, source, definedLayers)
	}
	remaps := p.remaps(table["remaps"], path+".remaps", scope, definedLayers)
	taps, tapPrefixes := p.taps(table["taps"], path+".taps", scope, definedLayers)
	tapDances := p.tapDances(table["tap-dance"], path+".tap-dance", scope, definedLayers, tapPrefixes)
	layer := config.NewLayer(actions, definition, remaps, taps, tapDances)
	layer.ShiftedDefinitions = p.shiftedDefinitions(table, path, scope, source, definedLayers)
	return layer
}

func isShiftingDefinitionField(name string) bool {
	return strings.HasPrefix(name, "def-") || strings.HasPrefix(name, "def:")
}

func (p *validator) shiftedDefinitions(
	table map[string]any,
	path string,
	scope config.ActionScope,
	source []keys.Key,
	layers map[string]bool,
) config.ShiftedDefinitions {
	var shifted config.ShiftedDefinitions
	var seen map[keys.Chord]bool
	for _, field := range slices.Sorted(maps.Keys(table)) {
		if !isShiftingDefinitionField(field) {
			continue
		}
		entry := joinPath(path, field)
		cond, err := keys.ParseShift(field[4:])
		if err != nil {
			if errors.Is(err, keys.ErrDuplicateModifier) {
				p.reportf(entry, "duplicate modifier in shifting definition key %q", field)
			} else {
				p.reportf(entry, "unsupported shifting definition key %q", field)
			}
			continue
		}
		if seen == nil {
			seen = make(map[keys.Chord]bool)
		}
		if seen[cond] {
			p.reportf(entry, "duplicate shifting definition key %q", field)
			continue
		}
		seen[cond] = true
		bindings := p.layerDefinition(table[field], entry, scope, source, layers)
		if bindings != nil {
			if shifted == nil {
				shifted = make(config.ShiftedDefinitions)
			}
			shifted[cond] = bindings
		}
	}
	return shifted
}

const (
	metaSection = "meta"
	srcSection  = "src"
)

func isReservedSection(name string) bool {
	switch name {
	case "global", metaSection, srcSection:
		return true
	default:
		return false
	}
}

func hasDefinition(raw map[string]any) bool {
	for name, value := range raw {
		if name == metaSection || name == srcSection {
			continue
		}
		table, ok := value.(map[string]any)
		if !ok {
			continue
		}
		for field := range table {
			if (field == "def" && table[field] != nil) || isShiftingDefinitionField(field) {
				return true
			}
		}
	}
	return false
}

func layerNames(raw map[string]any) map[string]bool {
	layers := make(map[string]bool)
	for name, value := range raw {
		if isReservedSection(name) {
			continue
		}
		if _, ok := value.(map[string]any); ok {
			layers[name] = true
		}
	}
	return layers
}

func (p *validator) defaultLayer(value any, layers map[string]config.Layer) string {
	var meta map[string]any
	if value != nil {
		meta = p.table(value, metaSection, false, "default")
		if meta == nil {
			return ""
		}
	}
	rawName, exists := meta["default"]
	if !exists {
		if len(layers) > 1 {
			p.reportf("meta.default", "[meta].default is required when multiple layers are defined")
			return ""
		}
		for name := range layers {
			return name
		}
		return ""
	}
	name, _ := rawName.(string)
	if name == "" {
		p.reportContentf("meta.default", "[meta].default must be a non-empty string layer name")
		return ""
	}
	if _, exists := layers[name]; !exists {
		p.reportContentf("meta.default", "[meta].default references undefined layer %q", name)
		return ""
	}
	return name
}

func (p *validator) table(value any, path string, allowShiftingDef bool, fields ...string) map[string]any {
	table, ok := value.(map[string]any)
	if !ok {
		p.reportValuef(path, "[%s] must be a TOML table", path)
		return nil
	}
	for _, field := range slices.Sorted(maps.Keys(table)) {
		if !slices.Contains(fields, field) && (!allowShiftingDef || !isShiftingDefinitionField(field)) {
			p.reportf(joinPath(path, field), "unsupported [%s] field %q", path, field)
		}
	}
	return table
}

func (p *validator) source(raw map[string]any) []keys.Key {
	if raw[srcSection] == nil {
		p.reportf(srcSection, "layer definition requires [src]")
		return nil
	}
	table := p.table(raw[srcSection], srcSection, false, "def")
	if table == nil {
		return nil
	}
	tokens := p.tokens(table["def"], "src.def")
	if tokens == nil {
		return nil
	}
	source := make([]keys.Key, len(tokens))
	seen := make(map[keys.Key]bool)
	valid := true
	for i, token := range tokens {
		path := indexPath("src.def", i)
		key, ok := keys.Lookup(token.value)
		switch {
		case !ok:
			p.reportf(path, "unsupported source layer key %q", token.value)
			valid = false
		case seen[key]:
			p.reportf(path, "duplicate source layer key %q", token.value)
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

func (p *validator) layerDefinition(
	value any,
	path string,
	scope config.ActionScope,
	source []keys.Key,
	layers map[string]bool,
) config.Bindings {
	bindings := make(config.Bindings)
	switch value := value.(type) {
	case nil:
		for _, key := range source {
			bindings[key] = config.NewKeyBinding(key)
		}
		return bindings
	case string:
		tokens := p.stringDefinitionTokens(value, path)
		if tokens == nil {
			return nil
		}
		aligned := p.checkDefinitionLength(path, source, len(tokens))
		for i, token := range tokens {
			if !token.escaped && token.value == "_" {
				continue
			}
			if binding, ok := p.stringTokenBinding(token, indexPath(path, i), "layer", scope, false); ok && aligned {
				bindings[source[i]] = binding
			}
		}
		return bindings
	case []any:
		if len(value) == 0 {
			p.reportValuef(path, "%s must contain at least one key", path)
			return nil
		}
		aligned := p.checkDefinitionLength(path, source, len(value))
		for i, entry := range value {
			if binding, ok := p.defEntryBinding(entry, indexPath(path, i), scope, layers); ok && aligned {
				bindings[source[i]] = binding
			}
		}
		return bindings
	default:
		p.reportValuef(path, "%s must be a string or array", path)
		return nil
	}
}

func (p *validator) checkDefinitionLength(path string, source []keys.Key, count int) bool {
	aligned := source != nil && len(source) == count
	if source != nil && !aligned {
		p.reportValuef(path, "source and layer definitions have different lengths: %d and %d", len(source), count)
	}
	return aligned
}

func (p *validator) defEntryBinding(
	raw any,
	itemPath string,
	scope config.ActionScope,
	layers map[string]bool,
) (config.Binding, bool) {
	switch entry := raw.(type) {
	case map[string]any:
		act, ok := p.parseActionTable(entry, itemPath, itemPath, layers)
		if !ok {
			return config.Binding{}, false
		}
		return config.NewInlineActionBinding(act), true
	case []any:
		act, ok := p.resolveInlineMultiAction(entry, itemPath, itemPath, layers, scope)
		if !ok {
			return config.Binding{}, false
		}
		return config.NewInlineActionBinding(act), true
	case string:
		token, ok := p.literal(entry, itemPath)
		if !ok {
			return config.Binding{}, false
		}
		if !token.escaped && token.value == "_" {
			return config.Binding{}, false
		}
		return p.stringTokenBinding(token, itemPath, "layer", scope, false)
	default:
		p.reportf(itemPath, "%s must be a string, table, or array", itemPath)
		return config.Binding{}, false
	}
}

func (p *validator) remaps(value any, path string, scope config.ActionScope, layers map[string]bool) config.Remaps {
	bindings := make(config.Remaps)
	if value == nil {
		return bindings
	}
	table, ok := value.(map[string]any)
	if !ok {
		p.reportValuef(path, "[%s].remaps must be a TOML table", strings.TrimSuffix(path, ".remaps"))
		return bindings
	}

	seen := make(map[keys.Chord]bool)
	for _, name := range slices.Sorted(maps.Keys(table)) {
		entry := joinPath(path, name)
		source, ok := p.literal(name, entry)
		if !ok {
			continue
		}
		chord, ok := p.parseRemapSource(source, entry)
		if !ok {
			continue
		}
		if seen[chord] {
			p.reportf(entry, "duplicate remap source key %q", name)
			continue
		}
		seen[chord] = true
		if binding, ok := p.remapDestination(table[name], entry, name, scope, layers); ok {
			bindings[chord] = binding
		}
	}
	return bindings
}

func (p *validator) remapDestination(
	raw any,
	entry, name string,
	scope config.ActionScope,
	layers map[string]bool,
) (config.Binding, bool) {
	switch dest := raw.(type) {
	case map[string]any:
		act, ok := p.parseActionTable(dest, entry, name, layers)
		if !ok {
			return config.Binding{}, false
		}
		return config.NewInlineActionBinding(act), true
	case []any:
		act, ok := p.resolveInlineMultiAction(dest, entry, name, layers, scope)
		if !ok {
			return config.Binding{}, false
		}
		return config.NewInlineActionBinding(act), true
	case string:
		return p.stringRemapBinding(dest, entry, scope)
	default:
		p.reportValuef(entry, "invalid remap destination: expected string, table, or array, got %s", tomlValueType(raw))
		return config.Binding{}, false
	}
}

func (p *validator) stringRemapBinding(destination, entry string, scope config.ActionScope) (config.Binding, bool) {
	keyName, err := unescapeKeyName(destination)
	if err != nil {
		p.reportContentf(entry, "%v", err)
		return config.Binding{}, false
	}
	token := definitionToken{value: keyName, escaped: keyName != destination}
	return p.stringTokenBinding(token, entry, "remap destination", scope, true)
}

func (p *validator) stringTokenBinding(
	token definitionToken,
	path, context string,
	scope config.ActionScope,
	allowChord bool,
) (config.Binding, bool) {
	if token.escaped || strings.HasPrefix(token.value, "@") {
		return p.binding(token, path, context, scope, allowChord)
	}
	if act, matched, ok := p.inlineStringAction(token.value, path); matched {
		if !ok {
			return config.Binding{}, false
		}
		return config.NewInlineActionBinding(act), true
	}
	return p.binding(token, path, context, scope, allowChord)
}

func (p *validator) inlineStringAction(value, path string) (config.Action, bool, bool) {
	if act, ok := lookupNoArgumentAction(value); ok {
		return act, true, true
	}
	if isDelayShorthand(value) {
		act, ok := p.parseDelayString(value, path)
		return act, true, ok
	}
	if strings.ContainsAny(value, " \t\r\n") && len(strings.Fields(value)) >= 2 {
		resolved, ok := p.parseActionKeys([]actionArg{{value: value, path: path}}, path, keysActionName, "key")
		if !ok {
			return config.Action{}, true, false
		}
		return config.NewKeysAction(resolved...), true, true
	}
	return config.Action{}, false, false
}

func (p *validator) parseRemapSource(source definitionToken, entry string) (keys.Chord, bool) {
	return p.parseChordToken(source, entry, "remap source", true, false)
}

func (p *validator) parseChordToken(token definitionToken, path, context string, allowChord, content bool) (keys.Chord, bool) {
	if token.escaped || !allowChord {
		chord, ok := keys.LookupChord(token.value)
		if !ok {
			p.reportScopedf(content, path, "unsupported %s key %q", context, token.value)
			return keys.Chord{}, false
		}
		return chord, true
	}
	chord, err := keys.ParseChord(token.value)
	if err != nil {
		switch {
		case errors.Is(err, keys.ErrDuplicateModifier):
			p.reportScopedf(content, path, "duplicate modifier in %s key %q", context, token.value)
		case errors.Is(err, keys.ErrSelfModifyingChord):
			p.reportScopedf(content, path, "%s key %q cannot modify itself", context, token.value)
		default:
			p.reportScopedf(content, path, "unsupported %s key %q", context, token.value)
		}
		return keys.Chord{}, false
	}
	return chord, true
}

func (p *validator) reportScopedf(content bool, path, format string, args ...any) {
	if content {
		p.reportContentf(path, format, args...)
		return
	}
	p.reportf(path, format, args...)
}

func tomlValueType(value any) string {
	switch value.(type) {
	case int64, float64:
		return "number"
	case bool:
		return "boolean"
	case time.Time, toml.LocalDateTime:
		return "date-time"
	case toml.LocalDate:
		return "date"
	case toml.LocalTime:
		return "time"
	default:
		return fmt.Sprintf("%T", value)
	}
}

func (p *validator) binding(token definitionToken, path, context string, scope config.ActionScope, allowChord bool) (config.Binding, bool) {
	if name, reference := strings.CutPrefix(token.value, "@"); reference && !token.escaped {
		_, ok := scope.Lookup(name)
		if !ok || name == "" {
			p.reportContentf(path, "undefined action %q", name)
			return config.Binding{}, false
		}
		return config.NewActionBinding(name), true
	}
	chord, ok := p.parseChordToken(token, path, context, allowChord, true)
	if !ok {
		return config.Binding{}, false
	}
	return config.NewChordBinding(chord), true
}

func indexPath(path string, index int) string {
	return fmt.Sprintf("%s[%d]", path, index)
}
