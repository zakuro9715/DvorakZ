package parser

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/config/diag"
	"github.com/zakuro9715/DvorakZ/config/parser/internal/ast"
	"github.com/zakuro9715/DvorakZ/keys"
)

type actionArg struct {
	node *ast.ValueNode
	path string
}

type textArg struct {
	value string
	span  ast.Span
	path  string
}

type rawActionStep struct {
	action  config.Action
	ref     string
	refPath string
	refSpan ast.Span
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
	keyWord                  = "key"
)

var argActions = []string{
	ast.KeysActionName,
	ast.SendKeysActionName,
	ast.UnicodeActionName,
	ast.WheelActionName,
	ast.DelayActionName,
	ast.LayerSwitchActionName,
	ast.LayerToggleActionName,
	ast.ClipboardActionName,
	ast.ClipboardSaveActionName,
	ast.ClipboardRestoreActionName,
	ast.ClipboardSwapActionName,
}

var noArgActions = map[string]config.Action{
	ast.NoopActionName:           config.NewNoopAction(),
	ast.ExitActionName:           config.NewExitAction(),
	ast.PauseActionName:          config.NewPauseAction(),
	ast.ResumeActionName:         config.NewResumeAction(),
	ast.PassthroughActionName:    config.NewPassthroughAction(),
	ast.PassthroughShorthand:     config.NewPassthroughAction(),
	ast.ClipboardClearActionName: config.NewClipboardClearAction(),
}

var optionalArgClipboardActions = map[string]func(...string) config.Action{
	ast.ClipboardSaveActionName:    config.NewClipboardSaveAction,
	ast.ClipboardRestoreActionName: config.NewClipboardRestoreAction,
	ast.ClipboardSwapActionName:    config.NewClipboardSwapAction,
}

func (v *validator) addError(path string, sp ast.Span, message string) {
	at := v.rootSource.Location(0, 1)
	if sp.Valid() {
		at = sp.Location()
	}
	v.issues = append(v.issues, diag.NewFieldError(at, path, message))
}

// addRequiredError reports a missing setting. Other environments may never occur in
// practice, so settings missing only there are ignored.
func (v *validator) addRequiredError(path string, sp ast.Span, message string) {
	if !v.otherEnv {
		v.addError(path, sp, message)
	}
}

func (v *validator) parseActions(entry *ast.EntryNode, path string, global config.Actions) config.Actions {
	if entry == nil {
		return make(config.Actions)
	}
	if entry.Value.Kind != ast.ValueTable {
		v.addError(path, entry.Value.Span, path+" must be a "+entry.Value.SyntaxTerm("table", "block"))
		return make(config.Actions)
	}
	rawActions := make(map[string]rawAction, len(entry.Value.Entries))
	for _, name := range slices.Sorted(maps.Keys(entry.Value.Entries)) {
		item := entry.Value.Entries[name]
		rawActions[name] = v.parseRawAction(item.Value, ast.JoinPath(path, name), name)
	}
	return v.resolveRawActions(rawActions, global, entry.Value.Entries)
}

func (v *validator) parseRawAction(node *ast.ValueNode, actionPath, name string) rawAction {
	if node.Kind == ast.ValueArray {
		return v.parseMultiAction(node.Items, node.Span, actionPath, name)
	}
	step, ok, matched := v.parseActionStep(node, actionPath, name)
	if !matched {
		v.addError(actionPath, node.Span, fmt.Sprintf("action %q must be %s", name, node.SyntaxTerm("a "+tomlBindingTypes, "an action or multi-action")))
		return rawAction{invalid: true}
	}
	if !ok {
		return rawAction{invalid: true}
	}
	return rawAction{steps: []rawActionStep{step}}
}

func (v *validator) parseMultiAction(items []*ast.ValueNode, containerSpan ast.Span, actionPath, name string) rawAction {
	if len(items) == 0 {
		v.addError(actionPath, containerSpan, fmt.Sprintf("action %q must contain at least one action", name))
		return rawAction{multi: true, invalid: true}
	}
	steps := make([]rawActionStep, 0, len(items))
	invalid := false
	for i, elem := range items {
		elemPath := ast.IndexPath(actionPath, i)
		step, ok, matched := v.parseActionStep(elem, elemPath, name)
		if !matched {
			v.addError(elemPath, elem.Span, fmt.Sprintf("action %q element at position %d must be a %s", name, i, elem.SyntaxTerm("string or table", "single action")))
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

func (v *validator) parseActionStep(node *ast.ValueNode, path, name string) (rawActionStep, bool, bool) {
	switch node.Kind {
	case ast.ValueTable:
		act, ok := v.parseActionTableNode(node, path, name)
		return rawActionStep{action: act}, ok, true
	case ast.ValueCall:
		if step, ok := singleTokenStep(node); ok {
			return v.parseActionStep(step, path, name)
		}
		act, ok := v.parseCallAction(node, path, name)
		return rawActionStep{action: act}, ok, true
	case ast.ValueScalar:
		if refName, isRef := strings.CutPrefix(node.Scalar, "@"); isRef && (node.Quoted || len(node.CmdTokens) <= 1) {
			if refName == "" {
				v.addError(path, node.ContentSpan(), fmt.Sprintf("undefined action %q", ""))
				return rawActionStep{}, false, true
			}
			return rawActionStep{ref: refName, refPath: path, refSpan: node.ContentSpan()}, true, true
		}
		if isActionTableEntry(node) {
			v.addError(path, node.Span, unsupportedActionTable)
			return rawActionStep{}, false, true
		}
		if act, matched, ok := v.parseCommandAction(node, path); matched {
			return rawActionStep{action: act}, ok, true
		}
		if len(node.CmdTokens) > 1 {
			v.addMultiKeyError(path, node.Span)
			return rawActionStep{}, false, true
		}
		act, _, ok := v.parseStringAction(node.Scalar, node.ContentSpan(), path, true, node.FromTOML, node.Quoted)
		return rawActionStep{action: act}, ok, true
	case ast.ValueArray, ast.ValueDefBlock, ast.ValueOther:
	}
	return rawActionStep{}, false, false
}

// isActionTableEntry reports whether node is a TOML-style "send-keys: a" step.
func isActionTableEntry(node *ast.ValueNode) bool {
	if node.Quoted || len(node.CmdTokens) == 0 {
		return false
	}
	name, ok := strings.CutSuffix(node.CmdTokens[0].Value, ":")
	if !ok {
		return false
	}
	if len(node.CmdTokens) >= 2 && name != "" {
		return true
	}
	_, noArg := noArgActions[name]
	return noArg || slices.Contains(argActions, name)
}

func (v *validator) parseActionTableNode(node *ast.ValueNode, path, name string) (config.Action, bool) {
	if !node.FromTOML {
		v.addError(path, node.Span, unsupportedActionTable)
		return config.Action{}, false
	}
	return v.parseActionTable(node, path, name)
}

// singleTokenStep unwraps "(x)" into the step x.
func singleTokenStep(node *ast.ValueNode) (*ast.ValueNode, bool) {
	if len(node.CmdTokens) != 1 {
		return nil, false
	}
	step := *node
	step.Kind = ast.ValueScalar
	return &step, true
}

func (v *validator) parseCallAction(node *ast.ValueNode, path, name string) (config.Action, bool) {
	if len(node.CmdTokens) == 0 {
		v.addError(path, node.Span, fmt.Sprintf("action %q must specify an action", name))
		return config.Action{}, false
	}
	act, matched, ok := v.parseCommandTokens(node.CmdTokens, node.Span, path)
	if !matched {
		return v.parseCommandKeys(ast.KeysActionName, node.CmdTokens, node.Span, path)
	}
	return act, ok
}

func (v *validator) parseCommandAction(node *ast.ValueNode, path string) (config.Action, bool, bool) {
	if node.Quoted {
		return config.Action{}, false, false
	}
	return v.parseCommandTokens(node.CmdTokens, node.Span, path)
}

func (v *validator) parseCommandTokens(cmdTokens []ast.CommandToken, fullSpan ast.Span, path string) (config.Action, bool, bool) {
	if len(cmdTokens) == 0 || cmdTokens[0].Quoted {
		return config.Action{}, false, false
	}
	cmd := cmdTokens[0].Value
	args := cmdTokens[1:]
	if act, matched, ok := v.buildNoArgAction(cmd, len(args) > 0, fullSpan, path); matched {
		return act, true, ok
	}
	switch cmd {
	case ast.KeysActionName, ast.SendKeysActionName:
		act, ok := v.parseCommandKeys(cmd, args, fullSpan, path)
		return act, true, ok
	case ast.UnicodeActionName:
		texts := make([]textArg, len(args))
		for i, arg := range args {
			texts[i] = textArg{value: arg.Value, span: arg.Span, path: path}
		}
		act, ok := v.buildUnicodeAction(texts, fullSpan, path)
		return act, true, ok
	case ast.WheelActionName:
		act, ok := v.parseWheelCommand(args, fullSpan, path)
		return act, true, ok
	case ast.DelayActionName:
		if len(args) != 1 {
			v.addError(path, fullSpan, "delay must contain exactly one duration")
			return config.Action{}, true, false
		}
		d, ok := v.parsePositiveDuration(args[0].Value, args[0].Span, path, ast.DelayActionName)
		return config.NewDelayAction(d), true, ok
	case ast.LayerSwitchActionName, ast.LayerToggleActionName:
		if len(args) != 1 {
			v.addError(path, fullSpan, cmd+" must contain exactly one layer")
			return config.Action{}, true, false
		}
		act, ok := v.buildLayerAction(cmd, args[0].Value, args[0].Span, path)
		return act, true, ok
	case ast.ClipboardActionName, ast.ClipboardSaveActionName, ast.ClipboardRestoreActionName, ast.ClipboardSwapActionName:
		act, ok := v.parseCommandClipboard(cmd, args, fullSpan, path)
		return act, true, ok
	default:
		return config.Action{}, false, false
	}
}

func (v *validator) buildNoArgAction(kind string, hasArgs bool, sp ast.Span, path string) (config.Action, bool, bool) {
	act, ok := noArgActions[kind]
	if !ok {
		return config.Action{}, false, false
	}
	if hasArgs {
		label := kind
		if label == ast.PassthroughShorthand {
			label = ast.PassthroughActionName
		}
		v.addError(path, sp, label+" action does not accept arguments")
		return config.Action{}, true, false
	}
	return act, true, true
}

func keysActionContext(kind string) string {
	if kind == ast.SendKeysActionName {
		return ast.SendKeysActionName
	}
	return ""
}

func buildKeysAction(kind string, chords []keys.Chord) config.Action {
	if kind == ast.SendKeysActionName {
		return config.NewSendKeysAction(chords...)
	}
	return config.NewKeysAction(chords...)
}

func (v *validator) buildLayerAction(kind, name string, sp ast.Span, path string) (config.Action, bool) {
	layer, ok := v.validateLayerName(name, sp, path, kind)
	if !ok {
		return config.Action{}, false
	}
	if kind == ast.LayerToggleActionName {
		return config.NewLayerToggleAction(layer), true
	}
	return config.NewLayerSwitchAction(layer), true
}

func (v *validator) buildUnicodeAction(args []textArg, fullSpan ast.Span, path string) (config.Action, bool) {
	var text strings.Builder
	for _, arg := range args {
		decoded, ok := decodeCodePoint(arg.value)
		if !ok {
			v.addError(arg.path, arg.span, fmt.Sprintf("invalid code point %q", arg.value))
			return config.Action{}, false
		}
		if strings.ContainsFunc(decoded, unicode.IsControl) {
			v.addError(arg.path, arg.span, ast.UnicodeActionName+" must not contain control characters")
			return config.Action{}, false
		}
		text.WriteString(decoded)
	}
	if text.Len() == 0 {
		v.addError(path, fullSpan, ast.UnicodeActionName+" must contain at least one character")
		return config.Action{}, false
	}
	return config.NewUnicodeAction(text.String()), true
}

// decodeCodePoint converts U+ notation to its character and returns other text unchanged.
func decodeCodePoint(value string) (string, bool) {
	digits, found := strings.CutPrefix(value, "U+")
	if !found || digits == "" || strings.Trim(digits, "0123456789abcdefABCDEF") != "" {
		return value, true
	}
	code, err := strconv.ParseInt(digits, 16, 32)
	if err != nil || !utf8.ValidRune(rune(code)) {
		return "", false
	}
	return string(rune(code)), true
}

func (v *validator) parseCommandKeys(cmd string, args []ast.CommandToken, fullSpan ast.Span, path string) (config.Action, bool) {
	if len(args) == 0 {
		v.addError(path, fullSpan, cmd+" must contain at least one key")
		return config.Action{}, false
	}
	context := keysActionContext(cmd)
	resolved := make([]keys.Chord, len(args))
	for i, arg := range args {
		chord, ok := v.parseChordArg(arg.Value, arg.Span, path, context, false, arg.Quoted)
		if !ok {
			return config.Action{}, false
		}
		resolved[i] = chord
	}
	return buildKeysAction(cmd, resolved), true
}

func (v *validator) addMultiKeyError(path string, sp ast.Span) {
	v.addError(path, sp, `multi-key keys shorthand must be enclosed in parentheses, e.g. "(ctrl c)"`)
}

func (v *validator) parseStringAction(value string, sp ast.Span, path string, allowSingleKey, allowMultiKey, quoted bool) (config.Action, bool, bool) {
	if act, ok := noArgActions[value]; ok {
		return act, true, true
	}
	if ctor, ok := optionalArgClipboardActions[value]; ok {
		return ctor(), true, true
	}
	if ast.IsDelayShorthand(value) {
		d, ok := v.parsePositiveDuration(value, sp, path, ast.DelayActionName)
		return config.NewDelayAction(d), true, ok
	}
	fields := strings.Fields(value)
	if len(fields) >= 2 && !allowMultiKey {
		v.addMultiKeyError(path, sp)
		return config.Action{}, true, false
	}
	if !allowSingleKey && len(fields) < 2 {
		return config.Action{}, false, false
	}
	if len(fields) == 0 {
		v.addError(path, sp, ast.KeysActionName+" must contain at least one key")
		return config.Action{}, true, false
	}
	resolved := make([]keys.Chord, len(fields))
	for i, field := range fields {
		chord, ok := v.parseChordArg(field, sp, path, "", allowMultiKey, quoted)
		if !ok {
			return config.Action{}, true, false
		}
		resolved[i] = chord
	}
	return config.NewKeysAction(resolved...), true, true
}

func (v *validator) parseActionTable(node *ast.ValueNode, path, actionName string) (config.Action, bool) {
	if len(node.Entries) == 0 {
		v.addRequiredError(path, node.Span, fmt.Sprintf("action %q must contain exactly one action", actionName))
		// Keep the name defined in other environments so references to it stay valid.
		return noArgActions[ast.NoopActionName], v.otherEnv
	}
	if len(node.Entries) != 1 {
		v.addError(path, node.Span, fmt.Sprintf("action %q must contain exactly one action", actionName))
		return config.Action{}, false
	}
	var entry *ast.EntryNode
	for _, item := range node.Entries {
		entry = item
	}
	kind := entry.Key
	kindPath := ast.JoinPath(path, kind)
	args := normalizeTableActionArgs(entry.Value, kindPath)
	if act, matched, ok := v.buildNoArgAction(kind, len(args) != 0, entry.Value.Span, kindPath); matched {
		return act, ok
	}
	switch kind {
	case ast.KeysActionName, ast.SendKeysActionName:
		resolved, ok := v.parseActionKeys(args, entry.Value.Span, kindPath, kind, keysActionContext(kind))
		if !ok {
			return config.Action{}, false
		}
		return buildKeysAction(kind, resolved), true
	case ast.UnicodeActionName:
		texts := make([]textArg, len(args))
		for i, arg := range args {
			if arg.node.Kind != ast.ValueScalar {
				v.addError(arg.path, arg.node.Span, fmt.Sprintf("%s argument at position %d must be a string", kind, i))
				return config.Action{}, false
			}
			texts[i] = textArg{value: arg.node.Scalar, span: arg.node.ContentSpan(), path: arg.path}
		}
		return v.buildUnicodeAction(texts, entry.Value.Span, kindPath)
	case ast.WheelActionName:
		return v.parseWheelTable(args, entry.Value.Span, kindPath)
	case ast.DelayActionName:
		raw, sp, argPath, ok := v.singleStringArg(args, kindPath, entry.Value.Span, ast.DelayActionName, "duration")
		if !ok {
			return config.Action{}, false
		}
		d, ok := v.parsePositiveDuration(raw, sp, argPath, ast.DelayActionName)
		if !ok {
			return config.Action{}, false
		}
		return config.NewDelayAction(d), true
	case ast.LayerSwitchActionName, ast.LayerToggleActionName:
		name, sp, argPath, ok := v.singleStringArg(args, kindPath, entry.Value.Span, kind, "layer")
		if !ok {
			return config.Action{}, false
		}
		return v.buildLayerAction(kind, name, sp, argPath)
	case ast.ClipboardActionName, ast.ClipboardSaveActionName, ast.ClipboardRestoreActionName, ast.ClipboardSwapActionName:
		return v.parseClipboardActionTable(kind, args, entry.Value.Span, kindPath)
	default:
		v.addError(kindPath, entry.KeySpan, fmt.Sprintf("unsupported action in %q", actionName))
		return config.Action{}, false
	}
}

func normalizeTableActionArgs(node *ast.ValueNode, path string) []actionArg {
	if node.Kind == ast.ValueArray {
		args := make([]actionArg, len(node.Items))
		for i, item := range node.Items {
			args[i] = actionArg{node: item, path: ast.IndexPath(path, i)}
		}
		return args
	}
	return []actionArg{{node: node, path: path}}
}

func (v *validator) resolveRawActions(rawActions map[string]rawAction, global config.Actions, entries map[string]*ast.EntryNode) config.Actions {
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
			if v.standalone {
				return nil, true
			}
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
		if !v.validateMultiPassthrough(flat, ast.JoinPath("", name), entries[name].Value.Span) {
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

func (v *validator) reserveActionReference(name, path string, sp ast.Span, steps []config.Action, remaining *int) bool {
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

func (v *validator) validateMultiPassthrough(steps []config.Action, path string, sp ast.Span) bool {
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

func (v *validator) resolveInlineMultiAction(node *ast.ValueNode, path, name string) (config.Action, bool) {
	raw := v.parseMultiAction(node.Items, node.Span, path, name)
	flat, ok := v.expandActionSteps(name, raw, func(step rawActionStep) ([]config.Action, bool) {
		if v.standalone {
			return nil, true
		}
		target, ok := v.scope.Lookup(step.ref)
		if !ok {
			v.addError(step.refPath, step.refSpan, fmt.Sprintf("undefined action %q", step.ref))
			return nil, false
		}
		return actionSteps(target), true
	})
	if !ok || !v.validateMultiPassthrough(flat, path, node.Span) {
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

func (v *validator) parseActionKeys(args []actionArg, containerSpan ast.Span, path, actionName, context string) ([]keys.Chord, bool) {
	if len(args) == 0 {
		v.addError(path, containerSpan, actionName+" must contain at least one key")
		return nil, false
	}
	names := make([]string, len(args))
	spans := make([]ast.Span, len(args))
	paths := make([]string, len(args))
	for i, arg := range args {
		if arg.node.Kind != ast.ValueScalar {
			v.addError(arg.path, arg.node.Span, fmt.Sprintf("%s argument at position %d must be a string", actionName, i))
			return nil, false
		}
		names[i] = arg.node.Scalar
		spans[i] = arg.node.ContentSpan()
		paths[i] = arg.path
	}
	if len(args) == 1 {
		names = strings.Fields(names[0])
		if len(names) == 0 {
			v.addError(args[0].path, args[0].node.Span, actionName+" must contain at least one key")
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
		chord, ok := v.parseChordArg(name, errSpan, errPath, context, argNode.FromTOML, argNode.Quoted)
		if !ok {
			return nil, false
		}
		resolved[i] = chord
	}
	return resolved, true
}

func (v *validator) singleStringArg(args []actionArg, path string, valSpan ast.Span, actionName, itemLabel string) (string, ast.Span, string, bool) {
	if len(args) != 1 {
		v.addError(path, valSpan, fmt.Sprintf("%s must contain exactly one %s", actionName, itemLabel))
		return "", ast.Span{}, "", false
	}
	arg := args[0]
	if arg.node.Kind != ast.ValueScalar {
		v.addError(arg.path, arg.node.Span, actionName+" argument must be a string")
		return "", ast.Span{}, "", false
	}
	return arg.node.Scalar, arg.node.ContentSpan(), arg.path, true
}

func (v *validator) validateLayerName(name string, sp ast.Span, path, actionName string) (string, bool) {
	if name == "" {
		v.addError(path, sp, actionName+" must specify a layer name")
		return "", false
	}
	if !v.standalone && !v.layers[name] {
		v.addError(path, sp, fmt.Sprintf("%s references undefined layer %q", actionName, name))
		return "", false
	}
	return name, true
}

func (v *validator) parsePositiveDuration(raw string, sp ast.Span, path, label string) (time.Duration, bool) {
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

func (v *validator) parseCommandClipboard(cmd string, args []ast.CommandToken, fullSpan ast.Span, path string) (config.Action, bool) {
	if cmd == ast.ClipboardActionName {
		if len(args) != 1 {
			v.addError(path, fullSpan, "clipboard must contain exactly one text")
			return config.Action{}, false
		}
		if args[0].Value == "" {
			return config.NewClipboardClearAction(), true
		}
		return config.NewClipboardAction(args[0].Value), true
	}
	maxArgs := 1
	if cmd == ast.ClipboardSwapActionName {
		maxArgs = 2
	}
	if len(args) > maxArgs {
		v.addClipboardMaxArgsError(path, fullSpan, cmd, maxArgs)
		return config.Action{}, false
	}
	ids := make([]string, len(args))
	for i, arg := range args {
		if arg.Value == "" {
			v.addError(path, arg.Span, cmd+" clipboard ID must not be empty")
			return config.Action{}, false
		}
		ids[i] = arg.Value
	}
	return optionalArgClipboardActions[cmd](ids...), true
}

func (v *validator) parseClipboardActionTable(kind string, args []actionArg, valSpan ast.Span, kindPath string) (config.Action, bool) {
	if kind == ast.ClipboardActionName {
		text, _, _, ok := v.singleStringArg(args, kindPath, valSpan, ast.ClipboardActionName, "text")
		if !ok {
			return config.Action{}, false
		}
		if text == "" {
			return config.NewClipboardClearAction(), true
		}
		return config.NewClipboardAction(text), true
	}
	maxArgs := 1
	if kind == ast.ClipboardSwapActionName {
		maxArgs = 2
	}
	ids, ok := v.parseClipboardIDs(args, valSpan, kindPath, kind, maxArgs)
	if !ok {
		return config.Action{}, false
	}
	return optionalArgClipboardActions[kind](ids...), true
}

func (v *validator) parseClipboardIDs(args []actionArg, valSpan ast.Span, path, actionName string, maxArgs int) ([]string, bool) {
	if len(args) > maxArgs {
		v.addClipboardMaxArgsError(path, valSpan, actionName, maxArgs)
		return nil, false
	}
	ids := make([]string, len(args))
	for i, arg := range args {
		if arg.node.Kind != ast.ValueScalar {
			v.addError(arg.path, arg.node.Span, actionName+" argument must be a string")
			return nil, false
		}
		if arg.node.Scalar == "" {
			v.addError(arg.path, arg.node.ContentSpan(), actionName+" clipboard ID must not be empty")
			return nil, false
		}
		ids[i] = arg.node.Scalar
	}
	return ids, true
}

func (v *validator) addClipboardMaxArgsError(path string, sp ast.Span, actionName string, maxArgs int) {
	if maxArgs == 1 {
		v.addError(path, sp, actionName+" accepts at most 1 clipboard ID")
		return
	}
	v.addError(path, sp, fmt.Sprintf("%s accepts at most %d clipboard IDs", actionName, maxArgs))
}

func (v *validator) parseWheelCommand(args []ast.CommandToken, fullSpan ast.Span, path string) (config.Action, bool) {
	words := make([]string, len(args))
	spans := make([]ast.Span, len(args))
	paths := make([]string, len(args))
	for i, arg := range args {
		words[i] = arg.Value
		spans[i] = arg.Span
		paths[i] = path
	}
	return v.buildWheelAction(words, spans, paths, fullSpan, path)
}

func (v *validator) parseWheelTable(args []actionArg, containerSpan ast.Span, path string) (config.Action, bool) {
	words := make([]string, len(args))
	spans := make([]ast.Span, len(args))
	paths := make([]string, len(args))
	for i, arg := range args {
		if arg.node.Kind != ast.ValueScalar {
			v.addError(arg.path, arg.node.Span, fmt.Sprintf("wheel argument at position %d must be a string", i))
			return config.Action{}, false
		}
		words[i] = arg.node.Scalar
		spans[i] = arg.node.ContentSpan()
		paths[i] = arg.path
	}
	if len(args) == 1 {
		words = strings.Fields(words[0])
		if len(words) == 0 {
			v.addError(args[0].path, args[0].node.Span, "wheel must specify a direction")
			return config.Action{}, false
		}
		spans = make([]ast.Span, len(words))
		paths = make([]string, len(words))
		for i := range words {
			spans[i] = args[0].node.ContentSpan()
			paths[i] = args[0].path
		}
	}
	return v.buildWheelAction(words, spans, paths, containerSpan, path)
}

func (v *validator) buildWheelAction(words []string, spans []ast.Span, paths []string, containerSpan ast.Span, path string) (config.Action, bool) {
	if len(words) == 0 {
		v.addError(path, containerSpan, "wheel must specify a direction")
		return config.Action{}, false
	}
	if len(words) > 2 {
		v.addError(path, containerSpan, "wheel accepts at most direction and amount")
		return config.Action{}, false
	}
	dir, ok := parseWheelDirection(words[0])
	if !ok {
		v.addError(paths[0], spans[0], fmt.Sprintf("wheel direction must be \"up\", \"down\", \"left\", or \"right\", got %q", words[0]))
		return config.Action{}, false
	}
	delta := config.DefaultWheelDelta
	if len(words) == 2 {
		amount, err := strconv.ParseFloat(words[1], 64)
		if err != nil || math.IsNaN(amount) || math.IsInf(amount, 0) || amount <= 0 {
			v.addError(paths[1], spans[1], fmt.Sprintf("wheel amount must be a positive number, got %q", words[1]))
			return config.Action{}, false
		}
		scaled := math.Round(amount * float64(config.DefaultWheelDelta))
		if scaled < 1 {
			v.addError(paths[1], spans[1], fmt.Sprintf("wheel amount %q is too small", words[1]))
			return config.Action{}, false
		}
		if scaled > math.MaxInt16 {
			v.addError(paths[1], spans[1], fmt.Sprintf("wheel amount %q is too large", words[1]))
			return config.Action{}, false
		}
		delta = int32(scaled)
	}
	return config.NewWheelAction(keys.Key{Wheel: dir}, delta), true
}

func parseWheelDirection(name string) (keys.WheelDirection, bool) {
	switch strings.ToLower(name) {
	case "up":
		return keys.WheelUp, true
	case "down":
		return keys.WheelDown, true
	case "left":
		return keys.WheelLeft, true
	case "right":
		return keys.WheelRight, true
	default:
		return 0, false
	}
}
