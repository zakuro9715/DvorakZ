package keys

import (
	"errors"
	"slices"
	"testing"
)

func TestParseChord(t *testing.T) {
	tests := []struct {
		expr string
		want Chord
	}{
		// Plain keys including '-' and '+' remain single keys.
		{expr: "a", want: Chord{Key: Key{ScanCode: A}}},
		{expr: "-", want: Chord{Key: Key{ScanCode: Minus}}},
		{expr: "kp-", want: Chord{Key: Key{ScanCode: NumpadSubtract}}},
		{expr: "kp+", want: Chord{Key: Key{ScanCode: NumpadAdd}}},
		{expr: "browser-back", want: Chord{Key: Key{VirtualKeyCode: VirtualKeyBrowserBack}}},

		// Generic modifiers with '-' and '+' and mixed case.
		{expr: "C-1", want: Chord{Modifiers: ModAnyCtrl, Key: Key{ScanCode: Digit1}}},
		{expr: "ctrl+2", want: Chord{Modifiers: ModAnyCtrl, Key: Key{ScanCode: Digit2}}},
		{expr: "c+a", want: Chord{Modifiers: ModAnyCtrl, Key: Key{ScanCode: A}}},
		{expr: "CTRL-h", want: Chord{Modifiers: ModAnyCtrl, Key: Key{ScanCode: H}}},
		{expr: "S-a", want: Chord{Modifiers: ModAnyShift, Key: Key{ScanCode: A}}},
		{expr: "shift+b", want: Chord{Modifiers: ModAnyShift, Key: Key{ScanCode: B}}},
		{expr: "A-c", want: Chord{Modifiers: ModAnyAlt, Key: Key{ScanCode: C}}},
		{expr: "M-x", want: Chord{Modifiers: ModAnyAlt, Key: Key{ScanCode: X}}},
		{expr: "alt+z", want: Chord{Modifiers: ModAnyAlt, Key: Key{ScanCode: Z}}},
		{expr: "W-d", want: Chord{Modifiers: ModAnyWin, Key: Key{ScanCode: D}}},
		{expr: "win+e", want: Chord{Modifiers: ModAnyWin, Key: Key{ScanCode: E}}},
		{expr: "windows+f", want: Chord{Modifiers: ModAnyWin, Key: Key{ScanCode: F}}},
		{expr: "Super-g", want: Chord{Modifiers: ModAnyWin, Key: Key{ScanCode: G}}},
		{expr: "met+1", want: Chord{Modifiers: ModAnyWin, Key: Key{ScanCode: Digit1}}},
		{expr: "meta+2", want: Chord{Modifiers: ModAnyWin, Key: Key{ScanCode: Digit2}}},

		// Side-specific modifiers.
		{expr: "LC-1", want: Chord{Modifiers: ModLeftCtrl, Key: Key{ScanCode: Digit1}}},
		{expr: "lctl+1", want: Chord{Modifiers: ModLeftCtrl, Key: Key{ScanCode: Digit1}}},
		{expr: "lctrl-1", want: Chord{Modifiers: ModLeftCtrl, Key: Key{ScanCode: Digit1}}},
		{expr: "leftctrl+1", want: Chord{Modifiers: ModLeftCtrl, Key: Key{ScanCode: Digit1}}},
		{expr: "RC-1", want: Chord{Modifiers: ModRightCtrl, Key: Key{ScanCode: Digit1}}},
		{expr: "rctl+1", want: Chord{Modifiers: ModRightCtrl, Key: Key{ScanCode: Digit1}}},
		{expr: "rctrl-1", want: Chord{Modifiers: ModRightCtrl, Key: Key{ScanCode: Digit1}}},
		{expr: "rightctrl+1", want: Chord{Modifiers: ModRightCtrl, Key: Key{ScanCode: Digit1}}},

		{expr: "LS-a", want: Chord{Modifiers: ModLeftShift, Key: Key{ScanCode: A}}},
		{expr: "lsft+a", want: Chord{Modifiers: ModLeftShift, Key: Key{ScanCode: A}}},
		{expr: "lshift-a", want: Chord{Modifiers: ModLeftShift, Key: Key{ScanCode: A}}},
		{expr: "leftshift+a", want: Chord{Modifiers: ModLeftShift, Key: Key{ScanCode: A}}},
		{expr: "RS-a", want: Chord{Modifiers: ModRightShift, Key: Key{ScanCode: A}}},
		{expr: "rsft+a", want: Chord{Modifiers: ModRightShift, Key: Key{ScanCode: A}}},
		{expr: "rshift-a", want: Chord{Modifiers: ModRightShift, Key: Key{ScanCode: A}}},
		{expr: "rightshift+a", want: Chord{Modifiers: ModRightShift, Key: Key{ScanCode: A}}},

		{expr: "LA-a", want: Chord{Modifiers: ModLeftAlt, Key: Key{ScanCode: A}}},
		{expr: "LM-a", want: Chord{Modifiers: ModLeftAlt, Key: Key{ScanCode: A}}},
		{expr: "lalt+a", want: Chord{Modifiers: ModLeftAlt, Key: Key{ScanCode: A}}},
		{expr: "leftalt-a", want: Chord{Modifiers: ModLeftAlt, Key: Key{ScanCode: A}}},
		{expr: "RA-a", want: Chord{Modifiers: ModRightAlt, Key: Key{ScanCode: A}}},
		{expr: "RM-a", want: Chord{Modifiers: ModRightAlt, Key: Key{ScanCode: A}}},
		{expr: "ralt+a", want: Chord{Modifiers: ModRightAlt, Key: Key{ScanCode: A}}},
		{expr: "rightalt-a", want: Chord{Modifiers: ModRightAlt, Key: Key{ScanCode: A}}},

		{expr: "LW-a", want: Chord{Modifiers: ModLeftWin, Key: Key{ScanCode: A}}},
		{expr: "lwin+a", want: Chord{Modifiers: ModLeftWin, Key: Key{ScanCode: A}}},
		{expr: "lmet-a", want: Chord{Modifiers: ModLeftWin, Key: Key{ScanCode: A}}},
		{expr: "leftwin+a", want: Chord{Modifiers: ModLeftWin, Key: Key{ScanCode: A}}},
		{expr: "lsuper-a", want: Chord{Modifiers: ModLeftWin, Key: Key{ScanCode: A}}},
		{expr: "RW-a", want: Chord{Modifiers: ModRightWin, Key: Key{ScanCode: A}}},
		{expr: "rwin+a", want: Chord{Modifiers: ModRightWin, Key: Key{ScanCode: A}}},
		{expr: "rmet-a", want: Chord{Modifiers: ModRightWin, Key: Key{ScanCode: A}}},
		{expr: "rightwin+a", want: Chord{Modifiers: ModRightWin, Key: Key{ScanCode: A}}},
		{expr: "rsuper-a", want: Chord{Modifiers: ModRightWin, Key: Key{ScanCode: A}}},

		// Multi-modifier combinations and special base keys containing '-' or '+'.
		{expr: "C-S-a", want: Chord{Modifiers: ModAnyCtrl | ModAnyShift, Key: Key{ScanCode: A}}},
		{expr: "ctrl+shift-alt+W-1", want: Chord{Modifiers: ModAnyCtrl | ModAnyShift | ModAnyAlt | ModAnyWin, Key: Key{ScanCode: Digit1}}},
		{expr: "lctrl+rctrl+1", want: Chord{Modifiers: ModLeftCtrl | ModRightCtrl, Key: Key{ScanCode: Digit1}}},
		{expr: "C--", want: Chord{Modifiers: ModAnyCtrl, Key: Key{ScanCode: Minus}}},
		{expr: "ctrl+-", want: Chord{Modifiers: ModAnyCtrl, Key: Key{ScanCode: Minus}}},
		{expr: "ctrl+kp+", want: Chord{Modifiers: ModAnyCtrl, Key: Key{ScanCode: NumpadAdd}}},
		{expr: "C-browser-back", want: Chord{Modifiers: ModAnyCtrl, Key: Key{VirtualKeyCode: VirtualKeyBrowserBack}}},
		{expr: "lctrl+rshift", want: Chord{Modifiers: ModLeftCtrl, Key: Key{ScanCode: RightShift}}},
	}
	for _, tc := range tests {
		t.Run(tc.expr, func(t *testing.T) {
			got, err := ParseChord(tc.expr)
			if err != nil {
				t.Fatalf("ParseChord(%q) unexpected error: %v", tc.expr, err)
			}
			if got != tc.want {
				t.Fatalf("ParseChord(%q) = %#v, want %#v", tc.expr, got, tc.want)
			}
		})
	}
}

func TestParseChordErrors(t *testing.T) {
	tests := []struct {
		expr    string
		wantErr error
	}{
		{expr: "", wantErr: ErrUnsupportedKey},
		{expr: "unknown", wantErr: ErrUnsupportedKey},
		{expr: "foo+a", wantErr: ErrUnsupportedKey},
		{expr: "enter-a", wantErr: ErrUnsupportedKey},
		{expr: "C-unknown", wantErr: ErrUnsupportedKey},
		{expr: "-a", wantErr: ErrUnsupportedKey},
		{expr: "+a", wantErr: ErrUnsupportedKey},
		{expr: "C-", wantErr: ErrMissingKey},
		{expr: "ctrl+", wantErr: ErrMissingKey},
		{expr: "C-S-", wantErr: ErrMissingKey},
		{expr: "C-C-a", wantErr: ErrDuplicateModifier},
		{expr: "ctrl+lctrl+a", wantErr: ErrDuplicateModifier},
		{expr: "lctrl+C-a", wantErr: ErrDuplicateModifier},
		{expr: "lctrl+lctrl+a", wantErr: ErrDuplicateModifier},
		{expr: "C-ctrl", wantErr: ErrDuplicateModifier},
		{expr: "C-lctrl", wantErr: ErrDuplicateModifier},
		{expr: "lctrl+lctrl", wantErr: ErrDuplicateModifier},
	}
	for _, tc := range tests {
		t.Run(tc.expr, func(t *testing.T) {
			got, err := ParseChord(tc.expr)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("ParseChord(%q) = (%#v, %v), want error %v", tc.expr, got, err, tc.wantErr)
			}
		})
	}
}

func TestModifiersHelpers(t *testing.T) {
	if got := ModifierForKey(Key{ScanCode: A}); got != 0 {
		t.Errorf("ModifierForKey(A) = %v, want 0", got)
	}
	if mod, idx := ModifierBitIndex(Key{ScanCode: A}); mod != 0 || idx != -1 {
		t.Errorf("ModifierBitIndex(A) = (%v, %d), want (0, -1)", mod, idx)
	}
	if mod, idx := ModifierBitIndex(Key{ScanCode: RightAlt, Extended: true}); mod != ModRightAlt || idx != 5 {
		t.Errorf("ModifierBitIndex(RightAlt) = (%v, %d), want (ModRightAlt, 5)", mod, idx)
	}
	if got := anyModifier(0); got != 0 {
		t.Errorf("anyModifier(0) = %v, want 0", got)
	}
	if got := ModifierKeyAt(0); got != (Key{ScanCode: LeftCtrl}) {
		t.Errorf("ModifierKeyAt(0) = %#v, want LeftCtrl", got)
	}

	if got := (ModAnyCtrl | ModRightShift | ModAnyAlt | ModAnyWin).Canonical(); got != (ModLeftCtrl | ModRightShift | ModLeftAlt | ModLeftWin) {
		t.Errorf("Canonical() = %b, want %b", got, ModLeftCtrl|ModRightShift|ModLeftAlt|ModLeftWin)
	}
	if got := (ModAnyCtrl | ModRightShift | ModAnyAlt | ModAnyWin).Expand(); got != (ModLeftCtrl | ModRightCtrl | ModRightShift | ModLeftAlt | ModRightAlt | ModLeftWin | ModRightWin) {
		t.Errorf("Expand() = %b, want %b", got, ModLeftCtrl|ModRightCtrl|ModRightShift|ModLeftAlt|ModRightAlt|ModLeftWin|ModRightWin)
	}
	if got := Modifiers(0).Keys(); got != nil {
		t.Errorf("Modifiers(0).Keys() = %#v, want nil", got)
	}
	wantKeys := []Key{
		{ScanCode: LeftCtrl},
		{ScanCode: RightShift},
		{ScanCode: LeftAlt},
		{ScanCode: LeftWin, Extended: true},
	}
	if got := (ModAnyCtrl | ModRightShift | ModAnyAlt | ModAnyWin).Keys(); !slices.Equal(got, wantKeys) {
		t.Errorf("Keys() = %#v, want %#v", got, wantKeys)
	}
}

func TestAppendMatchCandidates(t *testing.T) {
	if got := Modifiers(0).AppendMatchCandidates(nil); len(got) != 0 {
		t.Fatalf("AppendMatchCandidates(0) = %v, want empty", got)
	}

	two := (ModLeftCtrl | ModLeftShift).AppendMatchCandidates(nil)
	wantTwo := []Modifiers{
		ModLeftCtrl | ModLeftShift,
		ModAnyCtrl | ModLeftShift,
		ModLeftCtrl | ModAnyShift,
		ModAnyCtrl | ModAnyShift,
	}
	if !slices.Equal(two, wantTwo) {
		t.Errorf("2-family candidates = %v, want %v", two, wantTwo)
	}

	dual := (ModLeftCtrl | ModRightCtrl).AppendMatchCandidates(nil)
	wantDual := []Modifiers{
		ModLeftCtrl | ModRightCtrl,
		ModAnyCtrl,
	}
	if !slices.Equal(dual, wantDual) {
		t.Errorf("dual-side candidates = %v, want %v", dual, wantDual)
	}

	four := (ModLeftCtrl | ModLeftShift | ModLeftAlt | ModLeftWin).AppendMatchCandidates(nil)
	if len(four) != 16 {
		t.Fatalf("4-family candidates count = %d, want 16", len(four))
	}
	if four[0] != (ModLeftCtrl|ModLeftShift|ModLeftAlt|ModLeftWin) || four[15] != (ModAnyCtrl|ModAnyShift|ModAnyAlt|ModAnyWin) {
		t.Errorf("4-family bounds = (%v, %v)", four[0], four[15])
	}
}
