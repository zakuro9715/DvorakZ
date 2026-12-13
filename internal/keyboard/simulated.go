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
	config        config.Config
	activeLayer   string
	toggledLayers []toggledLayer
	output        Output
	pressed       map[keys.Key]*keyPress
	held          map[keys.Key]int
	emitted       map[keys.Key]bool
}

type toggledLayer struct {
	trigger keys.Key
	layer   string
}

type keyPress struct {
	passthrough bool
	steps       []actionStep
	held        []keys.Key
	toggled     bool
}

// NewSimulatedKeyboard creates a remapping engine.
func NewSimulatedKeyboard(cfg config.Config, output Output) *SimulatedKeyboard {
	k := &SimulatedKeyboard{
		output:  output,
		pressed: make(map[keys.Key]*keyPress),
		held:    make(map[keys.Key]int),
		emitted: make(map[keys.Key]bool),
	}
	k.ReplaceConfig(cfg)
	return k
}

// ReleaseAll releases synthetic output and clears physical state.
func (k *SimulatedKeyboard) ReleaseAll() error {
	k.mu.Lock()
	defer k.mu.Unlock()
	clear(k.pressed)
	clear(k.held)
	clear(k.toggledLayers)
	k.toggledLayers = k.toggledLayers[:0]
	var result error
	for key := range k.emitted {
		if err := k.output.Send(Event{Key: key, Kind: Release}); err != nil {
			result = errors.Join(result, err)
			continue
		}
		delete(k.emitted, key)
	}
	return result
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
	plan := k.resolvePlan(key)
	if plan.passthrough {
		k.pressed[key] = &keyPress{passthrough: true}
		return PassThrough, nil
	}

	p := &keyPress{steps: plan.steps}
	if err := k.runSteps(p, false); err != nil {
		return PassThrough, errors.Join(err, k.releaseKeys(p.held))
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

func (k *SimulatedKeyboard) repeat(key keys.Key, p *keyPress) (Disposition, error) {
	if p.passthrough {
		return PassThrough, nil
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
		return PassThrough, nil
	}
	if p.toggled {
		k.toggledLayers = slices.DeleteFunc(k.toggledLayers, func(tl toggledLayer) bool {
			return tl.trigger == key
		})
	}
	return Consume, k.releaseKeys(p.held)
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
			if err := k.sendSequence(step.keys); err != nil {
				return err
			}
			continue
		}
		if repeat {
			for _, key := range step.keys {
				if err := k.output.Send(Event{Key: key, Kind: Press}); err != nil {
					return err
				}
			}
			continue
		}
		held, err := k.acquireKeys(step.keys)
		p.held = append(p.held, held...)
		if err != nil {
			return err
		}
	}
	return nil
}

func (k *SimulatedKeyboard) acquireOutput(key keys.Key) error {
	k.held[key]++
	if k.held[key] == 1 {
		if err := k.output.Send(Event{Key: key, Kind: Press}); err != nil {
			delete(k.held, key)
			return err
		}
		k.emitted[key] = true
	}
	return nil
}

func (k *SimulatedKeyboard) releaseOutput(key keys.Key) error {
	if k.held[key] > 1 {
		k.held[key]--
		return nil
	}
	delete(k.held, key)
	if err := k.output.Send(Event{Key: key, Kind: Release}); err != nil {
		// Keep emitted[key] set so ReleaseAll can retry releasing it later.
		return err
	}
	delete(k.emitted, key)
	return nil
}

func (k *SimulatedKeyboard) acquireKeys(target []keys.Key) ([]keys.Key, error) {
	held := make([]keys.Key, 0, len(target))
	seen := make(map[keys.Key]bool, len(target))
	for _, key := range target {
		if seen[key] {
			if err := k.output.Send(Event{Key: key, Kind: Press}); err != nil {
				return held, err
			}
		}
		if err := k.acquireOutput(key); err != nil {
			return held, err
		}
		seen[key] = true
		held = append(held, key)
	}
	return held, nil
}

func (k *SimulatedKeyboard) releaseKeys(held []keys.Key) error {
	var result error
	for _, key := range slices.Backward(held) {
		if err := k.releaseOutput(key); err != nil {
			result = errors.Join(result, err)
		}
	}
	return result
}

func (k *SimulatedKeyboard) sendSequence(sequence []keys.Key) error {
	for _, key := range sequence {
		if err := k.acquireOutput(key); err != nil {
			return err
		}
		if err := k.releaseOutput(key); err != nil {
			return err
		}
	}
	return nil
}
