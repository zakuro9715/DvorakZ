package keyboard_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/zakuro9715/DvorakZ/internal/keyboard"
	"github.com/zakuro9715/DvorakZ/internal/keys"
)

func TestSimulatedKeyboardRemapsPressedKeyAfterMappingsReload(t *testing.T) {
	t.Parallel()

	mappings := keyboard.NewMappings(map[keys.Key]keys.Key{key(0x1E): key(0x30)}) // A -> B
	output := new(recordingOutput)
	simulated := keyboard.NewSimulatedKeyboard(mappings, output)

	// A pressed key keeps its original destination after the mapping reload.
	if handled, err := simulated.Handle(keyboard.Event{Key: key(0x1E)}); !handled || err != nil { // A
		t.Fatalf("handle key down = (%t, %v), want (true, nil)", handled, err)
	}
	mappings.Replace(map[keys.Key]keys.Key{key(0x1E): key(0x2E)})                                              // A -> C
	if handled, err := simulated.Handle(keyboard.Event{Key: key(0x1E), KeyUp: true}); !handled || err != nil { // A
		t.Fatalf("handle key up = (%t, %v), want (true, nil)", handled, err)
	}

	if got, want := output.events, []keyboard.Event{
		{Key: key(0x30)}, {Key: key(0x30), KeyUp: true}, // B
	}; len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("output events = %#v, want %#v", got, want)
	}
}

func TestSimulatedKeyboardPassesThroughWhenSendKeysFails(t *testing.T) {
	wantErr := errors.New("send event")
	output := &recordingOutput{err: wantErr}
	simulated := keyboard.NewSimulatedKeyboard(
		keyboard.NewMappingsWithActions(nil, nil, map[keys.Key][]keys.Key{key(0x1E): {key(0x1D)}}), // A triggers Ctrl.
		output,
	)

	handled, err := simulated.Handle(keyboard.Event{Key: key(0x1E)}) // A
	if handled || !errors.Is(err, wantErr) {
		t.Fatalf("handle action = (%t, %v), want (false, %v)", handled, err, wantErr)
	}
	if handled, err := simulated.Handle(keyboard.Event{Key: key(0x1E), KeyUp: true}); handled || err != nil {
		t.Fatalf("handle failed action release = (%t, %v), want (false, nil)", handled, err)
	}
}

func TestSendSequenceStopsAtFailedEvent(t *testing.T) {
	ctrl := key(keys.LeftCtrl)
	a := key(keys.A)
	shift := key(keys.LeftShift)
	sequence := []keys.Key{ctrl, a, shift}
	events := []keyboard.Event{
		{Key: ctrl},
		{Key: a},
		{Key: a, KeyUp: true},
		{Key: shift},
		{Key: shift, KeyUp: true},
		{Key: ctrl, KeyUp: true},
	}
	wantErr := errors.New("send event")

	// Inject a failure at each event and verify that no later event is attempted.
	for index, name := range []string{"ctrl down", "a down", "a up", "shift down", "shift up", "ctrl up"} {
		t.Run(name, func(t *testing.T) {
			output := &recordingOutput{err: wantErr, failAt: index + 1}
			if err := keyboard.SendSequence(output, sequence); !errors.Is(err, wantErr) {
				t.Fatalf("SendSequence error = %v, want %v", err, wantErr)
			}
			if want := events[:index+1]; !slices.Equal(output.events, want) {
				t.Errorf("attempted events = %v, want %v", output.events, want)
			}
		})
	}
}

func TestSimulatedKeyboardPassesThroughWhenOutputFails(t *testing.T) {
	wantErr := errors.New("send event")
	output := &recordingOutput{err: wantErr}
	simulated := keyboard.NewSimulatedKeyboard(
		keyboard.NewMappings(map[keys.Key]keys.Key{key(0x1E): key(0x30)}), // A -> B
		output,
	)

	// An output failure makes the event unhandled while preserving the error.
	handled, err := simulated.Handle(keyboard.Event{Key: key(0x1E)}) // A
	if handled || !errors.Is(err, wantErr) {
		t.Fatalf("handle key = (%t, %v), want (false, %v)", handled, err, wantErr)
	}
	if len(output.events) != 1 || output.events[0] != (keyboard.Event{Key: key(0x30)}) { // B
		t.Errorf("output events = %#v, want B down", output.events)
	}
}

type recordingOutput struct {
	events []keyboard.Event
	err    error
	failAt int
}

func key(scanCode uint16) keys.Key {
	return keys.Key{ScanCode: scanCode}
}

func (output *recordingOutput) Send(event keyboard.Event) error {
	output.events = append(output.events, event)
	if output.failAt != 0 && len(output.events) != output.failAt {
		return nil
	}
	return output.err
}
