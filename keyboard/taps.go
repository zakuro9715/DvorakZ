package keyboard

import (
	"errors"
	"time"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/keys"
)

type tapStage uint8

const (
	tapStageGlobal tapStage = iota
	tapStageLayer
)

type bufferedTap struct {
	res   keyResolution
	at    time.Time
	press *keyPress
	muted bool
}

func (entry *bufferedTap) discardPress() {
	if entry.press != nil {
		entry.press.tapEntry = nil
		entry.press.released = true
		entry.press = nil
	}
}

type tapTracker struct {
	stage        tapStage
	layerName    string
	scope        config.ActionScope
	trie         *tapNode
	node         *tapNode
	lastAt       time.Time
	maxGap       time.Duration
	entries      []*bufferedTap
	lastMatchLen int
	lastMatch    *compiledTapRule
	lastMatchMod keys.Modifiers
	timer        managedTimer
}

func (t *tapTracker) reset() {
	t.timer.stop()
	t.layerName = ""
	t.scope = config.ActionScope{}
	t.trie = nil
	t.node = nil
	t.lastAt = time.Time{}
	t.maxGap = 0
	t.entries = nil
	t.lastMatchLen = 0
	t.lastMatch = nil
	t.lastMatchMod = 0
}

func (t *tapTracker) cancel() {
	for _, e := range t.entries {
		e.discardPress()
	}
	t.reset()
}

func (t *tapTracker) hasMutedEntries() bool {
	for _, e := range t.entries {
		if e.muted {
			return true
		}
	}
	return false
}

func (k *SimulatedKeyboard) cancelAllTapTrackers() {
	for i := range k.taps {
		k.taps[i].cancel()
	}
}

func (k *SimulatedKeyboard) cancelUnmutedTapTrackers() {
	for i := range k.taps {
		t := &k.taps[i]
		if t.node != nil && !t.hasMutedEntries() {
			t.reset()
		}
	}
}

func (k *SimulatedKeyboard) scheduleTapTimer(t *tapTracker, delay time.Duration) {
	stage := t.stage
	t.timer.schedule(k.afterFunc, delay, func(gen uint64) {
		k.onTapTimeout(stage, gen)
	})
}

func (k *SimulatedKeyboard) onTapTimeout(stage tapStage, gen uint64) {
	k.mu.Lock()
	t := &k.taps[stage]
	if k.exiting() || t.node == nil || !t.timer.isCurrent(gen) {
		k.mu.Unlock()
		return
	}
	t.timer.clear()
	err := k.resolvePendingTap(t)
	handler := k.onError
	k.mu.Unlock()
	if err != nil && handler != nil {
		handler(err)
	}
}

func (k *SimulatedKeyboard) resolvePendingTap(t *tapTracker) error {
	now := k.nowFunc()
	totalErr := k.stepResolveTapTracker(t)
	// Buffered successors have been matched using their original press times.
	for t.node != nil {
		remaining := t.node.maxChildTimeout - max(0, now.Sub(t.lastAt))
		if remaining > 0 {
			k.scheduleTapTimer(t, remaining)
			break
		}
		totalErr = errors.Join(totalErr, k.stepResolveTapTracker(t))
	}
	return totalErr
}

func (k *SimulatedKeyboard) flushTrackerCompletely(t *tapTracker) error {
	var totalErr error
	for t.node != nil {
		totalErr = errors.Join(totalErr, k.stepResolveTapTracker(t))
	}
	return totalErr
}

func (k *SimulatedKeyboard) flushAllTapTrackers() error {
	var totalErr error
	for i := range k.taps {
		totalErr = errors.Join(totalErr, k.flushTrackerCompletely(&k.taps[i]))
	}
	return totalErr
}

func (k *SimulatedKeyboard) stepResolveTapTracker(t *tapTracker) error {
	entries := t.entries
	lastMatchLen := t.lastMatchLen
	lastMatch := t.lastMatch
	lastMatchMod := t.lastMatchMod
	scope := t.scope
	trie := t.trie
	layerName := t.layerName
	stage := t.stage
	t.reset()

	var totalErr error
	var rest []*bufferedTap
	if lastMatchLen > 0 {
		_, err := k.commitTapMatch(stage, scope, entries[:lastMatchLen], lastMatch, lastMatchMod, false)
		totalErr = errors.Join(totalErr, err)
		rest = entries[lastMatchLen:]
	} else if len(entries) > 0 {
		totalErr = errors.Join(totalErr, k.forwardMutedTap(stage, entries[0]))
		rest = entries[1:]
	}

	if len(rest) == 0 || k.exiting() {
		return totalErr
	}
	for _, entry := range rest {
		totalErr = errors.Join(totalErr, k.feedTapStageReplay(t, trie, layerName, scope, entry))
	}
	return totalErr
}

func (k *SimulatedKeyboard) feedTapStageReplay(
	t *tapTracker,
	trie *tapNode,
	layerName string,
	scope config.ActionScope,
	entry *bufferedTap,
) error {
	var totalErr error
	for {
		if k.exiting() {
			return totalErr
		}
		if t.stage == tapStageLayer && k.activeLayerName() != layerName {
			return errors.Join(totalErr, k.forwardMutedTap(t.stage, entry))
		}
		_, matched, err := k.tryAdvanceTapTracker(t, trie, layerName, scope, entry, false, true)
		if err != nil {
			return errors.Join(totalErr, err)
		}
		if matched {
			return totalErr
		}
		if t.node == nil {
			return errors.Join(totalErr, k.forwardMutedTap(t.stage, entry))
		}
		totalErr = errors.Join(totalErr, k.stepResolveTapTracker(t))
	}
}

func (k *SimulatedKeyboard) forwardMutedTap(stage tapStage, entry *bufferedTap) error {
	if !entry.muted {
		return nil
	}
	_, err := k.forwardFromTapStage(stage, entry, false)
	return err
}

func (k *SimulatedKeyboard) feedTapStage(
	t *tapTracker,
	trie *tapNode,
	layerName string,
	scope config.ActionScope,
	entry *bufferedTap,
	isLive bool,
) (Disposition, bool, error) {
	if t.node != nil && t.node.isModifierForNextEdge(entry.res.current, entry.res.remainingMods, max(t.maxGap, max(0, entry.at.Sub(t.lastAt)))) {
		disp, err := k.forwardFromTapStage(t.stage, entry, isLive)
		return disp, false, err
	}
	disp, matched, err := k.tryAdvanceTapTracker(t, trie, layerName, scope, entry, isLive, false)
	if matched {
		return disp, false, err
	}
	if t.node != nil {
		flushErr := k.resolvePendingTap(t)
		return disp, true, flushErr
	}
	disp, err = k.forwardFromTapStage(t.stage, entry, isLive)
	return disp, false, err
}

func (k *SimulatedKeyboard) tryAdvanceTapTracker(
	t *tapTracker,
	trie *tapNode,
	layerName string,
	scope config.ActionScope,
	entry *bufferedTap,
	isLive bool,
	isReplay bool,
) (Disposition, bool, error) {
	var newMaxGap time.Duration
	candidate := trie
	if t.node != nil {
		newMaxGap = max(t.maxGap, max(0, entry.at.Sub(t.lastAt)))
		candidate = t.node
	}
	if candidate == nil {
		return PassThrough, false, nil
	}

	child, consumed, ok := candidate.matchChild(entry.res.current, entry.res.remainingMods, newMaxGap)
	if !ok {
		return PassThrough, false, nil
	}

	if t.node == nil {
		t.trie = trie
		t.layerName = layerName
		t.scope = scope
	}
	t.node = child
	t.lastAt = entry.at
	t.maxGap = newMaxGap

	needsEmit := !isReplay || entry.muted
	hasValidRule := child.rule != nil && child.rule.timeout >= newMaxGap
	hasValidChild := child.maxChildTimeout > 0 && child.maxChildTimeout >= newMaxGap

	if hasValidRule && !hasValidChild {
		entries := make([]*bufferedTap, len(t.entries)+1)
		copy(entries, t.entries)
		entries[len(t.entries)] = entry
		stage, tScope := t.stage, t.scope
		t.reset()
		if !needsEmit {
			return Consume, true, nil
		}
		disp, err := k.commitTapMatch(stage, tScope, entries, child.rule, consumed, isLive)
		return disp, true, err
	}

	if hasValidRule && child.rule.immediate {
		if !isReplay {
			k.scheduleTapTimer(t, child.maxChildTimeout)
		}
		if !needsEmit {
			return Consume, true, nil
		}
		disp, err := k.executeMatchedTapTarget(t.stage, t.scope, entry, child.rule.target, consumed, isLive)
		return disp, true, err
	}

	if hasValidRule {
		t.lastMatchLen = len(t.entries) + 1
		t.lastMatch = child.rule
		t.lastMatchMod = consumed
	}

	shouldBuffer := (child.maxMutedChildTimeout > 0 && child.maxMutedChildTimeout >= newMaxGap) || hasValidRule
	if shouldBuffer {
		if needsEmit {
			k.attachBufferedPress(t.stage, entry, isLive)
		}
		t.entries = append(t.entries, entry)
		if !isReplay {
			k.scheduleTapTimer(t, child.maxChildTimeout)
		}
		return Consume, true, nil
	}

	entry.muted = false
	// Only the next stage should own the physical press after forwarding.
	trackedEntry := *entry
	trackedEntry.press = nil
	t.entries = append(t.entries, &trackedEntry)
	if !isReplay {
		k.scheduleTapTimer(t, child.maxChildTimeout)
	}
	if !needsEmit {
		return Consume, true, nil
	}
	disp, err := k.forwardFromTapStage(t.stage, entry, isLive)
	return disp, true, err
}

func (k *SimulatedKeyboard) attachBufferedPress(stage tapStage, entry *bufferedTap, isLive bool) {
	entry.muted = true
	if entry.press != nil {
		entry.press.tapEntry = entry
		entry.press.tapStage = stage
		return
	}
	if isLive {
		p := &keyPress{tapEntry: entry, tapStage: stage}
		k.pressed[entry.res.trigger] = p
		entry.press = p
	}
}

func (k *SimulatedKeyboard) commitTapMatch(
	stage tapStage,
	scope config.ActionScope,
	entries []*bufferedTap,
	rule *compiledTapRule,
	matchedMod keys.Modifiers,
	isLive bool,
) (Disposition, error) {
	var totalErr error
	for _, prev := range entries[:len(entries)-1] {
		totalErr = errors.Join(totalErr, k.handleMatchedPrefixEntry(stage, prev, rule.mute))
	}
	last := entries[len(entries)-1]
	disp, err := k.executeMatchedTapTarget(stage, scope, last, rule.target, matchedMod, isLive)
	return disp, errors.Join(totalErr, err)
}

func (k *SimulatedKeyboard) handleMatchedPrefixEntry(stage tapStage, prev *bufferedTap, mute bool) error {
	if mute {
		prev.discardPress()
		return nil
	}
	if !prev.muted {
		return nil
	}
	_, err := k.forwardFromTapStage(stage, prev, false)
	return err
}

func (k *SimulatedKeyboard) executeMatchedTapTarget(
	stage tapStage,
	scope config.ActionScope,
	last *bufferedTap,
	target config.Binding,
	matchedMod keys.Modifiers,
	isLive bool,
) (Disposition, error) {
	res := last.res
	res.consumedMods |= matchedMod
	res.remainingMods &^= matchedMod
	plan, nextKey, shortCircuit := resolveBindingPlan(k.config.layers, scope, target, res.trigger, res.current, res.consumedMods)
	if !shortCircuit {
		res.current = nextKey
		nextEntry := &bufferedTap{
			res:   res,
			at:    last.at,
			press: last.press,
			muted: last.muted,
		}
		return k.forwardFromTapStage(stage, nextEntry, isLive)
	}
	if stage == tapStageGlobal && k.taps[tapStageLayer].node != nil {
		if err := k.flushTrackerCompletely(&k.taps[tapStageLayer]); err != nil {
			last.discardPress()
			return Consume, err
		}
	}
	return k.executeEntryPlan(last, plan, isLive)
}

func (k *SimulatedKeyboard) forwardFromTapStage(stage tapStage, entry *bufferedTap, isLive bool) (Disposition, error) {
	if stage == tapStageGlobal {
		return k.continueToLayerStage(entry, isLive)
	}
	return k.executeEntryPlan(entry, finalizePlan(entry.res), isLive)
}
