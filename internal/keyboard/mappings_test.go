package keyboard

import (
	"maps"
	"slices"
	"testing"

	"github.com/zakuro9715/DvorakZ/internal/keys"
)

func TestMappingsReplaceCopiesAndSwapsMap(t *testing.T) {
	initial := map[keys.Key]keys.Key{key(1): key(2)}
	mappings := NewMappings(initial)
	initial[key(1)] = key(3)

	if got := mappings.Load()[key(1)]; got != key(2) {
		t.Fatalf("initial mapping = %#v, want 2", got)
	}

	replacement := map[keys.Key]keys.Key{key(1): key(4)}
	mappings.Replace(replacement)
	replacement[key(1)] = key(5)

	if got := mappings.Load()[key(1)]; got != key(4) {
		t.Fatalf("replacement mapping = %#v, want 4", got)
	}
}

func TestMappingsStageSnapshot(t *testing.T) {
	a, b, c, d := key(keys.A), key(keys.B), key(keys.C), key(keys.D)
	sequence := []keys.Key{c}
	first := map[keys.Key]StageMapping{
		a: {Destination: b},
		d: {SendKeys: sequence},
	}
	var mappings Mappings
	mappings.ReplaceStages([]MappingStage{
		{Mappings: first},
		{Mappings: map[keys.Key]StageMapping{
			b: {Passthrough: true},
		}},
	})

	// Mutating the source table and action after installation must leave the snapshot intact.
	delete(first, a)
	sequence[0] = b
	action, ok := mappings.Resolve(d)
	if !ok || !slices.Equal(action.SendKeys, []keys.Key{c}) {
		t.Fatalf("Resolve(D) = (%+v, %t), want a sequence containing C", action, ok)
	}
	action.SendKeys[0] = a
	again, ok := mappings.Resolve(d)
	if !ok || !slices.Equal(again.SendKeys, []keys.Key{c}) {
		t.Errorf("Resolve(D) after modifying result = (%+v, %t), want a sequence containing C", again, ok)
	}

	// A passthrough stage preserves an earlier destination, and Load includes only direct remaps.
	if got, want := mappings.Load(), map[keys.Key]keys.Key{a: b}; !maps.Equal(got, want) {
		t.Errorf("Load() = %v, want %v", got, want)
	}
}

func key(scanCode uint16) keys.Key {
	return keys.Key{ScanCode: scanCode}
}
