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

const (
	maxReferencedActionSteps = 4096
	maxConfigReferenceCost   = 65536
	keysActionName           = "keys"
	sendKeysActionName       = "send-keys"
	delayActionName          = "delay"
	layerSwitchActionName    = "layer-switch"
	layerToggleActionName    = "layer-toggle"
)

var noArgActions = map[string]config.Action{
	"noop":        config.NewNoopAction(),
	"exit":        config.NewExitAction(),
	"pause":       config.NewPauseAction(),
	"resume":      config.NewResumeAction(),
	"passthrough": config.NewPassthroughAction(),
	"_":           config.NewPassthroughAction(),
}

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

func (p *validator) parseActions(value any, path string, global config.Actions) config.Actions {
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
		rawActions[name] = p.parseRawAction(table[name], joinPath(path, name), name)
	}
	return p.resolveRawActions(rawActions, global, path)
}

func (p *validator) parseRawAction(entry any, actionPath, name string) rawAction {
	if entries, ok := entry.([]any); ok {
		return p.parseMultiAction(entries, actionPath, name)
	}
	step, ok, matched := p.parseActionStep(entry, actionPath, name)
	if !matched {
		p.reportValuef(actionPath, "action %q must be a TOML table, array, or string", name)
		return rawAction{invalid: true}
	}
	if !ok {
		return rawAction{invalid: true}
	}
	return rawAction{steps: []rawActionStep{step}}
}

func (p *validator) parseMultiAction(entries []any, actionPath, name string) rawAction {
	if len(entries) == 0 {
		p.reportValuef(actionPath, "action %q must contain at least one action", name)
		return rawAction{multi: true, invalid: true}
	}
	steps := make([]rawActionStep, 0, len(entries))
	invalid := false
	for index, elem := range entries {
		elemPath := indexPath(actionPath, index)
		step, ok, matched := p.parseActionStep(elem, elemPath, name)
		if !matched {
			p.reportf(elemPath, "action %q element at position %d must be a TOML table or string", name, index)
			invalid = true
			continue
		}
		if !ok {
			invalid = true
			continue
		}
		steps = append(steps, step)
	}
	return rawAction{multi: true, steps: steps, invalid: invalid}
}

func (p *validator) parseActionStep(raw any, path, name string) (rawActionStep, bool, bool) {
	switch elem := raw.(type) {
	case map[string]any:
		act, ok := p.parseActionTable(elem, path, name)
		return rawActionStep{action: act}, ok, true
	case string:
		if refName, isRef := strings.CutPrefix(elem, "@"); isRef {
			if refName == "" {
				p.reportContentf(path, "undefined action %q", "")
				return rawActionStep{}, false, true
			}
			return rawActionStep{ref: refName, refPath: path}, true, true
		}
		act, _, ok := p.parseStringAction(elem, path, true)
		return rawActionStep{action: act}, ok, true
	default:
		return rawActionStep{}, false, false
	}
}

func (p *validator) parseStringAction(value, path string, allowSingleKey bool) (config.Action, bool, bool) {
	if act, ok := noArgActions[value]; ok {
		return act, true, true
	}
	if isDelayShorthand(value) {
		d, ok := p.parsePositiveDuration(value, path, delayActionName)
		return config.NewDelayAction(d), true, ok
	}
	if !allowSingleKey && (!strings.ContainsAny(value, " \t\r\n") || len(strings.Fields(value)) < 2) {
		return config.Action{}, false, false
	}
	resolved, ok := p.parseActionKeys([]actionArg{{value: value, path: path}}, path, keysActionName, "key")
	if !ok {
		return config.Action{}, true, false
	}
	return config.NewKeysAction(resolved...), true, true
}

func isDelayShorthand(s string) bool {
	if len(s) < 2 || strings.ContainsAny(s, " \t\r\n") {
		return false
	}
	last := s[len(s)-1]
	if last != 's' && last != 'm' && last != 'h' {
		return false
	}
	rest := strings.TrimLeft(s, "+-")
	if len(rest) < 2 || len(s)-len(rest) > 1 {
		return false
	}
	if rest[0] == '.' {
		return len(rest) >= 3 && rest[1] >= '0' && rest[1] <= '9'
	}
	return rest[0] >= '0' && rest[0] <= '9'
}

func (p *validator) parseActionTable(body map[string]any, path, actionName string) (config.Action, bool) {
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
	if act, ok := noArgActions[kind]; ok {
		if len(args) != 0 {
			label := kind
			if label == "_" {
				label = "passthrough"
			}
			p.reportValuef(kindPath, "%s action does not accept arguments", label)
			return config.Action{}, false
		}
		return act, true
	}
	switch kind {
	case keysActionName, sendKeysActionName:
		keyLabel := "key"
		if kind == sendKeysActionName {
			keyLabel = "send-keys key"
		}
		resolved, ok := p.parseActionKeys(args, kindPath, kind, keyLabel)
		if !ok {
			return config.Action{}, false
		}
		if kind == sendKeysActionName {
			return config.NewSendKeysAction(resolved...), true
		}
		return config.NewKeysAction(resolved...), true
	case delayActionName:
		raw, argPath, ok := p.singleStringArg(args, kindPath, delayActionName, "duration")
		if !ok {
			return config.Action{}, false
		}
		d, ok := p.parsePositiveDuration(raw, argPath, delayActionName)
		if !ok {
			return config.Action{}, false
		}
		return config.NewDelayAction(d), true
	case layerSwitchActionName, layerToggleActionName:
		layer, ok := p.parseLayerTarget(args, kindPath, kind)
		if !ok {
			return config.Action{}, false
		}
		if kind == layerToggleActionName {
			return config.NewLayerToggleAction(layer), true
		}
		return config.NewLayerSwitchAction(layer), true
	default:
		p.reportf(kindPath, "unsupported action in %q", actionName)
		return config.Action{}, false
	}
}

func (p *validator) resolveRawActions(rawActions map[string]rawAction, global config.Actions, path string) config.Actions {
	actions := make(config.Actions, len(rawActions))
	visiting := make(map[string]bool, len(rawActions))
	done := make(map[string]bool, len(rawActions))
	var resolve func(name string) ([]config.Action, bool)
	resolve = func(name string) ([]config.Action, bool) {
		if done[name] {
			if act, ok := actions[name]; ok {
				return actionSteps(act), true
			}
			return nil, false
		}
		raw := rawActions[name]
		visiting[name] = true
		flat, ok := p.expandActionSteps(name, raw, func(step rawActionStep) ([]config.Action, bool) {
			return p.lookupRawActionRef(name, step, rawActions, global, visiting, resolve)
		})
		delete(visiting, name)
		done[name] = true
		if !ok {
			return nil, false
		}
		if !raw.multi && len(flat) == 1 {
			actions[name] = flat[0]
			return flat, true
		}
		if !p.validateMultiPassthrough(flat, joinPath(path, name)) {
			return nil, false
		}
		actions[name] = config.NewMultiAction(flat...)
		return flat, true
	}
	for _, name := range slices.Sorted(maps.Keys(rawActions)) {
		resolve(name)
	}
	return actions
}

func (p *validator) lookupRawActionRef(
	owner string,
	step rawActionStep,
	rawActions map[string]rawAction,
	global config.Actions,
	visiting map[string]bool,
	resolve func(string) ([]config.Action, bool),
) ([]config.Action, bool) {
	if p.inactive {
		return p.lookupInactiveActionRef(owner, step)
	}
	if _, inLocal := rawActions[step.ref]; inLocal {
		if visiting[step.ref] {
			p.reportContentf(step.refPath, "circular action reference %q", step.ref)
			return nil, false
		}
		return resolve(step.ref)
	}
	if globalAct, inGlobal := global[step.ref]; inGlobal {
		return actionSteps(globalAct), true
	}
	p.reportContentf(step.refPath, "undefined action %q", step.ref)
	return nil, false
}

func (p *validator) lookupInactiveActionRef(owner string, step rawActionStep) ([]config.Action, bool) {
	if step.ref == owner {
		p.reportContentf(step.refPath, "circular action reference %q", step.ref)
		return nil, false
	}
	if p.hasAction(step.ref) {
		return nil, true
	}
	p.reportContentf(step.refPath, "undefined action %q", step.ref)
	return nil, false
}

func (p *validator) expandActionSteps(
	name string,
	raw rawAction,
	lookup func(rawActionStep) ([]config.Action, bool),
) ([]config.Action, bool) {
	valid := !raw.invalid
	flat := make([]config.Action, 0, len(raw.steps))
	remaining := maxReferencedActionSteps
	for _, step := range raw.steps {
		if step.ref == "" {
			flat = append(flat, step.action)
			continue
		}
		sub, ok := lookup(step)
		if !ok {
			valid = false
			continue
		}
		if !p.reserveActionReference(name, step.refPath, sub, &remaining) {
			return nil, false
		}
		flat = append(flat, sub...)
	}
	if !valid {
		return nil, false
	}
	return flat, true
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

func (p *validator) resolveInlineMultiAction(entries []any, path, name string) (config.Action, bool) {
	raw := p.parseMultiAction(entries, path, name)
	flat, ok := p.expandActionSteps(name, raw, func(step rawActionStep) ([]config.Action, bool) {
		if p.inactive {
			if p.hasAction(step.ref) {
				return nil, true
			}
		} else if target, ok := p.scope.Lookup(step.ref); ok {
			return actionSteps(target), true
		}
		p.reportContentf(step.refPath, "undefined action %q", step.ref)
		return nil, false
	})
	if !ok || !p.validateMultiPassthrough(flat, path) {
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
	if len(args) == 0 {
		p.reportValuef(path, "%s must contain at least one key", actionName)
		return nil, false
	}
	names := make([]string, len(args))
	for i, arg := range args {
		s, ok := arg.value.(string)
		if !ok {
			p.reportValuef(arg.path, "%s argument at position %d must be a string", actionName, i)
			return nil, false
		}
		names[i] = s
	}
	if len(args) == 1 {
		names = strings.Fields(names[0])
		if len(names) == 0 {
			p.reportValuef(args[0].path, "%s must contain at least one key", actionName)
			return nil, false
		}
	}
	resolved := make([]keys.Chord, len(names))
	for i, name := range names {
		errPath := args[0].path
		if len(args) > 1 {
			errPath = args[i].path
		}
		chord, ok := keys.LookupChord(name)
		if !ok {
			p.reportContentf(errPath, "unsupported %s %q", keyLabel, name)
			return nil, false
		}
		resolved[i] = chord
	}
	return resolved, true
}

func (p *validator) singleStringArg(args []actionArg, path, actionName, itemLabel string) (string, string, bool) {
	if len(args) != 1 {
		p.reportValuef(path, "%s must contain exactly one %s", actionName, itemLabel)
		return "", "", false
	}
	arg := args[0]
	value, ok := arg.value.(string)
	if !ok {
		if arg.path == path {
			p.reportValuef(path, "%s argument must be a string", actionName)
		} else {
			p.reportf(arg.path, "%s argument must be a string", actionName)
		}
		return "", "", false
	}
	return value, arg.path, true
}

func (p *validator) parseLayerTarget(args []actionArg, path, actionName string) (string, bool) {
	name, argPath, ok := p.singleStringArg(args, path, actionName, "layer")
	if !ok {
		return "", false
	}
	if name == "" {
		p.reportContentf(argPath, "%s must specify a layer name", actionName)
		return "", false
	}
	if !p.layers[name] && (!p.inactive || !p.hasSkippedInclude) {
		p.reportContentf(argPath, "%s references undefined layer %q", actionName, name)
		return "", false
	}
	return name, true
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
