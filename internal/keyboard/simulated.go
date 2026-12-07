package keyboard

import (
	"errors"
	"slices"
	"sync"

	"github.com/zakuro9715/DvorakZ/internal/config"
	"github.com/zakuro9715/DvorakZ/internal/keys"
)

type heldKey struct {
	code     Code
	override bool
}

// SimulatedKeyboard owns input and output state. Serialize event operations;
// ReplaceConfig may run concurrently with them.
type SimulatedKeyboard struct {
	mu              sync.Mutex
	config          *snapshot
	activeLayer     string
	toggledLayers   []toggledLayer
	output          Output
	mode            Mode
	pressed         map[Code]*keyPress
	pendingReleases map[Code][]heldKey
	held            map[Code]int
	deferred        map[Code]bool
	consumed        map[Code]bool
	deferredOrder   []Code
	suppressed      map[Code]int
	overrideHeld    map[Code]int
	emitted         map[Code]bool
}

// NewSimulatedKeyboard creates an engine. Use Forward when the output must
// receive original keys as well as replacements, as with a virtual device.
func NewSimulatedKeyboard(cfg config.Config, output Output, mode Mode) *SimulatedKeyboard {
	k := &SimulatedKeyboard{
		output:          output,
		mode:            mode,
		pressed:         make(map[Code]*keyPress),
		pendingReleases: make(map[Code][]heldKey),
		held:            make(map[Code]int),
		deferred:        make(map[Code]bool),
		consumed:        make(map[Code]bool),
		suppressed:      make(map[Code]int),
		overrideHeld:    make(map[Code]int),
		emitted:         make(map[Code]bool),
	}
	k.ReplaceConfig(cfg)
	return k
}

// IsPressed reports whether a physical key is down.
func (k *SimulatedKeyboard) IsPressed(code Code) bool {
	p := k.pressed[code]
	return p != nil && !p.released
}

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
	case Press, Repeat, Tap:
		if _, err := k.retryModifierReleases(&event.Code); err != nil {
			if event.Kind == Press {
				k.consumeFailedPress(event.Code)
			}
			return Consume, err
		}
	}
	switch event.Kind {
	case Press:
		handled, err := k.press(event.InputKey, false)
		if !handled && blocksInput(k.pendingReleases[event.Code]) {
			k.consumeFailedPress(event.Code)
			return Consume, err
		}
		return Disposition(handled), err
	case Release:
		cleanupErr := k.retryReleases(event.Code)
		handled, err := k.release(event.Code, false)
		if err == nil {
			_, err = k.restoreImmediateModifiers()
		}
		return Disposition(handled), errors.Join(cleanupErr, err)
	case Repeat:
		return k.repeat(event.Code)
	case Tap:
		if err := k.retryReleases(event.Code); err != nil {
			return Disposition(k.mode == Forward), err
		}
		if err := k.finishFailedRelease(event.Code); err != nil {
			return Consume, err
		}
		handled, err := k.tap(event.InputKey)
		if err == nil {
			_, err = k.restoreImmediateModifiers()
		}
		return handled || Disposition(blocksInput(k.pendingReleases[event.Code])), err
	default:
		return false, nil
	}
}

func (k *SimulatedKeyboard) consumeFailedPress(code Code) {
	if k.pressed[code] == nil {
		k.pressed[code] = &keyPress{trigger: code, mapped: true}
	}
}

// PreparePointerInput retries pending modifier transitions before a pointer gesture.
// The backend should consume the current gesture if cleanup was attempted.
func (k *SimulatedKeyboard) PreparePointerInput() (bool, error) {
	return k.retryModifierReleases(nil)
}

func (k *SimulatedKeyboard) retryModifierReleases(current *Code) (bool, error) {
	attempted, result := k.retryPendingModifierReleases()
	for trigger, p := range k.pressed {
		if (current == nil || trigger != *current) && p.released && p.releaseFailed && slices.ContainsFunc(p.held, func(key heldKey) bool {
			return keys.ModifierForKey(key.code.Key) != 0
		}) {
			attempted = true
			_, err := k.release(trigger, false)
			result = errors.Join(result, err)
		}
	}
	if result == nil {
		restored, err := k.restoreImmediateModifiers()
		return attempted || restored, err
	}
	return attempted, result
}

func (k *SimulatedKeyboard) finishFailedRelease(code Code) error {
	if p := k.pressed[code]; p != nil && p.releaseFailed {
		if _, err := k.release(code, false); err != nil {
			return err
		}
		_, err := k.restoreImmediateModifiers()
		return err
	}
	return nil
}

func (k *SimulatedKeyboard) repeat(code Code) (Disposition, error) {
	p := k.pressed[code]
	if err := k.retryReleases(code); err != nil {
		return Disposition(p != nil && !p.passthrough), err
	}
	if p == nil {
		return false, nil
	}
	if p.released {
		return Disposition(!p.passthrough), nil
	}
	if err := k.prepareRepeatModifiers(p); err != nil {
		return Disposition(!p.passthrough), err
	}
	if !p.action {
		if p.passthrough {
			return false, nil
		}
		for _, dst := range p.held {
			if err := k.repeatHeld(dst, p.destinationChord); err != nil {
				return Consume, err
			}
		}
		return Consume, nil
	}

	err := k.repeatActionSteps(p)
	if err == nil && p.toggled {
		k.prioritizeToggle(code)
	}
	if err != nil && p.forwardStarted {
		p.steps = nil
		releaseErr := k.releaseHeld(p, true)
		if releaseErr == nil {
			k.releaseSuppressed(p)
		}
		return Consume, errors.Join(err, releaseErr)
	}
	if err != nil && len(p.held) == 0 && !p.toggled {
		k.releaseSuppressed(p)
		delete(k.pressed, code)
	}
	return Disposition(err == nil || len(p.held) > 0 || p.toggled || k.mode == Forward), err
}

func (k *SimulatedKeyboard) prepareRepeatModifiers(p *keyPress) error {
	if !p.action && !p.deferred && len(p.suppress) == 0 {
		return k.flushDestinationModifiers(p)
	}
	if p.action && !stepsEmitKeys(p.steps) {
		return nil
	}
	if len(p.suppress) == 0 {
		if p.action {
			return k.flushDeferred(nil, false)
		}
		return nil
	}
	repeat := keyPress{suppress: p.suppress}
	if p.action {
		// Earlier action steps can still need suppression on the initial press.
		repeat.suppress = slices.DeleteFunc(slices.Clone(p.suppress), func(code Code) bool {
			return slices.ContainsFunc(p.held, func(key heldKey) bool { return key.code == code })
		})
	}
	if err := k.suppressModifiers(&repeat); err != nil {
		return err
	}
	k.releaseSuppressed(&repeat)
	return nil
}

func (k *SimulatedKeyboard) flushDestinationModifiers(p *keyPress) error {
	if !p.mapped {
		return k.flushDeferred(p.suppress, true)
	}
	if len(p.destinations) != 1 || len(p.suppress) != 0 {
		return k.flushDeferred(p.suppress, false)
	}
	var excluded []Code
	for _, held := range k.pressed {
		if held.action && !stepsEmitKeys(held.steps) {
			for _, entry := range held.suppressed {
				excluded = append(excluded, entry.code)
			}
		}
	}
	return k.flushDeferred(excluded, true)
}

func (k *SimulatedKeyboard) tap(input InputKey) (Disposition, error) {
	p := k.preparePress(input)
	p.trigger = input.Code
	if p.action {
		disp, done, err := k.tapAction(input, p)
		if done {
			return disp, err
		}
		p = &keyPress{trigger: input.Code, destinations: []Code{input.Code}}
	}
	emit := p.mapped || k.mode == Forward
	if !emit {
		if err := k.flushDeferred(nil, true); err != nil {
			return Disposition(k.mode == Forward), err
		}
		return Disposition(k.IsOutputHeld(p.destinations[0]) || k.suppressed[p.destinations[0]] > 0), nil
	}
	if err := k.suppressModifiers(p); err != nil {
		return Disposition(k.mode == Forward), err
	}
	if err := k.flushDestinationModifiers(p); err != nil {
		return Disposition(k.mode == Forward), errors.Join(err, k.rollbackSuppressed(p))
	}
	if err := k.acquireDestinations(p, true, len(p.destinations) > 1); err != nil {
		return Disposition(k.mode == Forward), errors.Join(err, k.rollbackSuppressed(p))
	}
	err := k.rollbackHeld(p, true)
	k.releaseSuppressed(p)
	return Consume, err
}

func (k *SimulatedKeyboard) tapAction(input InputKey, p *keyPress) (Disposition, bool, error) {
	if err := k.suppressModifiers(p); err != nil {
		return Disposition(k.mode == Forward), true, err
	}
	if stepsEmitKeys(p.steps) {
		if err := k.flushDeferred(p.suppress, false); err != nil {
			return Disposition(k.mode == Forward), true, errors.Join(err, k.rollbackSuppressed(p))
		}
	}
	ran, err := k.runAction(p, true)
	if ran {
		if !p.forwardStarted || len(p.held) == 0 {
			if err != nil {
				err = errors.Join(err, k.rollbackSuppressed(p))
			} else {
				k.releaseSuppressed(p)
			}
		}
		disp, finishErr := k.finishActionTap(input.Code, p, err)
		return disp, true, finishErr
	}
	if rollbackErr := k.rollbackSuppressed(p); rollbackErr != nil {
		return Disposition(k.mode == Forward), true, rollbackErr
	}
	return false, false, nil
}

func (k *SimulatedKeyboard) finishActionTap(code Code, p *keyPress, err error) (Disposition, error) {
	if p.forwardStarted && len(p.held) != 0 {
		p.steps = nil
		k.pressed[code] = p
	}
	return Disposition(err == nil || p.forwardStarted || k.mode == Forward), err
}

func (k *SimulatedKeyboard) press(input InputKey, recovery bool) (bool, error) {
	previous := k.pressed[input.Code]
	if err := k.retryReleases(input.Code); err != nil {
		if k.mode == Intercept && previous == nil {
			p := &keyPress{trigger: input.Code, destinations: []Code{input.Code}}
			consumed, pressErr := k.pressDestinations(p, recovery)
			return consumed, errors.Join(err, pressErr)
		}
		return k.mode == Forward || (previous != nil && !previous.passthrough), err
	}
	if previous != nil {
		if !previous.releaseFailed {
			return !previous.passthrough, nil
		}
		if err := k.finishFailedRelease(input.Code); err != nil {
			return true, err
		}
	}
	p := k.preparePress(input)
	p.trigger = input.Code
	if p.action {
		if handled, err := k.pressAction(input.Code, p, recovery); handled || err != nil {
			return handled, err
		}
		p = &keyPress{trigger: input.Code, destinations: []Code{input.Code}}
	}
	return k.pressDestinations(p, recovery)
}

func (k *SimulatedKeyboard) pressDeferredModifier(p *keyPress) bool {
	code := p.destinations[0]
	if !p.deferrable || (k.held[code] > 0 && !k.deferred[code]) || k.overrideHeld[code] > 0 {
		return false
	}
	k.held[code]++
	k.markDeferred(code)
	p.held = []heldKey{{code: code}}
	p.deferred = true
	k.pressed[p.trigger] = p
	return true
}

func (k *SimulatedKeyboard) pressDestinations(p *keyPress, recovery bool) (bool, error) {
	if !recovery && k.pressDeferredModifier(p) {
		return true, nil
	}
	emit := p.mapped || (k.mode == Forward)
	p.passthrough = !emit && !k.IsOutputHeld(p.destinations[0]) && k.suppressed[p.destinations[0]] == 0
	if err := k.suppressModifiers(p); err != nil {
		return (k.mode == Forward), err
	}
	if err := k.flushDestinationModifiers(p); err != nil {
		return (k.mode == Forward), errors.Join(err, k.rollbackSuppressed(p))
	}
	k.pressed[p.trigger] = p
	// A consumed native press still needs output once suppression ends.
	emit = emit || k.suppressed[p.destinations[0]] > 0
	if err := k.acquireDestinations(p, emit, p.mapped && len(p.destinations) > 1); err != nil {
		delete(k.pressed, p.trigger)
		return (k.mode == Forward), errors.Join(err, k.rollbackSuppressed(p))
	}
	return !p.passthrough, nil
}

func (k *SimulatedKeyboard) pressAction(code Code, p *keyPress, recovery bool) (bool, error) {
	if recovery {
		p.recovered = true
		if p.forward != nil {
			if err := k.acquireForward(p); err != nil {
				return k.mode == Forward, err
			}
		}
		p.snapshot = nil
		k.pressed[code] = p
		return true, nil
	}
	if err := k.suppressModifiers(p); err != nil {
		return k.mode == Forward, err
	}
	if stepsEmitKeys(p.steps) {
		if err := k.flushDeferred(p.suppress, false); err != nil {
			return k.mode == Forward, errors.Join(err, k.rollbackSuppressed(p))
		}
	}
	ran, err := k.runAction(p, false)
	if err != nil {
		if p.forwardStarted {
			if len(p.held) == 0 {
				err = errors.Join(err, k.rollbackSuppressed(p))
			}
			p.steps = nil
			k.pressed[code] = p
		} else {
			err = errors.Join(err, k.rollbackSuppressed(p))
		}
		return p.forwardStarted || k.mode == Forward, err
	}
	if !ran {
		if rollbackErr := k.rollbackSuppressed(p); rollbackErr != nil {
			return k.mode == Forward, rollbackErr
		}
		return false, nil
	}
	p.snapshot = nil
	k.pressed[code] = p
	return true, nil
}

func (k *SimulatedKeyboard) release(code Code, syncing bool) (bool, error) {
	p := k.pressed[code]
	if p == nil {
		return (k.mode == Forward), nil
	}
	p.released = true
	if p.deferred {
		return k.releaseDeferredModifier(code, p, syncing)
	}
	if p.action {
		if p.toggled {
			k.deactivateToggle(code)
			p.toggled = false
		}
		if err := k.releaseHeld(p, true); err != nil {
			return true, err
		}
		k.releaseSuppressed(p)
		delete(k.pressed, code)
		return true, nil
	}
	emit := p.mapped || (k.mode == Forward)
	consumed := emit
	if len(p.held) == 1 {
		dst := p.held[0].code
		consumed = emit || k.held[dst] > 1 || k.suppressed[dst] > 0 || k.deferred[dst] || k.overrideHeld[dst] > 0
		emit = emit || (consumed && k.emitted[dst])
	}
	if p.releaseFailed {
		emit = true
		consumed = true
	}
	if err := k.releaseHeld(p, emit); err != nil {
		return consumed, err
	}
	k.releaseSuppressed(p)
	delete(k.pressed, code)
	return consumed, nil
}

func (k *SimulatedKeyboard) releaseDeferredModifier(trigger Code, p *keyPress, syncing bool) (bool, error) {
	code := p.held[0].code
	if k.held[code] > 1 {
		k.held[code]--
		delete(k.pressed, trigger)
		return true, nil
	}
	delete(k.held, code)
	if k.deferred[code] {
		return true, k.releaseUnflushedModifier(trigger, code, syncing)
	}
	if (k.suppressed[code] == 0 || k.emitted[code]) && k.overrideHeld[code] == 0 {
		if err := k.output.Send(Event{code, Release}); err != nil {
			k.held[code] = 1
			p.releaseFailed = true
			return true, err
		}
	}
	if k.overrideHeld[code] == 0 {
		delete(k.emitted, code)
	}
	delete(k.pressed, trigger)
	return true, nil
}

func (k *SimulatedKeyboard) releaseUnflushedModifier(trigger, code Code, syncing bool) error {
	wasConsumed := k.consumed[code]
	if k.overrideHeld[code] == 0 || k.emitted[code] {
		k.clearDeferred(code)
	}
	delete(k.pressed, trigger)
	if wasConsumed || syncing || k.suppressed[code] > 0 || k.overrideHeld[code] > 0 {
		return nil
	}
	if err := k.output.Send(Event{code, Press}); err != nil {
		return err
	}
	k.emitted[code] = true
	if err := k.output.Send(Event{code, Release}); err != nil {
		k.held[code] = 1
		k.pendingReleases[trigger] = append(k.pendingReleases[trigger], heldKey{code: code})
		return err
	}
	delete(k.emitted, code)
	return nil
}

// SyncPressed reconciles a device snapshot without running actions for recovered presses.
func (k *SimulatedKeyboard) SyncPressed(inputs []InputKey) error {
	var cleanupErr error
	for trigger := range k.pendingReleases {
		cleanupErr = errors.Join(cleanupErr, k.retryReleases(trigger))
	}
	present := make(map[Code]bool, len(inputs))
	for _, input := range inputs {
		present[input.Code] = true
	}
	for code, press := range k.pressed {
		if !present[code] || press.releaseFailed {
			if _, err := k.release(code, true); err != nil {
				cleanupErr = errors.Join(cleanupErr, err)
			}
		}
	}
	if cleanupErr != nil {
		return cleanupErr
	}
	for _, input := range inputs {
		if _, err := k.press(input, true); err != nil {
			return err
		}
	}
	return nil
}
