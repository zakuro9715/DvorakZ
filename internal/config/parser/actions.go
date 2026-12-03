// Package parser parses configuration files.
package parser

import (
	"maps"
	"slices"
	"strings"

	"github.com/zakuro9715/DvorakZ/internal/config"
	"github.com/zakuro9715/DvorakZ/internal/keys"
)

type rawActionStep struct {
	action  config.Action
	ref     string
	refPath string
}

type rawAction struct {
	multi   bool
	steps   []rawActionStep
	invalid bool
}

type visitState uint8

const (
	maxReferencedActionSteps = 4096
	maxConfigReferenceCost   = 65536
)

const (
	visitUnvisited visitState = iota
	visitVisiting
	visitVisited
)

func (p *validator) parseActions(value any, path string, layers map[string]bool, global config.Actions) config.Actions {
	if value == nil {
		return make(config.Actions)
	}
	table, ok := value.(map[string]any)
	if !ok {
		p.reportValuef(path, "%s must be a TOML table", path)
		return make(config.Actions)
	}
	rawActions := make(map[string]rawAction, len(table))
	for _, name := range slices.Sorted(maps.Keys(table)) {
		rawActions[name] = p.parseRawAction(table[name], joinPath(path, name), name, layers)
	}
	return p.resolveRawActions(rawActions, global)
}

func (p *validator) parseRawAction(entry any, actionPath, name string, layers map[string]bool) rawAction {
	switch entry := entry.(type) {
	case map[string]any:
		act, ok := p.parseActionTable(entry, actionPath, name, layers)
		if !ok {
			return rawAction{invalid: true}
		}
		return rawAction{steps: []rawActionStep{{action: act}}}
	case []any:
		return p.parseMultiAction(entry, actionPath, name, layers)
	default:
		p.reportValuef(actionPath, "action %q must be a TOML table or array", name)
		return rawAction{invalid: true}
	}
}

func (p *validator) parseMultiAction(entries []any, actionPath, name string, layers map[string]bool) rawAction {
	if len(entries) == 0 {
		p.reportValuef(actionPath, "action %q must contain at least one action", name)
		return rawAction{multi: true, invalid: true}
	}
	steps := make([]rawActionStep, 0, len(entries))
	invalid := false
	for index, elem := range entries {
		elemPath := indexPath(actionPath, index)
		switch elem := elem.(type) {
		case map[string]any:
			act, ok := p.parseActionTable(elem, elemPath, name, layers)
			if !ok {
				invalid = true
				continue
			}
			steps = append(steps, rawActionStep{action: act})
		case string:
			refName, hasPrefix := strings.CutPrefix(elem, "@")
			switch {
			case !hasPrefix:
				p.reportContentf(elemPath, "action reference in %q must start with @", name)
				invalid = true
			case refName == "":
				p.reportContentf(elemPath, "undefined action %q", "")
				invalid = true
			default:
				steps = append(steps, rawActionStep{ref: refName, refPath: elemPath})
			}
		default:
			p.reportf(elemPath, "action %q element at position %d must be a TOML table or action reference", name, index)
			invalid = true
		}
	}
	return rawAction{multi: true, steps: steps, invalid: invalid}
}

func (p *validator) parseActionTable(body map[string]any, path, actionName string, layers map[string]bool) (config.Action, bool) {
	if len(body) != 1 {
		p.reportValuef(path, "action %q must contain exactly one action", actionName)
		return config.Action{}, false
	}
	switch {
	case body["noop"] != nil:
		arguments, ok := body["noop"].([]any)
		if !ok || len(arguments) != 0 {
			p.reportValuef(path+".noop", "noop action does not accept arguments")
			return config.Action{}, false
		}
		return config.Action{Kind: config.NoopAction}, true
	case body["send-keys"] != nil:
		resolved, ok := p.parseSendKeys(body["send-keys"], path+".send-keys")
		if !ok {
			return config.Action{}, false
		}
		return config.Action{Kind: config.SendKeysAction, Keys: resolved}, true
	case body["layer-switch"] != nil:
		layer, ok := p.parseLayerSwitch(body["layer-switch"], path+".layer-switch", layers)
		if !ok {
			return config.Action{}, false
		}
		return config.Action{Kind: config.LayerSwitchAction, Layer: layer}, true
	default:
		for kind := range body {
			p.reportf(joinPath(path, kind), "unsupported action in %q", actionName)
		}
		return config.Action{}, false
	}
}

func (p *validator) resolveRawActions(rawActions map[string]rawAction, global config.Actions) config.Actions {
	actions := make(config.Actions, len(rawActions))
	state := make(map[string]visitState, len(rawActions))
	var resolve func(name string) ([]config.Action, bool)
	resolve = func(name string) ([]config.Action, bool) {
		if state[name] == visitVisited {
			act, ok := actions[name]
			if !ok {
				return nil, false
			}
			return actionSteps(act), true
		}
		raw := rawActions[name]
		state[name] = visitVisiting
		valid := !raw.invalid
		flat := make([]config.Action, 0, len(raw.steps))
		remaining := maxReferencedActionSteps
		for _, step := range raw.steps {
			if step.ref == "" {
				flat = append(flat, step.action)
				continue
			}
			var sub []config.Action
			if _, inLocal := rawActions[step.ref]; inLocal {
				if state[step.ref] == visitVisiting {
					p.reportContentf(step.refPath, "circular action reference %q", step.ref)
					valid = false
					continue
				}
				var ok bool
				sub, ok = resolve(step.ref)
				if !ok {
					valid = false
					continue
				}
			} else if globalAct, inGlobal := global[step.ref]; inGlobal {
				sub = actionSteps(globalAct)
			} else {
				p.reportContentf(step.refPath, "undefined action %q", step.ref)
				valid = false
				continue
			}
			if !p.reserveActionReference(name, step.refPath, sub, &remaining) {
				state[name] = visitVisited
				return nil, false
			}
			flat = append(flat, sub...)
		}
		state[name] = visitVisited
		if !valid {
			return nil, false
		}
		actions[name] = resolvedAction(raw.multi, flat)
		return flat, true
	}
	for _, name := range slices.Sorted(maps.Keys(rawActions)) {
		resolve(name)
	}
	return actions
}

func (p *validator) reserveActionReference(name, path string, steps []config.Action, remaining *int) bool {
	if len(steps) > *remaining {
		p.reportContentf(path, "action %q exceeds the limit of %d referenced steps", name, maxReferencedActionSteps)
		return false
	}
	budget := maxConfigReferenceCost - p.referenceCost - len(steps)
	for _, step := range steps {
		budget -= len(step.Keys)
		if budget < 0 {
			p.reportContentf(path, "action references exceed the configuration limit of %d expanded steps and keys", maxConfigReferenceCost)
			return false
		}
	}
	p.referenceCost = maxConfigReferenceCost - budget
	*remaining -= len(steps)
	return true
}

func resolvedAction(multi bool, steps []config.Action) config.Action {
	if multi {
		return config.Action{Kind: config.MultiAction, Actions: steps}
	}
	return steps[0]
}

func actionSteps(action config.Action) []config.Action {
	if action.Kind == config.MultiAction {
		return action.Actions
	}
	return []config.Action{action}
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
