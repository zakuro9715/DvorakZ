package keyboard

import (
	"errors"
	"slices"
	"sync"

	"github.com/zakuro9715/DvorakZ/internal/config"
	"github.com/zakuro9715/DvorakZ/internal/keys"
)

// SimulatedKeyboard owns input and output state. All methods are safe for
// concurrent use.
type SimulatedKeyboard struct {
	mu            sync.Mutex
	config        compiledConfig
	activeLayer   string
	toggledLayers []toggledLayer
	pressed       map[keys.Key]*keyPress
	out           outputState
}

type toggledLayer struct {
	trigger keys.Key
	layer   string
}

type keyPress struct {
	passthrough bool
	steps       []actionStep
	held        []keys.Key
	suppressed  []keys.Key
	toggled     bool
	released    bool
}

// NewSimulatedKeyboard creates a remapping engine.
func NewSimulatedKeyboard(cfg config.Config, output Output) *SimulatedKeyboard {
	k := &SimulatedKeyboard{
		pressed: make(map[keys.Key]*keyPress),
		out:     newOutputState(output),
	}
	k.ReplaceConfig(cfg)
	return k
}

// ReleaseAll releases synthetic output and clears physical state.
func (k *SimulatedKeyboard) ReleaseAll() error {
	k.mu.Lock()
	defer k.mu.Unlock()
	clear(k.pressed)
	clear(k.toggledLayers)
	k.toggledLayers = k.toggledLayers[:0]
	return k.out.releaseAll()
}

// Handle processes a physical event and reports whether the original is consumed.
func (k *SimulatedKeyboard) Handle(event Event) (Disposition, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	switch event.Kind {
	case Press:
		return k.press(event.Key)
	case Release:
		return k.release(event.Key)
	default:
		return PassThrough, nil
	}
}

func (k *SimulatedKeyboard) press(key keys.Key) (Disposition, error) {
	if p, ok := k.pressed[key]; ok {
		return k.repeat(key, p)
	}
	plan := resolvePlan(k.config, k.effectiveLayer(), key, k.activeModifiers())
	if shouldReleaseSuppressed(key, plan) {
		if err := k.releaseSuppressedPresses(); err != nil {
			return k.pressPassthrough(key), err
		}
	}
	if plan.passthrough {
		return k.pressPassthrough(key), nil
	}

	suppressed, err := k.out.suppressModifiers(plan.suppressMods)
	if err != nil {
		return k.pressPassthrough(key), errors.Join(err, k.out.unsuppressModifiers(suppressed))
	}

	p := &keyPress{steps: plan.steps, suppressed: suppressed}
	if err := k.runSteps(p, false); err != nil {
		releaseErr := k.out.releaseKeys(p.held)
		restoreErr := k.out.unsuppressModifiers(p.suppressed)
		return k.pressPassthrough(key), errors.Join(err, releaseErr, restoreErr)
	}
	if plan.switchLayer != "" {
		k.activeLayer = plan.switchLayer
	}
	if plan.toggleLayer != "" {
		k.toggledLayers = append(k.toggledLayers, toggledLayer{trigger: key, layer: plan.toggleLayer})
		p.toggled = true
	}
	k.pressed[key] = p
	return Consume, nil
}

func (k *SimulatedKeyboard) pressPassthrough(key keys.Key) Disposition {
	k.pressed[key] = &keyPress{passthrough: true}
	return k.out.passThroughPress(key)
}

func (k *SimulatedKeyboard) repeat(key keys.Key, p *keyPress) (Disposition, error) {
	if p.released {
		return Consume, nil
	}
	if p.passthrough {
		return k.out.passThroughRepeat(key), nil
	}
	err := k.runSteps(p, true)
	if err == nil && p.toggled {
		k.prioritizeToggle(key)
	}
	return Consume, err
}

func (k *SimulatedKeyboard) release(key keys.Key) (Disposition, error) {
	p, ok := k.pressed[key]
	if !ok {
		return PassThrough, nil
	}
	delete(k.pressed, key)
	if p.passthrough {
		return k.out.passThroughRelease(key), nil
	}
	if p.released {
		return Consume, nil
	}
	return Consume, k.releasePress(key, p)
}

func (k *SimulatedKeyboard) releasePress(trigger keys.Key, p *keyPress) error {
	if p.toggled {
		k.toggledLayers = slices.DeleteFunc(k.toggledLayers, func(tl toggledLayer) bool {
			return tl.trigger == trigger
		})
		p.toggled = false
	}
	releaseErr := k.out.releaseKeys(p.held)
	restoreErr := k.out.unsuppressModifiers(p.suppressed)
	p.steps = nil
	p.held = nil
	p.suppressed = nil
	p.released = true
	return errors.Join(releaseErr, restoreErr)
}

func shouldReleaseSuppressed(key keys.Key, plan pressPlan) bool {
	if plan.passthrough {
		_, isMod := keys.ModifierOf(key)
		return !isMod
	}
	return len(plan.steps) > 0
}

func (k *SimulatedKeyboard) releaseSuppressedPresses() error {
	var result error
	for trigger, p := range k.pressed {
		if len(p.suppressed) > 0 {
			result = errors.Join(result, k.releasePress(trigger, p))
		}
	}
	return result
}

func (k *SimulatedKeyboard) activeModifiers() keys.Modifiers {
	mods := k.out.activeModifiers()
	for key, p := range k.pressed {
		if !p.passthrough && !p.released && len(p.steps) == 0 {
			if mod, ok := keys.ModifierOf(key); ok {
				mods |= mod
			}
		}
	}
	return mods
}

func (k *SimulatedKeyboard) prioritizeToggle(trigger keys.Key) {
	last := len(k.toggledLayers) - 1
	i := slices.IndexFunc(k.toggledLayers, func(tl toggledLayer) bool {
		return tl.trigger == trigger
	})
	if i >= 0 && i < last {
		toggle := k.toggledLayers[i]
		copy(k.toggledLayers[i:], k.toggledLayers[i+1:])
		k.toggledLayers[last] = toggle
	}
}

func (k *SimulatedKeyboard) runSteps(p *keyPress, repeat bool) error {
	for _, step := range p.steps {
		if step.tap {
			if err := k.out.sendSequence(step.keys); err != nil {
				return err
			}
			continue
		}
		if repeat {
			if err := k.out.repeatKeys(step.keys); err != nil {
				return err
			}
			continue
		}
		if err := k.unsuppressForKeys(p, step.keys); err != nil {
			return err
		}
		held, err := k.out.acquireKeys(step.keys)
		p.held = append(p.held, held...)
		if err != nil {
			return err
		}
	}
	return nil
}

func (k *SimulatedKeyboard) unsuppressForKeys(p *keyPress, target []keys.Key) error {
	if len(p.suppressed) == 0 {
		return nil
	}
	var restore, keep []keys.Key
	for _, key := range p.suppressed {
		if slices.Contains(target, key) {
			restore = append(restore, key)
		} else {
			keep = append(keep, key)
		}
	}
	if len(restore) == 0 {
		return nil
	}
	p.suppressed = keep
	return k.out.unsuppressModifiers(restore)
}
