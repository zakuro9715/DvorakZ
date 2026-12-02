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
	stages []stage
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
	scope := config.ActionScope{Global: cloneActions(cfg.GlobalActions)}
	s := snapshot{stages: []stage{{maps.Clone(cfg.Global), scope}}}
	if layer, ok := cfg.Layers[cfg.DefaultLayer]; ok {
		scope.Local = cloneActions(layer.Actions)
		s.stages = append(s.stages, stage{maps.Clone(layer.Definition), scope}, stage{maps.Clone(layer.Remaps), scope})
	}
	k.config.Store(&s)
}

type keyPress struct {
	destination Code
	action      bool
	mapped      bool
	passthrough bool
	sequence    []sequenceKey
}

func (k *SimulatedKeyboard) preparePress(input InputKey) *keyPress {
	s := k.config.Load()
	fallback := &keyPress{destination: input.Code}
	if input.Key == (keys.Key{}) {
		return fallback
	}
	current := input.Key
	matched := false
	for _, stage := range s.stages {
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
			switch action.Kind {
			case config.NoopAction:
				return &keyPress{action: true, mapped: true}
			case config.SendKeysAction:
			default:
				return fallback
			}
			sequence := make([]sequenceKey, 0, len(action.Keys))
			for _, key := range action.Keys {
				code, ok := k.output.Resolve(key)
				if !ok {
					return fallback
				}
				sequence = append(sequence, sequenceKey{code, isModifier(key)})
			}
			return &keyPress{mapped: true, action: true, sequence: sequence}
		}
	}
	if matched {
		if code, ok := k.output.Resolve(current); ok && code != input.Code {
			return &keyPress{mapped: true, destination: code}
		}
	}
	return fallback
}
