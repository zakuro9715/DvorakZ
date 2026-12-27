package keyboard

import (
	"errors"
	"slices"

	"github.com/zakuro9715/DvorakZ/keys"
)

// outputState tracks OS-visible key state and temporary modifier suppression.
// Invariant for every key k:
//
//	isOSPressed(k) == (isPhysicalMod(k) || syntheticHeld[k] > 0) && suppressed[k] == 0
type outputState struct {
	sink          Output
	physicalMods  keys.Modifiers
	syntheticHeld map[keys.Key]int
	suppressed    map[keys.Key]int
	emitted       map[keys.Key]bool
}

func newOutputState(sink Output) outputState {
	return outputState{
		sink:          sink,
		syntheticHeld: make(map[keys.Key]int),
		suppressed:    make(map[keys.Key]int),
		emitted:       make(map[keys.Key]bool),
	}
}

func (o *outputState) isPhysicalMod(key keys.Key) bool {
	mod, ok := keys.ModifierOf(key)
	return ok && o.physicalMods.Contains(mod)
}

func (o *outputState) isLogicallyHeld(key keys.Key) bool {
	return o.isPhysicalMod(key) || o.syntheticHeld[key] > 0
}

func (o *outputState) isOSPressed(key keys.Key) bool {
	return o.isLogicallyHeld(key) && o.suppressed[key] == 0
}

func (o *outputState) activeModifiers() keys.Modifiers {
	mods := o.physicalMods
	for key, count := range o.syntheticHeld {
		if count > 0 {
			if mod, ok := keys.ModifierOf(key); ok {
				mods |= mod
			}
		}
	}
	return mods
}

func (o *outputState) passThroughPress(key keys.Key) Disposition {
	if mod, ok := keys.ModifierOf(key); ok {
		o.physicalMods |= mod
		if o.suppressed[key] > 0 {
			return Consume
		}
	}
	return PassThrough
}

func (o *outputState) passThroughRepeat(key keys.Key) Disposition {
	if o.suppressed[key] > 0 {
		return Consume
	}
	return PassThrough
}

func (o *outputState) passThroughRelease(key keys.Key) Disposition {
	mod, ok := keys.ModifierOf(key)
	if !ok {
		return PassThrough
	}
	wasOSPressed := o.isOSPressed(key)
	o.physicalMods &^= mod
	nowOSPressed := o.isOSPressed(key)
	if wasOSPressed && !nowOSPressed {
		delete(o.emitted, key)
		return PassThrough
	}
	if wasOSPressed && nowOSPressed {
		// Physical release was consumed while synthetic holds keep the key down;
		// track it so ReleaseAll can release it later.
		o.emitted[key] = true
	}
	return Consume
}

func (o *outputState) suppressModifiers(mods keys.Modifiers) ([]keys.Key, error) {
	if mods == 0 {
		return nil, nil
	}
	modKeys := mods.Keys()
	suppressed := make([]keys.Key, 0, len(modKeys))
	for _, key := range modKeys {
		if o.isOSPressed(key) {
			if err := o.sink.Send(Event{Key: key, Kind: Release}); err != nil {
				return suppressed, err
			}
			delete(o.emitted, key)
		}
		o.suppressed[key]++
		suppressed = append(suppressed, key)
	}
	return suppressed, nil
}

func (o *outputState) unsuppressModifiers(list []keys.Key) error {
	var result error
	for _, key := range slices.Backward(list) {
		if o.suppressed[key] > 1 {
			o.suppressed[key]--
			continue
		}
		delete(o.suppressed, key)
		if o.isLogicallyHeld(key) {
			if err := o.sink.Send(Event{Key: key, Kind: Press}); err != nil {
				result = errors.Join(result, err)
				continue
			}
			o.emitted[key] = true
		}
	}
	return result
}

func (o *outputState) acquireOutput(key keys.Key) error {
	// Each wheel press is a separate scroll, even while the key is already held.
	if o.suppressed[key] == 0 && (!o.isOSPressed(key) || keys.IsWheel(key)) {
		if err := o.sink.Send(Event{Key: key, Kind: Press}); err != nil {
			return err
		}
		o.emitted[key] = true
	}
	o.syntheticHeld[key]++
	return nil
}

func (o *outputState) releaseOutput(key keys.Key) error {
	wasOSPressed := o.isOSPressed(key)
	if o.syntheticHeld[key] > 1 {
		o.syntheticHeld[key]--
	} else {
		delete(o.syntheticHeld, key)
	}
	if wasOSPressed && !o.isOSPressed(key) {
		if err := o.sink.Send(Event{Key: key, Kind: Release}); err != nil {
			// Keep emitted[key] set so ReleaseAll can retry releasing it later.
			return err
		}
		delete(o.emitted, key)
	}
	return nil
}

func (o *outputState) acquireKeys(target []keys.Key) ([]keys.Key, error) {
	held := make([]keys.Key, 0, len(target))
	for i, key := range target {
		// acquireOutput already sends every wheel press.
		if slices.Contains(target[:i], key) && o.suppressed[key] == 0 && !keys.IsWheel(key) {
			if err := o.sink.Send(Event{Key: key, Kind: Press}); err != nil {
				return held, err
			}
		}
		if err := o.acquireOutput(key); err != nil {
			return held, err
		}
		held = append(held, key)
	}
	return held, nil
}

func (o *outputState) releaseKeys(held []keys.Key) error {
	var result error
	for _, key := range slices.Backward(held) {
		if err := o.releaseOutput(key); err != nil {
			result = errors.Join(result, err)
		}
	}
	return result
}

func (o *outputState) repeatKeys(target []keys.Key) error {
	for _, key := range target {
		if o.suppressed[key] > 0 || (keys.IsMouse(key) && !keys.IsWheel(key)) {
			continue
		}
		if err := o.sink.Send(Event{Key: key, Kind: Press}); err != nil {
			return err
		}
	}
	return nil
}

func (o *outputState) tapChord(chord keys.Chord) error {
	modKeys := chord.Modifiers.Keys()
	pressed := make([]keys.Key, 0, len(modKeys))
	for _, modKey := range modKeys {
		if err := o.pressTapKey(modKey); err != nil {
			return errors.Join(err, o.releaseTapKeys(pressed))
		}
		pressed = append(pressed, modKey)
	}
	tapErr := o.tapKey(chord.Key)
	return errors.Join(tapErr, o.releaseTapKeys(pressed))
}

func (o *outputState) sendText(text string) error {
	return o.sink.Send(Event{Text: text})
}

func (o *outputState) tapKey(key keys.Key) error {
	if err := o.pressTapKey(key); err != nil {
		return err
	}
	return o.releaseTapKey(key)
}

func (o *outputState) pressTapKey(key keys.Key) error {
	if o.suppressed[key] > 0 {
		if err := o.sink.Send(Event{Key: key, Kind: Press}); err != nil {
			return err
		}
		o.emitted[key] = true
		return nil
	}
	return o.acquireOutput(key)
}

func (o *outputState) releaseTapKey(key keys.Key) error {
	if o.suppressed[key] > 0 {
		if err := o.sink.Send(Event{Key: key, Kind: Release}); err != nil {
			return err
		}
		delete(o.emitted, key)
		return nil
	}
	return o.releaseOutput(key)
}

func (o *outputState) releaseTapKeys(list []keys.Key) error {
	var result error
	for _, key := range slices.Backward(list) {
		result = errors.Join(result, o.releaseTapKey(key))
	}
	return result
}

func (o *outputState) releaseAll() error {
	o.physicalMods = 0
	clear(o.syntheticHeld)
	clear(o.suppressed)
	var result error
	for key := range o.emitted {
		if err := o.sink.Send(Event{Key: key, Kind: Release}); err != nil {
			result = errors.Join(result, err)
			continue
		}
		delete(o.emitted, key)
	}
	return result
}
