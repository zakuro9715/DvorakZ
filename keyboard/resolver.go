package keyboard

import (
	"time"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/keys"
)

type stage struct {
	definition         map[keys.Key]config.Binding
	shiftedDefinitions []shiftedDefinition
	remaps             map[keys.Key][]chordBinding
	actions            config.ActionScope
}

type actionStep struct {
	keys    []keys.Key
	taps    []keys.Chord
	delay   time.Duration
	control config.ActionKind
}

func hasKeyOutput(steps []actionStep) bool {
	for _, step := range steps {
		if len(step.keys) > 0 || len(step.taps) > 0 {
			return true
		}
	}
	return false
}

type pressPlan struct {
	passthrough  bool
	steps        []actionStep
	suppressMods keys.Modifiers
	switchLayer  string
	toggleLayer  string
}

type stageOutcome struct {
	shortCircuit  bool
	plan          pressPlan
	current       keys.Key
	remainingMods keys.Modifiers
	consumedMods  keys.Modifiers
	consumedKey   keys.Key
}

func resolvePlan(
	cfg compiledConfig,
	layerName string,
	trigger keys.Key,
	activeMods keys.Modifiers,
	activeKeySets ...map[keys.Key]bool,
) pressPlan {
	if trigger == (keys.Key{}) {
		return pressPlan{passthrough: true}
	}
	activeMods = stripTriggerModifier(trigger, activeMods)
	var activeKeys map[keys.Key]bool
	if len(activeKeySets) > 0 {
		activeKeys = activeKeySets[0]
	}

	stages, count := buildStages(cfg, layerName)
	outcome := resolveStageSlice(cfg.layers, stages[:count], trigger, trigger, activeMods, 0, keys.Key{}, activeKeys)
	if outcome.shortCircuit {
		return outcome.plan
	}
	return finalizePlan(trigger, outcome.current, outcome.consumedMods)
}

func stripTriggerModifier(trigger keys.Key, activeMods keys.Modifiers) keys.Modifiers {
	// A modifier key cannot satisfy a chord requirement for itself.
	if mod, ok := keys.ModifierOf(trigger); ok {
		activeMods &^= mod
	}
	return activeMods
}

func resolveStageSlice(
	layers map[string]compiledLayer,
	stages []stage,
	trigger, current keys.Key,
	remainingMods, consumedMods keys.Modifiers,
	consumedKey keys.Key,
	activeKeys map[keys.Key]bool,
) stageOutcome {
	for _, s := range stages {
		binding, matchedMods, matchedKey, ok := lookupStage(s, current, trigger, remainingMods, activeKeys, consumedKey)
		if !ok {
			continue
		}
		if matchedMods != 0 {
			consumedMods |= matchedMods
			remainingMods &^= matchedMods
		}
		if matchedKey != (keys.Key{}) {
			consumedKey = matchedKey
		}
		plan, nextKey, shortCircuit := resolveBindingPlan(layers, s.actions, binding, trigger, current, consumedMods)
		if shortCircuit {
			return stageOutcome{shortCircuit: true, plan: plan}
		}
		current = nextKey
	}
	return stageOutcome{
		current:       current,
		remainingMods: remainingMods,
		consumedMods:  consumedMods,
		consumedKey:   consumedKey,
	}
}

func resolveBindingPlan(
	layers map[string]compiledLayer,
	scope config.ActionScope,
	binding config.Binding,
	trigger, current keys.Key,
	consumedMods keys.Modifiers,
) (pressPlan, keys.Key, bool) {
	switch binding.Kind {
	case config.RemapKey:
		if binding.Destination.Key == (keys.Key{}) {
			return pressPlan{passthrough: true}, keys.Key{}, true
		}
		if binding.Destination.Modifiers != 0 {
			return resolveChordDestination(binding.Destination, consumedMods), keys.Key{}, true
		}
		return pressPlan{}, binding.Destination.Key, false
	case config.ActionReference:
		return resolveActionPlan(layers, scope, binding.ActionName, trigger, current, consumedMods), keys.Key{}, true
	case config.InlineAction:
		return compileActionPlan(layers, binding.Action, trigger, current, consumedMods), keys.Key{}, true
	default:
		return pressPlan{passthrough: true}, keys.Key{}, true
	}
}

func finalizePlan(trigger, current keys.Key, consumedMods keys.Modifiers) pressPlan {
	if consumedMods == 0 && current == trigger {
		return pressPlan{passthrough: true}
	}
	steps := []actionStep{{keys: []keys.Key{current}}}
	return pressPlan{
		steps:        steps,
		suppressMods: computeSuppressMods(consumedMods, steps),
	}
}

func resolveChordDestination(dest keys.Chord, consumedMods keys.Modifiers) pressPlan {
	modKeys := dest.Modifiers.Keys()
	target := make([]keys.Key, 0, len(modKeys)+1)
	target = append(target, modKeys...)
	target = append(target, dest.Key)
	steps := []actionStep{{keys: target}}
	return pressPlan{
		steps:        steps,
		suppressMods: computeSuppressMods(consumedMods, steps),
	}
}

func buildGlobalStages(cfg compiledConfig) ([2]stage, config.ActionScope) {
	globalScope := config.NewActionScope(nil, cfg.global.actions)
	return [2]stage{
		{definition: cfg.global.definition, shiftedDefinitions: cfg.global.shiftedDefinitions, actions: globalScope},
		{remaps: cfg.global.remaps, actions: globalScope},
	}, globalScope
}

func buildLayerStages(cfg compiledConfig, layerName string) ([2]stage, config.ActionScope, *tapNode, string, bool) {
	if layerName == "" {
		layerName = cfg.defaultLayer
	}
	layer, ok := cfg.layers[layerName]
	if !ok {
		return [2]stage{}, config.ActionScope{}, nil, "", false
	}
	layerScope := config.NewActionScope(layer.actions, cfg.global.actions)
	return [2]stage{
		{definition: layer.definition, shiftedDefinitions: layer.shiftedDefinitions, actions: layerScope},
		{remaps: layer.remaps, actions: layerScope},
	}, layerScope, layer.taps, layerName, true
}

func buildStages(cfg compiledConfig, layerName string) ([4]stage, int) {
	globalStages, _ := buildGlobalStages(cfg)
	stages := [4]stage{globalStages[0], globalStages[1]}
	layerStages, _, _, _, ok := buildLayerStages(cfg, layerName)
	if !ok {
		return stages, 2
	}
	stages[2] = layerStages[0]
	stages[3] = layerStages[1]
	return stages, 4
}

func lookupStage(s stage, key, trigger keys.Key, activeMods keys.Modifiers, activeKeys map[keys.Key]bool, consumedKey keys.Key) (config.Binding, keys.Modifiers, keys.Key, bool) {
	if s.remaps != nil {
		for _, entry := range s.remaps[key] {
			if consumed, ok := activeMods.Match(entry.modifiers); ok {
				return entry.binding, consumed, keys.Key{}, true
			}
		}
		return config.Binding{}, 0, keys.Key{}, false
	}
	for _, shifted := range s.shiftedDefinitions {
		if shifted.condition.Key != (keys.Key{}) {
			if shifted.condition.Key == trigger || shifted.condition.Key == consumedKey || !activeKeys[shifted.condition.Key] {
				continue
			}
		}
		consumed, ok := activeMods.Match(shifted.condition.Modifiers)
		if !ok {
			continue
		}
		binding, found := shifted.bindings[key]
		if !found {
			// Shifted definition replaces base def; '_' does not fall back or consume modifiers.
			return config.Binding{}, 0, keys.Key{}, false
		}
		return binding, consumed, shifted.condition.Key, true
	}
	binding, ok := s.definition[key]
	return binding, 0, keys.Key{}, ok
}

func pausedAction(global compiledLayer, trigger keys.Key, mods keys.Modifiers) config.ActionKind {
	if mod, ok := keys.ModifierOf(trigger); ok {
		mods &^= mod
	}
	for _, entry := range global.remaps[trigger] {
		if _, ok := mods.Match(entry.modifiers); !ok {
			continue
		}
		action := entry.binding.Action
		if entry.binding.Kind == config.ActionReference {
			action = global.actions[entry.binding.ActionName]
		}
		if action.Kind == config.PauseAction || action.Kind == config.ResumeAction || action.Kind == config.ExitAction {
			return action.Kind
		}
	}
	return 0
}

func resolveActionPlan(
	layers map[string]compiledLayer,
	scope config.ActionScope,
	actionName string,
	trigger, current keys.Key,
	consumedMods keys.Modifiers,
) pressPlan {
	action, ok := scope.Lookup(actionName)
	if !ok {
		return pressPlan{passthrough: true}
	}
	return compileActionPlan(layers, action, trigger, current, consumedMods)
}

func compileActionPlan(
	layers map[string]compiledLayer,
	action config.Action,
	trigger, current keys.Key,
	consumedMods keys.Modifiers,
) pressPlan {
	plan, ok := compileAction(layers, current, action)
	if !ok {
		return pressPlan{passthrough: true}
	}
	if action.Kind != config.MultiAction && consumedMods == 0 && isIdentityHold(plan, trigger) {
		return pressPlan{passthrough: true}
	}
	plan.suppressMods = computeSuppressMods(consumedMods, plan.steps)
	return plan
}

func keyModifiers(list []keys.Key) keys.Modifiers {
	var mods keys.Modifiers
	for _, key := range list {
		if mod, ok := keys.ModifierOf(key); ok {
			mods |= mod
		}
	}
	return mods
}

func tapStepMods(taps []keys.Chord) keys.Modifiers {
	mods := keyModifiers(taps[0].Modifiers.Keys())
	for _, chord := range taps[1:] {
		mods &= keyModifiers(chord.Modifiers.Keys())
	}
	return mods
}

func commonOutputMods(steps []actionStep) keys.Modifiers {
	var common keys.Modifiers
	seen := false
	for _, step := range steps {
		var stepMods keys.Modifiers
		switch {
		case len(step.taps) > 0:
			stepMods = tapStepMods(step.taps)
		case len(step.keys) > 0:
			stepMods = keyModifiers(step.keys)
		default:
			continue
		}
		if !seen {
			common = stepMods
			seen = true
			continue
		}
		common &= stepMods
	}
	return common
}

func computeSuppressMods(consumed keys.Modifiers, steps []actionStep) keys.Modifiers {
	if consumed == 0 || !hasKeyOutput(steps) {
		return 0
	}
	var heldMods keys.Modifiers
	for _, step := range steps {
		if step.delay > 0 {
			continue
		}
		if len(step.taps) > 0 {
			if heldMods == 0 {
				heldMods = commonOutputMods(steps)
			}
			break
		}
		heldMods |= keyModifiers(step.keys)
	}
	return consumed &^ heldMods
}

func isIdentityHold(plan pressPlan, trigger keys.Key) bool {
	return plan.switchLayer == "" &&
		plan.toggleLayer == "" &&
		len(plan.steps) == 1 &&
		plan.steps[0].delay == 0 &&
		len(plan.steps[0].taps) == 0 &&
		len(plan.steps[0].keys) == 1 &&
		plan.steps[0].keys[0] == trigger
}

func compileAction(layers map[string]compiledLayer, current keys.Key, action config.Action) (pressPlan, bool) {
	var plan pressPlan
	var passthroughCount int
	if !appendActionSteps(layers, current, action, &plan, &passthroughCount) {
		return pressPlan{}, false
	}
	return plan, true
}

func appendActionSteps(layers map[string]compiledLayer, current keys.Key, action config.Action, plan *pressPlan, passthroughCount *int) bool {
	switch action.Kind {
	case config.NoopAction:
		return true
	case config.PauseAction, config.ResumeAction:
		plan.steps = append(plan.steps, actionStep{control: action.Kind})
		return true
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
		plan.steps = append(plan.steps, actionStep{keys: []keys.Key{current}})
		return true
	case config.KeysAction:
		if len(action.Keys) == 0 {
			return false
		}
		plan.steps = append(plan.steps, actionStep{keys: expandHoldChords(action.Keys)})
		return true
	case config.SendKeysAction:
		plan.steps = append(plan.steps, actionStep{taps: action.Keys})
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
			if !appendActionSteps(layers, current, sub, plan, passthroughCount) {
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
