package keys

import (
	"errors"
	"slices"
	"testing"
)

func TestModifierOfAndModifierKeyRoundTrip(t *testing.T) {
	t.Parallel()

	for _, entry := range modifierEntries {
		gotMod, ok := ModifierOf(entry.key)
		if !ok || gotMod != entry.bit {
			t.Fatalf("ModifierOf(%#v) = (%#x, %t), want (%#x, true)", entry.key, gotMod, ok, entry.bit)
		}
		gotKey, ok := ModifierKey(entry.bit)
		if !ok || gotKey != entry.key {
			t.Fatalf("ModifierKey(%#x) = (%#v, %t), want (%#v, true)", entry.bit, gotKey, ok, entry.key)
		}
	}

	if _, ok := ModifierOf(Key{ScanCode: A}); ok {
		t.Error("ModifierOf(A) = true, want false")
	}
	if _, ok := ModifierKey(0); ok {
		t.Error("ModifierKey(0) = true, want false")
	}
	if _, ok := ModifierKey(ModLeftCtrl | ModLeftShift); ok {
		t.Error("ModifierKey(combined) = true, want false")
	}
}

func TestModifiersMethods(t *testing.T) {
	t.Parallel()

	mods := ModLeftShift | ModLeftCtrl | ModRightAlt
	if !mods.Contains(ModLeftCtrl) || !mods.Contains(ModLeftCtrl|ModRightAlt) {
		t.Errorf("Contains returned false for subset of %#x", mods)
	}
	if mods.Contains(ModLeftAlt) {
		t.Errorf("Contains(ModLeftAlt) = true for %#x", mods)
	}
	if got := mods.Count(); got != 3 {
		t.Errorf("Count() = %d, want 3", got)
	}
	wantKeys := []Key{
		{ScanCode: LeftCtrl},
		{ScanCode: LeftShift},
		{ScanCode: RightAlt, Extended: true},
	}
	if got := mods.Keys(); !slices.Equal(got, wantKeys) {
		t.Errorf("Keys() = %#v, want %#v", got, wantKeys)
	}
	if got := Modifiers(0).Keys(); got != nil {
		t.Errorf("Modifiers(0).Keys() = %#v, want nil", got)
	}
}

func TestNewChord(t *testing.T) {
	t.Parallel()

	a := Key{ScanCode: A}
	if got := NewChord(a); got != (Chord{Key: a}) {
		t.Errorf("NewChord(a) = %#v, want unmodified a", got)
	}
	if got := NewChord(a, ModLeftCtrl); got != (Chord{Modifiers: ModLeftCtrl, Key: a}) {
		t.Errorf("NewChord(a, ModLeftCtrl) = %#v", got)
	}
	if got := NewChord(a, ModLeftCtrl, ModLeftShift); got != (Chord{Modifiers: ModLeftCtrl | ModLeftShift, Key: a}) {
		t.Errorf("NewChord(a, variadic) = %#v", got)
	}
	if got := NewChord(a, ModLeftCtrl|ModLeftAlt); got != (Chord{Modifiers: ModLeftCtrl | ModLeftAlt, Key: a}) {
		t.Errorf("NewChord(a, bitmask) = %#v", got)
	}
}

func TestParseChordValid(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		want Chord
	}{
		{name: "a", want: NewChord(Key{ScanCode: A})},
		{name: "-", want: NewChord(Key{ScanCode: Minus})},
		{name: "kp+", want: NewChord(Key{ScanCode: NumpadAdd})},
		{name: "kp-", want: NewChord(Key{ScanCode: NumpadSubtract})},
		{name: "volume-up", want: NewChord(Key{VirtualKeyCode: VirtualKeyVolumeUp})},
		{name: "ctrl", want: NewChord(Key{ScanCode: LeftCtrl})},
		{name: "rctl", want: NewChord(Key{ScanCode: RightCtrl, Extended: true})},
		{name: "C-1", want: NewChord(Key{ScanCode: Digit1}, ModLeftCtrl)},
		{name: "c-a", want: NewChord(Key{ScanCode: A}, ModLeftCtrl)},
		{name: "ctrl+2", want: NewChord(Key{ScanCode: Digit2}, ModLeftCtrl)},
		{name: "C-S-a", want: NewChord(Key{ScanCode: A}, ModLeftCtrl, ModLeftShift)},
		{name: "S-C-a", want: NewChord(Key{ScanCode: A}, ModLeftCtrl, ModLeftShift)},
		{name: "M-2", want: NewChord(Key{ScanCode: Digit2}, ModLeftAlt)},
		{name: "W-tab", want: NewChord(Key{ScanCode: Tab}, ModLeftWin)},
		{name: "LC-a", want: NewChord(Key{ScanCode: A}, ModLeftCtrl)},
		{name: "RC-a", want: NewChord(Key{ScanCode: A}, ModRightCtrl)},
		{name: "LS-a", want: NewChord(Key{ScanCode: A}, ModLeftShift)},
		{name: "RS-a", want: NewChord(Key{ScanCode: A}, ModRightShift)},
		{name: "LM-a", want: NewChord(Key{ScanCode: A}, ModLeftAlt)},
		{name: "RM-a", want: NewChord(Key{ScanCode: A}, ModRightAlt)},
		{name: "LW-a", want: NewChord(Key{ScanCode: A}, ModLeftWin)},
		{name: "RW-a", want: NewChord(Key{ScanCode: A}, ModRightWin)},
		{name: "lc+rw+a", want: NewChord(Key{ScanCode: A}, ModLeftCtrl, ModRightWin)},
		{name: "rc-rs-a", want: NewChord(Key{ScanCode: A}, ModRightCtrl, ModRightShift)},
		{name: "rctrl+rshift+a", want: NewChord(Key{ScanCode: A}, ModRightCtrl, ModRightShift)},
		{name: "Ctrl-Alt+Delete", want: NewChord(Key{ScanCode: Delete, Extended: true}, ModLeftCtrl, ModLeftAlt)},
		{name: "C--", want: NewChord(Key{ScanCode: Minus}, ModLeftCtrl)},
		{name: "C-kp+", want: NewChord(Key{ScanCode: NumpadAdd}, ModLeftCtrl)},
		{name: "C-volume-up", want: NewChord(Key{VirtualKeyCode: VirtualKeyVolumeUp}, ModLeftCtrl)},
		{name: "C-alt", want: NewChord(Key{ScanCode: LeftAlt}, ModLeftCtrl)},
		{name: "S-ctrl", want: NewChord(Key{ScanCode: LeftCtrl}, ModLeftShift)},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseChord(tc.name)
			if err != nil {
				t.Fatalf("ParseChord(%q) error = %v", tc.name, err)
			}
			if got != tc.want {
				t.Errorf("ParseChord(%q) = %#v, want %#v", tc.name, got, tc.want)
			}
		})
	}
}

func TestParseChordErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		wantErr error
	}{
		{name: "", wantErr: ErrInvalidChord},
		{name: "unknown", wantErr: ErrInvalidChord},
		{name: "X-a", wantErr: ErrInvalidChord},
		{name: "foo-a", wantErr: ErrInvalidChord},
		{name: "C-", wantErr: ErrInvalidChord},
		{name: "ctrl+", wantErr: ErrInvalidChord},
		{name: "-a", wantErr: ErrInvalidChord},
		{name: "C-unknown", wantErr: ErrInvalidChord},
		{name: "C-C-a", wantErr: ErrDuplicateModifier},
		{name: "C-LC-a", wantErr: ErrDuplicateModifier},
		{name: "C-ctrl-a", wantErr: ErrDuplicateModifier},
		{name: "C-ctrl", wantErr: ErrSelfModifyingChord},
		{name: "rctrl+rctl", wantErr: ErrSelfModifyingChord},
		{name: "RC-rctl", wantErr: ErrSelfModifyingChord},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseChord(tc.name)
			if !errors.Is(err, tc.wantErr) {
				t.Errorf("ParseChord(%q) error = %v, want %v", tc.name, err, tc.wantErr)
			}
		})
	}
}
