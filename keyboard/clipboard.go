package keyboard

import (
	"errors"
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
	writer    *keyPress // Owner of the last write.
	written   uint32    // Clipboard sequence after the last write.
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
	failed  bool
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
	if s.hasLease(owner) {
		return nil
	}
	return s.foreignContent(owner)
}

func (s *clipboardSlots) hasLease(owner *keyPress) bool {
	return slices.ContainsFunc(s.leases, func(l *clipboardLease) bool { return l.owner == owner })
}

// changed reports whether something else changed the clipboard after the last write.
func (s *clipboardSlots) changed() bool {
	return s.clipboard.Sequence() != s.written
}

// dropReplaced drops failed restores if the clipboard changed since. Changes before the first
// attempt do not count, because the keys of a macro can cause them, such as C-c.
func (s *clipboardSlots) dropReplaced() {
	if s.changed() {
		s.leases = slices.DeleteFunc(s.leases, func(l *clipboardLease) bool { return l.failed })
	}
}

// savesForeign reports whether a save takes the content of another macro's pending restore,
// because the clipboard holds temporary content of that macro.
func (s *clipboardSlots) savesForeign(owner *keyPress, lease *clipboardLease) bool {
	if s.changed() {
		// The owner may save what its own keys copied. Otherwise, a macro that restores later
		// must not replace the content that the other macro was going to restore.
		return lease != nil && !s.hasLease(owner)
	}
	return s.writer != owner
}

func (s *clipboardSlots) save(owner *keyPress, slot string, lease *clipboardLease) error {
	s.dropReplaced()
	content := s.foreignContent(owner)
	if content == nil || !s.savesForeign(owner, lease) {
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
	s.dropReplaced()
	hidden := s.hiddenContent(owner)
	if hidden == nil || sendsKeys {
		if err := s.apply(owner, items, 0); err != nil {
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
func (s *clipboardSlots) restoreLease(lease *clipboardLease, final, sendsKeys bool) error {
	s.dropReplaced()
	if !slices.Contains(s.leases, lease) {
		return nil
	}
	if !final {
		return s.apply(lease.owner, lease.content.items, 0)
	}
	// The last overlapping macro restores, so that earlier ones do not change what it pastes.
	if s.foreignContent(lease.owner) == nil || sendsKeys {
		if err := s.applyLease(lease); err != nil {
			return err
		}
	}
	s.leases = withoutLease(s.leases, lease)
	return nil
}

// applyLease performs the restore of lease. A retry does not replace content that something else
// wrote after the failure, even while the write waits for the clipboard.
func (s *clipboardSlots) applyLease(lease *clipboardLease) error {
	var sequence uint32
	if lease.failed {
		sequence = s.written
	}
	err := s.apply(lease.owner, lease.content.items, sequence)
	if errors.Is(err, ErrClipboardChanged) {
		s.dropReplaced()
		return nil
	}
	lease.failed = err != nil
	return err
}

func (s *clipboardSlots) swap(owner *keyPress, slot string, sendsKeys bool) error {
	s.dropReplaced()
	hidden := s.hiddenContent(owner)
	var current []ClipboardItem
	if hidden != nil {
		current = hidden.items
	} else {
		var err error
		if current, err = s.clipboard.Read(); err != nil {
			return err
		}
	}
	if err := s.put(owner, s.saved[slot], sendsKeys); err != nil {
		if hidden == nil && errors.Is(err, ErrClipboardCleared) {
			err = errors.Join(err, s.apply(owner, current, 0))
		}
		return err
	}
	s.set(owner, slot, &userContent{items: current})
	return nil
}

func (s *clipboardSlots) swapSlots(owner *keyPress, a, b string) {
	first, hasFirst := s.saved[a]
	second, hasSecond := s.saved[b]
	if hasSecond {
		s.set(owner, a, &userContent{items: second})
	} else {
		delete(s.saved, a)
	}
	if hasFirst {
		s.set(owner, b, &userContent{items: first})
	} else {
		delete(s.saved, b)
	}
}

// reset performs the oldest pending restore, which has the user's content, and clears all slots.
func (s *clipboardSlots) reset() error {
	var err error
	for range exitRestoreTries {
		if s.dropReplaced(); len(s.leases) == 0 {
			break
		}
		if err = s.applyLease(s.leases[0]); err == nil {
			break
		}
		// Nothing else is pending anymore, so any change is the user's.
		for _, l := range s.leases {
			l.failed = true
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

// apply writes items if sequence is 0 or still the current sequence.
func (s *clipboardSlots) apply(owner *keyPress, items []ClipboardItem, sequence uint32) error {
	before := s.clipboard.Sequence()
	err := s.clipboard.Write(items, sequence)
	if err != nil && !errors.Is(err, ErrClipboardCleared) {
		// Whatever changed during the attempt was not this write.
		if sequence == 0 {
			s.written = before
		}
		return err
	}
	s.writer = owner
	s.written = s.clipboard.Sequence()
	return err
}

// clipboardError marks failures that must not fall back to typing the trigger key.
type clipboardError struct {
	error
}

func (e clipboardError) Unwrap() error { return e.error }

// clipboardJob is a queued operation. press is nil when no press waits for it.
type clipboardJob struct {
	press   *keyPress
	restore *clipboardRestoreTask
	lease   *clipboardLease // Returned when the job succeeds.
	run     func() error
	err     error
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
		p.leases = withoutLease(p.leases, lease)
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
	job := &clipboardJob{run: operation}
	k.clipboardWaiting = append(k.clipboardWaiting, job)
	k.startClipboardJob()
	return job, nil
}

// startClipboardJob queues the next waiting job unless one is active. Queuing one at a time lets
// a press send its keys before the job of another press changes the clipboard.
func (k *SimulatedKeyboard) startClipboardJob() {
	if k.clipboardActive != nil || len(k.clipboardWaiting) == 0 {
		return
	}
	k.clipboardActive = k.clipboardWaiting[0]
	k.clipboardWaiting = k.clipboardWaiting[1:]
	k.queueClipboardJob(k.clipboardActive)
}

func (k *SimulatedKeyboard) queueClipboardJob(job *clipboardJob) {
	k.clipboardQueue(func() {
		err := job.run()
		k.mu.Lock()
		defer k.mu.Unlock()
		job.err = err
		k.clipboardDone = append(k.clipboardDone, job)
	})
}

// resetClipboard replaces the waiting jobs with the final restore. It does not wait for the
// active job to complete, because Tick may not be called anymore.
func (k *SimulatedKeyboard) resetClipboard() error {
	if k.slots.clipboard == nil {
		return nil
	}
	if k.clipboardQueue == nil {
		return k.slots.reset()
	}
	k.clipboardWaiting = nil
	k.queueClipboardJob(&clipboardJob{run: k.slots.reset})
	return nil
}

// clipboardOperation returns the operation of step index and the lease that its success returns.
func (k *SimulatedKeyboard) clipboardOperation(p *keyPress, index int) (func() error, *clipboardLease) {
	step := p.steps[index]
	rest := p.steps[index+1:]
	sendsKeys := hasKeyOutput(rest)
	slot := step.clipboardSlot()
	lease := leaseForSlot(p.leases, slot)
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
		final := !restoresNext(rest, slot)
		operation := func() error { return k.slots.restoreLease(lease, final, sendsKeys) }
		if final {
			return operation, lease
		}
		return operation, nil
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

type clipboardRestoreStep struct {
	delay time.Duration
	lease *clipboardLease
}

// clipboardRestoreTask keeps the timing of restores after their press ends.
type clipboardRestoreTask struct {
	steps    []clipboardRestoreStep
	leases   []*clipboardLease
	deadline time.Time
	seq      uint64
}

func (k *SimulatedKeyboard) finishRestores(p *keyPress) {
	if len(p.leases) == 0 {
		return
	}
	task := &clipboardRestoreTask{leases: p.leases}
	p.leases = nil
	if k.restores == nil {
		k.restores = make(map[*clipboardRestoreTask]bool)
	}
	if p.pending {
		for _, step := range p.steps[p.resumeStep:] {
			if step.delay > 0 {
				task.steps = append(task.steps, clipboardRestoreStep{delay: step.delay})
			} else if step.clipboard == config.ClipboardRestoreAction {
				if lease := leaseForSlot(task.leases, step.clipboardSlot()); lease != nil {
					task.steps = append(task.steps, clipboardRestoreStep{lease: lease})
				}
			}
		}
		task.deadline, task.seq = p.resumeAt, p.resumeSeq
		k.restores[task] = true
		return
	}
	k.retryRestores(task, 0)
}

func (k *SimulatedKeyboard) scheduleRestore(task *clipboardRestoreTask, at time.Time) {
	k.nextSeq++
	task.deadline, task.seq = at, k.nextSeq
	k.restores[task] = true
}

func (k *SimulatedKeyboard) retryRestores(task *clipboardRestoreTask, delay time.Duration) {
	task.steps = task.steps[:0]
	for _, lease := range slices.Backward(task.leases) {
		task.steps = append(task.steps, clipboardRestoreStep{lease: lease})
	}
	k.scheduleRestore(task, k.now.Add(delay))
}

func (k *SimulatedKeyboard) resumeRestore(task *clipboardRestoreTask, now time.Time) error {
	for len(task.steps) > 0 {
		step := task.steps[0]
		task.steps = task.steps[1:]
		if step.delay > 0 {
			k.scheduleRestore(task, now.Add(step.delay))
			return nil
		}
		final := !slices.ContainsFunc(task.steps, func(next clipboardRestoreStep) bool {
			return next.lease == step.lease
		})
		job, err := k.runClipboardJob(func() error {
			return k.slots.restoreLease(step.lease, final, false)
		})
		if err != nil {
			k.retryRestores(task, restoreRetryDelay)
			return err
		}
		var restored *clipboardLease
		if final {
			restored = step.lease
		}
		if job != nil {
			job.restore, job.lease = task, restored
			k.restores[task] = false
			return nil
		}
		task.leases = withoutLease(task.leases, restored)
	}
	delete(k.restores, task)
	return nil
}

func withoutLease(leases []*clipboardLease, lease *clipboardLease) []*clipboardLease {
	return slices.DeleteFunc(leases, func(l *clipboardLease) bool { return l == lease })
}

// leaseForSlot returns the lease that restores slot, or nil.
func leaseForSlot(leases []*clipboardLease, slot string) *clipboardLease {
	index := slices.IndexFunc(leases, func(l *clipboardLease) bool { return l.slot == slot })
	if index < 0 {
		return nil
	}
	return leases[index]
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
