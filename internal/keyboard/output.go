package keyboard

import "errors"

// ReleaseAll releases synthetic output and clears physical state.
func (k *SimulatedKeyboard) ReleaseAll() error {
	var result error
	clear(k.pressed)
	clear(k.held)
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

func (k *SimulatedKeyboard) sendSequence(sequence []Code) error {
	for _, code := range sequence {
		if err := k.acquire(code, true); err != nil {
			return err
		}
		if err := k.releaseOutput(code, true); err != nil {
			return errors.Join(err, k.releaseOutput(code, true))
		}
	}
	return nil
}
