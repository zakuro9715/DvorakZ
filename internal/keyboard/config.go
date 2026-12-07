// Package keyboard provides platform-independent keyboard remapping primitives.
package keyboard

import (
	"errors"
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
	globalScope := config.ActionScope{Global: cloneActions(cfg.Global.Actions)}
	globalStages := []stage{
		{bindings: maps.Clone(cfg.Global.Definition), actions: globalScope},
		{bindings: maps.Clone(cfg.Global.Remaps), actions: globalScope},
	}
	s := snapshot{
		defaultLayer: cfg.DefaultLayer,
		global:       globalStages,
		layers:       make(map[string][]stage, len(cfg.Layers)),
	}
	for name, layer := range cfg.Layers {
		scope := config.ActionScope{
			Local:  cloneActions(layer.Actions),
			Global: globalScope.Global,
		}
		s.layers[name] = append(
			slices.Clone(globalStages),
			stage{bindings: maps.Clone(layer.Definition), actions: scope},
			stage{bindings: maps.Clone(layer.Remaps), actions: scope},
		)
	}
	k.mu.Lock()
	k.config = &s
	if k.activeLayer != "" {
		if _, ok := s.layers[k.activeLayer]; !ok {
			k.activeLayer = ""
		}
	}
	k.toggledLayers = slices.DeleteFunc(k.toggledLayers, func(tl toggledLayer) bool {
		_, ok := s.layers[tl.layer]
		return !ok
	})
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

type toggledLayer struct {
	trigger Code
	layer   string
}

type stepKind uint8

const (
	_ stepKind = iota
	stepHoldKeys
	stepPassthrough
	stepSendKeys
	stepLayerSwitch
	stepLayerToggle
)

type actionStep struct {
	kind  stepKind
	layer string
	keys  []Code
}

type keyPress struct {
	forward        []Code
	forwardStarted bool
	recovered      bool
	trigger        Code
	destinations   []Code
	held           []Code
	action         bool
	mapped         bool
	passthrough    bool
	released       bool
	toggled        bool
	releaseFailed  bool
	steps          []actionStep
	snapshot       *snapshot
}

type resolvedBinding struct {
	key       keys.Key
	matched   bool
	action    config.Action
	hasAction bool
}

func (k *SimulatedKeyboard) effectiveLayer() string {
	if n := len(k.toggledLayers); n > 0 {
		return k.toggledLayers[n-1].layer
	}
	return k.activeLayer
}

func (k *SimulatedKeyboard) deactivateToggleLocked(trigger Code) {
	k.toggledLayers = slices.DeleteFunc(k.toggledLayers, func(tl toggledLayer) bool {
		return tl.trigger == trigger
	})
}

func (k *SimulatedKeyboard) deactivateToggle(trigger Code) {
	k.mu.Lock()
	k.deactivateToggleLocked(trigger)
	k.mu.Unlock()
}

func (k *SimulatedKeyboard) prioritizeToggle(trigger Code) {
	k.mu.Lock()
	defer k.mu.Unlock()
	last := len(k.toggledLayers) - 1
	for i, toggle := range k.toggledLayers {
		if toggle.trigger == trigger && i < last {
			copy(k.toggledLayers[i:], k.toggledLayers[i+1:])
			k.toggledLayers[last] = toggle
			return
		}
	}
}

func (k *SimulatedKeyboard) resolveBinding(key keys.Key) (*snapshot, resolvedBinding) {
	k.mu.Lock()
	defer k.mu.Unlock()
	s := k.config
	current := key
	matched := false
	for _, stage := range s.stages(k.effectiveLayer()) {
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
			if action.Kind == config.PassthroughAction {
				return s, resolvedBinding{key: current, matched: matched}
			}
			return s, resolvedBinding{key: current, action: action, hasAction: true}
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

func (k *SimulatedKeyboard) pressActionSteps(p *keyPress, tap bool) error {
	for _, step := range p.steps {
		switch step.kind {
		case stepLayerSwitch, stepLayerToggle:
		case stepPassthrough:
			if err := k.acquireForward(p); err != nil {
				return errors.Join(err, k.rollbackHeld(p, true))
			}
			if tap {
				last := len(p.held) - 1
				if err := k.releaseOutput(p.held[last], true); err != nil {
					return errors.Join(err, k.rollbackHeld(p, true))
				}
				p.held = p.held[:last]
			}
		case stepHoldKeys:
			if err := k.acquireCodes(p, step.keys, true); err != nil {
				return err
			}
		case stepSendKeys:
			if err := k.sendSequence(p.trigger, step.keys); err != nil {
				return errors.Join(err, k.rollbackHeld(p, true))
			}
		}
	}
	return nil
}

func (k *SimulatedKeyboard) acquireForward(p *keyPress) error {
	if err := k.acquire(p.forward[0], true); err != nil {
		return err
	}
	p.held = append(p.held, p.forward[0])
	p.forwardStarted = true
	return nil
}

func (k *SimulatedKeyboard) repeatActionSteps(p *keyPress) error {
	// Release removes keys from the end, so held keys follow the order of the action steps.
	held := p.held
	for _, step := range p.steps {
		switch step.kind {
		case stepLayerSwitch, stepLayerToggle:
		case stepPassthrough:
			if len(held) > 0 {
				if err := k.output.Send(Event{held[0], Repeat}); err != nil {
					return err
				}
				held = held[1:]
			}
		case stepHoldKeys:
			if p.recovered {
				continue
			}
			count := min(len(held), len(step.keys))
			for _, code := range held[:count] {
				if err := k.output.Send(Event{code, Repeat}); err != nil {
					return err
				}
			}
			held = held[count:]
		case stepSendKeys:
			if err := k.sendSequence(p.trigger, step.keys); err != nil {
				return err
			}
		}
	}
	return nil
}

func (p *keyPress) lastStepLayer(kind stepKind) string {
	for _, step := range slices.Backward(p.steps) {
		if step.kind == kind {
			return step.layer
		}
	}
	return ""
}

func (k *SimulatedKeyboard) runAction(p *keyPress, tap bool) (bool, error) {
	switchLayer := p.lastStepLayer(stepLayerSwitch)
	toggleLayer := p.lastStepLayer(stepLayerToggle)
	if switchLayer != "" || toggleLayer != "" {
		// Keep the selected snapshot installed through output, tap cleanup, and commit.
		k.mu.Lock()
		defer k.mu.Unlock()
		if k.config != p.snapshot {
			return false, nil
		}
	}
	if err := k.pressActionSteps(p, tap); err != nil {
		return true, err
	}
	if tap {
		if err := k.rollbackHeld(p, true); err != nil {
			return true, err
		}
	}
	if switchLayer != "" {
		k.activeLayer = switchLayer
	}
	if !tap && toggleLayer != "" {
		k.deactivateToggleLocked(p.trigger)
		k.toggledLayers = append(k.toggledLayers, toggledLayer{trigger: p.trigger, layer: toggleLayer})
		p.toggled = true
	}
	return true, nil
}

func (k *SimulatedKeyboard) resolveKeys(src []keys.Key) ([]Code, bool) {
	codes := make([]Code, 0, len(src))
	for _, key := range src {
		code, ok := k.output.Resolve(key)
		if !ok {
			return nil, false
		}
		codes = append(codes, code)
	}
	return codes, true
}

func (k *SimulatedKeyboard) prepareKeysAction(input InputKey, action config.Action, fallback *keyPress) *keyPress {
	if len(action.Keys) == 0 {
		return fallback
	}
	if len(action.Keys) == 1 {
		if code, ok := k.output.Resolve(action.Keys[0]); ok && code != input.Code {
			return &keyPress{mapped: true, destinations: []Code{code}}
		}
		return fallback
	}
	codes, ok := k.resolveKeys(action.Keys)
	if !ok {
		return fallback
	}
	return &keyPress{mapped: true, destinations: codes}
}

func (k *SimulatedKeyboard) preparePress(input InputKey) *keyPress {
	fallback := &keyPress{destinations: []Code{input.Code}}
	if input.Key == (keys.Key{}) {
		return fallback
	}
	s, resolved := k.resolveBinding(input.Key)
	if resolved.hasAction {
		if resolved.action.Kind == config.KeysAction {
			return k.prepareKeysAction(input, resolved.action, fallback)
		}
		steps, ok := k.prepareActionSteps(s, resolved.action, nil)
		if !ok {
			return fallback
		}
		if p := k.prepareCompoundPress(input, resolved.key, s, steps); p != nil {
			return p
		}
		return fallback
	}
	if resolved.matched {
		if code, ok := k.output.Resolve(resolved.key); ok && code != input.Code {
			return &keyPress{mapped: true, destinations: []Code{code}}
		}
	}
	return fallback
}

func (k *SimulatedKeyboard) prepareCompoundPress(input InputKey, current keys.Key, s *snapshot, steps []actionStep) *keyPress {
	p := &keyPress{action: true, mapped: true, steps: steps, snapshot: s}
	for _, step := range steps {
		if step.kind != stepPassthrough {
			continue
		}
		if p.forward != nil {
			return nil
		}
		code := input.Code
		if current != input.Key {
			var ok bool
			code, ok = k.output.Resolve(current)
			if !ok {
				return nil
			}
		}
		p.forward = []Code{code}
	}
	return p
}

func (k *SimulatedKeyboard) prepareActionSteps(s *snapshot, action config.Action, dst []actionStep) ([]actionStep, bool) {
	switch action.Kind {
	case config.PassthroughAction:
		return append(dst, actionStep{kind: stepPassthrough}), true
	case config.NoopAction:
		return dst, true
	case config.KeysAction:
		if len(action.Keys) == 0 {
			return nil, false
		}
		codes, ok := k.resolveKeys(action.Keys)
		if !ok {
			return nil, false
		}
		return append(dst, actionStep{kind: stepHoldKeys, keys: codes}), true
	case config.LayerSwitchAction:
		if !s.hasLayer(action.Layer) {
			return nil, false
		}
		return append(dst, actionStep{kind: stepLayerSwitch, layer: action.Layer}), true
	case config.LayerToggleAction:
		if !s.hasLayer(action.Layer) {
			return nil, false
		}
		return append(dst, actionStep{kind: stepLayerToggle, layer: action.Layer}), true
	case config.SendKeysAction:
		sequence, ok := k.resolveKeys(action.Keys)
		if !ok {
			return nil, false
		}
		return append(dst, actionStep{kind: stepSendKeys, keys: sequence}), true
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
