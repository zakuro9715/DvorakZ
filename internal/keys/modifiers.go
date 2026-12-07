package keys

import (
	"errors"
	"fmt"
	"strings"
)

// Modifiers represents a bitmask of keyboard modifier flags.
type Modifiers uint16

// Modifier bitmask flags for left, right, and side-independent modifiers.
const (
	ModLeftCtrl Modifiers = 1 << iota
	ModRightCtrl
	ModAnyCtrl

	ModLeftShift
	ModRightShift
	ModAnyShift

	ModLeftAlt
	ModRightAlt
	ModAnyAlt

	ModLeftWin
	ModRightWin
	ModAnyWin
)

// Chord pairs a modifier bitmask with a base key.
type Chord struct {
	Modifiers Modifiers
	Key       Key
}

var (
	// ErrUnsupportedKey reports an unrecognized key or modifier name.
	ErrUnsupportedKey = errors.New("unsupported key")
	// ErrMissingKey reports a modifier prefix without a trailing key.
	ErrMissingKey = errors.New("missing key after modifier")
	// ErrDuplicateModifier reports a repeated or conflicting modifier in one chord.
	ErrDuplicateModifier = errors.New("duplicate modifier")
)

type modifierFamily struct {
	left, right, any, mask Modifiers
}

var modifierFamilies = [4]modifierFamily{
	{left: ModLeftCtrl, right: ModRightCtrl, any: ModAnyCtrl, mask: ModLeftCtrl | ModRightCtrl | ModAnyCtrl},
	{left: ModLeftShift, right: ModRightShift, any: ModAnyShift, mask: ModLeftShift | ModRightShift | ModAnyShift},
	{left: ModLeftAlt, right: ModRightAlt, any: ModAnyAlt, mask: ModLeftAlt | ModRightAlt | ModAnyAlt},
	{left: ModLeftWin, right: ModRightWin, any: ModAnyWin, mask: ModLeftWin | ModRightWin | ModAnyWin},
}

var orderedModifierKeys = [8]struct {
	mod Modifiers
	key Key
}{
	{mod: ModLeftCtrl, key: Key{ScanCode: LeftCtrl}},
	{mod: ModRightCtrl, key: Key{ScanCode: RightCtrl, Extended: true}},
	{mod: ModLeftShift, key: Key{ScanCode: LeftShift}},
	{mod: ModRightShift, key: Key{ScanCode: RightShift}},
	{mod: ModLeftAlt, key: Key{ScanCode: LeftAlt}},
	{mod: ModRightAlt, key: Key{ScanCode: RightAlt, Extended: true}},
	{mod: ModLeftWin, key: Key{ScanCode: LeftWin, Extended: true}},
	{mod: ModRightWin, key: Key{ScanCode: RightWin, Extended: true}},
}

var shortModifiers = map[string]Modifiers{
	"c":      ModAnyCtrl,
	"lc":     ModLeftCtrl,
	"rc":     ModRightCtrl,
	"s":      ModAnyShift,
	"ls":     ModLeftShift,
	"rs":     ModRightShift,
	"a":      ModAnyAlt,
	"m":      ModAnyAlt,
	"la":     ModLeftAlt,
	"lm":     ModLeftAlt,
	"ra":     ModRightAlt,
	"rm":     ModRightAlt,
	"w":      ModAnyWin,
	"lw":     ModLeftWin,
	"rw":     ModRightWin,
	"lsuper": ModLeftWin,
	"rsuper": ModRightWin,
}

func anyModifier(mod Modifiers) Modifiers {
	for _, f := range modifierFamilies {
		if mod&f.mask != 0 {
			return f.any
		}
	}
	return 0
}

func lookupModifier(name string) (Modifiers, bool) {
	lower := strings.ToLower(name)
	if mod, ok := shortModifiers[lower]; ok {
		return mod, true
	}
	key, ok := named[lower]
	if !ok {
		return 0, false
	}
	mod := ModifierForKey(key)
	if mod == 0 {
		return 0, false
	}
	if strings.HasPrefix(lower, "l") || strings.HasPrefix(lower, "r") {
		return mod, true
	}
	return anyModifier(mod), true
}

// ModifierForKey returns the modifier bit for a physical modifier key, or 0.
func ModifierForKey(key Key) Modifiers {
	mod, _ := ModifierBitIndex(key)
	return mod
}

// ModifierBitIndex returns the modifier bit and canonical 0..7 index for a modifier key.
// Non-modifier keys return (0, -1).
func ModifierBitIndex(key Key) (Modifiers, int) {
	for i, entry := range orderedModifierKeys {
		if entry.key == key {
			return entry.mod, i
		}
	}
	return 0, -1
}

// ModifierKeyAt returns the physical modifier key for canonical index 0..7.
func ModifierKeyAt(index int) Key {
	return orderedModifierKeys[index].key
}

// Canonical converts side-independent ModAny* bits to their left-side equivalents.
func (m Modifiers) Canonical() Modifiers {
	for _, f := range modifierFamilies {
		if m&f.any != 0 {
			m &^= f.any
			m |= f.left
		}
	}
	return m
}

// Expand converts side-independent ModAny* bits to both ModLeft* and ModRight* bits.
func (m Modifiers) Expand() Modifiers {
	for _, f := range modifierFamilies {
		if m&f.any != 0 {
			m &^= f.any
			m |= f.left | f.right
		}
	}
	return m
}

// Keys returns the canonical modifier keys set in m in deterministic press order.
func (m Modifiers) Keys() []Key {
	c := m.Canonical()
	if c == 0 {
		return nil
	}
	var result []Key
	for _, entry := range orderedModifierKeys {
		if c&entry.mod != 0 {
			result = append(result, entry.key)
		}
	}
	return result
}

// AppendMatchCandidates appends candidate modifier bitmasks for exact-family lookup
// from held modifier state m, ordered from most specific (fewest ModAny*) to least specific.
func (m Modifiers) AppendMatchCandidates(dst []Modifiers) []Modifiers {
	type activeFamily struct {
		exact Modifiers
		any   Modifiers
	}
	var active [4]activeFamily
	count := 0
	for _, f := range modifierFamilies {
		if exact := m & (f.left | f.right); exact != 0 {
			active[count] = activeFamily{exact: exact, any: f.any}
			count++
		}
	}
	if count == 0 {
		return dst
	}
	total := 1 << count
	for anyCount := 0; anyCount <= count; anyCount++ {
		for mask := range total {
			if popcount4(mask) != anyCount {
				continue
			}
			var candidate Modifiers
			for i := range count {
				if mask&(1<<i) != 0 {
					candidate |= active[i].any
				} else {
					candidate |= active[i].exact
				}
			}
			dst = append(dst, candidate)
		}
	}
	return dst
}

func popcount4(v int) int {
	return (v & 1) + ((v >> 1) & 1) + ((v >> 2) & 1) + ((v >> 3) & 1)
}

func modifierConflict(existing, added Modifiers) bool {
	if existing&added != 0 {
		return true
	}
	for _, f := range modifierFamilies {
		if existing&f.mask != 0 && added&f.mask != 0 && (existing&f.any != 0 || added&f.any != 0) {
			return true
		}
	}
	return false
}

// ParseChord parses a key name or modifier-prefixed key chord such as "C-1" or "ctrl+shift+a".
func ParseChord(expr string) (Chord, error) {
	if key, ok := Lookup(expr); ok {
		return Chord{Key: key}, nil
	}
	rest := expr
	var mods Modifiers
	for {
		if mods != 0 {
			if key, ok := Lookup(rest); ok {
				if keyMod := ModifierForKey(key); keyMod != 0 && modifierConflict(mods, keyMod) {
					return Chord{}, fmt.Errorf("%w %q", ErrDuplicateModifier, rest)
				}
				return Chord{Modifiers: mods, Key: key}, nil
			}
		}
		sep := strings.IndexAny(rest, "-+")
		if sep < 0 {
			return Chord{}, ErrUnsupportedKey
		}
		prefix := rest[:sep]
		mod, ok := lookupModifier(prefix)
		if !ok {
			return Chord{}, ErrUnsupportedKey
		}
		if modifierConflict(mods, mod) {
			return Chord{}, fmt.Errorf("%w %q", ErrDuplicateModifier, prefix)
		}
		mods |= mod
		rest = rest[sep+1:]
		if rest == "" {
			return Chord{}, ErrMissingKey
		}
	}
}
