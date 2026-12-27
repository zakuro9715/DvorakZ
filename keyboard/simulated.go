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
	mu               sync.Mutex
	config           compiledConfig
	layers           layerStack
	focused          config.Window
	focusSeq         uint64 // Set by FocusChanged until SetApplication is called.
	pressed          map[keys.Key]*keyPress
	inFlight         map[*keyPress]keys.Key
	out              outputState
	slots            clipboardSlots
	clipboardQueue   func(job func())
	clipboardWaiting []*clipboardJob
	clipboardActive  *clipboardJob // Queued, or done but not completed by Tick.
	clipboardDone    []*clipboardJob
	restores         map[*clipboardRestoreTask]bool // True when scheduled, false while a clipboard job runs.
	now              time.Time                      // Latest time passed to Handle, Tick, or SetApplication.
	exitRequested    chan struct{}
	pauseChanged     chan struct{}
	paused           bool
	taps             [2]tapTracker
	nextSeq          uint64
}

type resolveEnv struct {
	layer     string
	mods      keys.Modifiers
	shiftKeys map[keys.Key]bool
}

func withClipboard(clipboard Clipboard) Option {
	return func(k *SimulatedKeyboard) {
		k.slots.clipboard = clipboard
	}
}

func withClipboardQueue(enqueue func(job func())) Option {
	return func(k *SimulatedKeyboard) {
		k.clipboardQueue = enqueue
	}
}

func newSimulatedKeyboard(cfg config.Config, output Output, opts ...Option) *SimulatedKeyboard {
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

// FocusChanged reports that another window got the focus. The current layer stays
// until SetApplication is called, which can be later if the application is not identified yet.
// A layer-switch pressed in between is kept.
func (k *SimulatedKeyboard) FocusChanged() {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.focusSeq = k.layers.nextSeq()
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
	k.now = now
	previous := k.focused
	k.focused = window
	seq := k.focusSeq
	k.focusSeq = 0
	app := k.config.matchApp(window)
	if app == k.config.matchApp(previous) {
		return nil
	}
	if seq == 0 {
		seq = k.layers.nextSeq()
	}
	layer := app.layerName()
	var err error
	next := k.layers
	next.selectApp(layer, seq)
	if next.active(k.config.defaultLayer) != k.activeLayerName() {
		// Keys pressed before the focus change belong to the previous layer.
		err = k.flushAllTapTrackers(now)
	}
	k.layers.selectApp(layer, seq)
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

// ReleaseAll cancels pending work, performs a pending clipboard restore, releases synthetic
// output, and clears physical state.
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
	clear(k.restores)
	clear(k.pressed)
	clipboardErr := k.resetClipboard()
	k.layers.clearToggles()
	return errors.Join(clipboardErr, k.out.releaseAll())
}

type pendingWork struct {
	deadline time.Time
	seq      uint64
	stage    tapStage
	press    *keyPress
	restore  *clipboardRestoreTask
}

func (k *SimulatedKeyboard) nextPendingLocked() (pendingWork, bool) {
	var best pendingWork
	var found bool
	consider := func(work pendingWork) {
		if !found || work.deadline.Before(best.deadline) || (work.deadline.Equal(best.deadline) && work.seq < best.seq) {
			best, found = work, true
		}
	}

	for p := range k.inFlight {
		if p.pending && p.clipboardJob == nil {
			consider(pendingWork{deadline: p.resumeAt, seq: p.resumeSeq, press: p})
		}
	}
	for task, scheduled := range k.restores {
		if scheduled {
			consider(pendingWork{deadline: task.deadline, seq: task.seq, restore: task})
		}
	}
	for i := range k.taps {
		if t := &k.taps[i]; t.hasDeadline {
			consider(pendingWork{deadline: t.deadline, seq: t.deadlineSeq, stage: t.stage})
		}
	}
	return best, found
}

// NextDeadline reports the earliest scheduled delay or multi-tap timeout deadline.
func (k *SimulatedKeyboard) NextDeadline() (time.Time, bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.exiting() {
		return time.Time{}, false
	}
	work, ok := k.nextPendingLocked()
	return work.deadline, ok
}

// Tick resumes presses whose queued clipboard jobs finished, then executes all pending
// delayed steps and multi-tap timeouts due at or before now.
func (k *SimulatedKeyboard) Tick(now time.Time) error {
	k.mu.Lock()
	defer k.mu.Unlock()

	k.now = now
	totalErr := k.completeClipboardJobs(now)
	for !k.exiting() {
		work, ok := k.nextPendingLocked()
		if !ok || work.deadline.After(now) {
			break
		}
		switch {
		case work.press != nil:
			trigger := k.inFlight[work.press]
			k.cancelPending(work.press)
			totalErr = errors.Join(totalErr, k.resumePressLocked(trigger, work.press, work.deadline))
		case work.restore != nil:
			totalErr = errors.Join(totalErr, k.resumeRestore(work.restore, work.deadline))
		default:
			tap := &k.taps[work.stage]
			tap.hasDeadline = false
			totalErr = errors.Join(totalErr, k.resolvePendingTap(tap, work.deadline))
		}
	}
	return totalErr
}

func (k *SimulatedKeyboard) completeClipboardJobs(now time.Time) error {
	var totalErr error
	for len(k.clipboardDone) > 0 {
		job := k.clipboardDone[0]
		k.clipboardDone = k.clipboardDone[1:]
		totalErr = errors.Join(totalErr, job.err)
		// Further jobs of the resumed work go first, so that others do not run between its steps.
		waiting := k.clipboardWaiting
		k.clipboardWaiting = nil
		if !k.exiting() {
			totalErr = errors.Join(totalErr, k.completeClipboardJob(job, now))
		}
		k.clipboardWaiting = append(k.clipboardWaiting, waiting...)
		if job == k.clipboardActive {
			k.clipboardActive = nil
		}
		k.startClipboardJob()
	}
	return totalErr
}

func (k *SimulatedKeyboard) completeClipboardJob(job *clipboardJob, now time.Time) error {
	if task := job.restore; task != nil {
		if _, active := k.restores[task]; !active {
			return nil
		}
		if job.err != nil {
			k.retryRestores(task, restoreRetryDelay)
			return nil
		}
		task.leases = withoutLease(task.leases, job.lease)
		return k.resumeRestore(task, now)
	}
	p := job.press
	if p == nil || p.clipboardJob != job {
		return nil
	}
	trigger := k.inFlight[p]
	k.cancelPending(p)
	p.clipboardJob = nil
	if job.err != nil {
		return k.releasePress(trigger, p)
	}
	p.leases = withoutLease(p.leases, job.lease)
	return k.resumePressLocked(trigger, p, now)
}

// Handle processes a physical event at now and reports whether the original is consumed.
func (k *SimulatedKeyboard) Handle(event Event, now time.Time) (Disposition, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.now = now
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
		if !keys.IsMouse(key) || keys.IsWheel(key) {
			return k.repeat(key, p, now)
		}
		// Mouse buttons do not auto-repeat, so the previous release was missed.
		_, releaseErr := k.release(key, now)
		disp, err := k.press(key, now)
		return disp, errors.Join(releaseErr, err)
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
	var paused bool
	var err error
	if !changesClipboardAfterKeys(p.steps) {
		p.repeating = true
		paused, err = k.runStepsFrom(key, p, 0, true, now)
	}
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

// MouseHeld reports whether a mouse press is still waiting for its physical release.
func (k *SimulatedKeyboard) MouseHeld() bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	for key := range k.pressed {
		if keys.IsMouse(key) {
			return true
		}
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
