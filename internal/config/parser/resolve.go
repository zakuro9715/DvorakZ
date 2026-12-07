package parser

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/pelletier/go-toml/v2"

	"github.com/zakuro9715/DvorakZ/internal/config"
	"github.com/zakuro9715/DvorakZ/internal/keys"
)

func (p *validator) resolve(raw map[string]any) config.Config {
	loaded := config.Config{Layers: make(map[string]config.Layer)}
	definedLayers := layerNames(raw)
	var source []keys.Key
	if raw["src"] != nil || hasDefinition(raw) {
		source = p.source(raw)
	}

	if value, ok := raw["global"]; ok {
		if table := p.table(value, "global", "def", "actions", "remaps"); table != nil {
			loaded.Global = p.parseLayer(table, "global", source, definedLayers, nil)
		}
	}

	for _, name := range slices.Sorted(maps.Keys(raw)) {
		if isReservedSection(name) {
			continue
		}
		path := joinPath("", name)
		if table := p.table(raw[name], path, "def", "actions", "remaps"); table != nil {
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
	scope := config.ActionScope{Local: actions, Global: globalActions}
	var definition config.Bindings
	if path != "global" || table["def"] != nil {
		definition = p.layerDefinition(table["def"], path+".def", scope, source)
	}
	return config.Layer{
		Actions:    actions,
		Definition: definition,
		Remaps:     p.remaps(table["remaps"], path+".remaps", scope),
	}
}

func isReservedSection(name string) bool {
	switch name {
	case "global", "meta", "src":
		return true
	default:
		return false
	}
}

func hasDefinition(raw map[string]any) bool {
	for name, value := range raw {
		if name == "meta" || name == "src" {
			continue
		}
		if table, ok := value.(map[string]any); ok && table["def"] != nil {
			return true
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
		meta = p.table(value, "meta", "default")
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

func (p *validator) table(value any, path string, fields ...string) map[string]any {
	table, ok := value.(map[string]any)
	if !ok {
		p.reportValuef(path, "[%s] must be a TOML table", path)
		return nil
	}
	for _, field := range slices.Sorted(maps.Keys(table)) {
		if !slices.Contains(fields, field) {
			p.reportf(joinPath(path, field), "unsupported [%s] field %q", path, field)
		}
	}
	return table
}

func (p *validator) source(raw map[string]any) []keys.Key {
	if raw["src"] == nil {
		p.reportf("src", "layer definition requires [src]")
		return nil
	}
	table := p.table(raw["src"], "src", "def")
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

func (p *validator) layerDefinition(value any, path string, scope config.ActionScope, source []keys.Key) config.Bindings {
	bindings := make(config.Bindings)
	if value == nil {
		for _, key := range source {
			chord := keys.Chord{Key: key}
			bindings[chord] = config.Binding{Kind: config.RemapKey, Destination: chord}
		}
		return bindings
	}
	tokens := p.tokens(value, path)
	if tokens == nil {
		return nil
	}
	aligned := source != nil && len(source) == len(tokens)
	if source != nil && !aligned {
		p.reportValuef(path, "source and layer definitions have different lengths: %d and %d", len(source), len(tokens))
	}
	for i, token := range tokens {
		if !token.escaped && token.value == "_" {
			continue
		}
		binding, ok := p.binding(token, indexPath(path, i), "layer", scope, false)
		if ok && aligned {
			bindings[keys.Chord{Key: source[i]}] = binding
		}
	}
	return bindings
}

func (p *validator) remaps(value any, path string, scope config.ActionScope) config.Bindings {
	bindings := make(config.Bindings)
	switch value := value.(type) {
	case nil:
	case map[string]any:
		p.mergeRemaps(bindings, value, path, scope)
	case []any:
		for i, entry := range value {
			entryPath := indexPath(path, i)
			if table, ok := entry.(map[string]any); ok {
				p.mergeRemaps(bindings, table, entryPath, scope)
			} else {
				p.reportf(entryPath, "%s must be a TOML table", entryPath)
			}
		}
	default:
		p.reportValuef(path, "[%s].remaps must be a TOML table or table array", strings.TrimSuffix(path, ".remaps"))
	}
	return bindings
}

func (p *validator) mergeRemaps(bindings config.Bindings, table map[string]any, path string, scope config.ActionScope) {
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
		destination, ok := table[name].(string)
		if !ok {
			p.reportValuef(entry, "invalid remap destination: expected string, got %s", tomlValueType(table[name]))
			continue
		}
		keyName, err := unescapeKeyName(destination)
		if err != nil {
			p.reportContentf(entry, "%v", err)
			continue
		}
		token := definitionToken{value: keyName, escaped: keyName != destination}
		if binding, ok := p.binding(token, entry, "remap destination", scope, true); ok {
			bindings[chord] = binding
		}
	}
}

func (p *validator) parseRemapSource(token definitionToken, path string) (keys.Chord, bool) {
	if token.escaped {
		key, ok := keys.Lookup(token.value)
		if !ok {
			p.reportf(path, "unsupported remap source key %q", token.value)
			return keys.Chord{}, false
		}
		return keys.Chord{Key: key}, true
	}
	chord, err := keys.ParseChord(token.value)
	if err != nil {
		if errors.Is(err, keys.ErrUnsupportedKey) {
			p.reportf(path, "unsupported remap source key %q", token.value)
		} else {
			p.reportf(path, "invalid remap source key %q: %v", token.value, err)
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
	case []any:
		return "array"
	case map[string]any:
		return "table"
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

func (p *validator) binding(token definitionToken, path, context string, scope config.ActionScope, allowModifiers bool) (config.Binding, bool) {
	if name, reference := strings.CutPrefix(token.value, "@"); reference && !token.escaped {
		_, ok := scope.Lookup(name)
		if !ok || name == "" {
			p.reportContentf(path, "undefined action %q", name)
			return config.Binding{}, false
		}
		return config.Binding{Kind: config.ActionReference, ActionName: name}, true
	}
	if allowModifiers && !token.escaped {
		chord, err := keys.ParseChord(token.value)
		if err != nil {
			if errors.Is(err, keys.ErrUnsupportedKey) {
				p.reportContentf(path, "unsupported %s key %q", context, token.value)
			} else {
				p.reportContentf(path, "invalid %s key %q: %v", context, token.value, err)
			}
			return config.Binding{}, false
		}
		chord.Modifiers = chord.Modifiers.Canonical()
		return config.Binding{Kind: config.RemapKey, Destination: chord}, true
	}
	key, ok := keys.Lookup(token.value)
	if !ok {
		p.reportContentf(path, "unsupported %s key %q", context, token.value)
		return config.Binding{}, false
	}
	return config.Binding{Kind: config.RemapKey, Destination: keys.Chord{Key: key}}, true
}

func indexPath(path string, index int) string {
	return fmt.Sprintf("%s[%d]", path, index)
}
