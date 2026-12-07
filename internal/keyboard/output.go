package keyboard

import (
	"errors"
	"slices"

	"github.com/zakuro9715/DvorakZ/internal/keys"
)

type suppressedKey struct {
	code           Code
	prevDeferred   bool
	prevConsumed   bool
	restoreEmitted bool
}

// ReleaseAll releases synthetic output and clears physical state.
func (k *SimulatedKeyboard) ReleaseAll() error {
	var result error
	clear(k.pressed)
	clear(k.pendingReleases)
	clear(k.held)
	clear(k.deferred)
	clear(k.consumed)
	k.deferredOrder = k.deferredOrder[:0]
	clear(k.suppressed)
	clear(k.overrideHeld)
	k.mu.Lock()
	clear(k.toggledLayers)
	k.toggledLayers = k.toggledLayers[:0]
	k.mu.Unlock()
	for code := range k.emitted {
		if err := k.output.Send(Event{code, Release}); err != nil {
			result = errors.Join(result, err)
			continue
		}
		delete(k.emitted, code)
	}
	return result
}

func (k *SimulatedKeyboard) acquire(code Code, emit bool) error {
	k.held[code]++
	if k.held[code] != 1 || !emit || k.deferred[code] {
		return nil
	}
	if k.suppressed[code] > 0 {
		k.markDeferred(code)
		return nil
	}
	if err := k.output.Send(Event{code, Press}); err != nil {
		delete(k.held, code)
		return err
	}
	k.emitted[code] = true
	return nil
}

func (k *SimulatedKeyboard) releaseOutput(code Code, emit bool) error {
	if k.held[code] > 1 {
		k.held[code]--
		return nil
	}
	delete(k.held, code)
	if k.deferred[code] {
		if k.overrideHeld[code] == 0 || k.emitted[code] {
			k.clearDeferred(code)
		}
	} else if emit && (k.suppressed[code] == 0 || k.emitted[code]) && k.overrideHeld[code] == 0 {
		if err := k.output.Send(Event{code, Release}); err != nil {
			k.held[code] = 1
			return err
		}
	}
	if k.overrideHeld[code] == 0 {
		delete(k.emitted, code)
	}
	return nil
}

func (k *SimulatedKeyboard) acquireKey(code Code, emit, allowOverride bool) (heldKey, error) {
	if allowOverride && emit && k.suppressed[code] > 0 {
		if !k.emitted[code] {
			if err := k.output.Send(Event{code, Press}); err != nil {
				return heldKey{}, err
			}
			k.emitted[code] = true
		}
		k.overrideHeld[code]++
		return heldKey{code: code, override: true}, nil
	}
	if err := k.acquire(code, emit); err != nil {
		return heldKey{}, err
	}
	return heldKey{code: code}, nil
}

func (k *SimulatedKeyboard) releaseKey(h heldKey, emit bool) error {
	if !h.override {
		return k.releaseOutput(h.code, emit)
	}
	if k.overrideHeld[h.code] > 1 {
		k.overrideHeld[h.code]--
		return nil
	}
	delete(k.overrideHeld, h.code)
	if k.held[h.code] > 0 && !k.deferred[h.code] {
		return nil
	}
	if emit && k.emitted[h.code] {
		if err := k.output.Send(Event{h.code, Release}); err != nil {
			k.overrideHeld[h.code] = 1
			return err
		}
	}
	delete(k.emitted, h.code)
	if k.held[h.code] == 0 {
		k.clearDeferred(h.code)
	}
	return nil
}

func (k *SimulatedKeyboard) markDeferred(code Code) {
	if !k.deferred[code] {
		k.deferred[code] = true
		k.deferredOrder = append(k.deferredOrder, code)
	}
}

func (k *SimulatedKeyboard) clearDeferred(code Code) {
	delete(k.deferred, code)
	delete(k.consumed, code)
	k.deferredOrder = slices.DeleteFunc(k.deferredOrder, func(c Code) bool {
		return c == code
	})
}

func (k *SimulatedKeyboard) hasOutputOwner(code Code) bool {
	return k.held[code] > 0 || k.overrideHeld[code] > 0
}

func (k *SimulatedKeyboard) flushDeferred(exclude []Code, includeSuppressed bool) error {
	_, err := k.flushDeferredWhere(func(code Code) bool {
		return (includeSuppressed || k.suppressed[code] == 0) && !slices.Contains(exclude, code)
	})
	return err
}

func (k *SimulatedKeyboard) restoreImmediateModifiers() (bool, error) {
	return k.flushDeferredWhere(func(code Code) bool {
		p := k.pressed[code]
		if k.suppressed[code] != 0 {
			return false
		}
		if p != nil && !p.released && p.immediateModifier {
			return true
		}
		if keys.ModifierForKey(code.Key) == 0 {
			return false
		}
		for _, owner := range k.pressed {
			if !owner.released && owner.mapped && len(owner.held) > 1 && slices.ContainsFunc(owner.held, func(key heldKey) bool { return key.code == code }) {
				return true
			}
		}
		return false
	})
}

func (k *SimulatedKeyboard) flushDeferredWhere(eligible func(Code) bool) (bool, error) {
	if len(k.deferredOrder) == 0 {
		return false, nil
	}
	remaining := k.deferredOrder[:0]
	var attempted bool
	var result error
	for _, code := range k.deferredOrder {
		if result != nil || !k.deferred[code] || !k.hasOutputOwner(code) || !eligible(code) {
			if k.deferred[code] && k.hasOutputOwner(code) {
				remaining = append(remaining, code)
			}
			continue
		}
		if !k.emitted[code] {
			attempted = true
			if err := k.output.Send(Event{code, Press}); err != nil {
				result = err
				remaining = append(remaining, code)
				continue
			}
		}
		k.emitted[code] = true
		delete(k.deferred, code)
		delete(k.consumed, code)
	}
	k.deferredOrder = remaining
	return attempted, result
}

func (k *SimulatedKeyboard) suppressModifiers(p *keyPress) error {
	for _, code := range p.suppress {
		entry := suppressedKey{
			code:           code,
			prevDeferred:   k.deferred[code],
			prevConsumed:   k.consumed[code],
			restoreEmitted: k.emitted[code],
		}
		if entry.restoreEmitted || (k.suppressed[code] == 0 && !k.deferred[code] && k.held[code] > 0 && k.overrideHeld[code] == 0) {
			if err := k.output.Send(Event{code, Release}); err != nil {
				return errors.Join(err, k.rollbackSuppressed(p))
			}
			delete(k.emitted, code)
			k.markDeferred(code)
		}
		k.consumed[code] = true
		k.suppressed[code]++
		p.suppressed = append(p.suppressed, entry)
	}
	return nil
}

func (k *SimulatedKeyboard) releaseSuppressed(p *keyPress) {
	for len(p.suppressed) > 0 {
		last := len(p.suppressed) - 1
		code := p.suppressed[last].code
		p.suppressed = p.suppressed[:last]
		if k.suppressed[code] > 1 {
			k.suppressed[code]--
			continue
		}
		delete(k.suppressed, code)
	}
}

func (k *SimulatedKeyboard) rollbackSuppressed(p *keyPress) error {
	var result error
	for len(p.suppressed) > 0 {
		last := len(p.suppressed) - 1
		entry := p.suppressed[last]
		p.suppressed = p.suppressed[:last]
		if entry.restoreEmitted {
			k.suppressed[entry.code]--
			if k.suppressed[entry.code] == 0 {
				delete(k.suppressed, entry.code)
			}
			if err := k.output.Send(Event{entry.code, Press}); err != nil {
				result = errors.Join(result, err)
				continue
			}
			k.emitted[entry.code] = true
			k.consumed[entry.code] = entry.prevConsumed
			if !entry.prevDeferred {
				k.clearDeferred(entry.code)
			}
			continue
		}
		if k.suppressed[entry.code] > 1 {
			k.suppressed[entry.code]--
			continue
		}
		delete(k.suppressed, entry.code)
		if !entry.prevDeferred {
			if k.held[entry.code] > 0 && k.overrideHeld[entry.code] == 0 {
				if err := k.output.Send(Event{entry.code, Press}); err != nil {
					result = errors.Join(result, err)
					continue
				}
				k.emitted[entry.code] = true
			}
			k.clearDeferred(entry.code)
		} else if k.deferred[entry.code] {
			k.consumed[entry.code] = entry.prevConsumed
		}
	}
	return result
}

func (k *SimulatedKeyboard) sendSequence(trigger Code, sequence []Code) error {
	for _, code := range sequence {
		hk, err := k.acquireKey(code, true, true)
		if err != nil {
			return err
		}
		if err := k.releaseKey(hk, true); err != nil {
			retryErr := k.releaseKey(hk, true)
			if retryErr != nil {
				k.pendingReleases[trigger] = append(k.pendingReleases[trigger], hk)
			}
			return errors.Join(err, retryErr)
		}
	}
	return nil
}

func (k *SimulatedKeyboard) acquireDestinations(p *keyPress, emit, allowOverride bool) error {
	p.held = make([]heldKey, 0, len(p.destinations))
	return k.acquireCodes(p, p.destinations, emit, allowOverride)
}

func (k *SimulatedKeyboard) acquireCodes(p *keyPress, codes []Code, emit, allowOverride bool) error {
	seen := make(map[Code]bool)
	for _, code := range codes {
		if emit && seen[code] {
			if err := k.output.Send(Event{code, Repeat}); err != nil {
				return errors.Join(err, k.rollbackHeld(p, emit))
			}
		}
		hk, err := k.acquireKey(code, emit, allowOverride)
		if err != nil {
			return errors.Join(err, k.rollbackHeld(p, emit))
		}
		seen[code] = true
		p.held = append(p.held, hk)
	}
	return nil
}

func (k *SimulatedKeyboard) releaseHeld(p *keyPress, emit bool) error {
	for len(p.held) > 0 {
		last := len(p.held) - 1
		if err := k.releaseKey(p.held[last], emit); err != nil {
			p.releaseFailed = true
			return err
		}
		p.held = p.held[:last]
	}
	return nil
}

func (k *SimulatedKeyboard) rollbackHeld(p *keyPress, emit bool) error {
	if p.forwardStarted {
		return k.releaseHeld(p, emit)
	}
	var result error
	for len(p.held) > 0 {
		last := len(p.held) - 1
		if err := k.releaseKey(p.held[last], emit); err != nil {
			result = errors.Join(result, err)
			k.pendingReleases[p.trigger] = append(k.pendingReleases[p.trigger], p.held[last])
		}
		p.held = p.held[:last]
	}
	return result
}

func (k *SimulatedKeyboard) retryPendingModifierReleases() (bool, error) {
	var attempted bool
	var result error
	for trigger, pending := range k.pendingReleases {
		if blocksInput(pending) {
			attempted = true
			result = errors.Join(result, k.retryReleases(trigger))
		}
	}
	return attempted, result
}

func blocksInput(pending []heldKey) bool {
	return slices.ContainsFunc(pending, func(key heldKey) bool { return keys.ModifierForKey(key.code.Key) != 0 })
}

func (k *SimulatedKeyboard) retryReleases(trigger Code) error {
	pending := k.pendingReleases[trigger]
	failed := pending[:0]
	var result error
	for _, hk := range pending {
		if err := k.releaseKey(hk, true); err != nil {
			result = errors.Join(result, err)
			failed = append(failed, hk)
		}
	}
	if len(failed) == 0 {
		delete(k.pendingReleases, trigger)
	} else {
		k.pendingReleases[trigger] = failed
	}
	return result
}

func (k *SimulatedKeyboard) repeatHeld(key heldKey, destinationChord bool) error {
	if (key.override || destinationChord) && !k.emitted[key.code] && keys.ModifierForKey(key.code.Key) != 0 {
		if err := k.output.Send(Event{key.code, Press}); err != nil {
			return err
		}
		k.emitted[key.code] = true
		if !key.override {
			k.clearDeferred(key.code)
		}
		return nil
	}
	if !k.emitted[key.code] && (key.override || k.suppressed[key.code] > 0) {
		return nil
	}
	if !key.override && k.deferred[key.code] {
		return nil
	}
	return k.output.Send(Event{key.code, Repeat})
}
