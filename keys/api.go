package keys

// New creates a Key, preferring a supported virtual-key code and otherwise
// using the scan code and extended flag.
func New(virtualKeyCode, scanCode uint16, extended bool) Key {
	return newKey(virtualKeyCode, scanCode, extended)
}

// IsWheel reports whether key represents a mouse wheel scroll direction.
func IsWheel(key Key) bool {
	return isWheel(key)
}

// IsMouse reports whether key represents a mouse button or wheel direction.
func IsMouse(key Key) bool {
	return isMouse(key)
}

// Lookup returns the key for a configured key name.
// Letter key names (a-z) are case-sensitive; all other key names are case-insensitive.
func Lookup(name string) (Key, bool) {
	return lookup(name)
}

// Name returns a canonical configured name for a key when one exists.
func Name(key Key) string {
	return name(key)
}

// NewChord constructs a Chord from a main key and optional modifiers.
func NewChord(key Key, modifiers ...Modifiers) Chord {
	return newChord(key, modifiers...)
}

// ModifierOf returns the modifier bit corresponding to key, if key is a modifier.
func ModifierOf(key Key) (Modifiers, bool) {
	return modifierOf(key)
}

// ModifierKey returns the physical key corresponding to a single modifier bit.
func ModifierKey(mod Modifiers) (Key, bool) {
	return modifierKey(mod)
}

// LookupChord returns the chord for a single configured key name without modifier prefixes.
// Uppercase letter names (A-Z) resolve to ModShift combined with the letter key.
func LookupChord(name string) (Chord, bool) {
	return lookupChord(name)
}

// LookupShiftedChord resolves a US keyboard symbol or brace alias to a Shift chord.
func LookupShiftedChord(name string) (Chord, bool) {
	return lookupShiftedChord(name)
}

// ParseChord parses a key name with optional modifier prefixes separated by '-' or '+',
// or Unicode modifier symbols without a separator.
func ParseChord(name string) (Chord, error) {
	return parseChord(name)
}

// ParseShift parses a shifting definition key specification consisting of
// one or more modifier key names, a single non-modifier key name, or
// modifier key names followed by a non-modifier key name, separated by '-' or '+'
// (or preceded by Unicode modifier symbols without a separator).
func ParseShift(name string) (Chord, error) {
	return parseShift(name)
}
