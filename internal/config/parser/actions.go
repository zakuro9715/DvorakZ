// Package parser parses configuration files.
package parser

import (
	"maps"
	"slices"
	"strings"

	"github.com/zakuro9715/DvorakZ/internal/config"
	"github.com/zakuro9715/DvorakZ/internal/keys"
)

func (p *validator) parseActions(value any, path string, layers map[string]bool) config.Actions {
	actions := make(config.Actions)
	if value == nil {
		return actions
	}
	table, ok := value.(map[string]any)
	if !ok {
		p.reportValuef(path, "%s must be a TOML table", path)
		return actions
	}
	for _, name := range slices.Sorted(maps.Keys(table)) {
		body, ok := table[name].(map[string]any)
		if !ok || len(body) != 1 {
			p.reportValuef(joinPath(path, name), "action %q must contain exactly one action", name)
			continue
		}
		switch {
		case body["noop"] != nil:
			arguments, ok := body["noop"].([]any)
			if !ok || len(arguments) != 0 {
				p.reportValuef(joinPath(path, name)+".noop", "noop action does not accept arguments")
				continue
			}
			actions[name] = config.Action{Kind: config.NoopAction}
		case body["send-keys"] != nil:
			keys, ok := p.parseSendKeys(body["send-keys"], joinPath(path, name)+".send-keys")
			if !ok {
				continue
			}
			actions[name] = config.Action{Kind: config.SendKeysAction, Keys: keys}
		case body["layer-switch"] != nil:
			layer, ok := p.parseLayerSwitch(body["layer-switch"], joinPath(path, name)+".layer-switch", layers)
			if !ok {
				continue
			}
			actions[name] = config.Action{Kind: config.LayerSwitchAction, Layer: layer}
		default:
			for kind := range body {
				p.reportf(joinPath(joinPath(path, name), kind), "unsupported action in %q", name)
			}
		}
	}
	return actions
}

func (p *validator) parseSendKeys(value any, path string) ([]keys.Key, bool) {
	var names []string
	switch value := value.(type) {
	case string:
		names = strings.Fields(value)
	case []any:
		names = make([]string, len(value))
		for index, item := range value {
			name, ok := item.(string)
			if !ok {
				p.reportf(indexPath(path, index), "send-keys argument at position %d must be a string", index)
				return nil, false
			}
			names[index] = name
		}
	default:
		p.reportValuef(path, "send-keys must be a string or string array")
		return nil, false
	}
	if len(names) == 0 {
		p.reportValuef(path, "send-keys must contain at least one key")
		return nil, false
	}
	resolved := make([]keys.Key, len(names))
	for index, name := range names {
		key, ok := keys.Lookup(name)
		if !ok {
			p.reportf(indexPath(path, index), "unsupported send-keys key %q", name)
			return nil, false
		}
		resolved[index] = key
	}
	return resolved, true
}

func (p *validator) parseLayerSwitch(value any, path string, layers map[string]bool) (string, bool) {
	var spelling, targetPath string
	switch value := value.(type) {
	case string:
		spelling, targetPath = value, path
	case []any:
		if len(value) != 1 {
			p.reportValuef(path, "layer-switch must contain exactly one layer")
			return "", false
		}
		name, ok := value[0].(string)
		if !ok {
			p.reportf(indexPath(path, 0), "layer-switch argument must be a string")
			return "", false
		}
		spelling, targetPath = name, indexPath(path, 0)
	default:
		p.reportValuef(path, "layer-switch must be a string or single-element string array")
		return "", false
	}
	name := strings.TrimPrefix(spelling, "&")
	if name == "" {
		p.reportContentf(targetPath, "layer-switch must specify a layer name")
		return "", false
	}
	if !layers[name] {
		p.reportContentf(targetPath, "layer-switch references undefined layer %q", name)
		return "", false
	}
	return name, true
}
