package keyboard

import (
	"cmp"
	"errors"
	"slices"
	"time"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/keys"
)

type compiledTapRule struct {
	target  config.Binding
	mute    bool
	timeout time.Duration
}

type tapEdge struct {
	modifiers keys.Modifiers
	child     *tapNode
}

type tapNode struct {
	children             map[keys.Key][]tapEdge
	rule                 *compiledTapRule
	maxSubtreeTimeout    time.Duration
	maxChildTimeout      time.Duration
	maxMutedChildTimeout time.Duration
}

type tapStage uint8

const (
	tapStageGlobal tapStage = iota
	tapStageLayer
)

type bufferedTap struct {
	trigger      keys.Key
	current      keys.Key
	remainingMod keys.Modifiers
	consumedMods keys.Modifiers
	at           time.Time
	press        *keyPress
	muted        bool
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
	timer        Timer
	timerGen     uint64
}

func compileTaps(taps config.Taps) *tapNode {
	if len(taps) == 0 {
		return nil
	}
	root := &tapNode{}
	for _, tb := range taps {
		if !validTapBinding(tb) {
			continue
		}
		timeout := tb.Timeout
		if timeout <= 0 {
			timeout = config.DefaultTapTimeout
		}
		insertTapRule(root, tb.Sequence, &compiledTapRule{
			target:  cloneBinding(tb.Target),
			mute:    tb.Mute,
			timeout: timeout,
		})
	}
	if len(root.children) == 0 {
		return nil
	}
	finalizeTapNode(root)
	return root
}

func validTapBinding(tb config.TapBinding) bool {
	if len(tb.Sequence) < 2 {
		return false
	}
	for _, chord := range tb.Sequence {
		if chord.Key == (keys.Key{}) {
			return false
		}
	}
	return true
}

func insertTapRule(root *tapNode, seq []keys.Chord, rule *compiledTapRule) {
	node := root
	for _, chord := range seq {
		node = getOrAddTapChild(node, chord)
	}
	node.rule = rule
}

func getOrAddTapChild(node *tapNode, chord keys.Chord) *tapNode {
	if node.children == nil {
		node.children = make(map[keys.Key][]tapEdge)
	}
	for _, edge := range node.children[chord.Key] {
		if edge.modifiers == chord.Modifiers {
			return edge.child
		}
	}
	child := &tapNode{}
	node.children[chord.Key] = append(node.children[chord.Key], tapEdge{
		modifiers: chord.Modifiers,
		child:     child,
	})
	return child
}

func finalizeTapNode(node *tapNode) {
	var maxChild time.Duration
	var maxMuted time.Duration
	for key, edges := range node.children {
		for _, edge := range edges {
			finalizeTapNode(edge.child)
			if edge.child.maxSubtreeTimeout > maxChild {
				maxChild = edge.child.maxSubtreeTimeout
			}
			childMuted := edge.child.maxMutedChildTimeout
			if edge.child.rule != nil && edge.child.rule.mute && edge.child.rule.timeout > childMuted {
				childMuted = edge.child.rule.timeout
			}
			if childMuted > maxMuted {
				maxMuted = childMuted
			}
		}
		slices.SortFunc(edges, compareTapEdges)
		node.children[key] = edges
	}
	node.maxChildTimeout = maxChild
	node.maxMutedChildTimeout = maxMuted
	node.maxSubtreeTimeout = maxChild
	if node.rule != nil && node.rule.timeout > node.maxSubtreeTimeout {
		node.maxSubtreeTimeout = node.rule.timeout
	}
}

func compareTapEdges(a, b tapEdge) int {
	if c := cmp.Compare(b.modifiers.Count(), a.modifiers.Count()); c != 0 {
		return c
	}
	if c := cmp.Compare(b.modifiers.SpecificCount(), a.modifiers.SpecificCount()); c != 0 {
		return c
	}
	return cmp.Compare(a.modifiers, b.modifiers)
}

func matchExactModifiers(active, req keys.Modifiers) (keys.Modifiers, bool) {
	consumed, ok := active.Match(req)
	if !ok || active&^consumed != 0 {
		return 0, false
	}
	return consumed, true
}

func matchTapChild(node *tapNode, key keys.Key, mods keys.Modifiers, maxGap time.Duration) (*tapNode, keys.Modifiers, bool) {
	for _, edge := range node.children[key] {
		if edge.child.maxSubtreeTimeout == 0 || edge.child.maxSubtreeTimeout < maxGap {
			continue
		}
		if consumed, ok := matchExactModifiers(mods, edge.modifiers); ok {
			return edge.child, consumed, true
		}
	}
	return nil, 0, false
}

func isModifierForNextEdge(node *tapNode, key keys.Key, mods keys.Modifiers, maxGap time.Duration) bool {
	mod, ok := keys.ModifierOf(key)
	if !ok {
		return false
	}
	if _, _, direct := matchTapChild(node, key, mods, maxGap); direct {
		return false
	}
	for _, edges := range node.children {
		for _, edge := range edges {
			if edge.child.maxSubtreeTimeout > 0 && edge.child.maxSubtreeTimeout >= maxGap && modifierCovers(edge.modifiers, mod) {
				return true
			}
		}
	}
	return false
}

func modifierCovers(req, physical keys.Modifiers) bool {
	if req&physical != 0 {
		return true
	}
	families := [...]struct {
		any  keys.Modifiers
		pair keys.Modifiers
	}{
		{keys.ModCtrl, keys.ModLeftCtrl | keys.ModRightCtrl},
		{keys.ModShift, keys.ModLeftShift | keys.ModRightShift},
		{keys.ModAlt, keys.ModLeftAlt | keys.ModRightAlt},
		{keys.ModWin, keys.ModLeftWin | keys.ModRightWin},
	}
	for _, f := range families {
		if req&f.any != 0 && physical&f.pair != 0 {
			return true
		}
	}
	return false
}

func (k *SimulatedKeyboard) trackerFor(stage tapStage) *tapTracker {
	if stage == tapStageGlobal {
		return &k.globalTap
	}
	return &k.layerTap
}

func (k *SimulatedKeyboard) stopTapTimer(t *tapTracker) {
	if t.timer != nil {
		t.timer.Stop()
		t.timer = nil
		t.timerGen++
	}
}

func (k *SimulatedKeyboard) resetTapTracker(t *tapTracker) {
	k.stopTapTimer(t)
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

func (k *SimulatedKeyboard) cancelTapTracker(t *tapTracker) {
	for _, e := range t.entries {
		if e.press != nil {
			e.press.tapEntry = nil
			e.press.released = true
			e.press = nil
		}
	}
	k.resetTapTracker(t)
}

func (k *SimulatedKeyboard) cancelUnmutedTapTrackers() {
	for _, t := range []*tapTracker{&k.globalTap, &k.layerTap} {
		if t.node == nil {
			continue
		}
		allUnmuted := true
		for _, e := range t.entries {
			if e.muted {
				allUnmuted = false
				break
			}
		}
		if allUnmuted {
			k.resetTapTracker(t)
		}
	}
}

func (k *SimulatedKeyboard) scheduleTapTimer(t *tapTracker, delay time.Duration) {
	k.stopTapTimer(t)
	t.timerGen++
	gen := t.timerGen
	stage := t.stage
	t.timer = k.afterFunc(delay, func() {
		k.onTapTimeout(stage, gen)
	})
}

func (k *SimulatedKeyboard) onTapTimeout(stage tapStage, gen uint64) {
	k.mu.Lock()
	t := k.trackerFor(stage)
	if k.exiting() || t.node == nil || t.timerGen != gen {
		k.mu.Unlock()
		return
	}
	t.timer = nil
	err := k.resolveTapTimeout(t)
	handler := k.onError
	k.mu.Unlock()
	if err != nil && handler != nil {
		handler(err)
	}
}

func (k *SimulatedKeyboard) resolveTapTimeout(t *tapTracker) error {
	now := k.nowFunc()
	var totalErr error
	for t.node != nil {
		if err := k.stepResolveTapTracker(t, now, false); err != nil {
			totalErr = errors.Join(totalErr, err)
		}
		if t.node != nil {
			elapsed := maxDuration(0, now.Sub(t.lastAt))
			remaining := t.node.maxChildTimeout - elapsed
			if remaining > 0 {
				k.scheduleTapTimer(t, remaining)
				break
			}
		}
	}
	return totalErr
}

func (k *SimulatedKeyboard) flushTrackerCompletely(t *tapTracker) error {
	now := k.nowFunc()
	var totalErr error
	for t.node != nil {
		if err := k.stepResolveTapTracker(t, now, true); err != nil {
			totalErr = errors.Join(totalErr, err)
		}
	}
	return totalErr
}

func (k *SimulatedKeyboard) flushAllTapTrackers() error {
	err1 := k.flushTrackerCompletely(&k.globalTap)
	err2 := k.flushTrackerCompletely(&k.layerTap)
	return errors.Join(err1, err2)
}

func (k *SimulatedKeyboard) stepResolveTapTracker(t *tapTracker, now time.Time, forceAll bool) error {
	entries := t.entries
	lastMatchLen := t.lastMatchLen
	lastMatch := t.lastMatch
	lastMatchMod := t.lastMatchMod
	scope := t.scope
	trie := t.trie
	layerName := t.layerName
	stage := t.stage
	k.resetTapTracker(t)

	var totalErr error
	var rest []*bufferedTap
	if lastMatchLen > 0 {
		totalErr = errors.Join(totalErr, k.commitTapMatch(stage, scope, entries[:lastMatchLen], lastMatch, lastMatchMod))
		rest = entries[lastMatchLen:]
	} else {
		totalErr = errors.Join(totalErr, k.forwardMutedTap(stage, entries[0]))
		rest = entries[1:]
	}

	if len(rest) == 0 || k.exiting() {
		return totalErr
	}
	totalErr = errors.Join(totalErr, k.replayTapEntries(t, trie, layerName, scope, rest, now, forceAll))
	return totalErr
}

func (k *SimulatedKeyboard) replayTapEntries(
	t *tapTracker,
	trie *tapNode,
	layerName string,
	scope config.ActionScope,
	rest []*bufferedTap,
	now time.Time,
	forceAll bool,
) error {
	var totalErr error
	for i, e := range rest {
		// Re-evaluating the tail requires no prior active sequence; if the tracker became active and
		// this entry mismatches, resolveTapMismatch will step and recursively replay.
		dispErr := k.feedTapStageReplay(t, trie, layerName, scope, e, now, forceAll)
		totalErr = errors.Join(totalErr, dispErr)
		if forceAll && t.node != nil && i == len(rest)-1 {
			totalErr = errors.Join(totalErr, k.flushTrackerCompletely(t))
		}
	}
	return totalErr
}

func (k *SimulatedKeyboard) feedTapStageReplay(
	t *tapTracker,
	trie *tapNode,
	layerName string,
	scope config.ActionScope,
	entry *bufferedTap,
	now time.Time,
	forceAll bool,
) error {
	if k.exiting() {
		return nil
	}
	if t.stage == tapStageLayer && k.resolvedLayerName() != layerName {
		return k.forwardMutedTap(t.stage, entry)
	}
	_, matched, err := k.tryAdvanceTapTracker(t, trie, layerName, scope, entry, now, false, true)
	if err != nil {
		return err
	}
	if matched {
		return nil
	}
	if t.node != nil {
		if err := k.stepResolveTapTracker(t, now, forceAll); err != nil {
			return errors.Join(err, k.feedTapStageReplay(t, trie, layerName, scope, entry, now, forceAll))
		}
		return k.feedTapStageReplay(t, trie, layerName, scope, entry, now, forceAll)
	}
	return k.forwardMutedTap(t.stage, entry)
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
	now := entry.at
	if t.node != nil && isModifierForNextEdge(t.node, entry.current, entry.remainingMod, maxDuration(t.maxGap, maxDuration(0, now.Sub(t.lastAt)))) {
		disp, err := k.forwardFromTapStage(t.stage, entry, isLive)
		return disp, false, err
	}
	disp, matched, err := k.tryAdvanceTapTracker(t, trie, layerName, scope, entry, now, isLive, false)
	if matched {
		return disp, false, err
	}
	if t.node != nil {
		flushErr := k.stepResolveTapTracker(t, now, false)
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
	now time.Time,
	isLive bool,
	isReplay bool,
) (Disposition, bool, error) {
	var newMaxGap time.Duration
	var candidate *tapNode
	if t.node == nil {
		if trie == nil {
			return PassThrough, false, nil
		}
		candidate = trie
	} else {
		gap := maxDuration(0, entry.at.Sub(t.lastAt))
		newMaxGap = maxDuration(t.maxGap, gap)
		candidate = t.node
	}

	child, consumed, ok := matchTapChild(candidate, entry.current, entry.remainingMod, newMaxGap)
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

	hasValidRule := child.rule != nil && child.rule.timeout >= newMaxGap
	hasValidChild := child.maxChildTimeout > 0 && child.maxChildTimeout >= newMaxGap

	if hasValidRule && !hasValidChild {
		entries := make([]*bufferedTap, len(t.entries)+1)
		copy(entries, t.entries)
		entries[len(t.entries)] = entry
		stage := t.stage
		tScope := t.scope
		k.resetTapTracker(t)
		disp, err := k.commitTerminalTapMatch(stage, tScope, entries, child.rule, consumed, isLive)
		return disp, true, err
	}

	if hasValidRule {
		t.lastMatchLen = len(t.entries) + 1
		t.lastMatch = child.rule
		t.lastMatchMod = consumed
	}

	shouldBuffer := (child.maxMutedChildTimeout > 0 && child.maxMutedChildTimeout >= newMaxGap) || hasValidRule
	if shouldBuffer {
		if !isReplay || entry.muted {
			k.attachBufferedPress(t.stage, entry, isLive)
		}
		t.entries = append(t.entries, entry)
		remaining := child.maxChildTimeout - maxDuration(0, now.Sub(entry.at))
		if isReplay && remaining <= 0 {
			return Consume, true, k.resolveTapTimeout(t)
		}
		k.scheduleTapTimer(t, remaining)
		return Consume, true, nil
	}

	wasMuted := entry.muted
	entry.muted = false
	// Only the next stage should own the physical press after forwarding.
	trackedEntry := *entry
	trackedEntry.press = nil
	t.entries = append(t.entries, &trackedEntry)
	remaining := child.maxChildTimeout - maxDuration(0, now.Sub(entry.at))
	if isReplay && remaining <= 0 {
		var err error
		if wasMuted {
			_, err = k.forwardFromTapStage(t.stage, entry, false)
		}
		return Consume, true, errors.Join(err, k.resolveTapTimeout(t))
	}
	k.scheduleTapTimer(t, remaining)
	if isReplay && !wasMuted {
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
		k.pressed[entry.trigger] = p
		entry.press = p
	}
}

func (k *SimulatedKeyboard) commitTerminalTapMatch(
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

func (k *SimulatedKeyboard) commitTapMatch(
	stage tapStage,
	scope config.ActionScope,
	entries []*bufferedTap,
	rule *compiledTapRule,
	matchedMod keys.Modifiers,
) error {
	var totalErr error
	for _, prev := range entries[:len(entries)-1] {
		totalErr = errors.Join(totalErr, k.handleMatchedPrefixEntry(stage, prev, rule.mute))
	}
	last := entries[len(entries)-1]
	_, err := k.executeMatchedTapTarget(stage, scope, last, rule.target, matchedMod, false)
	return errors.Join(totalErr, err)
}

func (k *SimulatedKeyboard) handleMatchedPrefixEntry(stage tapStage, prev *bufferedTap, mute bool) error {
	if mute {
		if prev.press != nil {
			prev.press.tapEntry = nil
			prev.press.released = true
			prev.press = nil
		}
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
	consumedMods := last.consumedMods | matchedMod
	remainingMods := last.remainingMod &^ matchedMod
	plan, nextKey, shortCircuit := resolveBindingPlan(k.config.layers, scope, target, last.trigger, last.current, consumedMods)
	if !shortCircuit {
		nextEntry := &bufferedTap{
			trigger:      last.trigger,
			current:      nextKey,
			remainingMod: remainingMods,
			consumedMods: consumedMods,
			at:           last.at,
			press:        last.press,
			muted:        last.muted,
		}
		return k.forwardFromTapStage(stage, nextEntry, isLive)
	}
	if stage == tapStageGlobal && k.layerTap.node != nil {
		if err := k.flushTrackerCompletely(&k.layerTap); err != nil {
			return Consume, err
		}
	}
	return k.executeEntryPlan(last, plan, isLive)
}

func (k *SimulatedKeyboard) forwardFromTapStage(stage tapStage, entry *bufferedTap, isLive bool) (Disposition, error) {
	if stage == tapStageGlobal {
		return k.continueToLayerStage(entry, isLive)
	}
	plan := finalizePlan(entry.trigger, entry.current, entry.consumedMods)
	return k.executeEntryPlan(entry, plan, isLive)
}

func maxDuration(a, b time.Duration) time.Duration {
	if a > b {
		return a
	}
	return b
}
