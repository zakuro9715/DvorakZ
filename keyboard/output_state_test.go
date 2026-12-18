package keyboard

import (
	"slices"
	"testing"

	"github.com/zakuro9715/DvorakZ/keys"
)

type recordingSink struct {
	events []Event
}

func (s *recordingSink) Send(event Event) error {
	s.events = append(s.events, event)
	return nil
}

func TestOutputStateNestedSuppressionRefCount(t *testing.T) {
	t.Parallel()

	ctrl := keys.Key{ScanCode: keys.LeftCtrl}
	sink := new(recordingSink)
	out := newOutputState(sink)

	if got, err := out.suppressModifiers(0); err != nil || got != nil {
		t.Fatalf("suppressModifiers(0) = (%v, %v), want (nil, nil)", got, err)
	}
	if got := out.passThroughPress(ctrl); got != PassThrough {
		t.Fatalf("passThroughPress(ctrl) = %t, want PassThrough", got)
	}
	first, err := out.suppressModifiers(keys.ModLeftCtrl)
	if err != nil {
		t.Fatal(err)
	}
	second, err := out.suppressModifiers(keys.ModLeftCtrl)
	if err != nil {
		t.Fatal(err)
	}
	if out.suppressed[ctrl] != 2 || out.isOSPressed(ctrl) {
		t.Fatalf("suppressed = %d, isOSPressed = %t, want 2 and false", out.suppressed[ctrl], out.isOSPressed(ctrl))
	}

	if err := out.unsuppressModifiers(second); err != nil {
		t.Fatal(err)
	}
	if out.suppressed[ctrl] != 1 || out.isOSPressed(ctrl) {
		t.Fatalf("after first unsuppress: suppressed = %d, isOSPressed = %t, want 1 and false", out.suppressed[ctrl], out.isOSPressed(ctrl))
	}

	if err := out.unsuppressModifiers(first); err != nil {
		t.Fatal(err)
	}
	if out.suppressed[ctrl] != 0 || !out.isOSPressed(ctrl) {
		t.Fatalf("after second unsuppress: suppressed = %d, isOSPressed = %t, want 0 and true", out.suppressed[ctrl], out.isOSPressed(ctrl))
	}

	want := []Event{
		{Key: ctrl, Kind: Release},
		{Key: ctrl, Kind: Press},
	}
	if !slices.Equal(sink.events, want) {
		t.Errorf("events = %v, want %v", sink.events, want)
	}
}
