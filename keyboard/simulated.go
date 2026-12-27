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
	focused       config.Window
	settled       config.Window // The last focused window that was not pending.
	pressed       map[keys.Key]*keyPress
	inFlight      map[*keyPress]keys.Key
	out           outputState
	exitRequested chan struct{}
	pauseChanged  chan struct{}
	paused        bool
	taps          [2]tapTracker
	nextSeq       uint64
}

type resolveEnv struct {
	layer     string
	mods      keys.Modifiers
	shiftKeys map[keys.Key]bool
}

func newSimulatedKeyboard(cfg config.Config, output Output) *SimulatedKeyboard {
	k := &SimulatedKeyboard{
		pressed:       make(map[keys.Key]*keyPress),
		inFlight:      make(map[*keyPress]keys.Key),
		out:           newOutputState(output),
		exitRequested: make(chan struct{}),
		pauseChanged:  make(chan struct{}, 1),
		taps: [2]tapTracker{
			{stage: tapStageGlobal},
			{stage: tapStageLayer},
		},
	}
	k.ReplaceConfig(cfg)
	return k
}

// ExitRequested returns a channel that closes when an exit action executes.
func (k *SimulatedKeyboard) ExitRequested() <-chan struct{} {
	return k.exitRequested
}

// PauseChanged signals a single consumer to read State().Paused after the state changes.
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

// SetApplication selects the base layer configured for the focused window.
// Call it again when the title changes.
// It has no effect while the same entry matches, so a manual layer-switch is kept.
func (k *SimulatedKeyboard) SetApplication(window config.Window, now time.Time) error {
	window.Exe = normalizeExe(window.Exe)
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.exiting() {
		return nil
	}
	if window.Pending && !k.focused.Pending && window.Handle != 0 && window.Handle == k.focused.Handle {
		// An identified window can lose its application for a moment.
		return nil
	}
	err := k.setApplicationLocked(window, now)
	if window.Overdue {
		k.settleOverdue(window)
	}
	return err
}

// settleOverdue records that the last identified application was left, while the layer and
// the switches of the starting application stay in layerStack.starting.
func (k *SimulatedKeyboard) settleOverdue(window config.Window) {
	if app := k.config.matchApp(window); app != k.config.matchApp(k.settled) {
		k.layers.selectApp(app.layerName())
	}
	k.settled = window
}

func (k *SimulatedKeyboard) setApplicationLocked(window config.Window, now time.Time) error {
	previous, settled := k.focused, k.settled
	k.focused = window
	if !window.Pending {
		k.settled = window
	}
	app := k.config.matchApp(window)
	samePrevious := app == k.config.matchApp(previous)
	continued := previous.Pending && (window.Handle == previous.Handle || app != nil && samePrevious)
	sameEntry := app == k.config.matchApp(settled)
	if window.Pending && continued && samePrevious || !window.Pending && !previous.Pending && sameEntry {
		return nil
	}
	change := func(s *layerStack) { s.startApp(app.layerName(), sameEntry, continued) }
	if !window.Pending {
		change = func(s *layerStack) { s.identifyApp(app.layerName(), sameEntry, continued) }
	}
	left := k.layers.starting
	err := k.changeApp(now, change)
	if left != nil {
		switch {
		case !continued:
			k.expireLayerSwitches(left.seq, k.layers.seq)
		case !window.Pending && left.layerSeq > left.seq:
			k.expireLayerSwitches(left.seq, left.layerSeq-1)
		}
	}
	return err
}

// expireLayerSwitches makes unfinished layer switches pressed in the given sequence range change only the base layer.
func (k *SimulatedKeyboard) expireLayerSwitches(first, last uint64) {
	for p := range k.inFlight {
		if p.layerSeq >= first && p.layerSeq <= last {
			p.layerSeq = 0
		}
	}
	for _, t := range k.taps {
		for _, entry := range t.entries {
			if entry.layerSeq >= first && entry.layerSeq <= last {
				entry.layerSeq = 0
			}
		}
	}
}

func (k *SimulatedKeyboard) changeApp(now time.Time, change func(*layerStack)) error {
	var err error
	next := k.layers
	change(&next)
	if next.active(k.config.defaultLayer) != k.activeLayerName() {
		// Keys pressed before the focus change belong to the previous layer.
		err = k.flushAllTapTrackers(now)
	}
	change(&k.layers)
	return err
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

// ReleaseAll cancels pending work, releases synthetic output, and clears physical state.
func (k *SimulatedKeyboard) ReleaseAll() error {
	k.mu.Lock()
	defer k.mu.Unlock()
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

func (k *SimulatedKeyboard) nextPendingLocked() (time.Time, tapStage, keys.Key, *keyPress, bool) {
	var bestOK bool
	var bestDeadline time.Time
	var bestSeq uint64
	var bestStage tapStage
	var bestTrigger keys.Key
	var bestPress *keyPress

	consider := func(deadline time.Time, seq uint64, stage tapStage, trigger keys.Key, p *keyPress) {
		if !bestOK || deadline.Before(bestDeadline) || (deadline.Equal(bestDeadline) && seq < bestSeq) {
			bestOK = true
			bestDeadline = deadline
			bestSeq = seq
			bestStage = stage
			bestTrigger = trigger
			bestPress = p
		}
	}

	for p, trigger := range k.inFlight {
		if p.pending {
			consider(p.resumeAt, p.resumeSeq, 0, trigger, p)
		}
	}
	for i := range k.taps {
		if t := &k.taps[i]; t.hasDeadline {
			consider(t.deadline, t.deadlineSeq, t.stage, keys.Key{}, nil)
		}
	}
	return bestDeadline, bestStage, bestTrigger, bestPress, bestOK
}

// NextDeadline reports the earliest scheduled delay or multi-tap timeout deadline.
func (k *SimulatedKeyboard) NextDeadline() (time.Time, bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.exiting() {
		return time.Time{}, false
	}
	deadline, _, _, _, ok := k.nextPendingLocked()
	return deadline, ok
}

// Tick executes all pending delayed steps and multi-tap timeouts due at or before now.
func (k *SimulatedKeyboard) Tick(now time.Time) error {
	k.mu.Lock()
	defer k.mu.Unlock()

	var totalErr error
	for !k.exiting() {
		deadline, stage, trigger, p, ok := k.nextPendingLocked()
		if !ok || deadline.After(now) {
			break
		}
		if p != nil {
			p.pending = false
			delete(k.inFlight, p)
			totalErr = errors.Join(totalErr, k.resumePressLocked(trigger, p, deadline))
			continue
		}
		k.taps[stage].hasDeadline = false
		totalErr = errors.Join(totalErr, k.resolvePendingTap(&k.taps[stage], deadline))
	}
	return totalErr
}

// Handle processes a physical event at now and reports whether the original is consumed.
func (k *SimulatedKeyboard) Handle(event Event, now time.Time) (Disposition, error) {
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
		return k.press(event.Key, now)
	case Release:
		return k.release(event.Key, now)
	default:
		return PassThrough, nil
	}
}

func (k *SimulatedKeyboard) press(key keys.Key, now time.Time) (Disposition, error) {
	if p, ok := k.pressed[key]; ok {
		return k.repeat(key, p, now)
	}
	if k.paused {
		return k.pressWhilePaused(key)
	}
	if key == (keys.Key{}) {
		return k.executeLivePlan(key, pressPlan{passthrough: true}, now)
	}
	if !k.config.hasTaps && !k.hasActiveTap() {
		plan := resolvePlan(k.config, k.activeLayerName(), key, k.activeModifiers(), k.activeShiftKeys())
		return k.executeLivePlan(key, plan, now)
	}
	return k.pressFromGlobal(key, now)
}

func (k *SimulatedKeyboard) pressFromGlobal(trigger keys.Key, at time.Time) (Disposition, error) {
	var totalErr error
	for {
		if k.exiting() {
			return Consume, totalErr
		}
		if k.paused {
			disp, err := k.pressWhilePaused(trigger)
			return disp, errors.Join(totalErr, err)
		}
		res := keyResolution{
			trigger:       trigger,
			current:       trigger,
			remainingMods: stripTriggerModifier(trigger, k.activeModifiers()),
		}
		res, plan, shortCircuit := resolveLayer(k.config.global, res, k.activeShiftKeys())
		entry := &bufferedTap{res: res, at: at, layerSeq: k.layers.seq}
		if shortCircuit {
			disp, retry, err := k.handleShortCircuit(tapStageGlobal, entry, plan, tapFeedLive, at)
			totalErr = errors.Join(totalErr, err)
			if !retry {
				return disp, totalErr
			}
			continue
		}
		ctx := tapContext{trie: k.config.global.taps}
		disp, mismatch, err := k.feedTapStage(&k.taps[tapStageGlobal], ctx, entry, tapFeedLive, at)
		totalErr = errors.Join(totalErr, err)
		if !mismatch {
			return disp, totalErr
		}
	}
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

func (k *SimulatedKeyboard) continueToLayerStage(entry *bufferedTap, mode tapFeedMode, now time.Time) (Disposition, error) {
	var totalErr error
	for {
		if k.exiting() {
			return Consume, totalErr
		}
		if mode == tapFeedLive && k.paused {
			disp, err := k.pressWhilePaused(entry.res.trigger)
			return disp, errors.Join(totalErr, err)
		}
		layerName := k.activeLayerName()
		layer, ok := k.config.layers[layerName]
		if !ok {
			disp, err := k.executeEntryPlan(entry, finalizePlan(entry.res), mode == tapFeedLive, now)
			return disp, errors.Join(totalErr, err)
		}
		res, plan, shortCircuit := resolveLayer(layer, entry.res, k.activeShiftKeys())
		if shortCircuit {
			disp, retry, err := k.handleShortCircuit(tapStageLayer, entry, plan, mode, now)
			totalErr = errors.Join(totalErr, err)
			if !retry {
				return disp, totalErr
			}
			entry = k.refreshLayerEntry(entry, mode)
			continue
		}
		layerEntry := &bufferedTap{
			res:      res,
			at:       entry.at,
			layerSeq: entry.layerSeq,
			press:    entry.press,
		}
		ctx := tapContext{trie: layer.taps, layerName: layerName}
		disp, mismatch, err := k.feedTapStage(&k.taps[tapStageLayer], ctx, layerEntry, mode, now)
		totalErr = errors.Join(totalErr, err)
		if !mismatch {
			return disp, totalErr
		}
		entry = k.refreshLayerEntry(entry, mode)
	}
}

func (k *SimulatedKeyboard) handleShortCircuit(
	stage tapStage,
	entry *bufferedTap,
	plan pressPlan,
	mode tapFeedMode,
	now time.Time,
) (Disposition, bool, error) {
	isLive := mode == tapFeedLive
	hasPending := k.taps[stage].node != nil
	if stage == tapStageGlobal {
		hasPending = k.hasActiveTap()
	}
	if !hasPending {
		disp, err := k.executeEntryPlan(entry, plan, isLive, now)
		return disp, false, err
	}
	env := k.captureEnv(entry.res.trigger)
	var err error
	if stage == tapStageGlobal {
		err = k.flushAllTapTrackers(now)
	} else {
		err = k.flushTrackerCompletely(&k.taps[tapStageLayer], now)
	}
	if k.exiting() {
		return Consume, false, err
	}
	if err != nil {
		entry.discardPress()
		if isLive {
			return k.pressPassthrough(entry.res.trigger), false, err
		}
		return Consume, false, err
	}
	after := k.captureEnv(entry.res.trigger)
	changed := !env.equal(after)
	if stage == tapStageGlobal {
		changed = !env.sameGlobal(after)
	}
	if changed {
		return Consume, true, nil
	}
	disp, execErr := k.executeEntryPlan(entry, plan, isLive, now)
	return disp, false, execErr
}

func (k *SimulatedKeyboard) refreshLayerEntry(entry *bufferedTap, mode tapFeedMode) *bufferedTap {
	if mode != tapFeedLive && entry.press == nil {
		return entry
	}
	res := entry.res
	res.remainingMods = stripTriggerModifier(res.trigger, k.activeModifiers()) &^ res.consumedMods
	return &bufferedTap{
		res:      res,
		at:       entry.at,
		layerSeq: entry.layerSeq,
		press:    entry.press,
	}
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

func (k *SimulatedKeyboard) repeat(key keys.Key, p *keyPress, now time.Time) (Disposition, error) {
	if p.released {
		return Consume, nil
	}
	if p.tapEntry != nil {
		flushErr := k.flushTrackerCompletely(&k.taps[p.tapStage], now)
		if nextP, ok := k.pressed[key]; ok && nextP.tapEntry != nil {
			flushErr = errors.Join(flushErr, k.flushTrackerCompletely(&k.taps[nextP.tapStage], now))
		}
		nextP, ok := k.pressed[key]
		if k.exiting() || !ok || nextP.released || nextP.tapEntry != nil {
			return Consume, flushErr
		}
		disp, repErr := k.repeat(key, nextP, now)
		return disp, errors.Join(flushErr, repErr)
	}
	if p.passthrough {
		k.cancelImmediateTapTrackers()
		return k.out.passThroughRepeat(key), nil
	}
	if k.paused || p.pending {
		return Consume, nil
	}
	k.cancelImmediateTapTrackers()
	p.repeating = true
	paused, err := k.runStepsFrom(key, p, 0, true, now)
	if !paused {
		p.repeating = false
		if err == nil && p.toggled {
			err = k.prioritizeToggle(key, now)
		}
	}
	return Consume, err
}

func (k *SimulatedKeyboard) release(key keys.Key, now time.Time) (Disposition, error) {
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
	return Consume, errors.Join(err, k.flushLayerTapAfterChange(prevLayer, now))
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

func (k *SimulatedKeyboard) prioritizeToggle(trigger keys.Key, now time.Time) error {
	prevLayer := k.activeLayerName()
	if k.layers.prioritize(trigger) {
		return k.flushLayerTapAfterChange(prevLayer, now)
	}
	return nil
}

func (k *SimulatedKeyboard) commitLayers(trigger keys.Key, p *keyPress, now time.Time) error {
	prevLayer := k.activeLayerName()
	if p.switchLayer != "" {
		if _, ok := k.config.layers[p.switchLayer]; ok {
			k.layers.switchTo(p.switchLayer, p.layerSeq)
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
	return k.flushLayerTapAfterChange(prevLayer, now)
}

func (k *SimulatedKeyboard) flushLayerTapAfterChange(prevLayer string, now time.Time) error {
	if k.activeLayerName() != prevLayer && k.taps[tapStageLayer].node != nil {
		return k.flushTrackerCompletely(&k.taps[tapStageLayer], now)
	}
	return nil
}
