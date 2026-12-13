package keys

import (
	"errors"
	"fmt"
	"math/bits"
	"strings"
)

// Modifiers is a bitmask of physical modifier keys.
type Modifiers uint8

// Modifiers bit values correspond 1:1 with physical modifier keys.
const (
	ModLeftCtrl Modifiers = 1 << iota
	ModRightCtrl
	ModLeftShift
	ModRightShift
	ModLeftAlt
	ModRightAlt
	ModLeftWin
	ModRightWin
)

// Chord represents a key combined with zero or more modifier keys.
type Chord struct {
	Modifiers Modifiers
	Key       Key
}

// NewChord constructs a Chord from a main key and optional modifiers.
func NewChord(key Key, modifiers ...Modifiers) Chord {
	var combined Modifiers
	for _, mod := range modifiers {
		combined |= mod
	}
	return Chord{Modifiers: combined, Key: key}
}

var (
	// ErrInvalidChord reports an unrecognized key or malformed modifier chord.
	ErrInvalidChord = errors.New("invalid chord")
	// ErrDuplicateModifier reports a modifier specified more than once in a chord.
	ErrDuplicateModifier = errors.New("duplicate modifier")
	// ErrSelfModifyingChord reports a chord whose main key is already listed in its modifiers.
	ErrSelfModifyingChord = errors.New("self-modifying chord")
)

var modifierEntries = [...]struct {
	bit Modifiers
	key Key
}{
	{ModLeftCtrl, Key{ScanCode: LeftCtrl}},
	{ModRightCtrl, Key{ScanCode: RightCtrl, Extended: true}},
	{ModLeftShift, Key{ScanCode: LeftShift}},
	{ModRightShift, Key{ScanCode: RightShift}},
	{ModLeftAlt, Key{ScanCode: LeftAlt}},
	{ModRightAlt, Key{ScanCode: RightAlt, Extended: true}},
	{ModLeftWin, Key{ScanCode: LeftWin, Extended: true}},
	{ModRightWin, Key{ScanCode: RightWin, Extended: true}},
}

var modifierKeysMap = map[Key]Modifiers{
	{ScanCode: LeftCtrl}:                  ModLeftCtrl,
	{ScanCode: RightCtrl, Extended: true}: ModRightCtrl,
	{ScanCode: LeftShift}:                 ModLeftShift,
	{ScanCode: RightShift}:                ModRightShift,
	{ScanCode: LeftAlt}:                   ModLeftAlt,
	{ScanCode: RightAlt, Extended: true}:  ModRightAlt,
	{ScanCode: LeftWin, Extended: true}:   ModLeftWin,
	{ScanCode: RightWin, Extended: true}:  ModRightWin,
}

var shortModifierAliases = map[string]Modifiers{
	"c":  ModLeftCtrl,
	"lc": ModLeftCtrl,
	"rc": ModRightCtrl,
	"s":  ModLeftShift,
	"ls": ModLeftShift,
	"rs": ModRightShift,
	"m":  ModLeftAlt,
	"lm": ModLeftAlt,
	"rm": ModRightAlt,
	"w":  ModLeftWin,
	"lw": ModLeftWin,
	"rw": ModRightWin,
}

func lookupModifier(name string) (Modifiers, bool) {
	lower := strings.ToLower(name)
	if mod, ok := shortModifierAliases[lower]; ok {
		return mod, true
	}
	if key, ok := Lookup(lower); ok {
		return ModifierOf(key)
	}
	return 0, false
}

// ModifierOf returns the modifier bit corresponding to key, if key is a modifier.
func ModifierOf(key Key) (Modifiers, bool) {
	mod, ok := modifierKeysMap[key]
	return mod, ok
}

// ModifierKey returns the physical key corresponding to a single modifier bit.
func ModifierKey(mod Modifiers) (Key, bool) {
	for _, entry := range modifierEntries {
		if entry.bit == mod {
			return entry.key, true
		}
	}
	return Key{}, false
}

// Contains reports whether m includes every modifier bit set in other.
func (m Modifiers) Contains(other Modifiers) bool {
	return m&other == other
}

// Count returns the number of modifier bits set in m.
func (m Modifiers) Count() int {
	return bits.OnesCount8(uint8(m))
}

// Keys returns the physical modifier keys set in m in deterministic bit order.
func (m Modifiers) Keys() []Key {
	if m == 0 {
		return nil
	}
	result := make([]Key, 0, m.Count())
	for _, entry := range modifierEntries {
		if m&entry.bit != 0 {
			result = append(result, entry.key)
		}
	}
	return result
}

// ParseChord parses a key name with optional modifier prefixes separated by '-' or '+'.
func ParseChord(name string) (Chord, error) {
	if key, ok := Lookup(name); ok {
		return NewChord(key), nil
	}
	var mods Modifiers
	rest := name
	for {
		sep := strings.IndexAny(rest, "-+")
		if sep <= 0 || sep == len(rest)-1 {
			return Chord{}, fmt.Errorf("%w: %q", ErrInvalidChord, name)
		}
		bit, ok := lookupModifier(rest[:sep])
		if !ok {
			return Chord{}, fmt.Errorf("%w: unknown modifier %q in %q", ErrInvalidChord, rest[:sep], name)
		}
		if mods.Contains(bit) {
			return Chord{}, fmt.Errorf("%w: %q in %q", ErrDuplicateModifier, rest[:sep], name)
		}
		mods |= bit
		rest = rest[sep+1:]
		if key, ok := Lookup(rest); ok {
			if keyMod, isMod := ModifierOf(key); isMod && mods.Contains(keyMod) {
				return Chord{}, fmt.Errorf("%w: %q", ErrSelfModifyingChord, name)
			}
			return NewChord(key, mods), nil
		}
	}
}
