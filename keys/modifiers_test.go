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

func TestLookupChord(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		want   Chord
		wantOK bool
	}{
		{name: "a", want: NewChord(Key{ScanCode: A}), wantOK: true},
		{name: "A", want: NewChord(Key{ScanCode: A}, ModShift), wantOK: true},
		{name: "Z", want: NewChord(Key{ScanCode: Z}, ModShift), wantOK: true},
		{name: "Esc", want: NewChord(Key{ScanCode: Escape}), wantOK: true},
		{name: "ESC", want: NewChord(Key{ScanCode: Escape}), wantOK: true},
		{name: "C-a"},
		{name: ""},
		{name: "unknown"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := LookupChord(tc.name)
			if ok != tc.wantOK || got != tc.want {
				t.Errorf("LookupChord(%q) = (%#v, %t), want (%#v, %t)", tc.name, got, ok, tc.want, tc.wantOK)
			}
		})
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
		{name: "C-1", want: NewChord(Key{ScanCode: Digit1}, ModCtrl)},
		{name: "c-a", want: NewChord(Key{ScanCode: A}, ModCtrl)},
		{name: "ctrl+2", want: NewChord(Key{ScanCode: Digit2}, ModCtrl)},
		{name: "C-S-a", want: NewChord(Key{ScanCode: A}, ModCtrl, ModShift)},
		{name: "S-C-a", want: NewChord(Key{ScanCode: A}, ModCtrl, ModShift)},
		{name: "M-2", want: NewChord(Key{ScanCode: Digit2}, ModAlt)},
		{name: "W-tab", want: NewChord(Key{ScanCode: Tab}, ModWin)},
		{name: "win+a", want: NewChord(Key{ScanCode: A}, ModWin)},
		{name: "super+a", want: NewChord(Key{ScanCode: A}, ModWin)},
		{name: "meta+a", want: NewChord(Key{ScanCode: A}, ModWin)},
		{name: "lctrl+a", want: NewChord(Key{ScanCode: A}, ModLeftCtrl)},
		{name: "lwin+a", want: NewChord(Key{ScanCode: A}, ModLeftWin)},
		{name: "LC-a", want: NewChord(Key{ScanCode: A}, ModLeftCtrl)},
		{name: "RC-a", want: NewChord(Key{ScanCode: A}, ModRightCtrl)},
		{name: "LS-a", want: NewChord(Key{ScanCode: A}, ModLeftShift)},
		{name: "RS-a", want: NewChord(Key{ScanCode: A}, ModRightShift)},
		{name: "LM-a", want: NewChord(Key{ScanCode: A}, ModLeftAlt)},
		{name: "RM-a", want: NewChord(Key{ScanCode: A}, ModRightAlt)},
		{name: "LW-a", want: NewChord(Key{ScanCode: A}, ModLeftWin)},
		{name: "RW-a", want: NewChord(Key{ScanCode: A}, ModRightWin)},
		{name: "lc+rw+a", want: NewChord(Key{ScanCode: A}, ModLeftCtrl, ModRightWin)},
		{name: "LC-RC-a", want: NewChord(Key{ScanCode: A}, ModLeftCtrl, ModRightCtrl)},
		{name: "rc-rs-a", want: NewChord(Key{ScanCode: A}, ModRightCtrl, ModRightShift)},
		{name: "rctrl+rshift+a", want: NewChord(Key{ScanCode: A}, ModRightCtrl, ModRightShift)},
		{name: "Ctrl-Alt+Delete", want: NewChord(Key{ScanCode: Delete, Extended: true}, ModCtrl, ModAlt)},
		{name: "C--", want: NewChord(Key{ScanCode: Minus}, ModCtrl)},
		{name: "C-kp+", want: NewChord(Key{ScanCode: NumpadAdd}, ModCtrl)},
		{name: "C-volume-up", want: NewChord(Key{VirtualKeyCode: VirtualKeyVolumeUp}, ModCtrl)},
		{name: "C-alt", want: NewChord(Key{ScanCode: LeftAlt}, ModCtrl)},
		{name: "S-ctrl", want: NewChord(Key{ScanCode: LeftCtrl}, ModShift)},
		{name: "LC-rctl", want: NewChord(Key{ScanCode: RightCtrl, Extended: true}, ModLeftCtrl)},
		{name: "RC-ctrl", want: NewChord(Key{ScanCode: LeftCtrl}, ModRightCtrl)},
		{name: "A", want: NewChord(Key{ScanCode: A}, ModShift)},
		{name: "Z", want: NewChord(Key{ScanCode: Z}, ModShift)},
		{name: "C-A", want: NewChord(Key{ScanCode: A}, ModCtrl, ModShift)},
		{name: "S-A", want: NewChord(Key{ScanCode: A}, ModShift)},
		{name: "LS-A", want: NewChord(Key{ScanCode: A}, ModLeftShift)},
		{name: "RS-A", want: NewChord(Key{ScanCode: A}, ModRightShift)},
		{name: "C-S-A", want: NewChord(Key{ScanCode: A}, ModCtrl, ModShift)},
		{name: "ctrl+A", want: NewChord(Key{ScanCode: A}, ModCtrl, ModShift)},
		{name: "shift+A", want: NewChord(Key{ScanCode: A}, ModShift)},
		{name: "lshift+A", want: NewChord(Key{ScanCode: A}, ModLeftShift)},
		{name: "rshift+A", want: NewChord(Key{ScanCode: A}, ModRightShift)},
		{name: "LS-RS-A", want: NewChord(Key{ScanCode: A}, ModLeftShift, ModRightShift)},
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
		{name: "LC-C-a", wantErr: ErrDuplicateModifier},
		{name: "C-RC-a", wantErr: ErrDuplicateModifier},
		{name: "RC-C-a", wantErr: ErrDuplicateModifier},
		{name: "C-ctrl-a", wantErr: ErrDuplicateModifier},
		{name: "C-ctrl", wantErr: ErrSelfModifyingChord},
		{name: "C-rctl", wantErr: ErrSelfModifyingChord},
		{name: "rctrl+rctl", wantErr: ErrSelfModifyingChord},
		{name: "RC-rctl", wantErr: ErrSelfModifyingChord},
		{name: "S-S-A", wantErr: ErrDuplicateModifier},
		{name: "S-LS-A", wantErr: ErrDuplicateModifier},
		{name: "A-b", wantErr: ErrInvalidChord},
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

func TestModifiersMatchAndSpecificCount(t *testing.T) {
	t.Parallel()

	if got := (ModCtrl | ModLeftShift).SpecificCount(); got != 1 {
		t.Errorf("SpecificCount() = %d, want 1", got)
	}
	if got, want := (ModCtrl | ModShift).Keys(), ([]Key{{ScanCode: LeftCtrl}, {ScanCode: LeftShift}}); !slices.Equal(got, want) {
		t.Errorf("(ModCtrl|ModShift).Keys() = %#v, want %#v", got, want)
	}

	cases := []struct {
		name     string
		active   Modifiers
		req      Modifiers
		wantMods Modifiers
		wantOK   bool
	}{
		{name: "empty matches none", active: ModLeftCtrl, req: 0, wantMods: 0, wantOK: true},
		{name: "side-agnostic matches left", active: ModLeftCtrl | ModLeftShift, req: ModCtrl, wantMods: ModLeftCtrl, wantOK: true},
		{name: "side-agnostic matches right", active: ModRightCtrl, req: ModCtrl, wantMods: ModRightCtrl, wantOK: true},
		{name: "side-agnostic consumes both when held", active: ModLeftCtrl | ModRightCtrl, req: ModCtrl, wantMods: ModLeftCtrl | ModRightCtrl, wantOK: true},
		{name: "side-agnostic fails when absent", active: ModLeftShift, req: ModCtrl, wantMods: 0, wantOK: false},
		{name: "side-specific requires exact side", active: ModRightCtrl, req: ModLeftCtrl, wantMods: 0, wantOK: false},
		{name: "mixed generic and specific match", active: ModRightCtrl | ModLeftShift, req: ModCtrl | ModLeftShift, wantMods: ModRightCtrl | ModLeftShift, wantOK: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := tc.active.Match(tc.req)
			if ok != tc.wantOK || got != tc.wantMods {
				t.Errorf("%#x.Match(%#x) = (%#x, %t), want (%#x, %t)", tc.active, tc.req, got, ok, tc.wantMods, tc.wantOK)
			}
		})
	}
}

func TestParseShiftValid(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		want Chord
	}{
		{name: "ctrl", want: Chord{Modifiers: ModCtrl}},
		{name: "CTRL", want: Chord{Modifiers: ModCtrl}},
		{name: "shift", want: Chord{Modifiers: ModShift}},
		{name: "alt", want: Chord{Modifiers: ModAlt}},
		{name: "win", want: Chord{Modifiers: ModWin}},
		{name: "windows", want: Chord{Modifiers: ModWin}},
		{name: "super", want: Chord{Modifiers: ModWin}},
		{name: "meta", want: Chord{Modifiers: ModWin}},
		{name: "met", want: Chord{Modifiers: ModWin}},
		{name: "lctl", want: Chord{Modifiers: ModLeftCtrl}},
		{name: "lctrl", want: Chord{Modifiers: ModLeftCtrl}},
		{name: "rctl", want: Chord{Modifiers: ModRightCtrl}},
		{name: "lsft", want: Chord{Modifiers: ModLeftShift}},
		{name: "rsft", want: Chord{Modifiers: ModRightShift}},
		{name: "lalt", want: Chord{Modifiers: ModLeftAlt}},
		{name: "ralt", want: Chord{Modifiers: ModRightAlt}},
		{name: "lmet", want: Chord{Modifiers: ModLeftWin}},
		{name: "lwin", want: Chord{Modifiers: ModLeftWin}},
		{name: "rmet", want: Chord{Modifiers: ModRightWin}},
		{name: "0", want: NewChord(Key{ScanCode: Digit0})},
		{name: "c", want: NewChord(Key{ScanCode: C})},
		{name: "C", want: NewChord(Key{ScanCode: C})},
		{name: "s", want: NewChord(Key{ScanCode: S})},
		{name: "m", want: NewChord(Key{ScanCode: M})},
		{name: "w", want: NewChord(Key{ScanCode: W})},
		{name: "-", want: NewChord(Key{ScanCode: Minus})},
		{name: "kp-", want: NewChord(Key{ScanCode: NumpadSubtract})},
		{name: "kp+", want: NewChord(Key{ScanCode: NumpadAdd})},
		{name: "volume-up", want: NewChord(Key{VirtualKeyCode: VirtualKeyVolumeUp})},
		{name: "ctrl-shift", want: Chord{Modifiers: ModCtrl | ModShift}},
		{name: "ctrl+shift", want: Chord{Modifiers: ModCtrl | ModShift}},
		{name: "lctl-rctl", want: Chord{Modifiers: ModLeftCtrl | ModRightCtrl}},
		{name: "ctrl-lalt-rwin", want: Chord{Modifiers: ModCtrl | ModLeftAlt | ModRightWin}},
		{name: "ctrl-0", want: NewChord(Key{ScanCode: Digit0}, ModCtrl)},
		{name: "ctrl+shift+0", want: NewChord(Key{ScanCode: Digit0}, ModCtrl, ModShift)},
		{name: "ctrl--", want: NewChord(Key{ScanCode: Minus}, ModCtrl)},
		{name: "ctrl-volume-up", want: NewChord(Key{VirtualKeyCode: VirtualKeyVolumeUp}, ModCtrl)},
		{name: "ctrl-shift-media-play-pause", want: NewChord(Key{VirtualKeyCode: VirtualKeyMediaPlayPause}, ModCtrl, ModShift)},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseShift(tc.name)
			if err != nil {
				t.Fatalf("ParseShift(%q) error = %v", tc.name, err)
			}
			if got != tc.want {
				t.Errorf("ParseShift(%q) = %#v, want %#v", tc.name, got, tc.want)
			}
		})
	}
}

func TestParseShiftErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		wantErr error
	}{
		{name: "", wantErr: ErrInvalidChord},
		{name: "unknown", wantErr: ErrInvalidChord},
		{name: "ctrl-", wantErr: ErrInvalidChord},
		{name: "+ctrl", wantErr: ErrInvalidChord},
		{name: "a-b", wantErr: ErrInvalidChord},
		{name: "c-0", wantErr: ErrInvalidChord},
		{name: "ctrl-unknown", wantErr: ErrInvalidChord},
		{name: "ctrl-shift-unknown", wantErr: ErrInvalidChord},
		{name: "ctrl-ctrl", wantErr: ErrDuplicateModifier},
		{name: "ctrl-lctl", wantErr: ErrDuplicateModifier},
		{name: "lctl-ctrl", wantErr: ErrDuplicateModifier},
		{name: "ctrl-ctrl-0", wantErr: ErrDuplicateModifier},
		{name: "ctrl-lctl-0", wantErr: ErrDuplicateModifier},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseShift(tc.name)
			if !errors.Is(err, tc.wantErr) {
				t.Errorf("ParseShift(%q) error = %v, want %v", tc.name, err, tc.wantErr)
			}
		})
	}
}

func TestModifiersPhysicalAndCovers(t *testing.T) {
	t.Parallel()

	if got := Modifiers(0).Physical(); got != 0 {
		t.Errorf("Modifiers(0).Physical() = %#x, want 0", got)
	}
	if got := (ModRightCtrl | ModShift | ModLeftAlt).Physical(); got != (ModRightCtrl | ModLeftShift | ModLeftAlt) {
		t.Errorf("Physical() = %#x, want %#x", got, ModRightCtrl|ModLeftShift|ModLeftAlt)
	}

	if !ModLeftCtrl.Covers(ModLeftCtrl) {
		t.Error("Covers should match exact physical bit")
	}
	if !ModCtrl.Covers(ModLeftCtrl) || !ModCtrl.Covers(ModRightCtrl) {
		t.Error("ModCtrl should cover left and right Ctrl")
	}
	if !ModShift.Covers(ModLeftShift) || !ModShift.Covers(ModRightShift) {
		t.Error("ModShift should cover left and right Shift")
	}
	if !ModAlt.Covers(ModLeftAlt) || !ModAlt.Covers(ModRightAlt) {
		t.Error("ModAlt should cover left and right Alt")
	}
	if !ModWin.Covers(ModLeftWin) || !ModWin.Covers(ModRightWin) {
		t.Error("ModWin should cover left and right Win")
	}
	if ModLeftCtrl.Covers(ModLeftShift) {
		t.Error("ModLeftCtrl should not cover ModLeftShift")
	}
	if ModLeftCtrl.Covers(0) {
		t.Error("ModLeftCtrl should not cover 0")
	}
}
