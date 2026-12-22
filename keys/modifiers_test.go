package keys

import (
	"slices"
	"testing"
)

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

func TestCanonicalsNameAndLookupRoundTrip(t *testing.T) {
	for wantKey, name := range canonical {
		t.Run(name, func(t *testing.T) {
			gotKey, ok := Lookup(name)
			if !ok {
				t.Fatalf("Lookup(%q) failed", name)
			}
			if gotKey != wantKey {
				t.Fatalf("Lookup(%q) = %#v, want %#v", name, gotKey, wantKey)
			}
			if gotName := Name(gotKey); gotName != name {
				t.Errorf("Name(%#v) = %q, want %q", gotKey, gotName, name)
			}
		})
	}
}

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
