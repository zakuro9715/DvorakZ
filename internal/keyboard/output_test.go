package keyboard_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/zakuro9715/DvorakZ/internal/keyboard"
	"github.com/zakuro9715/DvorakZ/internal/keys"
)

func TestSendSequenceStopsAtFailedEvent(t *testing.T) {
	ctrl := key(keys.LeftCtrl)
	a := key(keys.A)
	shift := key(keys.LeftShift)
	cfg := parseConfig(t, `[global.remaps]
b = "@sequence"
[global.actions]
sequence = { send-keys = "ctrl a shift" }`)
	events := []keyboard.Event{
		{Code: keyboard.Code{Key: ctrl}},
		{Code: keyboard.Code{Key: a}},
		{Code: keyboard.Code{Key: a}, Kind: keyboard.Release},
		{Code: keyboard.Code{Key: shift}},
		{Code: keyboard.Code{Key: shift}, Kind: keyboard.Release},
		{Code: keyboard.Code{Key: ctrl}, Kind: keyboard.Release},
	}
	wantErr := errors.New("send event")

	// After a failure, only releases for keys already acquired may follow.
	cleanup := [][]keyboard.Event{nil, {events[5]}, {events[2], events[5]}, {events[5]}, {events[5]}, nil}
	for index, name := range []string{"ctrl down", "a down", "a up", "shift down", "shift up", "ctrl up"} {
		t.Run(name, func(t *testing.T) {
			output := &recordingOutput{err: wantErr, failAt: index + 1}
			simulated := keyboard.NewSimulatedKeyboard(cfg, output, keyboard.Intercept)
			handled, err := simulated.Handle(inputEvent(key(keys.B), false))
			if handled != keyboard.PassThrough || !errors.Is(err, wantErr) {
				t.Fatalf("Handle = (%t, %v), want (false, %v)", handled, err, wantErr)
			}
			if want := slices.Concat(events[:index+1], cleanup[index]); !slices.Equal(output.events, want) {
				t.Errorf("attempted events = %v, want %v", output.events, want)
			}
		})
	}
}

func TestSequenceSharesHeldModifier(t *testing.T) {
	cfg := parseConfig(t, `[global.remaps]
a = "ctrl"
b = "@emit"
[global.actions]
emit = { send-keys = "ctrl c" }`)
	out := new(recordingOutput)
	k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)

	// Hold the modifier through a separate remap while the sequence uses it.
	for _, event := range []keyboard.InputEvent{
		inputEvent(key(keys.A), false),
		inputEvent(key(keys.B), false),
		inputEvent(key(keys.B), true),
		inputEvent(key(keys.A), true),
	} {
		if handled, err := k.Handle(event); handled != keyboard.Consume || err != nil {
			t.Fatalf("Handle = (%t, %v)", handled, err)
		}
	}
	ctrl, c := keyboard.Code{Key: key(keys.LeftCtrl)}, keyboard.Code{Key: key(keys.C)}
	want := []keyboard.Event{{Code: ctrl}, {Code: c}, {Code: c, Kind: keyboard.Release}, {Code: ctrl, Kind: keyboard.Release}}
	if !slices.Equal(out.events, want) {
		t.Errorf("events = %v, want %v", out.events, want)
	}
}

func TestReleaseAllAfterSequenceFailure(t *testing.T) {
	cfg := parseConfig(t, `[global.remaps]
a = "@emit"
[global.actions]
emit = { send-keys = "ctrl c" }`)
	failure := errors.New("output unavailable")
	out := &recordingOutput{err: failure, failAt: 2}
	k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)

	// A failed sequence releases Ctrl before shutdown; shutdown must not release it twice.
	if _, err := k.Handle(inputEvent(key(keys.A), false)); !errors.Is(err, failure) {
		t.Fatalf("Handle error = %v, want %v", err, failure)
	}
	if err := k.ReleaseAll(); err != nil {
		t.Fatal(err)
	}
	ctrl := keyboard.Code{Key: key(keys.LeftCtrl)}
	if len(out.events) != 3 || out.events[2] != (keyboard.Event{Code: ctrl, Kind: keyboard.Release}) || k.IsOutputHeld(ctrl) {
		t.Fatalf("modifier remained held after shutdown: %v", out.events)
	}
}

func TestReleaseAllCanRetryFailedOutput(t *testing.T) {
	cfg := parseConfig(t, `[global.remaps]
a = "b"`)
	failure := errors.New("release failed")
	out := &recordingOutput{err: failure, failAt: 2}
	k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)
	a := inputEvent(key(keys.A), false)

	// Shutdown clears the physical press and retries only the failed synthetic release.
	if handled, err := k.Handle(a); handled != keyboard.Consume || err != nil {
		t.Fatalf("press = (%t, %v)", handled, err)
	}
	if err := k.ReleaseAll(); !errors.Is(err, failure) || k.IsPressed(a.Code) {
		t.Fatalf("first shutdown did not clear the physical press: %v", err)
	}
	for range 2 {
		if err := k.ReleaseAll(); err != nil {
			t.Fatal(err)
		}
	}
	b := keyboard.Code{Key: key(keys.B)}
	want := []keyboard.Event{{Code: b}, {Code: b, Kind: keyboard.Release}, {Code: b, Kind: keyboard.Release}}
	if !slices.Equal(out.events, want) {
		t.Errorf("attempted events = %v, want %v", out.events, want)
	}
}
