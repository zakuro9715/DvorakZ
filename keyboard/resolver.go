package keyboard

import (
	"slices"
	"time"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/keys"
)

type actionStep struct {
	keys           []keys.Key
	taps           []keys.Chord
	text           string
	wheelKey       keys.Key
	wheelDelta     int32
	delay          time.Duration
	control        config.ActionKind
	clipboard      config.ActionKind
	clipboardText  string
	clipboardIDs   []string
	passthroughKey bool
}

func hasKeyOutput(steps []actionStep) bool {
	for _, step := range steps {
		if len(step.keys) > 0 || len(step.taps) > 0 || step.text != "" || step.wheelKey != (keys.Key{}) {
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

type keyResolution struct {
	trigger       keys.Key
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
	activeKeys map[keys.Key]bool,
) pressPlan {
	if trigger == (keys.Key{}) {
		return pressPlan{passthrough: true}
	}
	res := keyResolution{
		trigger:       trigger,
		current:       trigger,
		remainingMods: stripTriggerModifier(trigger, activeMods),
	}
	res, plan, shortCircuit := resolveLayer(cfg.global, res, activeKeys)
	if shortCircuit {
		return plan
	}
	if layerName == "" {
		layerName = cfg.defaultLayer
	}
	if layer, ok := cfg.layers[layerName]; ok {
		res, plan, shortCircuit = resolveLayer(layer, res, activeKeys)
		if shortCircuit {
			return plan
		}
	}
	return finalizePlan(res)
}

func stripTriggerModifier(trigger keys.Key, activeMods keys.Modifiers) keys.Modifiers {
	// A modifier key cannot satisfy a chord requirement for itself.
	if mod, ok := keys.ModifierOf(trigger); ok {
		activeMods &^= mod
	}
	return activeMods
}

func resolveLayer(
	layer compiledLayer,
	res keyResolution,
	activeKeys map[keys.Key]bool,
) (keyResolution, pressPlan, bool) {
	if binding, matchedMods, matchedKey, ok := lookupDefinition(layer, res, activeKeys); ok {
		var plan pressPlan
		var shortCircuit bool
		res, plan, shortCircuit = applyLayerMatch(res, binding, matchedMods, matchedKey)
		if shortCircuit {
			return res, plan, true
		}
	}
	if binding, matchedMods, ok := lookupRemap(layer, res); ok {
		return applyLayerMatch(res, binding, matchedMods, keys.Key{})
	}
	return res, pressPlan{}, false
}

func applyLayerMatch(
	res keyResolution,
	binding compiledBinding,
	matchedMods keys.Modifiers,
	matchedKey keys.Key,
) (keyResolution, pressPlan, bool) {
	if matchedMods != 0 {
		res.consumedMods |= matchedMods
		res.remainingMods &^= matchedMods
	}
	if matchedKey != (keys.Key{}) {
		res.consumedKey = matchedKey
	}
	plan, nextKey, shortCircuit := resolveCompiledBinding(binding, res)
	if shortCircuit {
		return res, plan, true
	}
	res.current = nextKey
	return res, pressPlan{}, false
}

func lookupDefinition(
	layer compiledLayer,
	res keyResolution,
	activeKeys map[keys.Key]bool,
) (compiledBinding, keys.Modifiers, keys.Key, bool) {
	for _, shifted := range layer.shiftedDefinitions {
		if shifted.condition.Key != (keys.Key{}) {
			if shifted.condition.Key == res.trigger || shifted.condition.Key == res.consumedKey || !activeKeys[shifted.condition.Key] {
				continue
			}
		}
		consumed, ok := res.remainingMods.Match(shifted.condition.Modifiers)
		if !ok {
			continue
		}
		binding, found := shifted.bindings[res.current]
		if !found {
			// Shifted definition replaces base def; '_' does not fall back or consume modifiers.
			return compiledBinding{}, 0, keys.Key{}, false
		}
		return binding, consumed, shifted.condition.Key, true
	}
	binding, ok := layer.definition[res.current]
	return binding, 0, keys.Key{}, ok
}

func lookupRemap(layer compiledLayer, res keyResolution) (compiledBinding, keys.Modifiers, bool) {
	for _, entry := range layer.remaps[res.current] {
		if consumed, ok := res.remainingMods.Match(entry.modifiers); ok {
			return entry.binding, consumed, true
		}
	}
	return compiledBinding{}, 0, false
}

func resolveCompiledBinding(binding compiledBinding, res keyResolution) (pressPlan, keys.Key, bool) {
	if binding.terminal == nil {
		return pressPlan{}, binding.nextKey, false
	}
	return materializePlan(binding.terminal, res), keys.Key{}, true
}

func materializePlan(cp *compiledPlan, res keyResolution) pressPlan {
	if cp.passthrough {
		return pressPlan{passthrough: true}
	}
	steps := cp.steps
	if cp.hasPassKey {
		steps = slices.Clone(cp.steps)
		for i := range steps {
			if steps[i].passthroughKey {
				steps[i].passthroughKey = false
				steps[i].keys = []keys.Key{res.current}
				break
			}
		}
	}
	plan := pressPlan{
		steps:       steps,
		switchLayer: cp.switchLayer,
		toggleLayer: cp.toggleLayer,
	}
	if !cp.isMulti && res.consumedMods == 0 && isIdentityHold(plan, res.trigger) {
		return pressPlan{passthrough: true}
	}
	plan.suppressMods = computeSuppressMods(res.consumedMods, plan.steps)
	return plan
}

func finalizePlan(res keyResolution) pressPlan {
	if res.consumedMods == 0 && res.current == res.trigger {
		return pressPlan{passthrough: true}
	}
	steps := []actionStep{{keys: []keys.Key{res.current}}}
	return pressPlan{
		steps:        steps,
		suppressMods: computeSuppressMods(res.consumedMods, steps),
	}
}

func pausedAction(global compiledLayer, trigger keys.Key, mods keys.Modifiers) config.ActionKind {
	mods = stripTriggerModifier(trigger, mods)
	for _, entry := range global.remaps[trigger] {
		if _, ok := mods.Match(entry.modifiers); !ok {
			continue
		}
		cp := entry.binding.terminal
		if cp == nil || cp.isMulti || len(cp.steps) != 1 {
			continue
		}
		kind := cp.steps[0].control
		if kind == config.PauseAction || kind == config.ResumeAction || kind == config.ExitAction {
			return kind
		}
	}
	return 0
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
	mods := taps[0].Modifiers.Physical()
	for _, chord := range taps[1:] {
		mods &= chord.Modifiers.Physical()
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
		case step.text != "":
			// Text is typed without modifiers.
		case step.wheelKey != (keys.Key{}):
			stepMods = 0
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
		if len(step.taps) > 0 || step.text != "" || step.wheelKey != (keys.Key{}) {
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
