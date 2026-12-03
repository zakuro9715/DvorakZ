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

type actionStep struct {
	layer    string
	sequence []sequenceKey
}

type keyPress struct {
	destination Code
	action      bool
	mapped      bool
	passthrough bool
	steps       []actionStep
	snapshot    *snapshot
}

type resolvedBinding struct {
	key       keys.Key
	matched   bool
	action    config.Action
	hasAction bool
}

func (k *SimulatedKeyboard) resolveBinding(key keys.Key) (*snapshot, resolvedBinding) {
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
				return s, resolvedBinding{}
			}
			return s, resolvedBinding{action: action, hasAction: true}
		}
	}
	return s, resolvedBinding{key: current, matched: matched}
}

func (s *snapshot) hasLayer(layer string) bool {
	if layer == "" {
		return false
	}
	_, ok := s.layers[layer]
	return ok
}

func (k *SimulatedKeyboard) sendAction(steps []actionStep) error {
	for _, step := range steps {
		if step.layer != "" {
			continue
		}
		if err := k.sendSequence(step.sequence); err != nil {
			return err
		}
	}
	return nil
}

func (k *SimulatedKeyboard) runPressAction(p *keyPress) (bool, error) {
	var layer string
	for _, step := range p.steps {
		if step.layer != "" {
			layer = step.layer
		}
	}
	if layer == "" {
		return true, k.sendAction(p.steps)
	}

	// Keep the selected snapshot installed until output succeeds and the layer is committed.
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.config != p.snapshot {
		return false, nil
	}
	if err := k.sendAction(p.steps); err != nil {
		return true, err
	}
	k.activeLayer = layer
	return true, nil
}

func (k *SimulatedKeyboard) preparePress(input InputKey) *keyPress {
	fallback := &keyPress{destination: input.Code}
	if input.Key == (keys.Key{}) {
		return fallback
	}
	s, resolved := k.resolveBinding(input.Key)
	if resolved.hasAction {
		steps, ok := k.prepareActionSteps(s, resolved.action, nil)
		if !ok {
			return fallback
		}
		return &keyPress{action: true, mapped: true, steps: steps, snapshot: s}
	}
	if resolved.matched {
		if code, ok := k.output.Resolve(resolved.key); ok && code != input.Code {
			return &keyPress{mapped: true, destination: code}
		}
	}
	return fallback
}

func (k *SimulatedKeyboard) prepareActionSteps(s *snapshot, action config.Action, dst []actionStep) ([]actionStep, bool) {
	switch action.Kind {
	case config.NoopAction:
		return dst, true
	case config.LayerSwitchAction:
		if !s.hasLayer(action.Layer) {
			return nil, false
		}
		return append(dst, actionStep{layer: action.Layer}), true
	case config.SendKeysAction:
		sequence := make([]sequenceKey, 0, len(action.Keys))
		for _, key := range action.Keys {
			code, ok := k.output.Resolve(key)
			if !ok {
				return nil, false
			}
			sequence = append(sequence, sequenceKey{code, isModifier(key)})
		}
		return append(dst, actionStep{sequence: sequence}), true
	case config.MultiAction:
		if len(action.Actions) == 0 {
			return nil, false
		}
		for _, sub := range action.Actions {
			var ok bool
			dst, ok = k.prepareActionSteps(s, sub, dst)
			if !ok {
				return nil, false
			}
		}
		return dst, true
	default:
		return nil, false
	}
}
