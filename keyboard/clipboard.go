package keyboard

import (
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/keys"
)

// clipboardSlots holds saved snapshots. Its methods run one at a time in step order:
// inline under SimulatedKeyboard.mu, or in the clipboard queue without it.
type clipboardSlots struct {
	clipboard Clipboard
	saved     map[string][]ClipboardItem
	leases    []*clipboardLease
}

const (
	// restoreRetryDelay is the time between attempts to perform a failed restore.
	restoreRetryDelay = time.Second
	exitRestoreTries  = 4
)

// userContent is what the clipboard holds for the user while macros use it for temporary
// content. Overlapping macros share it.
type userContent struct {
	items []ClipboardItem
}

// clipboardLease is a pending restore of a running macro.
type clipboardLease struct {
	owner   *keyPress
	slot    string
	content *userContent
	// failedAt is the clipboard sequence after a failed restore.
	failed   bool
	failedAt uint32
}

// foreignContent returns the user's content while another macro has a pending restore.
func (s *clipboardSlots) foreignContent(owner *keyPress) *userContent {
	index := slices.IndexFunc(s.leases, func(l *clipboardLease) bool { return l.owner != owner })
	if index < 0 {
		return nil
	}
	return s.leases[index].content
}

// hiddenContent is like foreignContent, but returns nil for a macro that itself uses the
// clipboard for temporary content.
func (s *clipboardSlots) hiddenContent(owner *keyPress) *userContent {
	if slices.ContainsFunc(s.leases, func(l *clipboardLease) bool { return l.owner == owner }) {
		return nil
	}
	return s.foreignContent(owner)
}

func (s *clipboardSlots) save(owner *keyPress, slot string, lease *clipboardLease) error {
	content := s.foreignContent(owner)
	if content == nil {
		items, err := s.clipboard.Read()
		if err != nil {
			return err
		}
		content = &userContent{items: items}
	}
	if lease != nil {
		lease.content = content
		if !slices.Contains(s.leases, lease) {
			s.leases = append(s.leases, lease)
		}
	}
	s.set(owner, slot, content)
	return nil
}

// put replaces the clipboard. While another macro has a pending restore, it changes what that
// restore applies, and needs to write now only if the owner sends keys that may paste it.
func (s *clipboardSlots) put(owner *keyPress, items []ClipboardItem, sendsKeys bool) error {
	hidden := s.hiddenContent(owner)
	if hidden == nil || sendsKeys {
		if err := s.apply(items); err != nil {
			return err
		}
	}
	if hidden != nil {
		hidden.items = items
	}
	return nil
}

func (s *clipboardSlots) restore(owner *keyPress, slot string, sendsKeys bool) error {
	items, ok := s.saved[slot]
	if !ok {
		return nil
	}
	return s.put(owner, items, sendsKeys)
}

// restoreLease applies the content of lease, and returns the lease if this is its final restore.
func (s *clipboardSlots) restoreLease(lease *clipboardLease, final bool) error {
	if !slices.Contains(s.leases, lease) {
		return nil
	}
	if !final {
		return s.apply(lease.content.items)
	}
	// The last overlapping macro restores, so that earlier ones do not change what it pastes.
	if s.foreignContent(lease.owner) == nil && !s.replaced(lease) {
		if err := s.apply(lease.content.items); err != nil {
			lease.failed = true
			lease.failedAt = s.clipboard.Sequence()
			return err
		}
	}
	s.leases = slices.DeleteFunc(s.leases, func(l *clipboardLease) bool { return l == lease })
	return nil
}

// replaced reports whether the clipboard changed after a failed restore. Changes before the
// first attempt are ignored, because clipboard managers may rewrite the temporary content.
func (s *clipboardSlots) replaced(lease *clipboardLease) bool {
	return lease.failed && s.clipboard.Sequence() != lease.failedAt
}

func (s *clipboardSlots) swap(owner *keyPress, slot string, sendsKeys bool) error {
	if hidden := s.hiddenContent(owner); hidden != nil {
		current := hidden.items
		if err := s.put(owner, s.saved[slot], sendsKeys); err != nil {
			return err
		}
		s.set(owner, slot, &userContent{items: current})
		return nil
	}
	current, err := s.clipboard.Read()
	if err != nil {
		return err
	}
	if err := s.apply(s.saved[slot]); err != nil {
		return errors.Join(err, s.apply(current))
	}
	s.set(owner, slot, &userContent{items: current})
	return nil
}

func (s *clipboardSlots) swapSlots(owner *keyPress, a, b string) {
	previous := maps.Clone(s.saved)
	for to, from := range map[string]string{a: b, b: a} {
		if items, ok := previous[from]; ok {
			s.set(owner, to, &userContent{items: items})
		} else {
			delete(s.saved, to)
		}
	}
}

// reset performs the oldest pending restore, which has the user's content, and clears all slots.
func (s *clipboardSlots) reset() error {
	var err error
	if len(s.leases) > 0 && !s.replaced(s.leases[0]) {
		for range exitRestoreTries {
			if err = s.apply(s.leases[0].content.items); err == nil {
				break
			}
		}
	}
	s.leases = nil
	clear(s.saved)
	return err
}

// set stores content in slot. Pending restores of other macros keep their content.
func (s *clipboardSlots) set(owner *keyPress, slot string, content *userContent) {
	if s.saved == nil {
		s.saved = make(map[string][]ClipboardItem)
	}
	s.saved[slot] = content.items
	for _, lease := range s.leases {
		if lease.owner == owner && lease.slot == slot {
			lease.content = content
		}
	}
}

func (s *clipboardSlots) apply(content []ClipboardItem) error {
	if len(content) == 0 {
		return s.clipboard.Clear()
	}
	return s.clipboard.Write(content)
}

// clipboardError marks failures that must not fall back to typing the trigger key.
type clipboardError struct {
	error
}

func (e clipboardError) Unwrap() error { return e.error }

// clipboardJob is a queued operation. press is nil when no press waits for it.
type clipboardJob struct {
	press *keyPress
	lease *clipboardLease // Returned when the job succeeds.
	err   error
}

// runClipboardStep runs step index of p and reports whether p waits for a queued job.
func (k *SimulatedKeyboard) runClipboardStep(trigger keys.Key, p *keyPress, index int) (bool, error) {
	if k.slots.clipboard == nil {
		return false, nil
	}
	operation, lease := k.clipboardOperation(p, index)
	job, err := k.runClipboardJob(operation)
	if err != nil {
		return false, err
	}
	if job == nil {
		p.dropLease(lease)
		return false, nil
	}
	job.press = p
	job.lease = lease
	p.pending = true
	p.resumeStep = index + 1
	p.clipboardJob = job
	k.inFlight[p] = trigger
	return true, nil
}

func (k *SimulatedKeyboard) runClipboardJob(operation func() error) (*clipboardJob, error) {
	if k.clipboardQueue == nil {
		if err := operation(); err != nil {
			return nil, clipboardError{err}
		}
		return nil, nil
	}
	job := new(clipboardJob)
	k.clipboardQueue(func() {
		err := operation()
		k.mu.Lock()
		defer k.mu.Unlock()
		job.err = err
		k.clipboardDone = append(k.clipboardDone, job)
	})
	return job, nil
}

// clipboardOperation returns the operation of step index and the lease that its success returns.
func (k *SimulatedKeyboard) clipboardOperation(p *keyPress, index int) (func() error, *clipboardLease) {
	step := p.steps[index]
	rest := p.steps[index+1:]
	sendsKeys := hasKeyOutput(rest)
	slot := step.clipboardSlot()
	var lease *clipboardLease
	if i := p.leaseIndex(slot); i >= 0 {
		lease = p.leases[i]
	}
	if step.clipboard == config.ClipboardAction {
		return func() error {
			return k.slots.put(p, k.slots.clipboard.EncodeText(step.clipboardText), sendsKeys)
		}, nil
	}
	if step.clipboard == config.ClipboardClearAction {
		return func() error { return k.slots.put(p, nil, sendsKeys) }, nil
	}
	if step.clipboard == config.ClipboardSaveAction {
		if lease == nil && restoresNext(rest, slot) {
			lease = &clipboardLease{owner: p, slot: slot}
			p.leases = append(p.leases, lease)
		}
		return func() error { return k.slots.save(p, slot, lease) }, nil
	}
	if step.clipboard == config.ClipboardRestoreAction {
		if lease == nil {
			return func() error { return k.slots.restore(p, slot, sendsKeys) }, nil
		}
		if restoresNext(rest, slot) {
			return func() error { return k.slots.restoreLease(lease, false) }, nil
		}
		return func() error { return k.slots.restoreLease(lease, true) }, lease
	}
	// config.ClipboardSwapAction
	if len(step.clipboardIDs) == 2 {
		return func() error {
			k.slots.swapSlots(p, step.clipboardIDs[0], step.clipboardIDs[1])
			return nil
		}, nil
	}
	return func() error { return k.slots.swap(p, slot, sendsKeys) }, nil
}

// finishRestores moves the pending restores of an ending press to a detached press.
// A press cancelled during a delay keeps the timing of its restores, so that a paste in
// progress still sees its content. After an error, the restores run until they succeed.
func (k *SimulatedKeyboard) finishRestores(p *keyPress) {
	if len(p.leases) == 0 {
		return
	}
	detached := &keyPress{leases: p.leases, releasePending: true, restoring: true}
	p.leases = nil
	if p.pending {
		for _, step := range p.steps[p.resumeStep:] {
			if step.delay > 0 || step.clipboard == config.ClipboardRestoreAction && detached.leaseIndex(step.clipboardSlot()) >= 0 {
				detached.steps = append(detached.steps, step)
			}
		}
		detached.pending = true
		detached.resumeAt = p.resumeAt
		detached.resumeSeq = p.resumeSeq
		k.inFlight[detached] = keys.Key{}
		return
	}
	for _, lease := range slices.Backward(detached.leases) {
		detached.steps = append(detached.steps, actionStep{
			clipboard:    config.ClipboardRestoreAction,
			clipboardIDs: []string{lease.slot},
		})
	}
	var delay time.Duration
	if p.restoring {
		delay = restoreRetryDelay
	}
	k.scheduleResume(keys.Key{}, detached, 0, k.now, delay)
}

func (p *keyPress) dropLease(lease *clipboardLease) {
	p.leases = slices.DeleteFunc(p.leases, func(l *clipboardLease) bool { return l == lease })
}

func (p *keyPress) leaseIndex(slot string) int {
	return slices.IndexFunc(p.leases, func(l *clipboardLease) bool { return l.slot == slot })
}

func (s actionStep) clipboardSlot() string {
	if len(s.clipboardIDs) == 0 {
		return ""
	}
	return s.clipboardIDs[0]
}

// restoresNext reports whether steps restore slot before saving it again.
func restoresNext(steps []actionStep, slot string) bool {
	for _, step := range steps {
		if step.clipboardSlot() != slot {
			continue
		}
		if step.clipboard == config.ClipboardRestoreAction {
			return true
		}
		if step.clipboard == config.ClipboardSaveAction {
			return false
		}
	}
	return false
}

// changesClipboardAfterKeys reports whether repeating only the keys would act on
// different clipboard content than the first pass did.
func changesClipboardAfterKeys(steps []actionStep) bool {
	hasKeys := false
	for _, step := range steps {
		if step.clipboard != 0 && hasKeys {
			return true
		}
		hasKeys = hasKeys || len(step.keys) > 0 || len(step.taps) > 0
	}
	return false
}
