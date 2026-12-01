package keyboard

import (
	"errors"
	"slices"

	"github.com/zakuro9715/DvorakZ/internal/keys"
)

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

type sequenceKey struct {
	code     Code
	modifier bool
}

func (k *SimulatedKeyboard) sendSequence(sequence []sequenceKey) (err error) {
	held := make([]Code, 0, len(sequence))
	// Release only references acquired by this sequence, including on partial failure.
	defer func() {
		for _, code := range slices.Backward(held) {
			err = errors.Join(err, k.releaseOutput(code, true))
		}
	}()
	for _, key := range sequence {
		if err := k.acquire(key.code, true); err != nil {
			return err
		}
		held = append(held, key.code)
		if !key.modifier {
			if err := k.releaseOutput(key.code, true); err != nil {
				return err
			}
			held = held[:len(held)-1]
		}
	}
	return nil
}

func isModifier(key keys.Key) bool {
	switch key.ScanCode {
	case keys.LeftCtrl, keys.LeftShift, keys.RightShift, keys.LeftAlt, keys.LeftWin, keys.RightWin:
		return true
	default:
		return false
	}
}
