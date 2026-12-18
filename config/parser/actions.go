// Package parser parses configuration files.
package parser

import (
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/keys"
)

type actionArg struct {
	value any
	path  string
}

type keyToken struct {
	name string
	path string
}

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
	keysActionName           = "keys"
	delayActionName          = "delay"
	layerSwitchActionName    = "layer-switch"
	layerToggleActionName    = "layer-toggle"
)

const (
	visitUnvisited visitState = iota
	visitVisiting
	visitVisited
)

func normalizeActionArgs(value any, path string) []actionArg {
	if items, ok := value.([]any); ok {
		args := make([]actionArg, len(items))
		for i, item := range items {
			args[i] = actionArg{value: item, path: indexPath(path, i)}
		}
		return args
	}
	return []actionArg{{value: value, path: path}}
}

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
	return p.resolveRawActions(rawActions, global, path)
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
	case string:
		if step, isRef, ok := p.parseActionReference(entry, actionPath); isRef {
			if !ok {
				return rawAction{invalid: true}
			}
			return rawAction{steps: []rawActionStep{step}}
		}
		act, ok := p.parseStringAction(entry, actionPath)
		if !ok {
			return rawAction{invalid: true}
		}
		return rawAction{steps: []rawActionStep{{action: act}}}
	default:
		p.reportValuef(actionPath, "action %q must be a TOML table, array, or string", name)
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
			if step, isRef, ok := p.parseActionReference(elem, elemPath); isRef {
				if !ok {
					invalid = true
					continue
				}
				steps = append(steps, step)
				continue
			}
			act, ok := p.parseStringAction(elem, elemPath)
			if !ok {
				invalid = true
				continue
			}
			steps = append(steps, rawActionStep{action: act})
		default:
			p.reportf(elemPath, "action %q element at position %d must be a TOML table or string", name, index)
			invalid = true
		}
	}
	return rawAction{multi: true, steps: steps, invalid: invalid}
}

func (p *validator) parseActionReference(entry, path string) (rawActionStep, bool, bool) {
	refName, hasPrefix := strings.CutPrefix(entry, "@")
	if !hasPrefix {
		return rawActionStep{}, false, false
	}
	if refName == "" {
		p.reportContentf(path, "undefined action %q", "")
		return rawActionStep{}, true, false
	}
	return rawActionStep{ref: refName, refPath: path}, true, true
}

func (p *validator) parseStringAction(entry, path string) (config.Action, bool) {
	if action, ok := lookupNoArgumentAction(entry); ok {
		return action, true
	}
	if isDelayShorthand(entry) {
		return p.parseDelayString(entry, path)
	}
	resolved, ok := p.parseActionKeys([]actionArg{{value: entry, path: path}}, path, keysActionName, "key")
	if !ok {
		return config.Action{}, false
	}
	return config.NewKeysAction(resolved...), true
}

func isDelayShorthand(s string) bool {
	if len(s) < 2 || strings.ContainsAny(s, " \t\r\n") {
		return false
	}
	last := s[len(s)-1]
	if last != 's' && last != 'm' && last != 'h' {
		return false
	}
	rest := s
	if rest[0] == '+' || rest[0] == '-' {
		rest = rest[1:]
	}
	if len(rest) < 2 {
		return false
	}
	if rest[0] == '.' {
		return len(rest) >= 3 && rest[1] >= '0' && rest[1] <= '9'
	}
	return rest[0] >= '0' && rest[0] <= '9'
}

func lookupNoArgumentAction(name string) (config.Action, bool) {
	switch name {
	case "noop":
		return config.NewNoopAction(), true
	case "exit":
		return config.NewExitAction(), true
	case "pause":
		return config.NewPauseAction(), true
	case "resume":
		return config.NewResumeAction(), true
	case "passthrough", "_":
		return config.NewPassthroughAction(), true
	default:
		return config.Action{}, false
	}
}

func (p *validator) parseActionTable(body map[string]any, path, actionName string, layers map[string]bool) (config.Action, bool) {
	if len(body) != 1 {
		p.reportValuef(path, "action %q must contain exactly one action", actionName)
		return config.Action{}, false
	}
	var kind string
	var value any
	for key, item := range body {
		kind, value = key, item
	}
	kindPath := joinPath(path, kind)
	args := normalizeActionArgs(value, kindPath)
	switch kind {
	case "noop", "exit", "pause", "resume":
		if len(args) != 0 {
			p.reportValuef(kindPath, "%s action does not accept arguments", kind)
			return config.Action{}, false
		}
		return lookupNoArgumentAction(kind)
	case keysActionName:
		resolved, ok := p.parseActionKeys(args, kindPath, keysActionName, "key")
		if !ok {
			return config.Action{}, false
		}
		return config.NewKeysAction(resolved...), true
	case "passthrough", "_":
		if len(args) != 0 {
			p.reportValuef(kindPath, "passthrough action does not accept arguments")
			return config.Action{}, false
		}
		return config.NewPassthroughAction(), true
	case "send-keys":
		resolved, ok := p.parseActionKeys(args, kindPath, "send-keys", "send-keys key")
		if !ok {
			return config.Action{}, false
		}
		return config.NewSendKeysAction(resolved...), true
	case delayActionName:
		return p.parseDelayTarget(args, kindPath)
	case layerSwitchActionName:
		layer, ok := p.parseLayerTarget(args, kindPath, layerSwitchActionName, layers)
		if !ok {
			return config.Action{}, false
		}
		return config.NewLayerSwitchAction(layer), true
	case layerToggleActionName:
		layer, ok := p.parseLayerTarget(args, kindPath, layerToggleActionName, layers)
		if !ok {
			return config.Action{}, false
		}
		return config.NewLayerToggleAction(layer), true
	default:
		p.reportf(kindPath, "unsupported action in %q", actionName)
		return config.Action{}, false
	}
}

func (p *validator) resolveRawActions(rawActions map[string]rawAction, global config.Actions, path string) config.Actions {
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
		return flat, p.storeResolvedAction(actions, raw.multi, flat, path, name)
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

func (p *validator) storeResolvedAction(actions config.Actions, multi bool, steps []config.Action, path, name string) bool {
	if !multi && len(steps) == 1 {
		actions[name] = steps[0]
		return true
	}
	if !p.validateMultiPassthrough(steps, joinPath(path, name)) {
		return false
	}
	actions[name] = config.NewMultiAction(steps...)
	return true
}

func (p *validator) validateMultiPassthrough(steps []config.Action, path string) bool {
	var count int
	for _, step := range steps {
		if step.Kind == config.PassthroughAction {
			count++
		}
	}
	if count > 1 {
		p.reportValuef(path, "multi-action can contain only one passthrough step")
		return false
	}
	return true
}

func (p *validator) resolveInlineMultiAction(
	entries []any,
	path, name string,
	layers map[string]bool,
	scope config.ActionScope,
) (config.Action, bool) {
	raw := p.parseMultiAction(entries, path, name, layers)
	valid := !raw.invalid
	flat := make([]config.Action, 0, len(raw.steps))
	remaining := maxReferencedActionSteps
	for _, step := range raw.steps {
		if step.ref == "" {
			flat = append(flat, step.action)
			continue
		}
		target, ok := scope.Lookup(step.ref)
		if !ok {
			p.reportContentf(step.refPath, "undefined action %q", step.ref)
			valid = false
			continue
		}
		sub := actionSteps(target)
		if !p.reserveActionReference(name, step.refPath, sub, &remaining) {
			return config.Action{}, false
		}
		flat = append(flat, sub...)
	}
	if !valid || !p.validateMultiPassthrough(flat, path) {
		return config.Action{}, false
	}
	return config.NewMultiAction(flat...), true
}

func actionSteps(action config.Action) []config.Action {
	if action.Kind == config.MultiAction {
		return action.Actions
	}
	return []config.Action{action}
}

func (p *validator) parseActionKeys(args []actionArg, path, actionName, keyLabel string) ([]keys.Chord, bool) {
	tokens, ok := p.actionKeyTokens(args, path, actionName)
	if !ok {
		return nil, false
	}
	resolved := make([]keys.Chord, len(tokens))
	for index, token := range tokens {
		chord, ok := keys.LookupChord(token.name)
		if !ok {
			p.reportContentf(token.path, "unsupported %s %q", keyLabel, token.name)
			return nil, false
		}
		resolved[index] = chord
	}
	return resolved, true
}

func (p *validator) actionKeyTokens(args []actionArg, path, actionName string) ([]keyToken, bool) {
	if len(args) == 0 {
		p.reportValuef(path, "%s must contain at least one key", actionName)
		return nil, false
	}
	values := make([]string, len(args))
	for index, arg := range args {
		value, ok := arg.value.(string)
		if !ok {
			p.reportValuef(arg.path, "%s argument at position %d must be a string", actionName, index)
			return nil, false
		}
		values[index] = value
	}
	if len(args) == 1 {
		names := strings.Fields(values[0])
		if len(names) == 0 {
			p.reportValuef(args[0].path, "%s must contain at least one key", actionName)
			return nil, false
		}
		tokens := make([]keyToken, len(names))
		for index, name := range names {
			tokens[index] = keyToken{name: name, path: args[0].path}
		}
		return tokens, true
	}
	tokens := make([]keyToken, len(args))
	for index, value := range values {
		tokens[index] = keyToken{name: value, path: args[index].path}
	}
	return tokens, true
}

func (p *validator) parseLayerTarget(args []actionArg, path, actionName string, layers map[string]bool) (string, bool) {
	if len(args) != 1 {
		p.reportValuef(path, "%s must contain exactly one layer", actionName)
		return "", false
	}
	arg := args[0]
	name, ok := arg.value.(string)
	if !ok {
		if arg.path == path {
			p.reportValuef(path, "%s argument must be a string", actionName)
		} else {
			p.reportf(arg.path, "%s argument must be a string", actionName)
		}
		return "", false
	}
	if name == "" {
		p.reportContentf(arg.path, "%s must specify a layer name", actionName)
		return "", false
	}
	if !layers[name] {
		p.reportContentf(arg.path, "%s references undefined layer %q", actionName, name)
		return "", false
	}
	return name, true
}

func (p *validator) parseDelayTarget(args []actionArg, path string) (config.Action, bool) {
	if len(args) != 1 {
		p.reportValuef(path, "delay must contain exactly one duration")
		return config.Action{}, false
	}
	arg := args[0]
	raw, ok := arg.value.(string)
	if !ok {
		if arg.path == path {
			p.reportValuef(path, "delay argument must be a string")
		} else {
			p.reportf(arg.path, "delay argument must be a string")
		}
		return config.Action{}, false
	}
	return p.parseDelayString(raw, arg.path)
}

func (p *validator) parseDelayString(raw, path string) (config.Action, bool) {
	d, ok := p.parsePositiveDuration(raw, path, "delay")
	if !ok {
		return config.Action{}, false
	}
	return config.NewDelayAction(d), true
}

func (p *validator) parsePositiveDuration(raw, path, label string) (time.Duration, bool) {
	d, err := time.ParseDuration(raw)
	if err != nil {
		p.reportContentf(path, "invalid %s duration %q", label, raw)
		return 0, false
	}
	if d <= 0 {
		p.reportContentf(path, "%s must be greater than 0", label)
		return 0, false
	}
	return d, true
}
