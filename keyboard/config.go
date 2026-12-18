package keyboard

import (
	"cmp"
	"maps"
	"slices"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/keys"
)

type chordBinding struct {
	modifiers keys.Modifiers
	binding   config.Binding
}

type shiftedDefinition struct {
	condition keys.Chord
	bindings  map[keys.Key]config.Binding
}

type compiledLayer struct {
	actions            config.Actions
	definition         map[keys.Key]config.Binding
	shiftedDefinitions []shiftedDefinition
	remaps             map[keys.Key][]chordBinding
	taps               *tapNode
}

type compiledConfig struct {
	defaultLayer string
	global       compiledLayer
	layers       map[string]compiledLayer
	shiftKeys    map[keys.Key]struct{}
}

func cloneAction(action config.Action) config.Action {
	action.Keys = slices.Clone(action.Keys)
	if len(action.Actions) != 0 {
		children := make([]config.Action, len(action.Actions))
		for i, child := range action.Actions {
			children[i] = cloneAction(child)
		}
		action.Actions = children
	}
	return action
}

func cloneActions(actions config.Actions) config.Actions {
	cloned := maps.Clone(actions)
	for name, action := range cloned {
		cloned[name] = cloneAction(action)
	}
	return cloned
}

func cloneBinding(binding config.Binding) config.Binding {
	if binding.Kind == config.InlineAction {
		binding.Action = cloneAction(binding.Action)
	}
	return binding
}

func cloneBindings(bindings config.Bindings) map[keys.Key]config.Binding {
	cloned := maps.Clone(bindings)
	for key, binding := range cloned {
		cloned[key] = cloneBinding(binding)
	}
	return cloned
}

func compileRemaps(remaps config.Remaps) map[keys.Key][]chordBinding {
	if len(remaps) == 0 {
		return nil
	}
	compiled := make(map[keys.Key][]chordBinding, len(remaps))
	for chord, binding := range remaps {
		compiled[chord.Key] = append(compiled[chord.Key], chordBinding{
			modifiers: chord.Modifiers,
			binding:   cloneBinding(binding),
		})
	}
	for key, list := range compiled {
		slices.SortFunc(list, func(a, b chordBinding) int {
			// Match higher total modifier count first, then more side-specific modifiers, then deterministically.
			if c := cmp.Compare(b.modifiers.Count(), a.modifiers.Count()); c != 0 {
				return c
			}
			if c := cmp.Compare(b.modifiers.SpecificCount(), a.modifiers.SpecificCount()); c != 0 {
				return c
			}
			return cmp.Compare(a.modifiers, b.modifiers)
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

func compareBool(a, b bool) int {
	if a == b {
		return 0
	}
	if !a {
		return -1
	}
	return 1
}

func compareKey(a, b keys.Key) int {
	return cmp.Or(
		cmp.Compare(a.ScanCode, b.ScanCode),
		compareBool(a.Extended, b.Extended),
		cmp.Compare(a.VirtualKeyCode, b.VirtualKeyCode),
	)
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

func compileShiftedDefinitions(defs config.ShiftedDefinitions, shiftKeys map[keys.Key]struct{}) []shiftedDefinition {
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
			bindings:  cloneBindings(bindings),
		})
	}
	slices.SortFunc(compiled, func(a, b shiftedDefinition) int {
		return compareShiftCondition(a.condition, b.condition)
	})
	return compiled
}

func compileLayer(layer config.Layer, shiftKeys map[keys.Key]struct{}) compiledLayer {
	return compiledLayer{
		actions:            cloneActions(layer.Actions),
		definition:         cloneBindings(layer.Definition),
		shiftedDefinitions: compileShiftedDefinitions(layer.ShiftedDefinitions, shiftKeys),
		remaps:             compileRemaps(layer.Remaps),
		taps:               compileTaps(layer.Taps, layer.TapDances),
	}
}

func compileConfig(cfg config.Config) compiledConfig {
	shiftKeys := make(map[keys.Key]struct{})
	compiled := compiledConfig{
		defaultLayer: cfg.DefaultLayer,
		global:       compileLayer(cfg.Global, shiftKeys),
		layers:       make(map[string]compiledLayer, len(cfg.Layers)),
	}
	for name, layer := range cfg.Layers {
		compiled.layers[name] = compileLayer(layer, shiftKeys)
	}
	if len(shiftKeys) > 0 {
		compiled.shiftKeys = shiftKeys
	}
	return compiled
}

// ReplaceConfig installs a snapshot for subsequent key presses.
func (k *SimulatedKeyboard) ReplaceConfig(cfg config.Config) {
	compiled := compileConfig(cfg)

	k.mu.Lock()
	k.cancelTapTracker(&k.globalTap)
	k.cancelTapTracker(&k.layerTap)
	k.config = compiled
	if k.activeLayer != "" {
		if _, ok := compiled.layers[k.activeLayer]; !ok {
			k.activeLayer = ""
		}
	}
	k.toggledLayers = slices.DeleteFunc(k.toggledLayers, func(tl toggledLayer) bool {
		_, ok := compiled.layers[tl.layer]
		return !ok
	})
	k.mu.Unlock()
}

func (k *SimulatedKeyboard) effectiveLayer() string {
	if n := len(k.toggledLayers); n > 0 {
		return k.toggledLayers[n-1].layer
	}
	return k.activeLayer
}
