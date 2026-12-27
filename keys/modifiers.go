package keys

import (
	"errors"
	"fmt"
	"math/bits"
	"strings"
	"unicode/utf8"
)

// Modifiers is a bitmask of physical and side-agnostic modifier keys.
type Modifiers uint16

// Physical modifier bit values correspond 1:1 with physical modifier keys.
const (
	ModLeftCtrl Modifiers = 1 << iota
	ModRightCtrl
	ModLeftShift
	ModRightShift
	ModLeftAlt
	ModRightAlt
	ModLeftWin
	ModRightWin

	// ModCtrl, ModShift, ModAlt, and ModWin match either the left or right physical key.
	ModCtrl
	ModShift
	ModAlt
	ModWin

	physicalModifiersMask = ModLeftCtrl | ModRightCtrl |
		ModLeftShift | ModRightShift |
		ModLeftAlt | ModRightAlt |
		ModLeftWin | ModRightWin
)

type modifierFamily struct {
	any   Modifiers
	left  Modifiers
	right Modifiers
}

var modifierFamilies = [...]modifierFamily{
	{any: ModCtrl, left: ModLeftCtrl, right: ModRightCtrl},
	{any: ModShift, left: ModLeftShift, right: ModRightShift},
	{any: ModAlt, left: ModLeftAlt, right: ModRightAlt},
	{any: ModWin, left: ModLeftWin, right: ModRightWin},
}

// Chord represents a key combined with zero or more modifier keys.
type Chord struct {
	Modifiers Modifiers
	Key       Key
}

func newChord(key Key, modifiers ...Modifiers) Chord {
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
	"c":  ModCtrl,
	"lc": ModLeftCtrl,
	"rc": ModRightCtrl,
	"s":  ModShift,
	"ls": ModLeftShift,
	"rs": ModRightShift,
	"m":  ModAlt,
	"lm": ModLeftAlt,
	"rm": ModRightAlt,
	"w":  ModWin,
	"lw": ModLeftWin,
	"rw": ModRightWin,
}

var symbolModifierAliases = map[rune]Modifiers{
	'⌃': ModCtrl,
	'⇧': ModShift,
	'⌥': ModAlt,
	'⌘': ModWin,
	'⊞': ModWin,
	'❖': ModWin,
}

func lookupModifierKeyName(lower string) (Modifiers, bool) {
	key, ok := Lookup(lower)
	if !ok {
		return 0, false
	}
	mod, ok := ModifierOf(key)
	if !ok {
		return 0, false
	}
	if !strings.HasPrefix(lower, "l") && !strings.HasPrefix(lower, "r") {
		for _, f := range modifierFamilies {
			if mod == f.left {
				return f.any, true
			}
		}
	}
	return mod, true
}

func lookupModifier(name string) (Modifiers, bool) {
	lower := strings.ToLower(name)
	if mod, ok := shortModifierAliases[lower]; ok {
		return mod, true
	}
	return lookupModifierKeyName(lower)
}

func modifierOf(key Key) (Modifiers, bool) {
	mod, ok := modifierKeysMap[key]
	return mod, ok
}

func modifierKey(mod Modifiers) (Key, bool) {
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
	return bits.OnesCount16(uint16(m))
}

// SpecificCount returns the number of side-specific physical modifier bits set in m.
func (m Modifiers) SpecificCount() int {
	return bits.OnesCount16(uint16(m & physicalModifiersMask))
}

// Match reports whether active physical modifiers m satisfy req, returning the
// physical modifier bits consumed by the match.
func (m Modifiers) Match(req Modifiers) (Modifiers, bool) {
	physical := req & physicalModifiersMask
	if m&physical != physical {
		return 0, false
	}
	consumed := physical
	for _, f := range modifierFamilies {
		if req&f.any == 0 {
			continue
		}
		matched := m & (f.left | f.right)
		if matched == 0 {
			return 0, false
		}
		consumed |= matched
	}
	return consumed, true
}

// Physical resolves side-agnostic modifier bits in m to their corresponding left physical modifier bits.
func (m Modifiers) Physical() Modifiers {
	physical := m & physicalModifiersMask
	for _, f := range modifierFamilies {
		if m&f.any != 0 {
			physical |= f.left
		}
	}
	return physical
}

// Keys returns the physical modifier keys set in m in deterministic bit order.
// Side-agnostic modifier bits resolve to the corresponding left physical key.
func (m Modifiers) Keys() []Key {
	if m == 0 {
		return nil
	}
	physical := m.Physical()
	result := make([]Key, 0, physical.Count())
	for _, entry := range modifierEntries {
		if physical&entry.bit != 0 {
			result = append(result, entry.key)
		}
	}
	return result
}

func conflictsModifier(existing, incoming Modifiers) bool {
	if existing&incoming != 0 {
		return true
	}
	for _, f := range modifierFamilies {
		pair := f.left | f.right
		if (incoming == f.any && existing&pair != 0) || (incoming&pair != 0 && existing&f.any != 0) {
			return true
		}
	}
	return false
}

// Covers reports whether m covers physical modifier bit physical, matching either exact physical bits or their side-agnostic family.
func (m Modifiers) Covers(physical Modifiers) bool {
	if m&physical != 0 {
		return true
	}
	for _, f := range modifierFamilies {
		if physical&(f.left|f.right) != 0 && m&f.any != 0 {
			return true
		}
	}
	return false
}

func lookupChord(name string) (Chord, bool) {
	if isUpperLetter(name) {
		key := named[strings.ToLower(name)]
		return NewChord(key, ModShift), true
	}
	key, ok := Lookup(name)
	if !ok {
		return Chord{}, false
	}
	return NewChord(key), true
}

func lookupChordWithShiftedSymbols(name string) (Chord, bool) {
	if chord, ok := lookupShiftedChord(name); ok {
		return chord, true
	}
	return lookupChord(name)
}

func consumeModifier(rest string, lookup func(string) (Modifiers, bool)) (bit Modifiers, token, next string, err error) {
	r, size := utf8.DecodeRuneInString(rest)
	if bit, ok := symbolModifierAliases[r]; ok && size < len(rest) {
		next = rest[size:]
		if next[0] == '-' || next[0] == '+' {
			if len(next) == 1 {
				return 0, "", "", ErrInvalidChord
			}
			next = next[1:]
		}
		return bit, string(r), next, nil
	}
	sep := strings.IndexAny(rest, "-+")
	if sep <= 0 || sep == len(rest)-1 {
		return 0, "", "", ErrInvalidChord
	}
	token = rest[:sep]
	bit, ok := lookup(token)
	if !ok {
		return 0, token, "", ErrInvalidChord
	}
	return bit, token, rest[sep+1:], nil
}

func parseChord(name string) (Chord, error) {
	cleaned := stripVariationSelectors(name)
	if chord, ok := lookupChordWithShiftedSymbols(cleaned); ok {
		return chord, nil
	}
	var mods Modifiers
	rest := cleaned
	for {
		bit, token, next, err := consumeModifier(rest, lookupModifier)
		if err != nil {
			if token != "" {
				return Chord{}, fmt.Errorf("%w: unknown modifier %q in %q", ErrInvalidChord, token, name)
			}
			return Chord{}, fmt.Errorf("%w: %q", ErrInvalidChord, name)
		}
		if conflictsModifier(mods, bit) {
			return Chord{}, fmt.Errorf("%w: %q in %q", ErrDuplicateModifier, token, name)
		}
		mods |= bit
		rest = next
		if chord, ok := lookupChordWithShiftedSymbols(rest); ok {
			if keyMod, isMod := ModifierOf(chord.Key); isMod && mods.Covers(keyMod) {
				return Chord{}, fmt.Errorf("%w: %q", ErrSelfModifyingChord, name)
			}
			if chord.Modifiers != 0 && mods&(ModShift|ModLeftShift|ModRightShift) == 0 {
				mods |= chord.Modifiers
			}
			return NewChord(chord.Key, mods), nil
		}
	}
}

func parseShift(name string) (Chord, error) {
	cleaned := stripVariationSelectors(name)
	if cleaned == "" {
		return Chord{}, fmt.Errorf("%w: %q", ErrInvalidChord, name)
	}
	lower := strings.ToLower(cleaned)
	if mod, ok := lookupModifierKeyName(lower); ok {
		return Chord{Modifiers: mod}, nil
	}
	if key, ok := Lookup(lower); ok {
		return NewChord(key), nil
	}
	var mods Modifiers
	rest := lower
	for {
		bit, token, next, err := consumeModifier(rest, lookupModifierKeyName)
		if err != nil {
			if token != "" {
				return Chord{}, fmt.Errorf("%w: unknown modifier %q in %q", ErrInvalidChord, token, name)
			}
			return Chord{}, fmt.Errorf("%w: %q", ErrInvalidChord, name)
		}
		if conflictsModifier(mods, bit) {
			return Chord{}, fmt.Errorf("%w: %q in %q", ErrDuplicateModifier, token, name)
		}
		mods |= bit
		rest = next
		if lastMod, ok := lookupModifierKeyName(rest); ok {
			if conflictsModifier(mods, lastMod) {
				return Chord{}, fmt.Errorf("%w: %q in %q", ErrDuplicateModifier, rest, name)
			}
			return Chord{Modifiers: mods | lastMod}, nil
		}
		if key, ok := Lookup(rest); ok {
			return NewChord(key, mods), nil
		}
	}
}
