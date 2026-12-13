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

func TestParseChordValid(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		want Chord
	}{
		{name: "a", want: Chord{Key: Key{ScanCode: A}}},
		{name: "-", want: Chord{Key: Key{ScanCode: Minus}}},
		{name: "kp+", want: Chord{Key: Key{ScanCode: NumpadAdd}}},
		{name: "kp-", want: Chord{Key: Key{ScanCode: NumpadSubtract}}},
		{name: "volume-up", want: Chord{Key: Key{VirtualKeyCode: VirtualKeyVolumeUp}}},
		{name: "ctrl", want: Chord{Key: Key{ScanCode: LeftCtrl}}},
		{name: "rctl", want: Chord{Key: Key{ScanCode: RightCtrl, Extended: true}}},
		{name: "C-1", want: Chord{Modifiers: ModLeftCtrl, Key: Key{ScanCode: Digit1}}},
		{name: "c-a", want: Chord{Modifiers: ModLeftCtrl, Key: Key{ScanCode: A}}},
		{name: "ctrl+2", want: Chord{Modifiers: ModLeftCtrl, Key: Key{ScanCode: Digit2}}},
		{name: "C-S-a", want: Chord{Modifiers: ModLeftCtrl | ModLeftShift, Key: Key{ScanCode: A}}},
		{name: "S-C-a", want: Chord{Modifiers: ModLeftCtrl | ModLeftShift, Key: Key{ScanCode: A}}},
		{name: "M-2", want: Chord{Modifiers: ModLeftAlt, Key: Key{ScanCode: Digit2}}},
		{name: "W-tab", want: Chord{Modifiers: ModLeftWin, Key: Key{ScanCode: Tab}}},
		{name: "rctrl+rshift+a", want: Chord{Modifiers: ModRightCtrl | ModRightShift, Key: Key{ScanCode: A}}},
		{name: "Ctrl-Alt+Delete", want: Chord{Modifiers: ModLeftCtrl | ModLeftAlt, Key: Key{ScanCode: Delete, Extended: true}}},
		{name: "C--", want: Chord{Modifiers: ModLeftCtrl, Key: Key{ScanCode: Minus}}},
		{name: "C-kp+", want: Chord{Modifiers: ModLeftCtrl, Key: Key{ScanCode: NumpadAdd}}},
		{name: "C-volume-up", want: Chord{Modifiers: ModLeftCtrl, Key: Key{VirtualKeyCode: VirtualKeyVolumeUp}}},
		{name: "C-alt", want: Chord{Modifiers: ModLeftCtrl, Key: Key{ScanCode: LeftAlt}}},
		{name: "S-ctrl", want: Chord{Modifiers: ModLeftShift, Key: Key{ScanCode: LeftCtrl}}},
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
		{name: "C-", wantErr: ErrInvalidChord},
		{name: "ctrl+", wantErr: ErrInvalidChord},
		{name: "-a", wantErr: ErrInvalidChord},
		{name: "C-unknown", wantErr: ErrInvalidChord},
		{name: "C-C-a", wantErr: ErrDuplicateModifier},
		{name: "C-ctrl-a", wantErr: ErrDuplicateModifier},
		{name: "C-ctrl", wantErr: ErrSelfModifyingChord},
		{name: "rctrl+rctl", wantErr: ErrSelfModifyingChord},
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
