package keyboard_test

import (
	"slices"
	"testing"

	"github.com/zakuro9715/DvorakZ/internal/keyboard"
	"github.com/zakuro9715/DvorakZ/internal/keys"
)

func TestNamedActionReload(t *testing.T) {
	cfg := parseConfig(t, `[global.remaps]
a="@emit"
[global.actions]
emit={send-keys="b"}`)
	out := new(recordingOutput)
	k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)
	a, b, c := key(keys.A), key(keys.B), key(keys.C)
	// Mutating the source config only takes effect after an explicit reload.
	cfg.GlobalActions["emit"].Keys[0] = c
	press := func(up bool) {
		t.Helper()
		event := inputEvent(a, up)
		if !up && k.IsPressed(event.Code) {
			event.Kind = keyboard.Repeat
		}
		if handled, err := k.Handle(event); err != nil || !handled {
			t.Fatalf("Handle = %v, %v", handled, err)
		}
	}
	press(false)
	k.ReplaceConfig(cfg)
	// Repeat the held action, then release and press again under the new config.
	press(false)
	press(true)
	press(false)
	press(true)
	want := []keyboard.Event{{Code: keyboard.Code{Key: b}}, {Code: keyboard.Code{Key: b}, Kind: keyboard.Release}, {Code: keyboard.Code{Key: b}}, {Code: keyboard.Code{Key: b}, Kind: keyboard.Release}, {Code: keyboard.Code{Key: c}}, {Code: keyboard.Code{Key: c}, Kind: keyboard.Release}}
	if !slices.Equal(out.events, want) {
		t.Errorf("events = %v, want %v", out.events, want)
	}
}

func TestSimulatedKeyboardRemapsPressedKeyAfterMappingsReload(t *testing.T) {
	t.Parallel()

	cfg := parseConfig(t, `[global.remaps]
a="b"`) // A -> B
	output := new(recordingOutput)
	simulated := keyboard.NewSimulatedKeyboard(cfg, output, keyboard.Intercept)

	// A pressed key keeps its original destination after the mapping reload.
	if handled, err := simulated.Handle(inputEvent(key(0x1E), false)); handled != keyboard.Consume || err != nil { // A
		t.Fatalf("handle key down = (%t, %v), want (true, nil)", handled, err)
	}
	simulated.ReplaceConfig(parseConfig(t, `[global.remaps]
a="c"`)) // A -> C
	if handled, err := simulated.Handle(inputEvent(key(0x1E), true)); handled != keyboard.Consume || err != nil { // A
		t.Fatalf("handle key up = (%t, %v), want (true, nil)", handled, err)
	}

	if got, want := output.events, []keyboard.Event{
		{Code: keyboard.Code{Key: key(0x30)}}, {Code: keyboard.Code{Key: key(0x30)}, Kind: keyboard.Release}, // B
	}; len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("output events = %#v, want %#v", got, want)
	}
}

type restrictedOutput struct {
	recordingOutput
	unavailable keys.Key
}

func (out *restrictedOutput) Resolve(key keys.Key) (keyboard.Code, bool) {
	return keyboard.Code{Key: key}, key != out.unavailable
}

func TestUnsupportedDestinationsPassThrough(t *testing.T) {
	cfg := parseConfig(t, `[meta]
default = "&base"
[src]
def = "a"
[base]
def = "@emit"
remaps = { b = "d" }
[base.actions]
emit = { send-keys = "c d" }`)
	out := &restrictedOutput{unavailable: key(keys.D)}
	k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)

	// Reject the whole action before emitting its first supported key.
	for _, scanCode := range []uint16{keys.A, keys.B} {
		for _, up := range []bool{false, true} {
			event := inputEvent(key(scanCode), up)
			if handled, err := k.Handle(event); handled != keyboard.PassThrough || err != nil || k.IsRemapped(event.Code) {
				t.Fatalf("Handle(%v) = (%t, %v), want passthrough", event, handled, err)
			}
		}
	}
	if len(out.events) != 0 {
		t.Errorf("unsupported destination produced output: %v", out.events)
	}
}
