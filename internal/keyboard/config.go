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
	bindings    config.Bindings
	actions     config.ActionScope
	hasModified bool
}

func newStage(bindings config.Bindings, actions config.ActionScope) stage {
	cloned := maps.Clone(bindings)
	hasModified := false
	for chord := range cloned {
		if chord.Modifiers != 0 {
			hasModified = true
			break
		}
	}
	return stage{bindings: cloned, actions: actions, hasModified: hasModified}
}

type snapshot struct {
	defaultLayer  string
	usedModifiers keys.Modifiers
	global        []stage
	layers        map[string][]stage
}

func stageUsedModifiers(stages []stage) keys.Modifiers {
	var used keys.Modifiers
	for _, s := range stages {
		for chord := range s.bindings {
			used |= chord.Modifiers.Expand()
		}
	}
	return used
}

func (s *snapshot) usesModifierKey(key keys.Key) bool {
	return s.usedModifiers&keys.ModifierForKey(key) != 0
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
		newStage(cfg.Global.Definition, globalScope),
		newStage(cfg.Global.Remaps, globalScope),
	}
	used := stageUsedModifiers(globalStages)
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
		stages := append(
			slices.Clone(globalStages),
			newStage(layer.Definition, scope),
			newStage(layer.Remaps, scope),
		)
		used |= stageUsedModifiers(stages[len(globalStages):])
		s.layers[name] = stages
	}
	s.usedModifiers = used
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
	immediateModifier bool
	forward           []Code
	forwardStarted    bool
	recovered         bool
	deferrable        bool
	deferred          bool
	trigger           Code
	destinations      []Code
	held              []heldKey
	suppress          []Code
	suppressed        []suppressedKey
	action            bool
	mapped            bool
	passthrough       bool
	released          bool
	toggled           bool
	releaseFailed     bool
	steps             []actionStep
	snapshot          *snapshot
	destinationChord  bool
}

type resolvedBinding struct {
	key          keys.Key
	destMods     keys.Modifiers
	suppressMods keys.Modifiers
	matched      bool
	action       config.Action
	hasAction    bool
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

func (k *SimulatedKeyboard) heldModifiers() (keys.Modifiers, [8]Code) {
	var mods keys.Modifiers
	var codes [8]Code
	for code, count := range k.held {
		if count <= 0 {
			continue
		}
		if bit, idx := keys.ModifierBitIndex(code.Key); idx >= 0 {
			mods |= bit
			codes[idx] = code
		}
	}
	for code := range k.overrideHeld {
		if bit, idx := keys.ModifierBitIndex(code.Key); idx >= 0 {
			mods |= bit
			codes[idx] = code
		}
	}
	for trigger, p := range k.pressed {
		if p.released || !p.action || len(p.held) > 0 {
			continue
		}
		if bit, idx := keys.ModifierBitIndex(trigger.Key); idx >= 0 {
			mods |= bit
		}
	}
	return mods, codes
}

func lookupStageBinding(s stage, mods keys.Modifiers, key keys.Key) (config.Binding, bool, bool) {
	if mods != 0 && s.hasModified {
		var buf [16]keys.Modifiers
		for _, candidate := range mods.AppendMatchCandidates(buf[:0]) {
			if binding, ok := s.bindings[keys.Chord{Modifiers: candidate, Key: key}]; ok {
				return binding, true, true
			}
		}
	}
	if binding, ok := s.bindings[keys.Chord{Key: key}]; ok {
		return binding, false, true
	}
	return config.Binding{}, false, false
}

func (k *SimulatedKeyboard) resolveBinding(key keys.Key, initialHeld keys.Modifiers) (*snapshot, resolvedBinding) {
	k.mu.Lock()
	defer k.mu.Unlock()
	s := k.config
	currentKey := key
	currentMods := initialHeld
	var destMods keys.Modifiers
	matched := false
	for _, stage := range s.stages(k.effectiveLayer()) {
		binding, matchedMods, ok := lookupStageBinding(stage, currentMods, currentKey)
		if !ok {
			continue
		}
		matched = true
		switch binding.Kind {
		case config.RemapKey:
			currentKey = binding.Destination.Key
			destinationMods := binding.Destination.Modifiers.Canonical()
			if matchedMods {
				currentMods = destinationMods
				destMods = destinationMods
			} else {
				currentMods |= destinationMods
				destMods |= destinationMods
			}
		case config.ActionReference:
			action, ok := stage.actions.Lookup(binding.ActionName)
			if !ok {
				return s, resolvedBinding{}
			}
			if action.Kind == config.PassthroughAction {
				return s, resolvedBinding{
					key:          currentKey,
					destMods:     destMods,
					suppressMods: initialHeld &^ currentMods,
					matched:      matched,
				}
			}
			if matchedMods {
				currentMods = 0
				destMods = 0
			}
			return s, resolvedBinding{
				key:          currentKey,
				destMods:     destMods,
				suppressMods: initialHeld &^ currentMods,
				action:       action,
				hasAction:    true,
			}
		}
	}
	return s, resolvedBinding{
		key:          currentKey,
		destMods:     destMods,
		suppressMods: initialHeld &^ currentMods,
		matched:      matched,
	}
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
				if err := k.releaseKey(p.held[last], true); err != nil {
					return errors.Join(err, k.rollbackHeld(p, true))
				}
				p.held = p.held[:last]
			}
		case stepHoldKeys:
			if err := k.acquireCodes(p, step.keys, true, true); err != nil {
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
	hk, err := k.acquireKey(p.forward[0], true, true)
	if err != nil {
		return err
	}
	p.held = append(p.held, hk)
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
				if err := k.repeatHeld(held[0], false); err != nil {
					return err
				}
				held = held[1:]
			}
		case stepHoldKeys:
			if p.recovered {
				continue
			}
			count := min(len(held), len(step.keys))
			for _, hk := range held[:count] {
				if err := k.repeatHeld(hk, len(p.held) > 1); err != nil {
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

func suppressCodesFor(suppressMods keys.Modifiers, heldCodes [8]Code) []Code {
	if suppressMods == 0 {
		return nil
	}
	var codes []Code
	for i := range 8 {
		if bit, _ := keys.ModifierBitIndex(keys.ModifierKeyAt(i)); suppressMods&bit != 0 && heldCodes[i] != (Code{}) {
			codes = append(codes, heldCodes[i])
		}
	}
	return codes
}

func stepsEmitKeys(steps []actionStep) bool {
	for _, step := range steps {
		switch step.kind {
		case stepHoldKeys, stepSendKeys, stepPassthrough:
			return true
		case stepLayerSwitch, stepLayerToggle:
		}
	}
	return false
}

func (k *SimulatedKeyboard) prepareKeysAction(input InputKey, s *snapshot, action config.Action, destMods keys.Modifiers, suppress []Code, fallback *keyPress) *keyPress {
	if len(action.Keys) == 0 {
		return fallback
	}
	combined := action.Keys
	if destMods != 0 {
		modKeys := destMods.Keys()
		combined = slices.Clone(modKeys)
		for _, actionKey := range action.Keys {
			if !slices.Contains(modKeys, actionKey) {
				combined = append(combined, actionKey)
			}
		}
	}
	codes, ok := k.resolveKeys(combined)
	if !ok {
		return fallback
	}
	suppress = excludeDestinations(suppress, codes)
	if len(codes) == 1 && codes[0] == input.Code && len(suppress) == 0 {
		return fallback
	}
	return &keyPress{
		mapped:           true,
		destinationChord: destMods != 0,
		deferrable:       len(codes) == 1 && len(suppress) == 0 && s.usesModifierKey(combined[0]),
		destinations:     codes,
		suppress:         suppress,
	}
}

func (k *SimulatedKeyboard) preparePress(input InputKey) *keyPress {
	fallback := &keyPress{destinations: []Code{input.Code}, immediateModifier: input.ImmediateModifier}
	if input.Key == (keys.Key{}) {
		return fallback
	}
	heldMods, heldCodes := k.heldModifiers()
	s, resolved := k.resolveBinding(input.Key, heldMods)
	fallback.deferrable = !input.ImmediateModifier && s.usesModifierKey(input.Key)
	suppress := suppressCodesFor(resolved.suppressMods, heldCodes)
	if resolved.hasAction {
		return k.prepareActionPress(input, s, resolved, suppress, fallback)
	}
	if resolved.matched {
		return k.prepareRemapPress(input, s, resolved, suppress, fallback)
	}
	return fallback
}

func (k *SimulatedKeyboard) prepareActionPress(
	input InputKey,
	s *snapshot,
	resolved resolvedBinding,
	suppress []Code,
	fallback *keyPress,
) *keyPress {
	if resolved.action.Kind == config.KeysAction {
		return k.prepareKeysAction(input, s, resolved.action, resolved.destMods, suppress, fallback)
	}
	steps, ok := k.prepareActionSteps(s, resolved.action, nil)
	if !ok {
		return fallback
	}
	emits := stepsEmitKeys(steps)
	if emits && resolved.destMods != 0 {
		modCodes, ok := k.resolveKeys(resolved.destMods.Keys())
		if !ok {
			return fallback
		}
		steps = slices.Insert(steps, 0, actionStep{kind: stepHoldKeys, keys: modCodes})
	}
	p := k.prepareCompoundPress(input, resolved.key, s, steps)
	if p == nil {
		return fallback
	}
	p.suppress = suppress
	return p
}

func (k *SimulatedKeyboard) prepareRemapPress(
	input InputKey,
	s *snapshot,
	resolved resolvedBinding,
	suppress []Code,
	fallback *keyPress,
) *keyPress {
	if resolved.destMods == 0 {
		code, ok := k.output.Resolve(resolved.key)
		if !ok {
			return fallback
		}
		suppress = excludeDestinations(suppress, []Code{code})
		if code == input.Code && len(suppress) == 0 {
			return fallback
		}
		return &keyPress{
			mapped:       true,
			deferrable:   len(suppress) == 0 && s.usesModifierKey(resolved.key),
			destinations: []Code{code},
			suppress:     suppress,
		}
	}
	destKeys := append(resolved.destMods.Keys(), resolved.key)
	codes, ok := k.resolveKeys(destKeys)
	if !ok {
		return fallback
	}
	return &keyPress{mapped: true, destinations: codes, suppress: excludeDestinations(suppress, codes), destinationChord: true}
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

func excludeDestinations(suppress, destinations []Code) []Code {
	return slices.DeleteFunc(suppress, func(code Code) bool {
		return slices.Contains(destinations, code)
	})
}
