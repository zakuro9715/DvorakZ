package keyboard_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/zakuro9715/DvorakZ/internal/config"
	"github.com/zakuro9715/DvorakZ/internal/config/parser"
	"github.com/zakuro9715/DvorakZ/internal/keyboard"
	"github.com/zakuro9715/DvorakZ/internal/keys"
)

func TestSimulatedKeyboardPassesThroughWhenSendKeysFails(t *testing.T) {
	wantErr := errors.New("send event")
	output := &recordingOutput{err: wantErr}
	simulated := keyboard.NewSimulatedKeyboard(
		parseConfig(t, `[global.remaps]
a="@ctrl"
[global.actions]
ctrl={send-keys="ctrl"}`), // A triggers Ctrl.
		output, keyboard.Intercept,
	)

	handled, err := simulated.Handle(inputEvent(key(0x1E), false)) // A
	if handled != keyboard.PassThrough || !errors.Is(err, wantErr) {
		t.Fatalf("handle action = (%t, %v), want (false, %v)", handled, err, wantErr)
	}
	if handled, err := simulated.Handle(inputEvent(key(0x1E), true)); handled != keyboard.PassThrough || err != nil {
		t.Fatalf("handle failed action release = (%t, %v), want (false, nil)", handled, err)
	}
}

func TestSimulatedKeyboardPassesThroughWhenOutputFails(t *testing.T) {
	wantErr := errors.New("send event")
	output := &recordingOutput{err: wantErr}
	simulated := keyboard.NewSimulatedKeyboard(
		parseConfig(t, `[global.remaps]
a="b"`), // A -> B
		output, keyboard.Intercept,
	)

	// An output failure makes the event unhandled while preserving the error.
	handled, err := simulated.Handle(inputEvent(key(0x1E), false)) // A
	if handled != keyboard.PassThrough || !errors.Is(err, wantErr) {
		t.Fatalf("handle key = (%t, %v), want (false, %v)", handled, err, wantErr)
	}
	if len(output.events) != 1 || output.events[0] != (keyboard.Event{Code: keyboard.Code{Key: key(0x30)}}) { // B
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

func parseConfig(t *testing.T, text string) config.Config {
	t.Helper()
	cfg, err := parser.Parse([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func inputEvent(key keys.Key, up bool) keyboard.InputEvent {
	var kind keyboard.EventKind = keyboard.Press
	if up {
		kind = keyboard.Release
	}
	return keyboard.InputEvent{Code: keyboard.Code{Key: key}, Key: key, Kind: kind}
}

func (*recordingOutput) Resolve(key keys.Key) (keyboard.Code, bool) {
	return keyboard.Code{Key: key}, true
}

func TestSyncPressedReconcilesDeviceState(t *testing.T) {
	cfg := parseConfig(t, `[global.remaps]
a = "b"
c = "@emit"
[global.actions]
emit = { send-keys = "d" }`)
	out := new(recordingOutput)
	k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Forward)
	a, b, c, d := key(keys.A), key(keys.B), key(keys.C), key(keys.D)
	first := inputEvent(a, false)
	action := inputEvent(c, false)

	// Recover a remapped press, then replace it with an action found in the next snapshot.
	if err := k.SyncPressed([]keyboard.InputKey{first.InputKey}); err != nil {
		t.Fatal(err)
	}
	if !k.IsPressed(first.Code) || !k.IsRemapped(first.Code) {
		t.Fatal("recovered press is missing its remapping")
	}
	if err := k.SyncPressed([]keyboard.InputKey{action.InputKey}); err != nil {
		t.Fatal(err)
	}
	bCode := keyboard.Code{Key: b}
	dCode := keyboard.Code{Key: d}
	want := []keyboard.Event{{Code: bCode}, {Code: bCode, Kind: keyboard.Release}, {Code: dCode}, {Code: dCode, Kind: keyboard.Release}}
	if !slices.Equal(out.events, want[:2]) || k.IsPressed(first.Code) || !k.IsRemapped(action.Code) {
		t.Fatalf("unexpected state after recovery: %v", out.events)
	}

	// The recovered action runs only when a real repeat arrives.
	action.Kind = keyboard.Repeat
	if handled, err := k.Handle(action); handled != keyboard.Consume || err != nil {
		t.Fatalf("repeat = (%t, %v)", handled, err)
	}
	if !slices.Equal(out.events, want) {
		t.Errorf("events = %v, want %v", out.events, want)
	}
}

func TestSyncPressedCanRetryFailedTransitions(t *testing.T) {
	cfg := parseConfig(t, `[global.remaps]
a = "b"`)
	failure := errors.New("output unavailable")
	input := inputEvent(key(keys.A), false)

	// A failed press leaves no held key, so the same snapshot can be retried.
	out := &recordingOutput{err: failure, failAt: 1}
	k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Forward)
	snapshot := []keyboard.InputKey{input.InputKey}
	if err := k.SyncPressed(snapshot); !errors.Is(err, failure) || k.IsPressed(input.Code) {
		t.Fatalf("failed press left unexpected state: %v", err)
	}
	if err := k.SyncPressed(snapshot); err != nil {
		t.Fatal(err)
	}

	// A failed release keeps the original press until the next snapshot succeeds.
	out.failAt = 3
	if err := k.SyncPressed(nil); !errors.Is(err, failure) || !k.IsPressed(input.Code) {
		t.Fatalf("failed release did not retain the press: %v", err)
	}
	if err := k.SyncPressed(nil); err != nil || k.IsPressed(input.Code) {
		t.Fatalf("release retry retained the press: %v", err)
	}
	b := keyboard.Code{Key: key(keys.B)}
	want := []keyboard.Event{{Code: b}, {Code: b}, {Code: b, Kind: keyboard.Release}, {Code: b, Kind: keyboard.Release}}
	if !slices.Equal(out.events, want) {
		t.Errorf("attempted events = %v, want %v", out.events, want)
	}
}

func TestTapAndRepeat(t *testing.T) {
	cfg := parseConfig(t, `[global.remaps]
a = "b"`)
	out := new(recordingOutput)
	k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)
	a := inputEvent(key(keys.A), false)
	c := inputEvent(key(keys.C), false)
	steps := []struct {
		input keyboard.InputKey
		kind  keyboard.EventKind
		want  bool
	}{
		{a.InputKey, keyboard.Repeat, false}, // No matching press.
		{a.InputKey, keyboard.Tap, true},
		{a.InputKey, keyboard.Press, true},
		{a.InputKey, keyboard.Press, true}, // Duplicate press emits nothing.
		{a.InputKey, keyboard.Repeat, true},
		{a.InputKey, keyboard.Release, true},
		{c.InputKey, keyboard.Press, false},
		{c.InputKey, keyboard.Repeat, false}, // The original repeat passes through.
		{c.InputKey, keyboard.Release, false},
	}
	for _, step := range steps {
		event := keyboard.InputEvent{InputKey: step.input, Kind: step.kind}
		if handled, err := k.Handle(event); bool(handled) != step.want || err != nil {
			t.Fatalf("Handle(%v) = (%t, %v), want (%t, nil)", event, handled, err, step.want)
		}
	}
	b := keyboard.Code{Key: key(keys.B)}
	want := []keyboard.Event{
		{Code: b},
		{Code: b, Kind: keyboard.Release},
		{Code: b},
		{Code: b, Kind: keyboard.Repeat},
		{Code: b, Kind: keyboard.Release},
	}
	if !slices.Equal(out.events, want) || k.IsPressed(a.Code) || k.IsOutputHeld(b) {
		t.Errorf("unexpected output or held state: %v, want %v", out.events, want)
	}
}

func TestTapWhilePhysicalKeyIsHeld(t *testing.T) {
	cfg := parseConfig(t, `[global.remaps]
a = "b"`)
	out := new(recordingOutput)
	k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)
	event := inputEvent(key(keys.A), false)
	// A tap on the same physical code must leave the original B press held.
	for _, kind := range []keyboard.EventKind{keyboard.Press, keyboard.Tap, keyboard.Repeat, keyboard.Release} {
		event.Kind = kind
		if disposition, err := k.Handle(event); disposition != keyboard.Consume || err != nil {
			t.Fatalf("Handle(%v) = (%v, %v)", kind, disposition, err)
		}
	}
	b := keyboard.Code{Key: key(keys.B)}
	want := []keyboard.Event{{Code: b}, {Code: b, Kind: keyboard.Repeat}, {Code: b, Kind: keyboard.Release}}
	if !slices.Equal(out.events, want) {
		t.Fatalf("events = %v, want %v", out.events, want)
	}
}

func TestLayerSwitchTapAndSyncPressed(t *testing.T) {
	cfg := parseConfig(t, `
[meta]
default = "&first"
[src]
def = ["a"]
[first]
def = ["b"]
[second]
def = ["c"]
[global.actions]
to-second = { layer-switch = "second" }
[global.remaps]
1 = "@to-second"
`)
	out := new(recordingOutput)
	k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)
	a, b, c, one := key(keys.A), key(keys.B), key(keys.C), key(keys.Digit1)

	// Recovering a held layer-switch key via SyncPressed must not trigger the switch.
	if err := k.SyncPressed([]keyboard.InputKey{{Code: keyboard.Code{Key: one}, Key: one}}); err != nil { // 1
		t.Fatal(err)
	}
	if handled, err := k.Handle(keyboard.InputEvent{Code: keyboard.Code{Key: one}, Key: one, Kind: keyboard.Repeat}); handled != keyboard.Consume || err != nil {
		t.Fatalf("repeat after recovery = (%t, %v)", handled, err)
	}
	if handled, err := k.Handle(inputEvent(one, true)); handled != keyboard.Consume || err != nil { // 1
		t.Fatalf("release after recovery = (%t, %v)", handled, err)
	}
	for _, up := range []bool{false, true} {
		if handled, err := k.Handle(inputEvent(a, up)); handled != keyboard.Consume || err != nil { // A
			t.Fatalf("a before tap = (%t, %v)", handled, err)
		}
	}

	// A Tap event switches to "second" and consumes the tap.
	if handled, err := k.Handle(keyboard.InputEvent{Code: keyboard.Code{Key: one}, Key: one, Kind: keyboard.Tap}); handled != keyboard.Consume || err != nil { // 1
		t.Fatalf("tap = (%t, %v)", handled, err)
	}
	for _, up := range []bool{false, true} {
		if handled, err := k.Handle(inputEvent(a, up)); handled != keyboard.Consume || err != nil { // A
			t.Fatalf("a after tap = (%t, %v)", handled, err)
		}
	}

	want := []keyboard.Event{
		{Code: keyboard.Code{Key: b}},
		{Code: keyboard.Code{Key: b}, Kind: keyboard.Release},
		{Code: keyboard.Code{Key: c}},
		{Code: keyboard.Code{Key: c}, Kind: keyboard.Release},
	}
	if !slices.Equal(out.events, want) {
		t.Errorf("events = %v, want %v", out.events, want)
	}
}

func TestLayerSwitchForwardMode(t *testing.T) {
	cfg := parseConfig(t, `
[meta]
default = "&first"
[src]
def = ["a"]
[first]
def = ["b"]
[second]
def = ["c"]
[global.actions]
to-second = { layer-switch = "second" }
[global.remaps]
1 = "@to-second"
`)
	out := new(recordingOutput)
	k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Forward)
	a, c, one := key(keys.A), key(keys.C), key(keys.Digit1)

	// In Forward mode, layer-switch press, repeat, release, and tap are consumed without forwarding the trigger key.
	for _, kind := range []keyboard.EventKind{keyboard.Press, keyboard.Repeat, keyboard.Release, keyboard.Tap} {
		if handled, err := k.Handle(keyboard.InputEvent{Code: keyboard.Code{Key: one}, Key: one, Kind: kind}); handled != keyboard.Consume || err != nil { // 1
			t.Fatalf("Handle(%v) = (%t, %v), want Consume", kind, handled, err)
		}
	}
	for _, up := range []bool{false, true} {
		if handled, err := k.Handle(inputEvent(a, up)); handled != keyboard.Consume || err != nil { // A
			t.Fatalf("a handle = (%t, %v)", handled, err)
		}
	}
	want := []keyboard.Event{{Code: keyboard.Code{Key: c}}, {Code: keyboard.Code{Key: c}, Kind: keyboard.Release}}
	if !slices.Equal(out.events, want) {
		t.Errorf("events = %v, want %v", out.events, want)
	}
}

func TestMultiActionSendFailureAbortsSubsequentSteps(t *testing.T) {
	cfg := parseConfig(t, `
[meta]
default = "&first"
[src]
def = ["a"]
[first]
def = ["b"]
[second]
def = ["c"]
[global.actions]
emit-and-switch = [ { send-keys = "x" }, { layer-switch = "second" } ]
[global.remaps]
1 = "@emit-and-switch"
`)
	wantErr := errors.New("send event")
	out := &recordingOutput{err: wantErr, failAt: 1}
	k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)
	a, b, one := key(keys.A), key(keys.B), key(keys.Digit1)

	// A send failure in an earlier step aborts the multi-action before the trailing layer-switch commits.
	if handled, err := k.Handle(inputEvent(one, false)); handled != keyboard.PassThrough || !errors.Is(err, wantErr) { // 1
		t.Fatalf("Handle(1 down) = (%t, %v), want (false, %v)", handled, err, wantErr)
	}
	if handled, err := k.Handle(inputEvent(one, true)); handled != keyboard.PassThrough || err != nil { // 1
		t.Fatalf("Handle(1 up) = (%t, %v), want (false, nil)", handled, err)
	}
	out.err = nil
	out.events = nil
	for _, up := range []bool{false, true} {
		if handled, err := k.Handle(inputEvent(a, up)); handled != keyboard.Consume || err != nil { // A
			t.Fatalf("Handle(a) = (%t, %v)", handled, err)
		}
	}
	want := []keyboard.Event{{Code: keyboard.Code{Key: b}}, {Code: keyboard.Code{Key: b}, Kind: keyboard.Release}}
	if !slices.Equal(out.events, want) {
		t.Errorf("events = %v, want %v", out.events, want)
	}
}

func TestMultiActionTapAndSyncPressed(t *testing.T) {
	cfg := parseConfig(t, `
[meta]
default = "&first"
[src]
def = ["a"]
[first]
def = ["b"]
[second]
def = ["c"]
[global.actions]
switch-and-emit = [ { layer-switch = "second" }, { send-keys = "x" } ]
[global.remaps]
1 = "@switch-and-emit"
`)
	out := new(recordingOutput)
	k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)
	a, b, c, x, one := key(keys.A), key(keys.B), key(keys.C), key(keys.X), key(keys.Digit1)

	// Recovering a held multi-action does not switch layers or emit keys; repeating emits send-keys without switching layers.
	if err := k.SyncPressed([]keyboard.InputKey{{Code: keyboard.Code{Key: one}, Key: one}}); err != nil { // 1
		t.Fatal(err)
	}
	if handled, err := k.Handle(keyboard.InputEvent{Code: keyboard.Code{Key: one}, Key: one, Kind: keyboard.Repeat}); handled != keyboard.Consume || err != nil { // 1
		t.Fatalf("repeat after recovery = (%t, %v)", handled, err)
	}
	if handled, err := k.Handle(inputEvent(one, true)); handled != keyboard.Consume || err != nil { // 1
		t.Fatalf("release after recovery = (%t, %v)", handled, err)
	}
	for _, up := range []bool{false, true} {
		if handled, err := k.Handle(inputEvent(a, up)); handled != keyboard.Consume || err != nil { // A
			t.Fatalf("a before tap = (%t, %v)", handled, err)
		}
	}

	// A Tap event runs both the layer-switch and send-keys steps in order.
	if handled, err := k.Handle(keyboard.InputEvent{Code: keyboard.Code{Key: one}, Key: one, Kind: keyboard.Tap}); handled != keyboard.Consume || err != nil { // 1
		t.Fatalf("tap = (%t, %v)", handled, err)
	}
	for _, up := range []bool{false, true} {
		if handled, err := k.Handle(inputEvent(a, up)); handled != keyboard.Consume || err != nil { // A
			t.Fatalf("a after tap = (%t, %v)", handled, err)
		}
	}

	want := []keyboard.Event{
		{Code: keyboard.Code{Key: x}},
		{Code: keyboard.Code{Key: x}, Kind: keyboard.Release},
		{Code: keyboard.Code{Key: b}},
		{Code: keyboard.Code{Key: b}, Kind: keyboard.Release},
		{Code: keyboard.Code{Key: x}},
		{Code: keyboard.Code{Key: x}, Kind: keyboard.Release},
		{Code: keyboard.Code{Key: c}},
		{Code: keyboard.Code{Key: c}, Kind: keyboard.Release},
	}
	if !slices.Equal(out.events, want) {
		t.Errorf("events = %v, want %v", out.events, want)
	}
}
