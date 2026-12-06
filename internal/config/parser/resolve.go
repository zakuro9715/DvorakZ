package parser

import (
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

	var globalDef any
	if value, ok := raw["global"]; ok {
		if table := p.table(value, "global", "def", "actions", "remaps"); table != nil {
			globalDef = table["def"]
			loaded.Global = p.parseLayer(table, "global", source, definedLayers, nil)
		}
	}
	globalMappings := len(loaded.Global.Definition) + len(loaded.Global.Remaps)
	globalOnly := len(raw) == 1 && raw["global"] != nil
	globalWithSource := len(raw) == 2 && globalDef != nil && raw["src"] != nil
	if len(raw) == 0 || globalOnly || globalWithSource {
		if globalMappings == 0 && len(p.issues) == 0 {
			p.reportf("", "config must define at least one mapping")
		}
		return loaded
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
	layer := loaded.Layers[loaded.DefaultLayer]
	if len(p.issues) == 0 && globalMappings+len(layer.Definition)+len(layer.Remaps) == 0 {
		defaultPath := joinPath("", loaded.DefaultLayer)
		if table, ok := raw[loaded.DefaultLayer].(map[string]any); ok && table["def"] != nil {
			p.reportValuef(defaultPath+".def", "config must define at least one mapping")
		} else {
			p.reportf(defaultPath, "config must define at least one mapping")
		}
	}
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
	if value == nil {
		p.reportf("meta", "layer configuration requires [meta]")
		return ""
	}
	meta := p.table(value, "meta", "default")
	if meta == nil {
		return ""
	}
	name, _ := meta["default"].(string)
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
			bindings[key] = config.Binding{Kind: config.RemapKey, Destination: key}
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
		binding, ok := p.binding(token, indexPath(path, i), "layer", scope)
		if ok && aligned {
			bindings[source[i]] = binding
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
	seen := make(map[keys.Key]bool)
	for _, name := range slices.Sorted(maps.Keys(table)) {
		entry := joinPath(path, name)
		source, ok := p.literal(name, entry)
		if !ok {
			continue
		}
		key, ok := keys.Lookup(source.value)
		if !ok {
			p.reportf(entry, "unsupported remap source key %q", source.value)
			continue
		}
		if seen[key] {
			p.reportf(entry, "duplicate remap source key %q", name)
			continue
		}
		seen[key] = true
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
		if binding, ok := p.binding(token, entry, "remap destination", scope); ok {
			bindings[key] = binding
		}
	}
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

func (p *validator) binding(token definitionToken, path, context string, scope config.ActionScope) (config.Binding, bool) {
	if name, reference := strings.CutPrefix(token.value, "@"); reference && !token.escaped {
		_, ok := scope.Lookup(name)
		if !ok || name == "" {
			p.reportContentf(path, "undefined action %q", name)
			return config.Binding{}, false
		}
		return config.Binding{Kind: config.ActionReference, ActionName: name}, true
	}
	key, ok := keys.Lookup(token.value)
	if !ok {
		p.reportContentf(path, "unsupported %s key %q", context, token.value)
		return config.Binding{}, false
	}
	return config.Binding{Kind: config.RemapKey, Destination: key}, true
}

func indexPath(path string, index int) string {
	return fmt.Sprintf("%s[%d]", path, index)
}
