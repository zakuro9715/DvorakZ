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

type actionStep struct {
	keys []keys.Key
	tap  bool
}

type pressPlan struct {
	passthrough bool
	steps       []actionStep
	switchLayer string
	toggleLayer string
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

func cloneLayer(layer config.Layer) config.Layer {
	return config.Layer{
		Actions:    cloneActions(layer.Actions),
		Definition: maps.Clone(layer.Definition),
		Remaps:     maps.Clone(layer.Remaps),
	}
}

func cloneConfig(cfg config.Config) config.Config {
	cloned := config.Config{
		DefaultLayer: cfg.DefaultLayer,
		Global:       cloneLayer(cfg.Global),
		Layers:       make(map[string]config.Layer, len(cfg.Layers)),
	}
	for name, layer := range cfg.Layers {
		cloned.Layers[name] = cloneLayer(layer)
	}
	return cloned
}

// ReplaceConfig installs a snapshot for subsequent key presses.
func (k *SimulatedKeyboard) ReplaceConfig(cfg config.Config) {
	cloned := cloneConfig(cfg)

	k.mu.Lock()
	k.config = cloned
	if k.activeLayer != "" {
		if _, ok := cloned.Layers[k.activeLayer]; !ok {
			k.activeLayer = ""
		}
	}
	k.toggledLayers = slices.DeleteFunc(k.toggledLayers, func(tl toggledLayer) bool {
		_, ok := cloned.Layers[tl.layer]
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

func (k *SimulatedKeyboard) activeLayerConfig() (config.Layer, bool) {
	name := k.effectiveLayer()
	if name == "" {
		name = k.config.DefaultLayer
	}
	layer, ok := k.config.Layers[name]
	return layer, ok
}

func (k *SimulatedKeyboard) resolvePlan(trigger keys.Key) pressPlan {
	if trigger == (keys.Key{}) {
		return pressPlan{passthrough: true}
	}

	globalScope := config.ActionScope{Global: k.config.Global.Actions}
	stages := [4]stage{
		{bindings: k.config.Global.Definition, actions: globalScope},
		{bindings: k.config.Global.Remaps, actions: globalScope},
	}
	n := 2
	if layer, ok := k.activeLayerConfig(); ok {
		layerScope := config.ActionScope{Local: layer.Actions, Global: k.config.Global.Actions}
		stages[2] = stage{bindings: layer.Definition, actions: layerScope}
		stages[3] = stage{bindings: layer.Remaps, actions: layerScope}
		n = 4
	}

	current := trigger
	for _, s := range stages[:n] {
		binding, ok := s.bindings[current]
		if !ok {
			continue
		}
		switch binding.Kind {
		case config.RemapKey:
			current = binding.Destination
		case config.ActionReference:
			action, ok := s.actions.Lookup(binding.ActionName)
			if !ok {
				return pressPlan{passthrough: true}
			}
			plan, ok := compileAction(k.config.Layers, current, action)
			if !ok {
				return pressPlan{passthrough: true}
			}
			if action.Kind != config.MultiAction && isIdentityHold(plan, trigger) {
				return pressPlan{passthrough: true}
			}
			return plan
		default:
			return pressPlan{passthrough: true}
		}
	}
	if current == trigger {
		return pressPlan{passthrough: true}
	}
	return pressPlan{steps: []actionStep{{keys: []keys.Key{current}}}}
}

func isIdentityHold(plan pressPlan, trigger keys.Key) bool {
	return plan.switchLayer == "" &&
		plan.toggleLayer == "" &&
		len(plan.steps) == 1 &&
		!plan.steps[0].tap &&
		len(plan.steps[0].keys) == 1 &&
		plan.steps[0].keys[0] == trigger
}

func compileAction(layers map[string]config.Layer, current keys.Key, action config.Action) (pressPlan, bool) {
	var plan pressPlan
	var passthroughCount int
	if !appendActionSteps(layers, current, action, &plan, &passthroughCount) {
		return pressPlan{}, false
	}
	return plan, true
}

func appendActionSteps(layers map[string]config.Layer, current keys.Key, action config.Action, plan *pressPlan, passthroughCount *int) bool {
	switch action.Kind {
	case config.NoopAction:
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
		plan.steps = append(plan.steps, actionStep{keys: action.Keys})
		return true
	case config.SendKeysAction:
		plan.steps = append(plan.steps, actionStep{keys: action.Keys, tap: true})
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
		}
		return true
	default:
		return false
	}
}
