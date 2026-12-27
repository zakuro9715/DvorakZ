package keyboard

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/keys"
)

func TestOutputStateNestedSuppressionRefCount(t *testing.T) {
	t.Parallel()

	ctrl := keys.Key{ScanCode: keys.LeftCtrl}
	sink := new(testOutput)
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

func TestUnicodeActionFailures(t *testing.T) {
	keyA, _ := keys.Lookup("a")
	ctrl, _ := keys.Lookup("ctrl")
	ctrlA := keys.NewChord(keyA)
	ctrlA.Modifiers = keys.ModLeftCtrl
	global := config.NewLayer(nil, nil, config.Remaps{
		ctrlA: config.NewInlineActionBinding(config.NewUnicodeAction("é")),
	}, nil)
	releaseCtrl := Event{Key: ctrl, Kind: Release}
	text := Event{Text: "é"}
	for _, tc := range []struct {
		name   string
		failAt int
		want   []Event
	}{
		{"suppress modifier", 1, []Event{releaseCtrl}},
		{"send text", 2, []Event{releaseCtrl, text, {Key: ctrl}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sendErr := errors.New("send failed")
			output := &testOutput{err: sendErr, failAt: tc.failAt}
			k := NewSimulatedKeyboard(config.NewConfig("", global, nil), output)
			_, err := k.Handle(Event{Key: ctrl}, time.Time{})
			require.NoError(t, err)

			disposition, err := k.Handle(Event{Key: keyA}, time.Time{})
			require.ErrorIs(t, err, sendErr)
			assert.Equal(t, PassThrough, disposition)
			assert.Equal(t, tc.want, output.events)
		})
	}
}

func TestEmptyUnicodeActionPassesThrough(t *testing.T) {
	binding := compileBinding(nil, config.ActionScope{}, config.NewInlineActionBinding(config.NewUnicodeAction("")))
	assert.True(t, binding.terminal.passthrough)
}
