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
	toggleLayer     string
	toggled         bool
	released        bool
	releasePending  bool
	repeating       bool
	timer           managedTimer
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
	return p.timer.active() && !p.repeating
}

func (p *keyPress) invalidate() {
	p.timer.stop()
	p.released = true
}

func (k *SimulatedKeyboard) executeEntryPlan(entry *bufferedTap, plan pressPlan, isLive bool) (Disposition, error) {
	if k.exiting() {
		return Consume, nil
	}
	if isLive && !entry.muted {
		return k.executeLivePlan(entry.res.trigger, plan)
	}
	return Consume, k.executeSyntheticPlan(entry, plan)
}

func (k *SimulatedKeyboard) executeLivePlan(key keys.Key, plan pressPlan) (Disposition, error) {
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

	p := &keyPress{
		steps:           plan.steps,
		pendingSuppress: plan.suppressMods,
		switchLayer:     plan.switchLayer,
		toggleLayer:     plan.toggleLayer,
	}
	waiting, err := k.runStepsFrom(key, p, 0, false)
	if err != nil {
		return k.pressPassthrough(key), errors.Join(err, k.rollbackPress(p))
	}
	k.pressed[key] = p
	if !waiting {
		// Live short-circuits have already flushed layerTap before reaching executeLivePlan.
		_ = k.commitLayers(key, p)
	}
	return Consume, nil
}

func (k *SimulatedKeyboard) executeSyntheticPlan(entry *bufferedTap, plan pressPlan) error {
	key := entry.res.trigger
	stillHeld := entry.press != nil
	if stillHeld {
		entry.press.tapEntry = nil
		entry.press.released = true
	}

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
	suppressed, err := k.out.suppressModifiers(suppressMods)
	if err != nil {
		return errors.Join(err, k.out.unsuppressModifiers(suppressed))
	}

	p := &keyPress{
		steps:       plan.steps,
		suppressed:  suppressed,
		switchLayer: plan.switchLayer,
		toggleLayer: plan.toggleLayer,
	}
	if len(extraModKeys) > 0 {
		heldMods, modErr := k.out.acquireKeys(extraModKeys)
		p.held = append(p.held, heldMods...)
		if modErr != nil {
			return errors.Join(modErr, k.rollbackPress(p))
		}
	}

	waiting, err := k.runStepsFrom(key, p, 0, false)
	if err != nil {
		return errors.Join(err, k.rollbackPress(p))
	}

	if stillHeld {
		k.pressed[key] = p
		if !waiting {
			return k.commitLayers(key, p)
		}
		return nil
	}
	if waiting {
		p.releasePending = true
		return nil
	}
	p.toggleLayer = ""
	return errors.Join(k.commitLayers(key, p), k.releasePress(key, p))
}

func (k *SimulatedKeyboard) rollbackPress(p *keyPress) error {
	k.cancelTimer(p)
	return errors.Join(
		k.out.releaseKeys(p.held),
		k.out.unsuppressModifiers(p.suppressed),
	)
}

func (k *SimulatedKeyboard) releasePress(trigger keys.Key, p *keyPress) error {
	k.cancelTimer(p)
	if p.toggled {
		k.layers.releaseTrigger(trigger)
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

func (k *SimulatedKeyboard) runStepsFrom(trigger keys.Key, p *keyPress, start int, repeat bool) (bool, error) {
	for i := start; i < len(p.steps) && !k.exiting(); i++ {
		step := p.steps[i]
		if step.control == config.ExitAction {
			k.cancelAllTapTrackers()
			close(k.exitRequested)
			return false, nil
		}
		if step.control == config.PauseAction {
			k.setPausedLocked(true)
			if err := k.flushAllTapTrackers(); err != nil {
				return false, err
			}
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
		if err := k.runKeyStep(p, step.keys, repeat); err != nil {
			return false, err
		}
	}
	return false, nil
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

func (k *SimulatedKeyboard) cancelTimer(p *keyPress) {
	if p.timer.active() {
		p.timer.stop()
		delete(k.inFlight, p)
	}
}

func (k *SimulatedKeyboard) scheduleResume(trigger keys.Key, p *keyPress, next int, repeat bool, d time.Duration) {
	k.inFlight[p] = trigger
	p.timer.schedule(k.afterFunc, d, func(gen uint64) {
		k.resumePress(trigger, p, next, repeat, gen)
	})
}

func (k *SimulatedKeyboard) resumePress(trigger keys.Key, p *keyPress, next int, repeat bool, gen uint64) {
	k.mu.Lock()
	if k.exiting() || p.released || !p.timer.isCurrent(gen) {
		k.mu.Unlock()
		return
	}
	p.timer.clear()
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
	var commitErr error
	if !repeat {
		commitErr = k.commitLayers(trigger, p)
	} else {
		p.repeating = false
		if p.toggled {
			commitErr = k.prioritizeToggle(trigger)
		}
	}
	var releaseErr error
	if p.releasePending {
		releaseErr = k.releasePress(trigger, p)
	}
	err = errors.Join(commitErr, releaseErr)
	handler := k.onError
	k.mu.Unlock()
	if err != nil && handler != nil {
		handler(err)
	}
}
