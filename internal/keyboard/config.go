// Package keyboard provides platform-independent keyboard remapping primitives.
package keyboard

import (
	"maps"
	"slices"

	"github.com/zakuro9715/DvorakZ/internal/config"
	"github.com/zakuro9715/DvorakZ/internal/keys"
)

type stage struct {
	bindings config.Bindings
	actions  config.ActionScope
}

type snapshot struct {
	defaultLayer string
	global       []stage
	layers       map[string][]stage
}

func cloneActions(actions config.Actions) config.Actions {
	cloned := maps.Clone(actions)
	for name, action := range cloned {
		action.Keys = slices.Clone(action.Keys)
		cloned[name] = action
	}
	return cloned
}

// ReplaceConfig installs a snapshot for subsequent key presses.
func (k *SimulatedKeyboard) ReplaceConfig(cfg config.Config) {
	globalScope := config.ActionScope{Global: cloneActions(cfg.GlobalActions)}
	globalStage := stage{maps.Clone(cfg.Global), globalScope}
	s := snapshot{
		defaultLayer: cfg.DefaultLayer,
		global:       []stage{globalStage},
		layers:       make(map[string][]stage, len(cfg.Layers)),
	}
	for name, layer := range cfg.Layers {
		scope := config.ActionScope{
			Local:  cloneActions(layer.Actions),
			Global: globalScope.Global,
		}
		s.layers[name] = []stage{
			globalStage,
			{maps.Clone(layer.Definition), scope},
			{maps.Clone(layer.Remaps), scope},
		}
	}
	k.mu.Lock()
	k.config = &s
	if k.activeLayer != "" {
		if _, ok := s.layers[k.activeLayer]; !ok {
			k.activeLayer = ""
		}
	}
	k.mu.Unlock()
}

func (s *snapshot) stages(activeLayer string) []stage {
	if activeLayer != "" {
		return s.layers[activeLayer]
	}
	if stages, ok := s.layers[s.defaultLayer]; ok {
		return stages
	}
	return s.global
}

type keyPress struct {
	destination Code
	action      bool
	mapped      bool
	passthrough bool
	sequence    []sequenceKey
}

type resolvedBinding struct {
	key       keys.Key
	matched   bool
	action    config.Action
	hasAction bool
}

func (k *SimulatedKeyboard) resolveBinding(key keys.Key, commitSwitch bool) resolvedBinding {
	k.mu.Lock()
	defer k.mu.Unlock()
	s := k.config
	current := key
	matched := false
	for _, stage := range s.stages(k.activeLayer) {
		binding, ok := stage.bindings[current]
		if !ok {
			continue
		}
		switch binding.Kind {
		case config.RemapKey:
			current = binding.Destination
			matched = true
		case config.ActionReference:
			action, ok := stage.actions.Lookup(binding.ActionName)
			if !ok {
				return resolvedBinding{}
			}
			if action.Kind == config.LayerSwitchAction && !k.applyLayerSwitch(s, action.Layer, commitSwitch) {
				return resolvedBinding{}
			}
			return resolvedBinding{action: action, hasAction: true}
		}
	}
	return resolvedBinding{key: current, matched: matched}
}

func (k *SimulatedKeyboard) applyLayerSwitch(s *snapshot, layer string, commit bool) bool {
	if layer == "" {
		return false
	}
	if _, ok := s.layers[layer]; !ok {
		return false
	}
	if commit {
		k.activeLayer = layer
	}
	return true
}

func (k *SimulatedKeyboard) preparePress(input InputKey, commitSwitch bool) *keyPress {
	fallback := &keyPress{destination: input.Code}
	if input.Key == (keys.Key{}) {
		return fallback
	}
	resolved := k.resolveBinding(input.Key, commitSwitch)
	if resolved.hasAction {
		return k.prepareAction(resolved.action, fallback)
	}
	if resolved.matched {
		if code, ok := k.output.Resolve(resolved.key); ok && code != input.Code {
			return &keyPress{mapped: true, destination: code}
		}
	}
	return fallback
}

func (k *SimulatedKeyboard) prepareAction(action config.Action, fallback *keyPress) *keyPress {
	switch action.Kind {
	case config.NoopAction, config.LayerSwitchAction:
		return &keyPress{action: true, mapped: true}
	case config.SendKeysAction:
		sequence := make([]sequenceKey, 0, len(action.Keys))
		for _, key := range action.Keys {
			code, ok := k.output.Resolve(key)
			if !ok {
				return fallback
			}
			sequence = append(sequence, sequenceKey{code, isModifier(key)})
		}
		return &keyPress{mapped: true, action: true, sequence: sequence}
	default:
		return fallback
	}
}
