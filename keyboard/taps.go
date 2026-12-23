package keyboard

import (
	"errors"
	"slices"
	"time"

	"github.com/zakuro9715/DvorakZ/keys"
)

type tapStage uint8

const (
	tapStageGlobal tapStage = iota
	tapStageLayer
)

type tapFeedMode uint8

const (
	tapFeedLive tapFeedMode = iota
	tapFeedForwarded
	tapFeedReplay
)

type tapContext struct {
	trie      *tapNode
	layerName string
}

type tapMatch struct {
	length int
	rule   *compiledTapRule
	mods   keys.Modifiers
}

type bufferedTap struct {
	res      keyResolution
	at       time.Time
	layerSeq uint64
	press    *keyPress
}

func (entry *bufferedTap) discardPress() {
	if entry.press != nil {
		entry.press.tapEntry = nil
		entry.press.released = true
		entry.press = nil
	}
}

type tapTracker struct {
	stage       tapStage
	ctx         tapContext
	node        *tapNode
	lastAt      time.Time
	maxGap      time.Duration
	entries     []*bufferedTap
	lastMatch   tapMatch
	hasDeadline bool
	deadline    time.Time
	deadlineSeq uint64
}

func (t *tapTracker) reset() {
	*t = tapTracker{stage: t.stage}
}

func (t *tapTracker) cancel() {
	for _, e := range t.entries {
		e.discardPress()
	}
	t.reset()
}

func (k *SimulatedKeyboard) hasActiveTap() bool {
	return k.taps[tapStageGlobal].node != nil || k.taps[tapStageLayer].node != nil
}

func (k *SimulatedKeyboard) cancelAllTapTrackers() {
	for i := range k.taps {
		k.taps[i].cancel()
	}
}

func (k *SimulatedKeyboard) cancelImmediateTapTrackers() {
	for i := range k.taps {
		t := &k.taps[i]
		if t.node != nil && len(t.entries) == 0 {
			t.reset()
		}
	}
}

func (k *SimulatedKeyboard) setTapDeadline(t *tapTracker, at time.Time, delay time.Duration) {
	k.nextSeq++
	t.hasDeadline = true
	t.deadline = at.Add(delay)
	t.deadlineSeq = k.nextSeq
}

func (k *SimulatedKeyboard) resolvePendingTap(t *tapTracker, now time.Time) error {
	totalErr := k.stepResolveTapTracker(t, now)
	// Buffered successors have been matched using their original press times.
	for t.node != nil {
		remaining := t.node.maxChildTimeout - max(0, now.Sub(t.lastAt))
		if remaining > 0 {
			k.setTapDeadline(t, now, remaining)
			break
		}
		totalErr = errors.Join(totalErr, k.stepResolveTapTracker(t, now))
	}
	return totalErr
}

func (k *SimulatedKeyboard) flushTrackerCompletely(t *tapTracker, now time.Time) error {
	var totalErr error
	for t.node != nil {
		totalErr = errors.Join(totalErr, k.stepResolveTapTracker(t, now))
	}
	return totalErr
}

func (k *SimulatedKeyboard) flushAllTapTrackers(now time.Time) error {
	var totalErr error
	for i := range k.taps {
		totalErr = errors.Join(totalErr, k.flushTrackerCompletely(&k.taps[i], now))
	}
	return totalErr
}

func (k *SimulatedKeyboard) stepResolveTapTracker(t *tapTracker, now time.Time) error {
	entries := t.entries
	match := t.lastMatch
	ctx := t.ctx
	stage := t.stage
	t.reset()

	var totalErr error
	var rest []*bufferedTap
	if match.length > 0 {
		_, err := k.commitTapMatch(stage, entries[:match.length], match.rule, match.mods, false, now)
		totalErr = errors.Join(totalErr, err)
		rest = entries[match.length:]
	} else if len(entries) > 0 {
		_, err := k.forwardFromTapStage(stage, entries[0], tapFeedForwarded, now)
		totalErr = errors.Join(totalErr, err)
		rest = entries[1:]
	}

	if len(rest) == 0 || k.exiting() {
		return totalErr
	}
	for _, entry := range rest {
		totalErr = errors.Join(totalErr, k.feedTapStageReplay(t, ctx, entry, now))
	}
	return totalErr
}

func (k *SimulatedKeyboard) feedTapStageReplay(t *tapTracker, ctx tapContext, entry *bufferedTap, now time.Time) error {
	var totalErr error
	for {
		if k.exiting() {
			return totalErr
		}
		if t.stage == tapStageLayer && k.activeLayerName() != ctx.layerName {
			_, err := k.forwardFromTapStage(t.stage, entry, tapFeedForwarded, now)
			return errors.Join(totalErr, err)
		}
		_, matched, err := k.tryAdvanceTapTracker(t, ctx, entry, tapFeedReplay, now)
		if err != nil {
			return errors.Join(totalErr, err)
		}
		if matched {
			return totalErr
		}
		if t.node == nil {
			_, err := k.forwardFromTapStage(t.stage, entry, tapFeedForwarded, now)
			return errors.Join(totalErr, err)
		}
		totalErr = errors.Join(totalErr, k.stepResolveTapTracker(t, now))
	}
}

func (k *SimulatedKeyboard) feedTapStage(
	t *tapTracker,
	ctx tapContext,
	entry *bufferedTap,
	mode tapFeedMode,
	now time.Time,
) (Disposition, bool, error) {
	if t.node != nil && t.node.isModifierForNextEdge(entry.res.current, entry.res.remainingMods, max(t.maxGap, max(0, entry.at.Sub(t.lastAt)))) {
		disp, err := k.forwardFromTapStage(t.stage, entry, mode, now)
		return disp, false, err
	}
	disp, matched, err := k.tryAdvanceTapTracker(t, ctx, entry, mode, now)
	if matched {
		return disp, false, err
	}
	if t.node != nil {
		flushErr := k.resolvePendingTap(t, now)
		return disp, true, flushErr
	}
	disp, err = k.forwardFromTapStage(t.stage, entry, mode, now)
	return disp, false, err
}

func (k *SimulatedKeyboard) tryAdvanceTapTracker(
	t *tapTracker,
	ctx tapContext,
	entry *bufferedTap,
	mode tapFeedMode,
	now time.Time,
) (Disposition, bool, error) {
	var newMaxGap time.Duration
	candidate := ctx.trie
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
		t.ctx = ctx
	}
	t.node = child
	t.lastAt = entry.at
	t.maxGap = newMaxGap

	isLive := mode == tapFeedLive
	isReplay := mode == tapFeedReplay
	hasValidRule := child.rule != nil && child.rule.timeout >= newMaxGap
	hasValidChild := child.maxChildTimeout > 0 && child.maxChildTimeout >= newMaxGap

	if hasValidRule && !hasValidChild {
		entries := append(slices.Clone(t.entries), entry)
		stage := t.stage
		t.reset()
		disp, err := k.commitTapMatch(stage, entries, child.rule, consumed, isLive, now)
		return disp, true, err
	}

	if hasValidRule && child.rule.immediate {
		if !isReplay {
			k.setTapDeadline(t, entry.at, child.maxChildTimeout)
		}
		disp, err := k.executeMatchedTapTarget(t.stage, entry, child.rule.target, consumed, isLive, now)
		return disp, true, err
	}

	if hasValidRule {
		t.lastMatch = tapMatch{
			length: len(t.entries) + 1,
			rule:   child.rule,
			mods:   consumed,
		}
	}

	if !isReplay {
		k.attachBufferedPress(t.stage, entry, isLive)
	}
	t.entries = append(t.entries, entry)
	if !isReplay {
		k.setTapDeadline(t, entry.at, child.maxChildTimeout)
	}
	return Consume, true, nil
}

func (k *SimulatedKeyboard) attachBufferedPress(stage tapStage, entry *bufferedTap, isLive bool) {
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
	entries []*bufferedTap,
	rule *compiledTapRule,
	matchedMod keys.Modifiers,
	isLive bool,
	now time.Time,
) (Disposition, error) {
	for _, prev := range entries[:len(entries)-1] {
		prev.discardPress()
	}
	last := entries[len(entries)-1]
	return k.executeMatchedTapTarget(stage, last, rule.target, matchedMod, isLive, now)
}

func (k *SimulatedKeyboard) executeMatchedTapTarget(
	stage tapStage,
	last *bufferedTap,
	target compiledBinding,
	matchedMod keys.Modifiers,
	isLive bool,
	now time.Time,
) (Disposition, error) {
	res := last.res
	res.consumedMods |= matchedMod
	res.remainingMods &^= matchedMod
	plan, nextKey, shortCircuit := resolveCompiledBinding(target, res)
	if !shortCircuit {
		res.current = nextKey
		nextEntry := &bufferedTap{
			res:      res,
			at:       last.at,
			layerSeq: last.layerSeq,
			press:    last.press,
		}
		mode := tapFeedForwarded
		if isLive {
			mode = tapFeedLive
		}
		return k.forwardFromTapStage(stage, nextEntry, mode, now)
	}
	if stage == tapStageGlobal && k.taps[tapStageLayer].node != nil {
		if err := k.flushTrackerCompletely(&k.taps[tapStageLayer], now); err != nil {
			last.discardPress()
			return Consume, err
		}
	}
	return k.executeEntryPlan(last, plan, isLive, now)
}

func (k *SimulatedKeyboard) forwardFromTapStage(stage tapStage, entry *bufferedTap, mode tapFeedMode, now time.Time) (Disposition, error) {
	if stage == tapStageGlobal {
		return k.continueToLayerStage(entry, mode, now)
	}
	return k.executeEntryPlan(entry, finalizePlan(entry.res), mode == tapFeedLive, now)
}
