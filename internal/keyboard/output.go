package keyboard

import "errors"

// ReleaseAll releases synthetic output and clears physical state.
func (k *SimulatedKeyboard) ReleaseAll() error {
	var result error
	clear(k.pressed)
	clear(k.pendingReleases)
	clear(k.held)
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
	if k.held[code] == 1 && emit {
		if err := k.output.Send(Event{code, Press}); err != nil {
			delete(k.held, code)
			return err
		}
		k.emitted[code] = true
	}
	return nil
}

func (k *SimulatedKeyboard) releaseOutput(code Code, emit bool) error {
	if k.held[code] > 1 {
		k.held[code]--
		return nil
	}
	delete(k.held, code)
	if emit {
		if err := k.output.Send(Event{code, Release}); err != nil {
			k.held[code] = 1
			return err
		}
	}
	delete(k.emitted, code)
	return nil
}

func (k *SimulatedKeyboard) sendSequence(trigger Code, sequence []Code) error {
	for _, code := range sequence {
		if err := k.acquire(code, true); err != nil {
			return err
		}
		if err := k.releaseOutput(code, true); err != nil {
			retryErr := k.releaseOutput(code, true)
			if retryErr != nil {
				k.pendingReleases[trigger] = append(k.pendingReleases[trigger], code)
			}
			return errors.Join(err, retryErr)
		}
	}
	return nil
}

func (k *SimulatedKeyboard) acquireDestinations(p *keyPress, emit bool) error {
	p.held = make([]Code, 0, len(p.destinations))
	return k.acquireCodes(p, p.destinations, emit)
}

func (k *SimulatedKeyboard) acquireCodes(p *keyPress, codes []Code, emit bool) error {
	seen := make(map[Code]bool)
	for _, code := range codes {
		if emit && seen[code] {
			if err := k.output.Send(Event{code, Repeat}); err != nil {
				return errors.Join(err, k.rollbackHeld(p, emit))
			}
		}
		if err := k.acquire(code, emit); err != nil {
			return errors.Join(err, k.rollbackHeld(p, emit))
		}
		seen[code] = true
		p.held = append(p.held, code)
	}
	return nil
}

func (k *SimulatedKeyboard) releaseHeld(p *keyPress, emit bool) error {
	for len(p.held) > 0 {
		last := len(p.held) - 1
		if err := k.releaseOutput(p.held[last], emit); err != nil {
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
		if err := k.releaseOutput(p.held[last], emit); err != nil {
			result = errors.Join(result, err)
			k.pendingReleases[p.trigger] = append(k.pendingReleases[p.trigger], p.held[last])
		}
		p.held = p.held[:last]
	}
	return result
}

func (k *SimulatedKeyboard) retryReleases(trigger Code) error {
	pending := k.pendingReleases[trigger]
	failed := pending[:0]
	var result error
	for _, code := range pending {
		if err := k.releaseOutput(code, true); err != nil {
			result = errors.Join(result, err)
			failed = append(failed, code)
		}
	}
	if len(failed) == 0 {
		delete(k.pendingReleases, trigger)
	} else {
		k.pendingReleases[trigger] = failed
	}
	return result
}
