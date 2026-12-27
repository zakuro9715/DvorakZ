package keyboard

import (
	"errors"
	"maps"
	"slices"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/keys"
)

// clipboardSlots holds saved snapshots. Its methods run one at a time in step order:
// inline under SimulatedKeyboard.mu, or in the clipboard queue without it.
type clipboardSlots struct {
	clipboard Clipboard
	saved     map[string]ClipboardContent
	leases    []*clipboardLease
}

// clipboardLease marks a slot whose snapshot a running macro still has to restore.
type clipboardLease struct {
	slot string
}

func (s *clipboardSlots) leased(slot string) bool {
	return slices.ContainsFunc(s.leases, func(l *clipboardLease) bool { return l.slot == slot })
}

func (s *clipboardSlots) save(slot string, lease *clipboardLease) error {
	// The clipboard holds temporary content until the pending restore, so keep the first snapshot.
	if !s.leased(slot) {
		content, err := s.clipboard.Read()
		if err != nil {
			return err
		}
		s.set(slot, content)
	}
	if lease != nil {
		s.leases = append(s.leases, lease)
	}
	return nil
}

func (s *clipboardSlots) restore(slot string, lease *clipboardLease) error {
	if lease != nil {
		index := slices.Index(s.leases, lease)
		if index < 0 {
			return nil
		}
		s.leases = slices.Delete(s.leases, index, index+1)
		// The last overlapping macro restores, so that earlier ones do not change what it pastes.
		if s.leased(slot) {
			return nil
		}
	}
	content, ok := s.saved[slot]
	if !ok {
		return nil
	}
	return s.apply(content)
}

func (s *clipboardSlots) swap(slot string) error {
	current, err := s.clipboard.Read()
	if err != nil {
		return err
	}
	saved := s.saved[slot]
	if current.Format == ClipboardOther || saved.Format == ClipboardOther {
		return nil
	}
	if err := s.apply(saved); err != nil {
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
		err = s.apply(s.saved[s.leases[0].slot])
	}
	s.leases = nil
	clear(s.saved)
	return err
}

func (s *clipboardSlots) set(slot string, content ClipboardContent) {
	if s.saved == nil {
		s.saved = make(map[string]ClipboardContent)
	}
	s.saved[slot] = content
}

func (s *clipboardSlots) apply(content ClipboardContent) error {
	if content.Format == ClipboardText {
		return s.clipboard.Write(content)
	}
	if content.Format == ClipboardOther {
		return nil
	}
	return s.clipboard.Clear()
}

// clipboardError marks failures that must not fall back to typing the trigger key.
type clipboardError struct {
	error
}

func (e clipboardError) Unwrap() error { return e.error }

// clipboardJob is a queued operation. press is nil when no press waits for it.
type clipboardJob struct {
	press *keyPress
	err   error
}

// runClipboardStep runs step index of p and reports whether p waits for a queued job.
func (k *SimulatedKeyboard) runClipboardStep(trigger keys.Key, p *keyPress, index int) (bool, error) {
	if k.slots.clipboard == nil {
		return false, nil
	}
	job, err := k.runClipboardJob(p, k.clipboardOperation(p, index))
	if job == nil {
		return false, err
	}
	p.pending = true
	p.resumeStep = index + 1
	p.clipboardJob = job
	k.inFlight[p] = trigger
	return true, nil
}

func (k *SimulatedKeyboard) runClipboardJob(p *keyPress, operation func() error) (*clipboardJob, error) {
	if k.clipboardQueue == nil {
		if err := operation(); err != nil {
			return nil, clipboardError{err}
		}
		return nil, nil
	}
	job := &clipboardJob{press: p}
	k.clipboardQueue(func() {
		err := operation()
		k.mu.Lock()
		defer k.mu.Unlock()
		job.err = err
		k.clipboardDone = append(k.clipboardDone, job)
	})
	return job, nil
}

func (k *SimulatedKeyboard) clipboardOperation(p *keyPress, index int) func() error {
	step := p.steps[index]
	slot := step.clipboardSlot()
	if step.clipboard == config.ClipboardAction {
		return func() error {
			return k.slots.clipboard.Write(ClipboardContent{Format: ClipboardText, Text: step.clipboardText})
		}
	}
	if step.clipboard == config.ClipboardClearAction {
		return k.slots.clipboard.Clear
	}
	if step.clipboard == config.ClipboardSaveAction {
		var lease *clipboardLease
		if p.leaseIndex(slot) < 0 && slices.ContainsFunc(p.steps[index+1:], func(s actionStep) bool { return s.restores(slot) }) {
			lease = &clipboardLease{slot: slot}
			p.leases = append(p.leases, lease)
		}
		return func() error { return k.slots.save(slot, lease) }
	}
	if step.clipboard == config.ClipboardRestoreAction {
		var lease *clipboardLease
		if i := p.leaseIndex(slot); i >= 0 {
			lease = p.leases[i]
			p.leases = slices.Delete(p.leases, i, i+1)
		}
		return func() error { return k.slots.restore(slot, lease) }
	}
	// config.ClipboardSwapAction
	if len(step.clipboardIDs) == 2 {
		return func() error {
			k.slots.swapSlots(step.clipboardIDs[0], step.clipboardIDs[1])
			return nil
		}
	}
	return func() error { return k.slots.swap(slot) }
}

// finishRestores keeps the restores of a cancelled press. A waiting press hands its remaining
// delays and restores to a detached press, so that a paste in progress still sees its content.
func (k *SimulatedKeyboard) finishRestores(p *keyPress) error {
	leases := p.leases
	p.leases = nil
	if len(leases) == 0 {
		return nil
	}
	if !p.pending {
		var result error
		for _, lease := range slices.Backward(leases) {
			_, err := k.runClipboardJob(nil, func() error { return k.slots.restore(lease.slot, lease) })
			result = errors.Join(result, err)
		}
		return result
	}
	detached := &keyPress{
		leases:         leases,
		releasePending: true,
		pending:        true,
		resumeAt:       p.resumeAt,
		resumeSeq:      p.resumeSeq,
		clipboardJob:   p.clipboardJob,
	}
	for _, step := range p.steps[p.resumeStep:] {
		if step.delay > 0 || step.clipboard == config.ClipboardRestoreAction && detached.leaseIndex(step.clipboardSlot()) >= 0 {
			detached.steps = append(detached.steps, step)
		}
	}
	if detached.clipboardJob != nil {
		detached.clipboardJob.press = detached
	}
	k.inFlight[detached] = k.inFlight[p]
	return nil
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
