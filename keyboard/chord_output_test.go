package keyboard

import (
	"errors"
	"slices"
	"testing"

	"github.com/zakuro9715/DvorakZ/keys"
)

func TestExpandHoldChords(t *testing.T) {
	t.Parallel()

	a, b := keys.Key{ScanCode: keys.A}, keys.Key{ScanCode: keys.B}
	ctrl := keys.Key{ScanCode: keys.LeftCtrl}
	shift := keys.Key{ScanCode: keys.LeftShift}
	rshift := keys.Key{ScanCode: keys.RightShift}

	tests := []struct {
		name   string
		chords []keys.Chord
		want   []keys.Key
	}{
		{"plain", []keys.Chord{keys.NewChord(a)}, []keys.Key{a}},
		{"shifted", []keys.Chord{keys.NewChord(a, keys.ModShift)}, []keys.Key{shift, a}},
		{"shared shift", []keys.Chord{keys.NewChord(a, keys.ModShift), keys.NewChord(b, keys.ModShift)}, []keys.Key{shift, a, b}},
		{"explicit shift", []keys.Chord{keys.NewChord(shift), keys.NewChord(a, keys.ModShift)}, []keys.Key{shift, a}},
		{"explicit right shift", []keys.Chord{keys.NewChord(rshift), keys.NewChord(a, keys.ModShift)}, []keys.Key{rshift, a}},
		{"partially held", []keys.Chord{keys.NewChord(ctrl), keys.NewChord(a, keys.ModCtrl, keys.ModShift)}, []keys.Key{ctrl, shift, a}},
		{"repeated key", []keys.Chord{keys.NewChord(a), keys.NewChord(a)}, []keys.Key{a, a}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			if got := expandHoldChords(test.chords); !slices.Equal(got, test.want) {
				t.Errorf("expandHoldChords() = %v, want %v", got, test.want)
			}
		})
	}
}

type failingSink struct {
	events []Event
	failAt map[int]bool
}

func (s *failingSink) Send(event Event) error {
	s.events = append(s.events, event)
	if s.failAt[len(s.events)] {
		return errors.New("send failed")
	}
	return nil
}

func TestTapChordModifierPressFailureReleasesPressedModifiers(t *testing.T) {
	t.Parallel()

	a := keys.Key{ScanCode: keys.A}
	ctrl := keys.Key{ScanCode: keys.LeftCtrl}
	shift := keys.Key{ScanCode: keys.LeftShift}
	sink := &failingSink{failAt: map[int]bool{2: true}}
	out := newOutputState(sink)

	if err := out.tapChord(keys.NewChord(a, keys.ModCtrl, keys.ModShift)); err == nil {
		t.Fatal("tapChord() = nil, want error")
	}
	want := []Event{
		{Key: ctrl, Kind: Press},
		{Key: shift, Kind: Press},
		{Key: ctrl, Kind: Release},
	}
	if !slices.Equal(sink.events, want) {
		t.Errorf("events = %v, want %v", sink.events, want)
	}
}

func TestTapChordSuppressedModifierFailures(t *testing.T) {
	t.Parallel()

	a := keys.Key{ScanCode: keys.A}
	shift := keys.Key{ScanCode: keys.LeftShift}
	chord := keys.NewChord(a, keys.ModShift)

	t.Run("press", func(t *testing.T) {
		t.Parallel()

		sink := &failingSink{failAt: map[int]bool{1: true}}
		out := newOutputState(sink)
		out.suppressed[shift] = 1
		if err := out.tapChord(chord); err == nil {
			t.Fatal("tapChord() = nil, want error")
		}
		if len(sink.events) != 1 || out.emitted[shift] {
			t.Errorf("events = %v, emitted = %v, want one event and no emitted shift", sink.events, out.emitted)
		}
	})

	t.Run("release", func(t *testing.T) {
		t.Parallel()

		sink := &failingSink{failAt: map[int]bool{4: true}}
		out := newOutputState(sink)
		out.suppressed[shift] = 1
		if err := out.tapChord(chord); err == nil {
			t.Fatal("tapChord() = nil, want error")
		}
		if !out.emitted[shift] {
			t.Error("emitted[shift] = false, want true so ReleaseAll can release it")
		}
	})
}
