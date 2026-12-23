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

const (
	metaSection   = "meta"
	srcSection    = "src"
	globalSection = "global"
	defaultField  = "default"
	defField      = "def"
	actionsField  = "actions"
	remapsField   = "remaps"
	tapsField     = "taps"
)

var layerFields = []string{defField, actionsField, remapsField, tapsField, tapDanceLabel}

func (p *validator) resolve(raw map[string]any) config.Config {
	loaded := config.NewConfig("", config.NewLayer(nil, nil, nil, nil, nil), nil)
	p.layers = layerNames(raw)
	if raw[srcSection] != nil || hasDefinition(raw) {
		p.source = p.parseSource(raw)
	}

	if value, ok := raw[globalSection]; ok {
		if table := p.table(value, globalSection, true, layerFields...); table != nil {
			p.currentSection = globalSection
			loaded.Global = p.parseLayer(table, globalSection, nil)
		}
	}

	for _, name := range slices.Sorted(maps.Keys(raw)) {
		if isReservedSection(name) {
			continue
		}
		path := joinPath("", name)
		if table := p.table(raw[name], path, true, layerFields...); table != nil {
			p.currentSection = name
			loaded.Layers[name] = p.parseLayer(table, path, loaded.Global.Actions)
		}
	}

	loaded.DefaultLayer = p.defaultLayer(raw[metaSection], loaded.Layers)
	return loaded
}

func (p *validator) parseLayer(table map[string]any, path string, globalActions config.Actions) config.Layer {
	actions := p.parseActions(table[actionsField], path+".actions", globalActions)
	p.scope = config.NewActionScope(actions, globalActions)
	var definition config.Bindings
	if path != globalSection || table[defField] != nil {
		definition = p.layerDefinition(table[defField], path+".def")
	}
	remaps := p.remaps(table[remapsField], path+".remaps")
	taps, tapPrefixes := p.taps(table[tapsField], path+".taps")
	tapDances := p.tapDances(table[tapDanceLabel], path+".tap-dance", tapPrefixes)
	layer := config.NewLayer(actions, definition, remaps, taps, tapDances)
	layer.ShiftedDefinitions = p.shiftedDefinitions(table, path)
	return layer
}

func isShiftingDefinitionField(name string) bool {
	return strings.HasPrefix(name, "def-") || strings.HasPrefix(name, "def:")
}

func (p *validator) shiftedDefinitions(table map[string]any, path string) config.ShiftedDefinitions {
	var shifted config.ShiftedDefinitions
	seen := make(map[keys.Chord]bool)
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
		if seen[cond] {
			p.reportf(entry, "duplicate shifting definition key %q", field)
			continue
		}
		seen[cond] = true
		if bindings := p.layerDefinition(table[field], entry); bindings != nil {
			if shifted == nil {
				shifted = make(config.ShiftedDefinitions)
			}
			shifted[cond] = bindings
		}
	}
	return shifted
}

func isReservedSection(name string) bool {
	return name == globalSection || name == metaSection || name == srcSection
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
			if (field == defField && table[field] != nil) || isShiftingDefinitionField(field) {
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
		meta = p.table(value, metaSection, false, defaultField)
		if meta == nil {
			return ""
		}
	}
	rawName, exists := meta[defaultField]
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
	return p.validateDefaultLayerValue(rawName)
}

func (p *validator) validateDefaultLayerValue(rawName any) string {
	name, _ := rawName.(string)
	if name == "" {
		p.reportContentf("meta.default", "[meta].default must be a non-empty string layer name")
		return ""
	}
	if !p.layers[name] {
		if p.inactive && p.hasSkippedInclude {
			return name
		}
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

func (p *validator) sectionTable(value any, path, section string) map[string]any {
	if value == nil {
		return nil
	}
	table, ok := value.(map[string]any)
	if !ok {
		p.reportValuef(path, "[%s].%s must be a TOML table", strings.TrimSuffix(path, "."+section), section)
		return nil
	}
	return table
}

func (p *validator) parseSource(raw map[string]any) []keys.Key {
	if raw[srcSection] == nil {
		p.reportf(srcSection, "layer definition requires [src]")
		return nil
	}
	table := p.table(raw[srcSection], srcSection, false, defField)
	if table == nil {
		return nil
	}
	return p.parseSourceDef(table[defField])
}

func (p *validator) parseSourceDef(value any) []keys.Key {
	tokens := p.tokens(value, "src.def")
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

func (p *validator) layerDefinition(value any, path string) config.Bindings {
	bindings := make(config.Bindings)
	switch value := value.(type) {
	case nil:
		for _, key := range p.source {
			bindings[key] = config.NewKeyBinding(key)
		}
		return bindings
	case string:
		tokens := p.stringDefinitionTokens(value, path)
		if tokens == nil {
			return nil
		}
		aligned := p.checkDefinitionLength(path, len(tokens))
		for i, token := range tokens {
			if !token.escaped && token.value == "_" {
				continue
			}
			if binding, ok := p.parseTokenBinding(token, indexPath(path, i), "layer", false); ok && aligned {
				bindings[p.source[i]] = binding
			}
		}
		return bindings
	case []any:
		if len(value) == 0 {
			p.reportValuef(path, "%s must contain at least one key", path)
			return nil
		}
		aligned := p.checkDefinitionLength(path, len(value))
		for i, entry := range value {
			if binding, ok := p.defEntryBinding(entry, indexPath(path, i)); ok && aligned {
				bindings[p.source[i]] = binding
			}
		}
		return bindings
	default:
		p.reportValuef(path, "%s must be a string or array", path)
		return nil
	}
}

func (p *validator) checkDefinitionLength(path string, count int) bool {
	if p.inactive {
		return false
	}
	aligned := p.source != nil && len(p.source) == count
	if p.source != nil && !aligned {
		p.reportValuef(path, "source and layer definitions have different lengths: %d and %d", len(p.source), count)
	}
	return aligned
}

func (p *validator) defEntryBinding(raw any, itemPath string) (config.Binding, bool) {
	if binding, ok, matched := p.parseCompositeAction(raw, itemPath, itemPath); matched {
		return binding, ok
	}
	entry, ok := raw.(string)
	if !ok {
		p.reportf(itemPath, "%s must be a string, table, or array", itemPath)
		return config.Binding{}, false
	}
	if entry == "{" || entry == "}" {
		return p.parseTokenBinding(definitionToken{value: entry}, itemPath, "layer", false)
	}
	token, ok := p.literal(entry, itemPath)
	if !ok || (!token.escaped && token.value == "_") {
		return config.Binding{}, false
	}
	return p.parseTokenBinding(token, itemPath, "layer", false)
}

func unescapeRemapKey(name string) (string, error) {
	if name != "" && strings.IndexAny(name, "{}") == len(name)-1 &&
		(len(name) == 1 || strings.ContainsRune("-+", rune(name[len(name)-2]))) {
		return name, nil
	}
	return unescapeKeyName(name)
}

func (p *validator) remaps(value any, path string) config.Remaps {
	bindings := make(config.Remaps)
	table := p.sectionTable(value, path, "remaps")
	if table == nil {
		return bindings
	}

	seen := make(map[keys.Chord]bool)
	for _, name := range slices.Sorted(maps.Keys(table)) {
		entry := joinPath(path, name)
		keyName, err := unescapeRemapKey(name)
		if err != nil {
			p.reportf(entry, "%v", err)
			continue
		}
		chord, ok := p.parseChordToken(definitionToken{value: keyName, escaped: keyName != name}, entry, "remap source", true, false)
		if !ok {
			continue
		}
		if seen[chord] {
			p.reportf(entry, "duplicate remap source key %q", name)
			continue
		}
		seen[chord] = true
		if binding, ok := p.parseTargetBinding(table[name], entry, name, "invalid remap destination"); ok {
			bindings[chord] = binding
		}
	}
	return bindings
}

func (p *validator) parseCompositeAction(raw any, path, name string) (config.Binding, bool, bool) {
	switch dest := raw.(type) {
	case map[string]any:
		act, ok := p.parseActionTable(dest, path, name)
		return config.NewInlineActionBinding(act), ok, true
	case []any:
		act, ok := p.resolveInlineMultiAction(dest, path, name)
		return config.NewInlineActionBinding(act), ok, true
	default:
		return config.Binding{}, false, false
	}
}

func (p *validator) parseTargetBinding(raw any, path, name, errPrefix string) (config.Binding, bool) {
	if binding, ok, matched := p.parseCompositeAction(raw, path, name); matched {
		return binding, ok
	}
	dest, ok := raw.(string)
	if !ok {
		p.reportValuef(path, "%s: expected string, table, or array, got %s", errPrefix, tomlValueType(raw))
		return config.Binding{}, false
	}
	keyName, err := unescapeRemapKey(dest)
	if err != nil {
		p.reportContentf(path, "%v", err)
		return config.Binding{}, false
	}
	return p.parseTokenBinding(definitionToken{value: keyName, escaped: keyName != dest}, path, "remap destination", true)
}

func (p *validator) parseTokenBinding(token definitionToken, path, context string, allowChord bool) (config.Binding, bool) {
	if token.escaped {
		chord, ok := p.parseChordToken(token, path, context, allowChord, true)
		return config.NewChordBinding(chord), ok
	}
	if name, reference := strings.CutPrefix(token.value, "@"); reference && token.value != "@" {
		if !p.hasAction(name) {
			p.reportContentf(path, "undefined action %q", name)
			return config.Binding{}, false
		}
		return config.NewActionBinding(name), true
	}
	if act, matched, ok := p.parseStringAction(token.value, path, false); matched {
		return config.NewInlineActionBinding(act), ok
	}
	chord, ok := p.parseChordToken(token, path, context, allowChord, true)
	return config.NewChordBinding(chord), ok
}

func (p *validator) hasAction(name string) bool {
	if _, ok := p.scope.Lookup(name); ok {
		return true
	}
	if !p.inactive {
		return false
	}
	if p.hasSkippedInclude {
		return true
	}
	return p.allActions[p.currentSection][name] > 0 || p.allActions[globalSection][name] > 0
}

func (p *validator) hasMultipleActionDefs(name string) bool {
	return p.allActions[p.currentSection][name] > 1
}

func (p *validator) parseChordToken(token definitionToken, path, context string, allowChord, content bool) (keys.Chord, bool) {
	report := p.reportf
	if content {
		report = p.reportContentf
	}
	if token.escaped || !allowChord {
		if chord, ok := keys.LookupShiftedChord(token.value); ok {
			return chord, true
		}
		chord, ok := keys.LookupChord(token.value)
		if !ok {
			report(path, "unsupported %s key %q", context, token.value)
			return keys.Chord{}, false
		}
		return chord, true
	}
	chord, err := keys.ParseChord(token.value)
	if err != nil {
		switch {
		case errors.Is(err, keys.ErrDuplicateModifier):
			report(path, "duplicate modifier in %s key %q", context, token.value)
		case errors.Is(err, keys.ErrSelfModifyingChord):
			report(path, "%s key %q cannot modify itself", context, token.value)
		default:
			report(path, "unsupported %s key %q", context, token.value)
		}
		return keys.Chord{}, false
	}
	return chord, true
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

func indexPath(path string, index int) string {
	return fmt.Sprintf("%s[%d]", path, index)
}
