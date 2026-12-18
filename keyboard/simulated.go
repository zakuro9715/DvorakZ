package keyboard

import (
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/keys"
)

// SimulatedKeyboard owns input and output state. All methods are safe for
// concurrent use.
type SimulatedKeyboard struct {
	mu            sync.Mutex
	config        compiledConfig
	activeLayer   string
	toggledLayers []toggledLayer
	pressed       map[keys.Key]*keyPress
	inFlight      map[*keyPress]keys.Key
	out           outputState
	afterFunc     AfterFunc
	onError       func(error)
	exitRequested chan struct{}
	pauseChanged  chan struct{}
	paused        bool
}

type toggledLayer struct {
	trigger keys.Key
	layer   string
}

type keyPress struct {
	passthrough     bool
	steps           []actionStep
	held            []keys.Key
	suppressed      []keys.Key
	pendingSuppress keys.Modifiers
	switchLayer     string
	toggleLayer     string
	toggled         bool
	released        bool
	releasePending  bool
	repeating       bool
	timer           Timer
	timerGen        uint64
}

//nolint:ireturn // Matches AfterFunc signature returning Timer interface.
func defaultAfterFunc(d time.Duration, f func()) Timer {
	return time.AfterFunc(d, f)
}

// NewSimulatedKeyboard creates a remapping engine.
func NewSimulatedKeyboard(cfg config.Config, output Output, opts ...OptionFunc) *SimulatedKeyboard {
	k := &SimulatedKeyboard{
		pressed:       make(map[keys.Key]*keyPress),
		inFlight:      make(map[*keyPress]keys.Key),
		out:           newOutputState(output),
		afterFunc:     defaultAfterFunc,
		exitRequested: make(chan struct{}),
		pauseChanged:  make(chan struct{}, 1),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(k)
		}
	}
	k.ReplaceConfig(cfg)
	return k
}

// ExitRequested returns a channel that closes when an exit action executes.
func (k *SimulatedKeyboard) ExitRequested() <-chan struct{} {
	return k.exitRequested
}

// Paused reports whether remapping is paused.
func (k *SimulatedKeyboard) Paused() bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.paused
}

// PauseChanged signals a single consumer to read Paused after the state changes.
// Multiple changes may share one pending notification.
func (k *SimulatedKeyboard) PauseChanged() <-chan struct{} {
	return k.pauseChanged
}

// SetPaused changes the pause state without clearing held keys or pending actions.
func (k *SimulatedKeyboard) SetPaused(paused bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.setPausedLocked(paused)
}

func (k *SimulatedKeyboard) setPausedLocked(paused bool) {
	if k.paused == paused {
		return
	}
	k.paused = paused
	select {
	case k.pauseChanged <- struct{}{}:
	default:
	}
}

// RequestExit stops further remapping and notifies the application to shut down.
func (k *SimulatedKeyboard) RequestExit() {
	k.mu.Lock()
	defer k.mu.Unlock()
	if !k.exiting() {
		close(k.exitRequested)
	}
}

func (k *SimulatedKeyboard) exiting() bool {
	select {
	case <-k.exitRequested:
		return true
	default:
		return false
	}
}

// ReleaseAll releases synthetic output and clears physical state.
func (k *SimulatedKeyboard) ReleaseAll() error {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.releaseAllLocked()
}

// Reset releases synthetic output, clears physical state, and restores the default layer.
func (k *SimulatedKeyboard) Reset() error {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.activeLayer = ""
	return k.releaseAllLocked()
}

func (k *SimulatedKeyboard) releaseAllLocked() error {
	for p := range k.inFlight {
		stopPressTimer(p)
		p.released = true
	}
	for _, p := range k.pressed {
		stopPressTimer(p)
		p.released = true
	}
	clear(k.inFlight)
	clear(k.pressed)
	clear(k.toggledLayers)
	k.toggledLayers = k.toggledLayers[:0]
	return k.out.releaseAll()
}

// Handle processes a physical event and reports whether the original is consumed.
func (k *SimulatedKeyboard) Handle(event Event) (Disposition, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.exiting() {
		if p := k.pressed[event.Key]; p != nil && !p.passthrough {
			return Consume, nil
		}
		return PassThrough, nil
	}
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
	if k.paused {
		return k.pressWhilePaused(key)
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

	p := &keyPress{
		steps:           plan.steps,
		pendingSuppress: plan.suppressMods,
		switchLayer:     plan.switchLayer,
		toggleLayer:     plan.toggleLayer,
	}
	waiting, err := k.runStepsFrom(key, p, 0, false)
	if err != nil {
		k.cancelTimer(p)
		releaseErr := k.out.releaseKeys(p.held)
		restoreErr := k.out.unsuppressModifiers(p.suppressed)
		return k.pressPassthrough(key), errors.Join(err, releaseErr, restoreErr)
	}
	if !waiting {
		k.commitLayers(key, p)
	}
	k.pressed[key] = p
	return Consume, nil
}

func (k *SimulatedKeyboard) pressWhilePaused(key keys.Key) (Disposition, error) {
	action := pausedAction(k.config.global, key, k.physicalModifiers())
	if action == 0 {
		if shouldReleaseSuppressed(key, pressPlan{passthrough: true}) {
			if err := k.releaseSuppressedPresses(); err != nil {
				return k.pressPassthrough(key), err
			}
		}
		return k.pressPassthrough(key), nil
	}
	if action == config.ResumeAction {
		k.setPausedLocked(false)
	}
	if action == config.ExitAction {
		close(k.exitRequested)
	}
	k.pressed[key] = &keyPress{released: true}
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
	if k.paused || p.timer != nil {
		return Consume, nil
	}
	p.repeating = true
	paused, err := k.runStepsFrom(key, p, 0, true)
	if !paused {
		p.repeating = false
		if err == nil && p.toggled {
			k.prioritizeToggle(key)
		}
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
	if p.timer != nil && !p.repeating {
		p.releasePending = true
		return Consume, nil
	}
	return Consume, k.releasePress(key, p)
}

func (k *SimulatedKeyboard) releasePress(trigger keys.Key, p *keyPress) error {
	k.cancelTimer(p)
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
	p.pendingSuppress = 0
	p.switchLayer = ""
	p.toggleLayer = ""
	p.releasePending = false
	p.repeating = false
	p.released = true
	return errors.Join(releaseErr, restoreErr)
}

func shouldReleaseSuppressed(key keys.Key, plan pressPlan) bool {
	if plan.passthrough {
		_, isMod := keys.ModifierOf(key)
		return !isMod
	}
	return hasKeyOutput(plan.steps)
}

func (k *SimulatedKeyboard) releaseSuppressedPresses() error {
	var result error
	for trigger, p := range k.pressed {
		if len(p.suppressed) > 0 || p.pendingSuppress != 0 {
			result = errors.Join(result, k.releasePress(trigger, p))
		}
	}
	for p, trigger := range k.inFlight {
		if len(p.suppressed) > 0 || p.pendingSuppress != 0 {
			result = errors.Join(result, k.releasePress(trigger, p))
		}
	}
	return result
}

func (k *SimulatedKeyboard) activeModifiers() keys.Modifiers {
	mods := k.out.activeModifiers()
	for key, p := range k.pressed {
		if !p.passthrough && !p.released && !hasKeyOutput(p.steps) {
			if mod, ok := keys.ModifierOf(key); ok {
				mods |= mod
			}
		}
	}
	return mods
}

func (k *SimulatedKeyboard) physicalModifiers() keys.Modifiers {
	var mods keys.Modifiers
	for key := range k.pressed {
		if mod, ok := keys.ModifierOf(key); ok {
			mods |= mod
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

func (k *SimulatedKeyboard) runStepsFrom(trigger keys.Key, p *keyPress, start int, repeat bool) (bool, error) {
	for i := start; i < len(p.steps); i++ {
		step := p.steps[i]
		if step.control == config.ExitAction {
			close(k.exitRequested)
			return false, nil
		}
		if step.control == config.PauseAction {
			k.setPausedLocked(true)
			continue
		}
		if step.control == config.ResumeAction {
			k.setPausedLocked(false)
			continue
		}
		if step.delay > 0 {
			k.scheduleResume(trigger, p, i+1, repeat, step.delay)
			return true, nil
		}
		if len(step.taps) > 0 {
			if err := k.runTapStep(p, step.taps); err != nil {
				return false, err
			}
			continue
		}
		if p.pendingSuppress != 0 {
			needSuppress := p.pendingSuppress &^ keyModifiers(step.keys)
			if err := k.suppressPending(p, needSuppress); err != nil {
				return false, err
			}
		}
		if repeat {
			if err := k.out.repeatKeys(step.keys); err != nil {
				return false, err
			}
			continue
		}
		if err := k.unsuppressKeys(p, step.keys, false); err != nil {
			return false, err
		}
		held, err := k.out.acquireKeys(step.keys)
		p.held = append(p.held, held...)
		if err != nil {
			return false, err
		}
	}
	return false, nil
}

func (k *SimulatedKeyboard) suppressPending(p *keyPress, mods keys.Modifiers) error {
	if mods == 0 {
		return nil
	}
	suppressed, err := k.out.suppressModifiers(mods)
	p.suppressed = append(p.suppressed, suppressed...)
	p.pendingSuppress &^= mods
	return err
}

func (k *SimulatedKeyboard) runTapStep(p *keyPress, taps []keys.Chord) error {
	for _, chord := range taps {
		modKeys := chord.Modifiers.Keys()
		if p.pendingSuppress != 0 {
			needSuppress := p.pendingSuppress &^ keyModifiers(modKeys)
			if err := k.suppressPending(p, needSuppress); err != nil {
				return err
			}
		}
		if err := k.unsuppressKeys(p, modKeys, true); err != nil {
			return err
		}
		if err := k.out.tapChord(chord); err != nil {
			return err
		}
	}
	return nil
}

func stopPressTimer(p *keyPress) {
	if p.timer != nil {
		p.timer.Stop()
		p.timer = nil
		p.timerGen++
	}
}

func (k *SimulatedKeyboard) cancelTimer(p *keyPress) {
	if p.timer != nil {
		stopPressTimer(p)
		delete(k.inFlight, p)
	}
}

func (k *SimulatedKeyboard) scheduleResume(trigger keys.Key, p *keyPress, next int, repeat bool, d time.Duration) {
	p.timerGen++
	gen := p.timerGen
	k.inFlight[p] = trigger
	p.timer = k.afterFunc(d, func() {
		k.resumePress(trigger, p, next, repeat, gen)
	})
}

func (k *SimulatedKeyboard) resumePress(trigger keys.Key, p *keyPress, next int, repeat bool, gen uint64) {
	k.mu.Lock()
	if k.exiting() || p.released || p.timerGen != gen {
		k.mu.Unlock()
		return
	}
	p.timer = nil
	delete(k.inFlight, p)

	paused, err := k.runStepsFrom(trigger, p, next, repeat)
	if err != nil {
		if !repeat {
			err = errors.Join(err, k.releasePress(trigger, p))
		} else {
			p.repeating = false
		}
		handler := k.onError
		k.mu.Unlock()
		if handler != nil {
			handler(err)
		}
		return
	}
	if paused {
		k.mu.Unlock()
		return
	}
	if !repeat {
		k.commitLayers(trigger, p)
	} else {
		p.repeating = false
		if p.toggled {
			k.prioritizeToggle(trigger)
		}
	}
	var releaseErr error
	if p.releasePending {
		releaseErr = k.releasePress(trigger, p)
	}
	handler := k.onError
	k.mu.Unlock()
	if releaseErr != nil && handler != nil {
		handler(releaseErr)
	}
}

func (k *SimulatedKeyboard) commitLayers(trigger keys.Key, p *keyPress) {
	if p.switchLayer != "" {
		if _, ok := k.config.layers[p.switchLayer]; ok {
			k.activeLayer = p.switchLayer
		}
		p.switchLayer = ""
	}
	if p.toggleLayer != "" {
		if !p.releasePending {
			if _, ok := k.config.layers[p.toggleLayer]; ok {
				k.toggledLayers = append(k.toggledLayers, toggledLayer{trigger: trigger, layer: p.toggleLayer})
				p.toggled = true
			}
		}
		p.toggleLayer = ""
	}
}

func (k *SimulatedKeyboard) unsuppressKeys(p *keyPress, target []keys.Key, requeue bool) error {
	if len(p.suppressed) == 0 || len(target) == 0 {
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
	if requeue {
		p.pendingSuppress |= keyModifiers(restore)
	}
	return k.out.unsuppressModifiers(restore)
}
