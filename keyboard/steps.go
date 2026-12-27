package keyboard

import (
	"errors"
	"slices"
	"time"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/keys"
)

type keyPress struct {
	passthrough     bool
	steps           []actionStep
	held            []keys.Key
	suppressed      []keys.Key
	pendingSuppress keys.Modifiers
	switchLayer     string
	layerSeq        uint64
	toggleLayer     string
	toggled         bool
	released        bool
	releasePending  bool
	repeating       bool
	pending         bool
	resumeAt        time.Time
	resumeSeq       uint64
	resumeStep      int
	tapEntry        *bufferedTap
	tapStage        tapStage
}

func (p *keyPress) isPassiveHold() bool {
	return !p.passthrough && !p.released && !hasKeyOutput(p.steps)
}

func (p *keyPress) hasSuppression() bool {
	return len(p.suppressed) > 0 || p.pendingSuppress != 0
}

func (p *keyPress) isDelayingInitial() bool {
	return p.pending && !p.repeating
}

func (p *keyPress) invalidate() {
	p.pending = false
	p.released = true
}

func (k *SimulatedKeyboard) executeEntryPlan(entry *bufferedTap, plan pressPlan, isLive bool, now time.Time) (Disposition, error) {
	if k.exiting() {
		return Consume, nil
	}
	if isLive {
		return k.executeLivePlan(entry.res.trigger, plan, now)
	}
	return Consume, k.executeSyntheticPlan(entry, plan, now)
}

func (k *SimulatedKeyboard) startPlan(
	key keys.Key,
	plan pressPlan,
	suppressMods keys.Modifiers,
	extraModKeys []keys.Key,
	now time.Time,
) (*keyPress, bool, error) {
	p := &keyPress{
		steps:           plan.steps,
		pendingSuppress: suppressMods,
		switchLayer:     plan.switchLayer,
		layerSeq:        k.layers.seq,
		toggleLayer:     plan.toggleLayer,
	}
	if len(extraModKeys) > 0 {
		heldMods, modErr := k.out.acquireKeys(extraModKeys)
		p.held = append(p.held, heldMods...)
		if modErr != nil {
			return nil, false, errors.Join(modErr, k.rollbackPress(p))
		}
	}
	waiting, err := k.runStepsFrom(key, p, 0, false, now)
	if err != nil {
		return nil, false, errors.Join(err, k.rollbackPress(p))
	}
	return p, waiting, nil
}

func (k *SimulatedKeyboard) executeLivePlan(key keys.Key, plan pressPlan, now time.Time) (Disposition, error) {
	if k.paused {
		return k.pressWhilePaused(key)
	}
	if shouldReleaseSuppressed(key, plan) {
		if err := k.releaseSuppressedPresses(); err != nil {
			return k.pressPassthrough(key), err
		}
	}
	if plan.passthrough {
		return k.pressPassthrough(key), nil
	}

	p, waiting, err := k.startPlan(key, plan, plan.suppressMods, nil, now)
	if err != nil {
		return k.pressPassthrough(key), err
	}
	k.pressed[key] = p
	if !waiting {
		return Consume, k.commitLayers(key, p, now)
	}
	return Consume, nil
}

func (k *SimulatedKeyboard) executeSyntheticPlan(entry *bufferedTap, plan pressPlan, now time.Time) error {
	key := entry.res.trigger
	stillHeld := entry.press != nil
	entry.discardPress()

	var extraModKeys []keys.Key
	if !stillHeld {
		missingMods := entry.res.remainingMods &^ k.out.activeModifiers()
		if extraMods := missingMods &^ plan.suppressMods; extraMods != 0 {
			extraModKeys = extraMods.Keys()
		}
	}

	if shouldReleaseSuppressed(key, plan) {
		if err := k.releaseSuppressedPresses(); err != nil {
			return err
		}
	}
	if plan.passthrough {
		plan.passthrough = false
		plan.steps = []actionStep{{keys: []keys.Key{entry.res.current}}}
	}

	unexpectedMods := k.out.activeModifiers() &^ entry.res.remainingMods &^ entry.res.consumedMods
	suppressMods := plan.suppressMods | computeSuppressMods(unexpectedMods, plan.steps)

	p, waiting, err := k.startPlan(key, plan, suppressMods, extraModKeys, now)
	if err != nil {
		return err
	}
	p.layerSeq = entry.layerSeq

	if stillHeld {
		k.pressed[key] = p
		if !waiting {
			return k.commitLayers(key, p, now)
		}
		return nil
	}
	if waiting {
		p.releasePending = true
		return nil
	}
	p.toggleLayer = ""
	return errors.Join(k.commitLayers(key, p, now), k.releasePress(key, p))
}

func (k *SimulatedKeyboard) rollbackPress(p *keyPress) error {
	k.cancelPending(p)
	return errors.Join(
		k.out.releaseKeys(p.held),
		k.out.unsuppressModifiers(p.suppressed),
	)
}

func (k *SimulatedKeyboard) releasePress(trigger keys.Key, p *keyPress) error {
	k.cancelPending(p)
	if p.toggled {
		k.layers.releaseTrigger(trigger)
		p.toggled = false
	}
	releaseErr := k.out.releaseKeys(p.held)
	restoreErr := k.out.unsuppressModifiers(p.suppressed)
	*p = keyPress{released: true}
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
		if p.hasSuppression() {
			result = errors.Join(result, k.releasePress(trigger, p))
		}
	}
	for p, trigger := range k.inFlight {
		if p.hasSuppression() {
			result = errors.Join(result, k.releasePress(trigger, p))
		}
	}
	return result
}

func (k *SimulatedKeyboard) runStepsFrom(trigger keys.Key, p *keyPress, start int, repeat bool, now time.Time) (bool, error) {
	for i := start; i < len(p.steps) && !k.exiting(); i++ {
		step := p.steps[i]
		if step.control == config.ExitAction {
			k.cancelAllTapTrackers()
			close(k.exitRequested)
			return false, nil
		}
		if step.control == config.PauseAction {
			k.setPausedLocked(true)
			if err := k.flushAllTapTrackers(now); err != nil {
				return false, err
			}
			continue
		}
		if step.control == config.ResumeAction {
			k.setPausedLocked(false)
			continue
		}
		if step.clipboard != 0 {
			if !repeat {
				if err := k.runClipboardStep(step); err != nil {
					return false, err
				}
			}
			continue
		}
		if step.delay > 0 {
			k.scheduleResume(trigger, p, i+1, now, step.delay)
			return true, nil
		}
		if len(step.taps) > 0 {
			if err := k.runTapStep(p, step.taps); err != nil {
				return false, err
			}
			continue
		}
		if err := k.runKeyStep(p, step.keys, repeat); err != nil {
			return false, err
		}
	}
	return false, nil
}

func (k *SimulatedKeyboard) runClipboardStep(step actionStep) error {
	if step.clipboard == config.ClipboardSwapAction && len(step.clipboardIDs) == 2 {
		k.swapSavedClipboardSlots(step.clipboardIDs[0], step.clipboardIDs[1])
		return nil
	}
	if k.clipboard == nil {
		return nil
	}
	slotID := ""
	if len(step.clipboardIDs) > 0 {
		slotID = step.clipboardIDs[0]
	}
	if step.clipboard == config.ClipboardAction {
		return k.clipboard.WriteText(step.clipboardText)
	}
	if step.clipboard == config.ClipboardClearAction {
		return k.clipboard.Clear()
	}
	if step.clipboard == config.ClipboardSaveAction {
		text, ok, err := k.clipboard.ReadText()
		if err != nil {
			return err
		}
		k.setSavedClipboardSlot(slotID, clipboardSnapshot{text: text, has: ok})
		return nil
	}
	if step.clipboard == config.ClipboardRestoreAction {
		snap, ok := k.savedClipboard[slotID]
		if !ok {
			return nil
		}
		return k.applyClipboardSnapshot(snap)
	}
	// config.ClipboardSwapAction (0 or 1 ID)
	curText, curHas, err := k.clipboard.ReadText()
	if err != nil {
		return err
	}
	snap := k.savedClipboard[slotID]
	if err := k.applyClipboardSnapshot(snap); err != nil {
		return err
	}
	k.setSavedClipboardSlot(slotID, clipboardSnapshot{text: curText, has: curHas})
	return nil
}

func (k *SimulatedKeyboard) setSavedClipboardSlot(id string, snap clipboardSnapshot) {
	if k.savedClipboard == nil {
		k.savedClipboard = make(map[string]clipboardSnapshot)
	}
	k.savedClipboard[id] = snap
}

func (k *SimulatedKeyboard) applyClipboardSnapshot(snap clipboardSnapshot) error {
	if snap.has {
		return k.clipboard.WriteText(snap.text)
	}
	return k.clipboard.Clear()
}

func (k *SimulatedKeyboard) swapSavedClipboardSlots(a, b string) {
	if a == b || k.savedClipboard == nil {
		return
	}
	snapA, okA := k.savedClipboard[a]
	snapB, okB := k.savedClipboard[b]
	if okB {
		k.savedClipboard[a] = snapB
	} else {
		delete(k.savedClipboard, a)
	}
	if okA {
		k.savedClipboard[b] = snapA
	} else {
		delete(k.savedClipboard, b)
	}
}

func (k *SimulatedKeyboard) runKeyStep(p *keyPress, target []keys.Key, repeat bool) error {
	if err := k.suppressPendingExcept(p, target); err != nil {
		return err
	}
	if repeat {
		return k.out.repeatKeys(target)
	}
	if err := k.unsuppressKeys(p, target, false); err != nil {
		return err
	}
	held, err := k.out.acquireKeys(target)
	p.held = append(p.held, held...)
	return err
}

func (k *SimulatedKeyboard) runTapStep(p *keyPress, taps []keys.Chord) error {
	for _, chord := range taps {
		modKeys := chord.Modifiers.Keys()
		if err := k.suppressPendingExcept(p, modKeys); err != nil {
			return err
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

func (k *SimulatedKeyboard) suppressPendingExcept(p *keyPress, keep []keys.Key) error {
	if p.pendingSuppress == 0 {
		return nil
	}
	return k.suppressPending(p, p.pendingSuppress&^keyModifiers(keep))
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

func (k *SimulatedKeyboard) cancelPending(p *keyPress) {
	if p.pending {
		p.pending = false
		delete(k.inFlight, p)
	}
}

func (k *SimulatedKeyboard) scheduleResume(trigger keys.Key, p *keyPress, next int, at time.Time, d time.Duration) {
	k.nextSeq++
	p.pending = true
	p.resumeAt = at.Add(d)
	p.resumeSeq = k.nextSeq
	p.resumeStep = next
	k.inFlight[p] = trigger
}

func (k *SimulatedKeyboard) resumePressLocked(trigger keys.Key, p *keyPress, now time.Time) error {
	paused, err := k.runStepsFrom(trigger, p, p.resumeStep, p.repeating, now)
	if err != nil {
		if !p.repeating {
			return errors.Join(err, k.releasePress(trigger, p))
		}
		p.repeating = false
		return err
	}
	if paused {
		return nil
	}
	var commitErr error
	if !p.repeating {
		commitErr = k.commitLayers(trigger, p, now)
	} else {
		p.repeating = false
		if p.toggled {
			commitErr = k.prioritizeToggle(trigger, now)
		}
	}
	var releaseErr error
	if p.releasePending {
		releaseErr = k.releasePress(trigger, p)
	}
	return errors.Join(commitErr, releaseErr)
}
