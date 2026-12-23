package parser

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/config/diag"
	"github.com/zakuro9715/DvorakZ/keys"
)

type actionArg struct {
	node *valueNode
	path string
}

type rawActionStep struct {
	action  config.Action
	ref     string
	refPath string
	refSpan span
}

type rawAction struct {
	multi   bool
	steps   []rawActionStep
	invalid bool
}

const (
	unsupportedActionTable   = `action tables are not supported in .dvk; use "action args" or "(action args)"`
	maxReferencedActionSteps = 4096
	maxConfigReferenceCost   = 65536
	keysActionName           = "keys"
	sendKeysActionName       = "send-keys"
	delayActionName          = "delay"
	layerSwitchActionName    = "layer-switch"
	layerToggleActionName    = "layer-toggle"
	passthroughActionName    = "passthrough"
	keyWord                  = "key"
)

var argActions = []string{keysActionName, sendKeysActionName, delayActionName, layerSwitchActionName, layerToggleActionName}

var noArgActions = map[string]config.Action{
	"noop":                config.NewNoopAction(),
	"exit":                config.NewExitAction(),
	"pause":               config.NewPauseAction(),
	"resume":              config.NewResumeAction(),
	passthroughActionName: config.NewPassthroughAction(),
	"_":                   config.NewPassthroughAction(),
}

func (v *validator) addError(path string, sp span, message string) {
	at := diag.Location{Path: v.rootSource.path, Line: 1, Column: 1, Length: 1, Text: lineText(v.rootSource.sourceLines(), 1)}
	if sp.valid() {
		at = sp.location()
	}
	v.issues = append(v.issues, diag.NewFieldError(at, path, message))
}

func (v *validator) parseActions(entry *entryNode, path string, global config.Actions) config.Actions {
	if entry == nil {
		return make(config.Actions)
	}
	if entry.value.kind != valueTable {
		v.addError(path, entry.value.span, path+" must be a "+entry.value.syntaxTerm("table", "block"))
		return make(config.Actions)
	}
	rawActions := make(map[string]rawAction, len(entry.value.entries))
	for _, name := range slices.Sorted(maps.Keys(entry.value.entries)) {
		item := entry.value.entries[name]
		rawActions[name] = v.parseRawAction(item.value, joinPath(path, name), name)
	}
	return v.resolveRawActions(rawActions, global, entry.value.entries)
}

func (v *validator) parseRawAction(node *valueNode, actionPath, name string) rawAction {
	if node.kind == valueArray {
		return v.parseMultiAction(node.items, node.span, actionPath, name)
	}
	step, ok, matched := v.parseActionStep(node, actionPath, name)
	if !matched {
		v.addError(actionPath, node.span, fmt.Sprintf("action %q must be %s", name, node.syntaxTerm("a "+tomlBindingTypes, "an action or multi-action")))
		return rawAction{invalid: true}
	}
	if !ok {
		return rawAction{invalid: true}
	}
	return rawAction{steps: []rawActionStep{step}}
}

func (v *validator) parseMultiAction(items []*valueNode, containerSpan span, actionPath, name string) rawAction {
	if len(items) == 0 {
		v.addError(actionPath, containerSpan, fmt.Sprintf("action %q must contain at least one action", name))
		return rawAction{multi: true, invalid: true}
	}
	steps := make([]rawActionStep, 0, len(items))
	invalid := false
	for i, elem := range items {
		elemPath := indexPath(actionPath, i)
		step, ok, matched := v.parseActionStep(elem, elemPath, name)
		if !matched {
			v.addError(elemPath, elem.span, fmt.Sprintf("action %q element at position %d must be a %s", name, i, elem.syntaxTerm("string or table", "single action")))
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

func (v *validator) parseActionStep(node *valueNode, path, name string) (rawActionStep, bool, bool) {
	switch node.kind {
	case valueTable:
		act, ok := v.parseActionTableNode(node, path, name)
		return rawActionStep{action: act}, ok, true
	case valueCall:
		if step, ok := singleTokenStep(node); ok {
			return v.parseActionStep(step, path, name)
		}
		act, ok := v.parseCallAction(node, path, name)
		return rawActionStep{action: act}, ok, true
	case valueScalar:
		if refName, isRef := strings.CutPrefix(node.scalar, "@"); isRef && (node.quoted || len(node.cmdTokens) <= 1) {
			if refName == "" {
				v.addError(path, node.contentSpan(), fmt.Sprintf("undefined action %q", ""))
				return rawActionStep{}, false, true
			}
			return rawActionStep{ref: refName, refPath: path, refSpan: node.contentSpan()}, true, true
		}
		if isActionTableEntry(node) {
			v.addError(path, node.span, unsupportedActionTable)
			return rawActionStep{}, false, true
		}
		if act, matched, ok := v.parseCommandAction(node, path); matched {
			return rawActionStep{action: act}, ok, true
		}
		act, _, ok := v.parseStringAction(node.scalar, node.contentSpan(), path, true, node.fromTOML, node.quoted)
		return rawActionStep{action: act}, ok, true
	case valueArray, valueDefBlock, valueOther:
	}
	return rawActionStep{}, false, false
}

// isActionTableEntry reports whether node is a TOML-style "send-keys: a" step.
func isActionTableEntry(node *valueNode) bool {
	if node.quoted || len(node.cmdTokens) == 0 {
		return false
	}
	name, ok := strings.CutSuffix(node.cmdTokens[0].value, ":")
	if !ok {
		return false
	}
	if len(node.cmdTokens) >= 2 && name != "" {
		return true
	}
	_, noArg := noArgActions[name]
	return noArg || slices.Contains(argActions, name)
}

func (v *validator) parseActionTableNode(node *valueNode, path, name string) (config.Action, bool) {
	if !node.fromTOML {
		v.addError(path, node.span, unsupportedActionTable)
		return config.Action{}, false
	}
	return v.parseActionTable(node, path, name)
}

// singleTokenStep unwraps "(x)" into the step x.
func singleTokenStep(node *valueNode) (*valueNode, bool) {
	if len(node.cmdTokens) != 1 {
		return nil, false
	}
	step := *node
	step.kind = valueScalar
	return &step, true
}

func (v *validator) parseCallAction(node *valueNode, path, name string) (config.Action, bool) {
	if len(node.cmdTokens) == 0 {
		v.addError(path, node.span, fmt.Sprintf("action %q must specify an action", name))
		return config.Action{}, false
	}
	act, matched, ok := v.parseCommandTokens(node.cmdTokens, node.span, path)
	if !matched {
		return v.parseCommandKeys(keysActionName, node.cmdTokens, node.span, path)
	}
	return act, ok
}

func (v *validator) parseCommandAction(node *valueNode, path string) (config.Action, bool, bool) {
	if node.quoted {
		return config.Action{}, false, false
	}
	return v.parseCommandTokens(node.cmdTokens, node.span, path)
}

func (v *validator) parseCommandTokens(cmdTokens []commandToken, fullSpan span, path string) (config.Action, bool, bool) {
	if len(cmdTokens) == 0 || cmdTokens[0].quoted {
		return config.Action{}, false, false
	}
	cmd := cmdTokens[0].value
	args := cmdTokens[1:]
	if act, ok := noArgActions[cmd]; ok {
		if len(args) == 0 {
			return act, true, true
		}
		label := cmd
		if label == "_" {
			label = passthroughActionName
		}
		v.addError(path, fullSpan, label+" action does not accept arguments")
		return config.Action{}, true, false
	}
	switch cmd {
	case keysActionName, sendKeysActionName:
		act, ok := v.parseCommandKeys(cmd, args, fullSpan, path)
		return act, true, ok
	case delayActionName:
		if len(args) != 1 {
			v.addError(path, fullSpan, "delay must contain exactly one duration")
			return config.Action{}, true, false
		}
		d, ok := v.parsePositiveDuration(args[0].value, args[0].span, path, delayActionName)
		return config.NewDelayAction(d), true, ok
	case layerSwitchActionName, layerToggleActionName:
		if len(args) != 1 {
			v.addError(path, fullSpan, cmd+" must contain exactly one layer")
			return config.Action{}, true, false
		}
		layer, ok := v.validateLayerName(args[0].value, args[0].span, path, cmd)
		if !ok {
			return config.Action{}, true, false
		}
		if cmd == layerToggleActionName {
			return config.NewLayerToggleAction(layer), true, true
		}
		return config.NewLayerSwitchAction(layer), true, true
	default:
		return config.Action{}, false, false
	}
}

func (v *validator) parseCommandKeys(cmd string, args []commandToken, fullSpan span, path string) (config.Action, bool) {
	if len(args) == 0 {
		v.addError(path, fullSpan, cmd+" must contain at least one key")
		return config.Action{}, false
	}
	context := ""
	if cmd == sendKeysActionName {
		context = sendKeysActionName
	}
	resolved := make([]keys.Chord, len(args))
	for i, arg := range args {
		tok := defToken{value: arg.value, span: arg.span}
		if !arg.quoted {
			var ok bool
			if tok, ok = v.literalToken(arg.value, arg.span, path); !ok {
				return config.Action{}, false
			}
		}
		chord, ok := v.parseChordToken(tok, path, context, true)
		if !ok {
			return config.Action{}, false
		}
		resolved[i] = chord
	}
	if cmd == sendKeysActionName {
		return config.NewSendKeysAction(resolved...), true
	}
	return config.NewKeysAction(resolved...), true
}

func (v *validator) parseStringAction(value string, sp span, path string, allowSingleKey, allowMultiKey bool, quoted ...bool) (config.Action, bool, bool) {
	if act, ok := noArgActions[value]; ok {
		return act, true, true
	}
	if isDelayShorthand(value) {
		d, ok := v.parsePositiveDuration(value, sp, path, delayActionName)
		return config.NewDelayAction(d), true, ok
	}
	fields := strings.Fields(value)
	if len(fields) >= 2 && !allowMultiKey {
		v.addError(path, sp, `multi-key keys shorthand must be enclosed in parentheses, e.g. "(ctrl c)"`)
		return config.Action{}, true, false
	}
	if !allowSingleKey && len(fields) < 2 {
		return config.Action{}, false, false
	}
	isQuoted := len(quoted) > 0 && quoted[0]
	resolved, ok := v.parseActionKeys([]actionArg{{node: &valueNode{kind: valueScalar, span: sp, content: sp, quoted: isQuoted, fromTOML: allowMultiKey, scalar: value}, path: path}}, sp, path, keysActionName, "")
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

func (v *validator) parseActionTable(node *valueNode, path, actionName string) (config.Action, bool) {
	if len(node.entries) != 1 {
		v.addError(path, node.span, fmt.Sprintf("action %q must contain exactly one action", actionName))
		return config.Action{}, false
	}
	var entry *entryNode
	for _, item := range node.entries {
		entry = item
	}
	kind := entry.key
	kindPath := joinPath(path, kind)
	args := normalizeTableActionArgs(entry.value, kindPath)
	if act, ok := noArgActions[kind]; ok {
		if len(args) != 0 {
			label := kind
			if label == "_" {
				label = passthroughActionName
			}
			v.addError(kindPath, entry.value.span, label+" action does not accept arguments")
			return config.Action{}, false
		}
		return act, true
	}
	switch kind {
	case keysActionName, sendKeysActionName:
		context := ""
		if kind == sendKeysActionName {
			context = sendKeysActionName
		}
		resolved, ok := v.parseActionKeys(args, entry.value.span, kindPath, kind, context)
		if !ok {
			return config.Action{}, false
		}
		if kind == sendKeysActionName {
			return config.NewSendKeysAction(resolved...), true
		}
		return config.NewKeysAction(resolved...), true
	case delayActionName:
		raw, sp, argPath, ok := v.singleStringArg(args, kindPath, entry.value.span, delayActionName, "duration")
		if !ok {
			return config.Action{}, false
		}
		d, ok := v.parsePositiveDuration(raw, sp, argPath, delayActionName)
		if !ok {
			return config.Action{}, false
		}
		return config.NewDelayAction(d), true
	case layerSwitchActionName, layerToggleActionName:
		layer, ok := v.parseLayerTarget(args, kindPath, entry.value.span, kind)
		if !ok {
			return config.Action{}, false
		}
		if kind == layerToggleActionName {
			return config.NewLayerToggleAction(layer), true
		}
		return config.NewLayerSwitchAction(layer), true
	default:
		v.addError(kindPath, entry.keySpan, fmt.Sprintf("unsupported action in %q", actionName))
		return config.Action{}, false
	}
}

func normalizeTableActionArgs(node *valueNode, path string) []actionArg {
	if node.kind == valueArray {
		args := make([]actionArg, len(node.items))
		for i, item := range node.items {
			args[i] = actionArg{node: item, path: indexPath(path, i)}
		}
		return args
	}
	return []actionArg{{node: node, path: path}}
}

func (v *validator) resolveRawActions(rawActions map[string]rawAction, global config.Actions, entries map[string]*entryNode) config.Actions {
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
		flat, ok := v.expandActionSteps(name, raw, func(step rawActionStep) ([]config.Action, bool) {
			if _, inLocal := rawActions[step.ref]; inLocal {
				if visiting[step.ref] {
					v.addError(step.refPath, step.refSpan, fmt.Sprintf("circular action reference %q", step.ref))
					return nil, false
				}
				return resolve(step.ref)
			}
			if globalAct, inGlobal := global[step.ref]; inGlobal {
				return actionSteps(globalAct), true
			}
			v.addError(step.refPath, step.refSpan, fmt.Sprintf("undefined action %q", step.ref))
			return nil, false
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
		if !v.validateMultiPassthrough(flat, joinPath("", name), entries[name].value.span) {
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

func (v *validator) expandActionSteps(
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
		if !v.reserveActionReference(name, step.refPath, step.refSpan, sub, &remaining) {
			return nil, false
		}
		flat = append(flat, sub...)
	}
	if !valid {
		return nil, false
	}
	return flat, true
}

func (v *validator) reserveActionReference(name, path string, sp span, steps []config.Action, remaining *int) bool {
	if len(steps) > *remaining {
		v.addError(path, sp, fmt.Sprintf("action %q exceeds the limit of %d referenced steps", name, maxReferencedActionSteps))
		return false
	}
	budget := maxConfigReferenceCost - v.referenceCost - len(steps)
	for _, step := range steps {
		budget -= len(step.Keys)
		if budget < 0 {
			v.addError(path, sp, fmt.Sprintf("action references exceed the configuration limit of %d expanded steps and keys", maxConfigReferenceCost))
			return false
		}
	}
	v.referenceCost = maxConfigReferenceCost - budget
	*remaining -= len(steps)
	return true
}

func (v *validator) validateMultiPassthrough(steps []config.Action, path string, sp span) bool {
	var count int
	for _, step := range steps {
		if step.Kind == config.PassthroughAction {
			count++
		}
	}
	if count > 1 {
		v.addError(path, sp, "multi-action can contain only one passthrough step")
		return false
	}
	return true
}

func (v *validator) resolveInlineMultiAction(node *valueNode, path, name string) (config.Action, bool) {
	raw := v.parseMultiAction(node.items, node.span, path, name)
	flat, ok := v.expandActionSteps(name, raw, func(step rawActionStep) ([]config.Action, bool) {
		target, ok := v.scope.Lookup(step.ref)
		if !ok {
			v.addError(step.refPath, step.refSpan, fmt.Sprintf("undefined action %q", step.ref))
			return nil, false
		}
		return actionSteps(target), true
	})
	if !ok || !v.validateMultiPassthrough(flat, path, node.span) {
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

func (v *validator) parseActionKeys(args []actionArg, containerSpan span, path, actionName, context string) ([]keys.Chord, bool) {
	if len(args) == 0 {
		v.addError(path, containerSpan, actionName+" must contain at least one key")
		return nil, false
	}
	names := make([]string, len(args))
	spans := make([]span, len(args))
	paths := make([]string, len(args))
	for i, arg := range args {
		if arg.node.kind != valueScalar {
			v.addError(arg.path, arg.node.span, fmt.Sprintf("%s argument at position %d must be a string", actionName, i))
			return nil, false
		}
		names[i] = arg.node.scalar
		spans[i] = arg.node.contentSpan()
		paths[i] = arg.path
	}
	if len(args) == 1 {
		names = strings.Fields(names[0])
		if len(names) == 0 {
			v.addError(args[0].path, args[0].node.span, actionName+" must contain at least one key")
			return nil, false
		}
	}
	resolved := make([]keys.Chord, len(names))
	for i, name := range names {
		errPath := paths[0]
		errSpan := spans[0]
		argNode := args[0].node
		if len(args) > 1 {
			errPath = paths[i]
			errSpan = spans[i]
			argNode = args[i].node
		}
		tok := defToken{value: name, span: errSpan}
		if argNode.fromTOML {
			keyName, err := unescapeRemapKey(name)
			if err != nil {
				v.addError(errPath, errSpan, err.Error())
				return nil, false
			}
			tok = defToken{value: keyName, escaped: keyName != name, span: errSpan}
		} else if !argNode.quoted {
			var ok bool
			if tok, ok = v.literalToken(name, errSpan, errPath); !ok {
				return nil, false
			}
		}
		chord, ok := v.parseChordToken(tok, errPath, context, !argNode.fromTOML)
		if !ok {
			return nil, false
		}
		resolved[i] = chord
	}
	return resolved, true
}

func (v *validator) singleStringArg(args []actionArg, path string, valSpan span, actionName, itemLabel string) (string, span, string, bool) {
	if len(args) != 1 {
		v.addError(path, valSpan, fmt.Sprintf("%s must contain exactly one %s", actionName, itemLabel))
		return "", span{}, "", false
	}
	arg := args[0]
	if arg.node.kind != valueScalar {
		v.addError(arg.path, arg.node.span, actionName+" argument must be a string")
		return "", span{}, "", false
	}
	return arg.node.scalar, arg.node.contentSpan(), arg.path, true
}

func (v *validator) parseLayerTarget(args []actionArg, path string, valSpan span, actionName string) (string, bool) {
	name, sp, argPath, ok := v.singleStringArg(args, path, valSpan, actionName, "layer")
	if !ok {
		return "", false
	}
	return v.validateLayerName(name, sp, argPath, actionName)
}

func (v *validator) validateLayerName(name string, sp span, path, actionName string) (string, bool) {
	if name == "" {
		v.addError(path, sp, actionName+" must specify a layer name")
		return "", false
	}
	if !v.layers[name] {
		v.addError(path, sp, fmt.Sprintf("%s references undefined layer %q", actionName, name))
		return "", false
	}
	return name, true
}

func (v *validator) parsePositiveDuration(raw string, sp span, path, label string) (time.Duration, bool) {
	d, err := time.ParseDuration(raw)
	if err != nil {
		v.addError(path, sp, fmt.Sprintf("invalid %s duration %q", label, raw))
		return 0, false
	}
	if d <= 0 {
		v.addError(path, sp, label+" must be greater than 0")
		return 0, false
	}
	return d, true
}
