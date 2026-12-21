package keyboard

import (
	"errors"
	"maps"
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
	layers        layerStack
	pressed       map[keys.Key]*keyPress
	inFlight      map[*keyPress]keys.Key
	out           outputState
	afterFunc     AfterFunc
	nowFunc       NowFunc
	onError       func(error)
	exitRequested chan struct{}
	pauseChanged  chan struct{}
	paused        bool
	taps          [2]tapTracker
}

type resolveEnv struct {
	layer     string
	mods      keys.Modifiers
	shiftKeys map[keys.Key]bool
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
		nowFunc:       time.Now,
		exitRequested: make(chan struct{}),
		pauseChanged:  make(chan struct{}, 1),
		taps: [2]tapTracker{
			{stage: tapStageGlobal},
			{stage: tapStageLayer},
		},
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
	k.layers.reset()
	return k.releaseAllLocked()
}

func (k *SimulatedKeyboard) releaseAllLocked() error {
	k.cancelAllTapTrackers()
	for p := range k.inFlight {
		p.invalidate()
	}
	for _, p := range k.pressed {
		p.invalidate()
	}
	clear(k.inFlight)
	clear(k.pressed)
	k.layers.clearToggles()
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
	if key == (keys.Key{}) {
		return k.executeLivePlan(key, pressPlan{passthrough: true})
	}
	return k.pressFromGlobal(key, k.nowFunc())
}

func (k *SimulatedKeyboard) pressFromGlobal(trigger keys.Key, at time.Time) (Disposition, error) {
	if k.exiting() {
		return Consume, nil
	}
	if k.paused {
		return k.pressWhilePaused(trigger)
	}
	env := k.captureEnv(trigger)
	res := keyResolution{
		trigger:       trigger,
		current:       trigger,
		remainingMods: env.mods,
	}
	res, plan, shortCircuit := resolveLayer(k.config.layers, k.config.global, res, env.shiftKeys)
	if shortCircuit {
		return k.handleGlobalShortCircuit(trigger, at, env, plan)
	}
	entry := &bufferedTap{
		res: res,
		at:  at,
	}
	disp, mismatch, err := k.feedTapStage(&k.taps[tapStageGlobal], k.config.global.taps, "", k.config.global.scope, entry, true)
	if mismatch {
		reDisp, reErr := k.pressFromGlobal(trigger, at)
		return reDisp, errors.Join(err, reErr)
	}
	return disp, err
}

func (k *SimulatedKeyboard) handleGlobalShortCircuit(
	trigger keys.Key,
	at time.Time,
	env resolveEnv,
	plan pressPlan,
) (Disposition, error) {
	err := k.flushAllTapTrackers()
	if k.exiting() {
		return Consume, err
	}
	if err != nil {
		return k.pressPassthrough(trigger), err
	}
	if !env.sameGlobal(k.captureEnv(trigger)) {
		return k.pressFromGlobal(trigger, at)
	}
	return k.executeLivePlan(trigger, plan)
}

func (k *SimulatedKeyboard) activeLayerName() string {
	return k.layers.active(k.config.defaultLayer)
}

func (k *SimulatedKeyboard) captureEnv(trigger keys.Key) resolveEnv {
	return resolveEnv{
		layer:     k.activeLayerName(),
		mods:      stripTriggerModifier(trigger, k.activeModifiers()),
		shiftKeys: k.activeShiftKeys(),
	}
}

func (e resolveEnv) sameGlobal(other resolveEnv) bool {
	return e.mods == other.mods && maps.Equal(e.shiftKeys, other.shiftKeys)
}

func (e resolveEnv) equal(other resolveEnv) bool {
	return e.layer == other.layer && e.sameGlobal(other)
}

func (k *SimulatedKeyboard) continueToLayerStage(entry *bufferedTap, isLive bool) (Disposition, error) {
	if k.exiting() {
		return Consume, nil
	}
	if isLive && k.paused {
		return k.pressWhilePaused(entry.res.trigger)
	}
	layerName := k.activeLayerName()
	layer, ok := k.config.layers[layerName]
	if !ok {
		return k.executeEntryPlan(entry, finalizePlan(entry.res), isLive)
	}
	res, plan, shortCircuit := resolveLayer(k.config.layers, layer, entry.res, k.activeShiftKeys())
	if shortCircuit {
		return k.handleLayerShortCircuit(entry, layerName, plan, isLive)
	}
	layerEntry := &bufferedTap{
		res:   res,
		at:    entry.at,
		press: entry.press,
		muted: entry.muted,
	}
	disp, mismatch, err := k.feedTapStage(&k.taps[tapStageLayer], layer.taps, layerName, layer.scope, layerEntry, isLive)
	if mismatch {
		reDisp, reErr := k.continueToLayerStageWithFreshState(entry, isLive)
		return reDisp, errors.Join(err, reErr)
	}
	return disp, err
}

func (k *SimulatedKeyboard) handleLayerShortCircuit(entry *bufferedTap, layerName string, plan pressPlan, isLive bool) (Disposition, error) {
	if k.taps[tapStageLayer].node == nil {
		return k.executeEntryPlan(entry, plan, isLive)
	}
	env := resolveEnv{
		layer:     layerName,
		mods:      k.activeModifiers(),
		shiftKeys: k.activeShiftKeys(),
	}
	err := k.flushTrackerCompletely(&k.taps[tapStageLayer])
	if k.exiting() {
		return Consume, err
	}
	if err != nil {
		entry.discardPress()
		if isLive {
			return k.pressPassthrough(entry.res.trigger), err
		}
		return Consume, err
	}
	if !env.equal(resolveEnv{layer: k.activeLayerName(), mods: k.activeModifiers(), shiftKeys: k.activeShiftKeys()}) {
		return k.continueToLayerStageWithFreshState(entry, isLive)
	}
	return k.executeEntryPlan(entry, plan, isLive)
}

func (k *SimulatedKeyboard) continueToLayerStageWithFreshState(entry *bufferedTap, isLive bool) (Disposition, error) {
	if !isLive && entry.press == nil {
		return k.continueToLayerStage(entry, false)
	}
	res := entry.res
	res.remainingMods = stripTriggerModifier(res.trigger, k.activeModifiers()) &^ res.consumedMods
	freshEntry := &bufferedTap{
		res:   res,
		at:    entry.at,
		press: entry.press,
		muted: entry.muted,
	}
	return k.continueToLayerStage(freshEntry, isLive)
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
	if p.tapEntry != nil {
		flushErr := k.flushTrackerCompletely(&k.taps[p.tapStage])
		if nextP, ok := k.pressed[key]; ok && nextP.tapEntry != nil {
			flushErr = errors.Join(flushErr, k.flushTrackerCompletely(&k.taps[nextP.tapStage]))
		}
		nextP, ok := k.pressed[key]
		if k.exiting() || !ok || nextP.released || nextP.tapEntry != nil {
			return Consume, flushErr
		}
		disp, repErr := k.repeat(key, nextP)
		return disp, errors.Join(flushErr, repErr)
	}
	if p.passthrough {
		k.cancelUnmutedTapTrackers()
		return k.out.passThroughRepeat(key), nil
	}
	if k.paused || p.timer.active() {
		return Consume, nil
	}
	k.cancelUnmutedTapTrackers()
	p.repeating = true
	paused, err := k.runStepsFrom(key, p, 0, true)
	if !paused {
		p.repeating = false
		if err == nil && p.toggled {
			err = k.prioritizeToggle(key)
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
	if p.tapEntry != nil {
		p.tapEntry.press = nil
		p.tapEntry = nil
		return Consume, nil
	}
	if p.passthrough {
		return k.out.passThroughRelease(key), nil
	}
	if p.released {
		return Consume, nil
	}
	if p.isDelayingInitial() {
		p.releasePending = true
		return Consume, nil
	}
	prevLayer := k.activeLayerName()
	err := k.releasePress(key, p)
	return Consume, errors.Join(err, k.flushLayerTapAfterChange(prevLayer))
}

func (k *SimulatedKeyboard) activeModifiers() keys.Modifiers {
	mods := k.out.activeModifiers()
	for key, p := range k.pressed {
		if p.isPassiveHold() {
			if mod, ok := keys.ModifierOf(key); ok {
				mods |= mod
			}
		}
	}
	return mods
}

func (k *SimulatedKeyboard) activeShiftKeys() map[keys.Key]bool {
	if len(k.config.shiftKeys) == 0 {
		return nil
	}
	var active map[keys.Key]bool
	for key := range k.config.shiftKeys {
		if k.isLogicallyActive(key) {
			if active == nil {
				active = make(map[keys.Key]bool)
			}
			active[key] = true
		}
	}
	return active
}

func (k *SimulatedKeyboard) isLogicallyActive(key keys.Key) bool {
	if k.out.syntheticHeld[key] > 0 {
		return true
	}
	if p, ok := k.pressed[key]; ok {
		return p.passthrough || p.isPassiveHold()
	}
	return false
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

func (k *SimulatedKeyboard) prioritizeToggle(trigger keys.Key) error {
	prevLayer := k.activeLayerName()
	if k.layers.prioritize(trigger) {
		return k.flushLayerTapAfterChange(prevLayer)
	}
	return nil
}

func (k *SimulatedKeyboard) commitLayers(trigger keys.Key, p *keyPress) error {
	prevLayer := k.activeLayerName()
	if p.switchLayer != "" {
		if _, ok := k.config.layers[p.switchLayer]; ok {
			k.layers.switchTo(p.switchLayer)
		}
		p.switchLayer = ""
	}
	if p.toggleLayer != "" {
		if !p.releasePending {
			if _, ok := k.config.layers[p.toggleLayer]; ok {
				k.layers.toggle(trigger, p.toggleLayer)
				p.toggled = true
			}
		}
		p.toggleLayer = ""
	}
	return k.flushLayerTapAfterChange(prevLayer)
}

func (k *SimulatedKeyboard) flushLayerTapAfterChange(prevLayer string) error {
	if k.activeLayerName() != prevLayer && k.taps[tapStageLayer].node != nil {
		return k.flushTrackerCompletely(&k.taps[tapStageLayer])
	}
	return nil
}
