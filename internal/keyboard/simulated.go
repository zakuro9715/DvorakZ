package keyboard

import (
	"sync/atomic"

	"github.com/zakuro9715/DvorakZ/internal/config"
)

// SimulatedKeyboard owns input and output state. Serialize event operations;
// ReplaceConfig may run concurrently with them.
type SimulatedKeyboard struct {
	config      atomic.Pointer[snapshot]
	output      Output
	mode        Mode
	activeLayer string
	pressed     map[Code]*keyPress
	held        map[Code]int
	emitted     map[Code]bool
}

// NewSimulatedKeyboard creates an engine. Use Forward when the output must
// receive original keys as well as replacements, as with a virtual device.
func NewSimulatedKeyboard(cfg config.Config, output Output, mode Mode) *SimulatedKeyboard {
	k := &SimulatedKeyboard{
		output:      output,
		mode:        mode,
		activeLayer: cfg.DefaultLayer,
		pressed:     make(map[Code]*keyPress),
		held:        make(map[Code]int),
		emitted:     make(map[Code]bool),
	}
	k.ReplaceConfig(cfg)
	return k
}

// IsPressed reports whether a physical key is down.
func (k *SimulatedKeyboard) IsPressed(code Code) bool { _, ok := k.pressed[code]; return ok }

// IsRemapped reports whether a physical key's original event is replaced.
func (k *SimulatedKeyboard) IsRemapped(code Code) bool {
	p := k.pressed[code]
	return p != nil && p.mapped
}

// IsOutputHeld reports whether the destination is held.
func (k *SimulatedKeyboard) IsOutputHeld(code Code) bool { return k.held[code] > 0 }

// Handle processes a physical event and reports whether the original is consumed.
func (k *SimulatedKeyboard) Handle(event InputEvent) (Disposition, error) {
	switch event.Kind {
	case Press:
		handled, err := k.press(event.InputKey, false)
		return Disposition(handled), err
	case Release:
		handled, err := k.release(event.Code)
		return Disposition(handled), err
	case Repeat:
		p := k.pressed[event.Code]
		if p == nil {
			return false, nil
		}
		if p.action {
			err := k.sendSequence(p.sequence)
			if err != nil {
				delete(k.pressed, event.Code)
			}
			return Disposition(err == nil || k.mode == Forward), err
		}
		if p.passthrough {
			return false, nil
		}
		return true, k.output.Send(Event{p.destination, Repeat})
	case Tap:
		p := k.preparePress(event.InputKey)
		if p.action {
			if p.switchLayer != "" {
				k.activeLayer = p.switchLayer
			}
			err := k.sendSequence(p.sequence)
			return Disposition(err == nil || k.mode == Forward), err
		}
		emit := p.mapped || k.mode == Forward
		if !emit {
			return Disposition(k.IsOutputHeld(p.destination)), nil
		}
		if err := k.acquire(p.destination, true); err != nil {
			return Disposition(k.mode == Forward), err
		}
		return Consume, k.releaseOutput(p.destination, true)
	default:
		return false, nil
	}
}

func (k *SimulatedKeyboard) press(input InputKey, recovery bool) (bool, error) {
	if p := k.pressed[input.Code]; p != nil {
		return !p.passthrough, nil
	}
	p := k.preparePress(input)
	k.pressed[input.Code] = p
	if p.action {
		if recovery {
			return true, nil
		}
		if p.switchLayer != "" {
			k.activeLayer = p.switchLayer
		}
		if err := k.sendSequence(p.sequence); err != nil {
			delete(k.pressed, input.Code)
			return (k.mode == Forward), err
		}
		return true, nil
	}
	emit := p.mapped || (k.mode == Forward)
	p.passthrough = !emit && !k.IsOutputHeld(p.destination)
	if err := k.acquire(p.destination, emit); err != nil {
		delete(k.pressed, input.Code)
		return (k.mode == Forward), err
	}
	return !p.passthrough, nil
}

func (k *SimulatedKeyboard) release(code Code) (bool, error) {
	p := k.pressed[code]
	if p == nil {
		return (k.mode == Forward), nil
	}
	if p.action {
		delete(k.pressed, code)
		return true, nil
	}
	emit := p.mapped || (k.mode == Forward)
	consumed := emit || k.held[p.destination] > 1
	if err := k.releaseOutput(p.destination, emit); err != nil {
		return (k.mode == Forward), err
	}
	delete(k.pressed, code)
	return consumed, nil
}

// SyncPressed reconciles a device snapshot without running actions for recovered presses.
func (k *SimulatedKeyboard) SyncPressed(inputs []InputKey) error {
	present := make(map[Code]bool, len(inputs))
	for _, input := range inputs {
		present[input.Code] = true
	}
	for code := range k.pressed {
		if !present[code] {
			if _, err := k.release(code); err != nil {
				return err
			}
		}
	}
	for _, input := range inputs {
		if _, err := k.press(input, true); err != nil {
			return err
		}
	}
	return nil
}
