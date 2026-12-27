package keyboard

import (
	"cmp"
	"slices"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/keys"
)

type compiledPlan struct {
	passthrough bool
	steps       []actionStep
	switchLayer string
	toggleLayer string
	isMulti     bool
	hasPassKey  bool
}

type compiledBinding struct {
	nextKey  keys.Key
	terminal *compiledPlan
}

type chordBinding struct {
	modifiers keys.Modifiers
	binding   compiledBinding
}

type shiftedDefinition struct {
	condition keys.Chord
	bindings  map[keys.Key]compiledBinding
}

type compiledLayer struct {
	definition         map[keys.Key]compiledBinding
	shiftedDefinitions []shiftedDefinition
	remaps             map[keys.Key][]chordBinding
	taps               *tapNode
}

type compiledConfig struct {
	defaultLayer string
	global       compiledLayer
	layers       map[string]compiledLayer
	shiftKeys    map[keys.Key]struct{}
	hasTaps      bool
	apps         []appMatcher
}

func compareModifiers(a, b keys.Modifiers) int {
	// Match higher total modifier count first, then more side-specific modifiers, then deterministically.
	return cmp.Or(
		cmp.Compare(b.Count(), a.Count()),
		cmp.Compare(b.SpecificCount(), a.SpecificCount()),
		cmp.Compare(a, b),
	)
}

func compileDefinition(
	layers map[string]config.Layer,
	scope config.ActionScope,
	defs config.Bindings,
) map[keys.Key]compiledBinding {
	if len(defs) == 0 {
		return nil
	}
	compiled := make(map[keys.Key]compiledBinding, len(defs))
	for key, binding := range defs {
		compiled[key] = compileBinding(layers, scope, binding)
	}
	return compiled
}

func compileRemaps(
	layers map[string]config.Layer,
	scope config.ActionScope,
	remaps config.Remaps,
) map[keys.Key][]chordBinding {
	if len(remaps) == 0 {
		return nil
	}
	compiled := make(map[keys.Key][]chordBinding, len(remaps))
	for chord, binding := range remaps {
		compiled[chord.Key] = append(compiled[chord.Key], chordBinding{
			modifiers: chord.Modifiers,
			binding:   compileBinding(layers, scope, binding),
		})
	}
	for key, list := range compiled {
		slices.SortFunc(list, func(a, b chordBinding) int {
			return compareModifiers(a.modifiers, b.modifiers)
		})
		compiled[key] = list
	}
	return compiled
}

func shiftKeyCount(key keys.Key) int {
	if key != (keys.Key{}) {
		return 1
	}
	return 0
}

func compareKey(a, b keys.Key) int {
	if result := cmp.Compare(a.ScanCode, b.ScanCode); result != 0 {
		return result
	}
	if a.Extended != b.Extended {
		if !a.Extended {
			return -1
		}
		return 1
	}
	if result := cmp.Compare(a.Wheel, b.Wheel); result != 0 {
		return result
	}
	return cmp.Compare(a.VirtualKeyCode, b.VirtualKeyCode)
}

func compareShiftCondition(a, b keys.Chord) int {
	// Match higher total condition key count first, then more side-specific/non-modifier keys, then deterministically.
	aTotal := a.Modifiers.Count() + shiftKeyCount(a.Key)
	bTotal := b.Modifiers.Count() + shiftKeyCount(b.Key)
	aSpecific := a.Modifiers.SpecificCount() + shiftKeyCount(a.Key)
	bSpecific := b.Modifiers.SpecificCount() + shiftKeyCount(b.Key)
	return cmp.Or(
		cmp.Compare(bTotal, aTotal),
		cmp.Compare(bSpecific, aSpecific),
		cmp.Compare(a.Modifiers, b.Modifiers),
		compareKey(a.Key, b.Key),
	)
}

func compileShiftedDefinitions(
	layers map[string]config.Layer,
	scope config.ActionScope,
	defs config.ShiftedDefinitions,
	shiftKeys map[keys.Key]struct{},
) []shiftedDefinition {
	if len(defs) == 0 {
		return nil
	}
	compiled := make([]shiftedDefinition, 0, len(defs))
	for cond, bindings := range defs {
		if cond.Key != (keys.Key{}) {
			shiftKeys[cond.Key] = struct{}{}
		}
		compiled = append(compiled, shiftedDefinition{
			condition: cond,
			bindings:  compileDefinition(layers, scope, bindings),
		})
	}
	slices.SortFunc(compiled, func(a, b shiftedDefinition) int {
		return compareShiftCondition(a.condition, b.condition)
	})
	return compiled
}

func compileBinding(layers map[string]config.Layer, scope config.ActionScope, binding config.Binding) compiledBinding {
	switch binding.Kind {
	case config.RemapKey:
		if binding.Destination.Key == (keys.Key{}) {
			return compiledBinding{terminal: &compiledPlan{passthrough: true}}
		}
		if binding.Destination.Modifiers != 0 {
			modKeys := binding.Destination.Modifiers.Keys()
			target := make([]keys.Key, 0, len(modKeys)+1)
			target = append(target, modKeys...)
			target = append(target, binding.Destination.Key)
			return compiledBinding{terminal: &compiledPlan{
				steps: []actionStep{{keys: target}},
			}}
		}
		return compiledBinding{nextKey: binding.Destination.Key}
	case config.ActionReference:
		action, ok := scope.Lookup(binding.ActionName)
		if !ok {
			return compiledBinding{terminal: &compiledPlan{passthrough: true}}
		}
		return compileActionBinding(layers, action)
	case config.InlineAction:
		return compileActionBinding(layers, binding.Action)
	default:
		return compiledBinding{terminal: &compiledPlan{passthrough: true}}
	}
}

func compileActionBinding(layers map[string]config.Layer, action config.Action) compiledBinding {
	plan := compiledPlan{isMulti: action.Kind == config.MultiAction}
	var passthroughCount int
	if !appendActionSteps(layers, action, &plan, &passthroughCount) {
		return compiledBinding{terminal: &compiledPlan{passthrough: true}}
	}
	return compiledBinding{terminal: &plan}
}

func appendActionSteps(layers map[string]config.Layer, action config.Action, plan *compiledPlan, passthroughCount *int) bool {
	switch action.Kind {
	case config.NoopAction:
		return true
	case config.PauseAction, config.ResumeAction:
		plan.steps = append(plan.steps, actionStep{control: action.Kind})
		return true
	case config.ClipboardAction, config.ClipboardClearAction, config.ClipboardSaveAction, config.ClipboardRestoreAction, config.ClipboardSwapAction:
		return appendClipboardStep(action, plan)
	case config.ExitAction:
		plan.steps = append(plan.steps, actionStep{control: action.Kind})
		plan.switchLayer = ""
		plan.toggleLayer = ""
		return true
	case config.PassthroughAction:
		*passthroughCount++
		if *passthroughCount > 1 {
			return false
		}
		plan.steps = append(plan.steps, actionStep{passthroughKey: true})
		plan.hasPassKey = true
		return true
	case config.KeysAction:
		if len(action.Keys) == 0 {
			return false
		}
		plan.steps = append(plan.steps, actionStep{keys: expandHoldChords(action.Keys)})
		return true
	case config.SendKeysAction:
		plan.steps = append(plan.steps, actionStep{taps: slices.Clone(action.Keys)})
		return true
	case config.UnicodeAction:
		if action.Text == "" {
			return false
		}
		plan.steps = append(plan.steps, actionStep{text: action.Text})
		return true
	case config.WheelAction:
		if !keys.IsWheel(action.Wheel) || action.WheelDelta <= 0 {
			return false
		}
		plan.steps = append(plan.steps, actionStep{wheelKey: action.Wheel, wheelDelta: action.WheelDelta})
		return true
	case config.DelayAction:
		if action.Delay <= 0 {
			return false
		}
		plan.steps = append(plan.steps, actionStep{delay: action.Delay})
		return true
	case config.LayerSwitchAction:
		if _, ok := layers[action.Layer]; action.Layer == "" || !ok {
			return false
		}
		plan.switchLayer = action.Layer
		return true
	case config.LayerToggleAction:
		if _, ok := layers[action.Layer]; action.Layer == "" || !ok {
			return false
		}
		plan.toggleLayer = action.Layer
		return true
	case config.MultiAction:
		if len(action.Actions) == 0 {
			return false
		}
		for _, sub := range action.Actions {
			if !appendActionSteps(layers, sub, plan, passthroughCount) {
				return false
			}
			if len(plan.steps) > 0 && plan.steps[len(plan.steps)-1].control == config.ExitAction {
				break
			}
		}
		return true
	default:
		return false
	}
}

func appendClipboardStep(action config.Action, plan *compiledPlan) bool {
	if action.Kind == config.ClipboardAction {
		if action.Text == "" {
			plan.steps = append(plan.steps, actionStep{clipboard: config.ClipboardClearAction})
			return true
		}
		plan.steps = append(plan.steps, actionStep{
			clipboard:     config.ClipboardAction,
			clipboardText: action.Text,
		})
		return true
	}
	if action.Kind == config.ClipboardClearAction {
		plan.steps = append(plan.steps, actionStep{clipboard: config.ClipboardClearAction})
		return true
	}
	maxIDs := 1
	if action.Kind == config.ClipboardSwapAction {
		maxIDs = 2
	}
	if len(action.ClipboardIDs) > maxIDs || slices.Contains(action.ClipboardIDs, "") {
		return false
	}
	plan.steps = append(plan.steps, actionStep{
		clipboard:    action.Kind,
		clipboardIDs: slices.Clone(action.ClipboardIDs),
	})
	return true
}

// expandHoldChords flattens chords into the keys to hold, adding each missing
// modifier once before the key that needs it.
func expandHoldChords(chords []keys.Chord) []keys.Key {
	result := make([]keys.Key, 0, len(chords))
	var heldMods keys.Modifiers
	for _, chord := range chords {
		result, heldMods = appendMissingModifiers(result, heldMods, chord.Modifiers)
		result = append(result, chord.Key)
		if mod, ok := keys.ModifierOf(chord.Key); ok {
			heldMods |= mod
		}
	}
	return result
}

func appendMissingModifiers(result []keys.Key, heldMods, req keys.Modifiers) ([]keys.Key, keys.Modifiers) {
	if _, satisfied := heldMods.Match(req); satisfied {
		return result, heldMods
	}
	for _, modKey := range req.Keys() {
		mod, _ := keys.ModifierOf(modKey)
		if heldMods.Contains(mod) {
			continue
		}
		result = append(result, modKey)
		heldMods |= mod
	}
	return result, heldMods
}

func compileLayer(
	layers map[string]config.Layer,
	layer config.Layer,
	scope config.ActionScope,
	shiftKeys map[keys.Key]struct{},
) compiledLayer {
	return compiledLayer{
		definition:         compileDefinition(layers, scope, layer.Definition),
		shiftedDefinitions: compileShiftedDefinitions(layers, scope, layer.ShiftedDefinitions, shiftKeys),
		remaps:             compileRemaps(layers, scope, layer.Remaps),
		taps:               compileTaps(layer.Taps, layer.TapDances, layers, scope),
	}
}

func compileConfig(cfg config.Config) compiledConfig {
	shiftKeys := make(map[keys.Key]struct{})
	globalScope := config.NewActionScope(nil, cfg.Global.Actions)
	globalLayer := compileLayer(cfg.Layers, cfg.Global, globalScope, shiftKeys)
	hasTaps := globalLayer.taps != nil
	compiled := compiledConfig{
		defaultLayer: cfg.DefaultLayer,
		global:       globalLayer,
		layers:       make(map[string]compiledLayer, len(cfg.Layers)),
		apps:         compileApps(cfg.Apps, cfg.Layers),
	}
	for name, layer := range cfg.Layers {
		layerScope := config.NewActionScope(layer.Actions, cfg.Global.Actions)
		cl := compileLayer(cfg.Layers, layer, layerScope, shiftKeys)
		if cl.taps != nil {
			hasTaps = true
		}
		compiled.layers[name] = cl
	}
	compiled.hasTaps = hasTaps
	if len(shiftKeys) > 0 {
		compiled.shiftKeys = shiftKeys
	}
	return compiled
}

// ReplaceConfig installs a snapshot for subsequent key presses.
func (k *SimulatedKeyboard) ReplaceConfig(cfg config.Config) {
	compiled := compileConfig(cfg)

	k.mu.Lock()
	k.cancelAllTapTrackers()
	previous := k.config
	k.config = compiled
	base := k.layers.base
	k.layers.prune(compiled.layers)
	// Keep a manual layer-switch unless its layer or the application's rule changed.
	// Selecting a layer expires delayed switches, so a removed base layer that the
	// application's layer hides must not select it again.
	if k.layers.base != base && k.layers.app == "" || compiled.matchApp(k.focused).layerName() != previous.matchApp(k.focused).layerName() {
		k.layers.selectApp(compiled.matchApp(k.focused).layerName(), k.layers.nextSeq())
	}
	k.mu.Unlock()
}
