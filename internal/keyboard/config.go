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

func (k *SimulatedKeyboard) activeConfig() (*snapshot, []stage) {
	k.mu.Lock()
	s := k.config
	active := k.activeLayer
	k.mu.Unlock()
	if active != "" {
		return s, s.layers[active]
	}
	if stages, ok := s.layers[s.defaultLayer]; ok {
		return s, stages
	}
	return s, s.global
}

func (k *SimulatedKeyboard) switchLayer(layer string) {
	k.mu.Lock()
	if _, ok := k.config.layers[layer]; ok {
		k.activeLayer = layer
	}
	k.mu.Unlock()
}

type keyPress struct {
	destination Code
	action      bool
	mapped      bool
	passthrough bool
	switchLayer string
	sequence    []sequenceKey
}

func (k *SimulatedKeyboard) preparePress(input InputKey) *keyPress {
	fallback := &keyPress{destination: input.Code}
	if input.Key == (keys.Key{}) {
		return fallback
	}
	s, stages := k.activeConfig()
	current := input.Key
	matched := false
	for _, stage := range stages {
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
				return fallback
			}
			return k.prepareAction(s, action, fallback)
		}
	}
	if matched {
		if code, ok := k.output.Resolve(current); ok && code != input.Code {
			return &keyPress{mapped: true, destination: code}
		}
	}
	return fallback
}

func (k *SimulatedKeyboard) prepareAction(s *snapshot, action config.Action, fallback *keyPress) *keyPress {
	switch action.Kind {
	case config.NoopAction:
		return &keyPress{action: true, mapped: true}
	case config.LayerSwitchAction:
		if action.Layer == "" {
			return fallback
		}
		if _, ok := s.layers[action.Layer]; !ok {
			return fallback
		}
		return &keyPress{action: true, mapped: true, switchLayer: action.Layer}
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
