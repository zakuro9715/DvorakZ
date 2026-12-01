//go:build amd64 || arm64

package linux

import (
	"github.com/zakuro9715/DvorakZ/internal/config"
	"github.com/zakuro9715/DvorakZ/internal/keyboard"
	"github.com/zakuro9715/DvorakZ/internal/keys"
)

type remapper struct {
	keyboard *keyboard.SimulatedKeyboard
	write    func(uint16, int32) error
}

func newRemapper(cfg config.Config, write func(uint16, int32) error) *remapper {
	r := &remapper{write: write}
	r.keyboard = keyboard.NewSimulatedKeyboard(cfg, r, keyboard.Forward)
	return r
}

func (r *remapper) Resolve(key keys.Key) (keyboard.Code, bool) {
	code, ok := keyToCode[key]
	return keyboard.Code{Native: int(code)}, ok
}

func (r *remapper) Send(event keyboard.Event) error {
	value := int32(1)
	switch event.Kind {
	case keyboard.Press:
	case keyboard.Release:
		value = 0
	case keyboard.Repeat:
		value = 2
	default:
		return nil
	}
	return r.write(uint16(event.Code.Native), value)
}

func (r *remapper) handle(code uint16, value int32) error {
	if code == 0 || code > keyMax {
		return nil
	}
	var kind keyboard.EventKind
	switch value {
	case 0:
		kind = keyboard.Release
	case 1:
		kind = keyboard.Press
	case 2:
		kind = keyboard.Repeat
	default:
		return nil
	}
	_, err := r.keyboard.Handle(keyboard.InputEvent{InputKey: inputKey(code), Kind: kind})
	return err
}

func inputKey(code uint16) keyboard.InputKey {
	return keyboard.InputKey{Code: keyboard.Code{Native: int(code)}, Key: codeToKey[code]}
}

func (r *remapper) sync(bits keyBits) error {
	var inputs []keyboard.InputKey
	for code := uint16(1); code <= keyMax; code++ {
		if bits.has(code) {
			inputs = append(inputs, inputKey(code))
		}
	}
	return r.keyboard.SyncPressed(inputs)
}
