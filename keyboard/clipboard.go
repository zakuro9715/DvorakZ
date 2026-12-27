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

// restoreRetryDelay is the time between attempts to perform a failed restore.
const restoreRetryDelay = time.Second

// clipboardLease is a pending restore of a running macro. Until it is returned,
// the clipboard holds temporary content instead of content.
type clipboardLease struct {
	owner   *keyPress
	slot    string
	content []ClipboardItem
}

// foreignLease returns the oldest pending restore of another macro, which has the user's content.
func (s *clipboardSlots) foreignLease(owner *keyPress) *clipboardLease {
	index := slices.IndexFunc(s.leases, func(l *clipboardLease) bool { return l.owner != owner })
	if index < 0 {
		return nil
	}
	return s.leases[index]
}

func (s *clipboardSlots) save(owner *keyPress, slot string, lease *clipboardLease) error {
	var content []ClipboardItem
	if foreign := s.foreignLease(owner); foreign != nil {
		content = foreign.content
	} else {
		var err error
		if content, err = s.clipboard.Read(); err != nil {
			return err
		}
	}
	s.set(slot, content)
	if lease != nil {
		lease.content = content
		if !slices.Contains(s.leases, lease) {
			s.leases = append(s.leases, lease)
		}
	}
	return nil
}

func (s *clipboardSlots) restore(slot string, lease *clipboardLease) error {
	if lease != nil {
		if !slices.Contains(s.leases, lease) {
			return nil
		}
		// The last overlapping macro restores, so that earlier ones do not change what it pastes.
		if s.foreignLease(lease.owner) != nil {
			s.returnLease(lease)
			return nil
		}
	}
	if content, ok := s.saved[slot]; ok {
		if err := s.apply(content); err != nil {
			return err
		}
	}
	s.returnLease(lease)
	return nil
}

func (s *clipboardSlots) returnLease(lease *clipboardLease) {
	s.leases = slices.DeleteFunc(s.leases, func(l *clipboardLease) bool { return l == lease })
}

func (s *clipboardSlots) swap(slot string) error {
	current, err := s.clipboard.Read()
	if err != nil {
		return err
	}
	if err := s.apply(s.saved[slot]); err != nil {
		return errors.Join(err, s.apply(current))
	}
	s.set(slot, current)
	return nil
}

func (s *clipboardSlots) swapSlots(a, b string) {
	previous := maps.Clone(s.saved)
	for to, from := range map[string]string{a: b, b: a} {
		if content, ok := previous[from]; ok {
			s.set(to, content)
		} else {
			delete(s.saved, to)
		}
	}
}

// reset performs the oldest pending restore, which holds the user's content, and clears all slots.
func (s *clipboardSlots) reset() error {
	var err error
	if len(s.leases) > 0 {
		err = s.apply(s.leases[0].content)
	}
	s.leases = nil
	clear(s.saved)
	return err
}

func (s *clipboardSlots) set(slot string, content []ClipboardItem) {
	if s.saved == nil {
		s.saved = make(map[string][]ClipboardItem)
	}
	s.saved[slot] = content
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
	slot := step.clipboardSlot()
	var lease *clipboardLease
	if i := p.leaseIndex(slot); i >= 0 {
		lease = p.leases[i]
	}
	if step.clipboard == config.ClipboardAction {
		return func() error { return k.slots.clipboard.WriteText(step.clipboardText) }, nil
	}
	if step.clipboard == config.ClipboardClearAction {
		return k.slots.clipboard.Clear, nil
	}
	if step.clipboard == config.ClipboardSaveAction {
		if lease == nil && slices.ContainsFunc(p.steps[index+1:], func(s actionStep) bool { return s.restores(slot) }) {
			lease = &clipboardLease{owner: p, slot: slot}
			p.leases = append(p.leases, lease)
		}
		return func() error { return k.slots.save(p, slot, lease) }, nil
	}
	if step.clipboard == config.ClipboardRestoreAction {
		return func() error { return k.slots.restore(slot, lease) }, lease
	}
	// config.ClipboardSwapAction
	if len(step.clipboardIDs) == 2 {
		return func() error {
			k.slots.swapSlots(step.clipboardIDs[0], step.clipboardIDs[1])
			return nil
		}, nil
	}
	return func() error { return k.slots.swap(slot) }, nil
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

func (s actionStep) restores(slot string) bool {
	return s.clipboard == config.ClipboardRestoreAction && s.clipboardSlot() == slot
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
