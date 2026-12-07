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

	// A failed release keeps output ownership until the next snapshot succeeds.
	out.failAt = 3
	if err := k.SyncPressed(nil); !errors.Is(err, failure) || k.IsPressed(input.Code) {
		t.Fatalf("failed release reported the input as pressed or returned the wrong error: %v", err)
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

func TestSyncPressedContinuesCleanupAfterReleaseFailures(t *testing.T) {
	cfg := parseConfig(t, `[global.remaps]
x = "@emit"
[global.actions]
emit = { send-keys = "ctrl" }`)
	pendingErr := errors.New("pending release failed")
	firstErr := errors.New("first snapshot release failed")
	secondErr := errors.New("second snapshot release failed")
	out := &rollbackOutput{failures: map[int]error{
		2: pendingErr, 3: pendingErr, 7: pendingErr, 8: firstErr, 9: secondErr,
	}}
	k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Forward)
	if _, err := k.Handle(inputEvent(key(keys.X), false)); !errors.Is(err, pendingErr) {
		t.Fatalf("initial action error = %v, want %v", err, pendingErr)
	}
	pressed := []uint16{keys.A, keys.B, keys.C}
	for _, scanCode := range pressed {
		event := inputEvent(key(scanCode), false)
		if _, err := k.Handle(event); err != nil {
			t.Fatal(err)
		}
	}
	next := inputEvent(key(keys.D), false).InputKey
	snapshot := []keyboard.InputKey{next}
	err := k.SyncPressed(snapshot)
	if !errors.Is(err, pendingErr) || !errors.Is(err, firstErr) || !errors.Is(err, secondErr) {
		t.Fatalf("cleanup error = %v, want all three release failures", err)
	}
	if len(out.events) != 10 || k.IsPressed(next.Code) {
		t.Fatalf("cleanup should attempt every release and defer the new press: %v", out.events)
	}
	if err := k.SyncPressed(snapshot); err != nil {
		t.Fatal(err)
	}
	for _, scanCode := range pressed {
		code := keyboard.Code{Key: key(scanCode)}
		if k.IsPressed(code) {
			t.Errorf("key %v still pressed after retry", code)
		}
	}
	if !k.IsPressed(next.Code) {
		t.Error("new key was not recovered after cleanup succeeded")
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
default = "first"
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
default = "first"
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
default = "first"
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
default = "first"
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

func TestKeysActionSingleIdentityAndMultiTapRepeat(t *testing.T) {
	cfg := parseConfig(t, `
[global.actions]
self-a = "a"
abc = "a b c"

[global.remaps]
a = "@self-a"
x = "@abc"
`)
	out := new(recordingOutput)
	k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)
	a, b, c, x := key(keys.A), key(keys.B), key(keys.C), key(keys.X)

	// Single-key identity action passes through in Intercept mode, matching remap behavior.
	for _, kind := range []keyboard.EventKind{keyboard.Press, keyboard.Repeat, keyboard.Release, keyboard.Tap} {
		if handled, err := k.Handle(keyboard.InputEvent{Code: keyboard.Code{Key: a}, Key: a, Kind: kind}); handled != keyboard.PassThrough || err != nil {
			t.Fatalf("self-a Handle(%v) = (%t, %v), want passthrough", kind, handled, err)
		}
	}
	if len(out.events) != 0 {
		t.Fatalf("self-a emitted events: %v", out.events)
	}

	// Multi-key Tap presses in order and releases in reverse order; Repeat repeats every key in order.
	for _, kind := range []keyboard.EventKind{keyboard.Tap, keyboard.Press, keyboard.Repeat, keyboard.Release} {
		if handled, err := k.Handle(keyboard.InputEvent{Code: keyboard.Code{Key: x}, Key: x, Kind: kind}); handled != keyboard.Consume || err != nil {
			t.Fatalf("abc Handle(%v) = (%t, %v), want consume", kind, handled, err)
		}
	}
	aCode, bCode, cCode := keyboard.Code{Key: a}, keyboard.Code{Key: b}, keyboard.Code{Key: c}
	want := []keyboard.Event{
		{Code: aCode},
		{Code: bCode},
		{Code: cCode},
		{Code: cCode, Kind: keyboard.Release},
		{Code: bCode, Kind: keyboard.Release},
		{Code: aCode, Kind: keyboard.Release},
		{Code: aCode},
		{Code: bCode},
		{Code: cCode},
		{Code: aCode, Kind: keyboard.Repeat},
		{Code: bCode, Kind: keyboard.Repeat},
		{Code: cCode, Kind: keyboard.Repeat},
		{Code: cCode, Kind: keyboard.Release},
		{Code: bCode, Kind: keyboard.Release},
		{Code: aCode, Kind: keyboard.Release},
	}
	if !slices.Equal(out.events, want) {
		t.Errorf("events = %v, want %v", out.events, want)
	}
}

func TestKeysActionSyncPressedAndReleaseRetry(t *testing.T) {
	cfg := parseConfig(t, `
[global.actions]
abc = "a b c"

[global.remaps]
x = "@abc"
`)
	failure := errors.New("release failed")
	// Events: 1=a:down, 2=b:down, 3=c:down, 4=c:up, 5=b:up (fails), 6=b:up (retry), 7=a:up.
	out := &recordingOutput{err: failure, failAt: 5}
	k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)
	x := inputEvent(key(keys.X), false)

	if err := k.SyncPressed([]keyboard.InputKey{x.InputKey}); err != nil {
		t.Fatal(err)
	}
	if !k.IsPressed(x.Code) || !k.IsRemapped(x.Code) {
		t.Fatal("recovered multi-key keys action is not pressed/remapped")
	}

	// Failed release on B leaves [A, B] held. Retrying releases B and A without re-releasing C.
	if err := k.SyncPressed(nil); !errors.Is(err, failure) || k.IsPressed(x.Code) {
		t.Fatalf("failed release = %v, pressed = %t", err, k.IsPressed(x.Code))
	}
	if err := k.SyncPressed(nil); err != nil || k.IsPressed(x.Code) {
		t.Fatalf("retry release = %v, pressed = %t", err, k.IsPressed(x.Code))
	}
	aCode, bCode, cCode := keyboard.Code{Key: key(keys.A)}, keyboard.Code{Key: key(keys.B)}, keyboard.Code{Key: key(keys.C)}
	want := []keyboard.Event{
		{Code: aCode},
		{Code: bCode},
		{Code: cCode},
		{Code: cCode, Kind: keyboard.Release},
		{Code: bCode, Kind: keyboard.Release},
		{Code: bCode, Kind: keyboard.Release},
		{Code: aCode, Kind: keyboard.Release},
	}
	if !slices.Equal(out.events, want) {
		t.Errorf("events = %v, want %v", out.events, want)
	}
}

func TestMultiActionWithKeysActionTapSyncPressedAndRepeatError(t *testing.T) {
	cfg := parseConfig(t, `
[meta]
default = "first"
[src]
def = ["a"]
[first]
def = ["b"]
[second]
def = ["c"]
[global.actions]
combo = ["ctrl", { send-keys = "x" }, { layer-switch = "second" }]
[global.remaps]
1 = "@combo"
`)
	out := new(recordingOutput)
	k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)
	one, ctrl, x := key(keys.Digit1), key(keys.LeftCtrl), key(keys.X)
	oneInput := keyboard.InputKey{Code: keyboard.Code{Key: one}, Key: one}

	// SyncPressed skips running the multi-action; Repeat runs send-keys without emitting unheld ctrl repeats.
	if err := k.SyncPressed([]keyboard.InputKey{oneInput}); err != nil {
		t.Fatal(err)
	}
	if handled, err := k.Handle(keyboard.InputEvent{InputKey: oneInput, Kind: keyboard.Repeat}); handled != keyboard.Consume || err != nil {
		t.Fatalf("repeat after recovery = (%t, %v)", handled, err)
	}
	if handled, err := k.Handle(inputEvent(one, true)); handled != keyboard.Consume || err != nil {
		t.Fatalf("release after recovery = (%t, %v)", handled, err)
	}

	// Tap presses ctrl, taps x, switches layer, and releases ctrl.
	if handled, err := k.Handle(keyboard.InputEvent{InputKey: oneInput, Kind: keyboard.Tap}); handled != keyboard.Consume || err != nil {
		t.Fatalf("tap = (%t, %v)", handled, err)
	}
	ctrlCode, xCode := keyboard.Code{Key: ctrl}, keyboard.Code{Key: x}
	want := []keyboard.Event{
		{Code: xCode},
		{Code: xCode, Kind: keyboard.Release},
		{Code: ctrlCode},
		{Code: xCode},
		{Code: xCode, Kind: keyboard.Release},
		{Code: ctrlCode, Kind: keyboard.Release},
	}
	if !slices.Equal(out.events, want) {
		t.Fatalf("events = %v, want %v", out.events, want)
	}

	// A repeat error while holding a keys action inside multi-action retains the pressed state so release frees ctrl.
	failure := errors.New("repeat failed")
	out.events = nil
	out.err = failure
	out.failAt = 4 // 1=ctrl:down, 2=x:down, 3=x:up, 4=ctrl:repeat (fails)
	if handled, err := k.Handle(inputEvent(one, false)); handled != keyboard.Consume || err != nil {
		t.Fatalf("press = (%t, %v)", handled, err)
	}
	if handled, err := k.Handle(keyboard.InputEvent{InputKey: oneInput, Kind: keyboard.Repeat}); handled != keyboard.Consume || !errors.Is(err, failure) {
		t.Fatalf("repeat = (%t, %v), want consume with error", handled, err)
	}

	if !k.IsPressed(oneInput.Code) {
		t.Fatal("pressed state dropped while ctrl remained held")
	}
	if handled, err := k.Handle(inputEvent(one, true)); handled != keyboard.Consume || err != nil {
		t.Fatalf("release after repeat error = (%t, %v)", handled, err)
	}
	if k.IsOutputHeld(ctrlCode) {
		t.Fatal("ctrl remained held after release")
	}
}

func TestTapDoesNotCommitLayerBeforeCleanup(t *testing.T) {
	cfg := parseConfig(t, `
[meta]
default = "first"
[src]
def = ["a"]
[first]
def = ["b"]
[second]
def = ["c"]
[global.actions]
combo = ["ctrl", { layer-switch = "second" }]
[global.remaps]
1 = "@combo"
`)
	failure := errors.New("release failed")
	out := &recordingOutput{err: failure, failAt: 2}
	k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)
	one := inputEvent(key(keys.Digit1), false)
	one.Kind = keyboard.Tap

	if handled, err := k.Handle(one); handled != keyboard.PassThrough || !errors.Is(err, failure) {
		t.Fatalf("tap = (%t, %v), want passthrough with %v", handled, err, failure)
	}

	out.err = nil
	out.failAt = 0
	if handled, err := k.Handle(inputEvent(one.Key, true)); handled != keyboard.PassThrough || err != nil {
		t.Fatalf("cleanup = (%t, %v), want passthrough", handled, err)
	}

	out.events = nil
	a := inputEvent(key(keys.A), false)
	aRelease := inputEvent(a.Key, true)
	if handled, err := k.Handle(a); handled != keyboard.Consume || err != nil {
		t.Fatalf("first-layer press = (%t, %v)", handled, err)
	}
	if handled, err := k.Handle(aRelease); handled != keyboard.Consume || err != nil {
		t.Fatalf("first-layer release = (%t, %v)", handled, err)
	}
	want := []keyboard.Event{
		{Code: keyboard.Code{Key: key(keys.B)}},
		{Code: keyboard.Code{Key: key(keys.B)}, Kind: keyboard.Release},
	}
	if !slices.Equal(out.events, want) {
		t.Fatalf("events = %v, want %v", out.events, want)
	}
}

const passthroughTestConfig = `
[meta]
default = "layer"
[global.actions]
pass = "passthrough"
[global.remaps]
a = "@pass"
c = "d"
[src]
def = ["a", "d"]
[layer]
def = ["x", "@pass"]
remaps = { d = "e" }
`

func TestPassthroughInterceptMode(t *testing.T) {
	cfg := parseConfig(t, passthroughTestConfig)
	a, c, d := key(keys.A), key(keys.C), key(keys.D)
	aCode, cCode, dCode := keyboard.Code{Key: a}, keyboard.Code{Key: c}, keyboard.Code{Key: d}
	out := new(recordingOutput)
	k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)

	// Direct passthrough in Intercept mode returns PassThrough without emitting synthetic events.
	for _, kind := range []keyboard.EventKind{keyboard.Press, keyboard.Repeat, keyboard.Release, keyboard.Tap} {
		event := keyboard.InputEvent{Code: aCode, Key: a, Kind: kind} // A
		if handled, err := k.Handle(event); handled != keyboard.PassThrough || err != nil {
			t.Fatalf("Handle(A, %v) = (%t, %v), want PassThrough", kind, handled, err)
		}
		if k.IsRemapped(aCode) {
			t.Fatalf("IsRemapped(A) = true after %v, want false", kind)
		}
	}
	if len(out.events) != 0 {
		t.Fatalf("direct passthrough emitted events: %v", out.events)
	}

	// Earlier-stage remap (C -> D) into passthrough stays remapped and consumes physical C.
	for _, kind := range []keyboard.EventKind{keyboard.Press, keyboard.Repeat, keyboard.Release, keyboard.Tap} {
		event := keyboard.InputEvent{Code: cCode, Key: c, Kind: kind} // C
		if handled, err := k.Handle(event); handled != keyboard.Consume || err != nil {
			t.Fatalf("Handle(C, %v) = (%t, %v), want Consume", kind, handled, err)
		}
		if kind == keyboard.Press && !k.IsRemapped(cCode) {
			t.Fatal("IsRemapped(C) = false while held, want true")
		}
	}
	want := []keyboard.Event{
		{Code: dCode, Kind: keyboard.Press},
		{Code: dCode, Kind: keyboard.Repeat},
		{Code: dCode, Kind: keyboard.Release},
		{Code: dCode, Kind: keyboard.Press},
		{Code: dCode, Kind: keyboard.Release},
	}
	if !slices.Equal(out.events, want) {
		t.Errorf("events = %v, want %v", out.events, want)
	}
}

func TestPassthroughForwardMode(t *testing.T) {
	cfg := parseConfig(t, passthroughTestConfig)
	a := key(keys.A)
	aCode := keyboard.Code{Key: a}
	out := new(recordingOutput)
	k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Forward)

	// In Forward mode, passthrough forwards press, repeat, release, and tap of the original key.
	for _, kind := range []keyboard.EventKind{keyboard.Press, keyboard.Repeat, keyboard.Release, keyboard.Tap} {
		event := keyboard.InputEvent{Code: aCode, Key: a, Kind: kind} // A
		if handled, err := k.Handle(event); handled != keyboard.Consume || err != nil {
			t.Fatalf("Handle(A, %v) = (%t, %v), want Consume", kind, handled, err)
		}
	}

	// SyncPressed recovers and releases a held passthrough key without marking it remapped.
	if err := k.SyncPressed([]keyboard.InputKey{{Code: aCode, Key: a}}); err != nil { // A
		t.Fatalf("SyncPressed(A) error = %v", err)
	}
	if !k.IsPressed(aCode) || k.IsRemapped(aCode) {
		t.Fatalf("recovered A state: pressed=%t remapped=%t, want true/false", k.IsPressed(aCode), k.IsRemapped(aCode))
	}
	if err := k.SyncPressed(nil); err != nil {
		t.Fatalf("SyncPressed(nil) error = %v", err)
	}

	want := []keyboard.Event{
		{Code: aCode, Kind: keyboard.Press},
		{Code: aCode, Kind: keyboard.Repeat},
		{Code: aCode, Kind: keyboard.Release},
		{Code: aCode, Kind: keyboard.Press},
		{Code: aCode, Kind: keyboard.Release},
		{Code: aCode, Kind: keyboard.Press},
		{Code: aCode, Kind: keyboard.Release},
	}
	if !slices.Equal(out.events, want) {
		t.Errorf("events = %v, want %v", out.events, want)
	}
}

func TestMultiActionPassthroughOutputFailures(t *testing.T) {
	cfg := parseConfig(t, `
[global.actions]
combo = ["_", "b"]
[global.remaps]
a = "@combo"
`)
	failure := errors.New("output failed")
	press := inputEvent(key(keys.A), false)
	release := inputEvent(press.Key, true)
	expect := func(t *testing.T, k *keyboard.SimulatedKeyboard, event keyboard.InputEvent, want keyboard.Disposition, wantErr error) {
		t.Helper()
		if got, err := k.Handle(event); got != want || !errors.Is(err, wantErr) {
			t.Fatalf("Handle(%v) = (%t, %v), want (%t, %v)", event.Kind, got, err, want, wantErr)
		}
	}

	t.Run("recovery retries a failed forwarded press", func(t *testing.T) {
		out := &rollbackOutput{failures: map[int]error{1: failure}}
		k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)
		inputs := []keyboard.InputKey{press.InputKey}
		if err := k.SyncPressed(inputs); !errors.Is(err, failure) {
			t.Fatalf("SyncPressed error = %v, want %v", err, failure)
		}
		if k.IsPressed(press.Code) || k.IsOutputHeld(press.Code) {
			t.Fatal("failed recovery left A pressed or held")
		}
		if err := k.SyncPressed(inputs); err != nil {
			t.Fatal(err)
		}
		repeat := press
		repeat.Kind = keyboard.Repeat
		expect(t, k, repeat, keyboard.Consume, nil)
		expect(t, k, release, keyboard.Consume, nil)
		want := []keyboard.Event{
			{Code: press.Code},
			{Code: press.Code},
			{Code: press.Code, Kind: keyboard.Repeat},
			{Code: press.Code, Kind: keyboard.Release},
		}
		if !slices.Equal(out.events, want) {
			t.Errorf("events = %v, want %v", out.events, want)
		}
	})

	t.Run("failed tap cleanup is retried on release", func(t *testing.T) {
		out := &rollbackOutput{failures: map[int]error{2: failure, 3: failure}}
		k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)
		tap := press
		tap.Kind = keyboard.Tap
		expect(t, k, tap, keyboard.Consume, failure)
		if !k.IsOutputHeld(press.Code) {
			t.Fatal("A should remain held after both release attempts fail")
		}
		expect(t, k, release, keyboard.Consume, nil)
		up := keyboard.Event{Code: press.Code, Kind: keyboard.Release}
		want := []keyboard.Event{{Code: press.Code}, up, up, up}
		if k.IsPressed(press.Code) || k.IsOutputHeld(press.Code) || !slices.Equal(out.events, want) {
			t.Errorf("A was not cleaned up as expected: events = %v, want %v", out.events, want)
		}
	})

	t.Run("failed repeat releases the forwarded key and held action keys", func(t *testing.T) {
		out := &rollbackOutput{failures: map[int]error{3: failure}}
		k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)
		expect(t, k, press, keyboard.Consume, nil)
		repeat := press
		repeat.Kind = keyboard.Repeat
		expect(t, k, repeat, keyboard.Consume, failure)
		expect(t, k, repeat, keyboard.Consume, nil)
		expect(t, k, release, keyboard.Consume, nil)
		b := keyboard.Code{Key: key(keys.B)}
		want := []keyboard.Event{
			{Code: press.Code},
			{Code: b},
			{Code: press.Code, Kind: keyboard.Repeat},
			{Code: b, Kind: keyboard.Release},
			{Code: press.Code, Kind: keyboard.Release},
		}
		if k.IsPressed(press.Code) || k.IsOutputHeld(press.Code) || k.IsOutputHeld(b) || !slices.Equal(out.events, want) {
			t.Errorf("action was not cleaned up as expected: events = %v, want %v", out.events, want)
		}
	})
}

func TestLayerToggleTapAndSyncPressed(t *testing.T) {
	cfg := parseConfig(t, `
[meta]
default = "first"
[src]
def = ["a"]
[first]
def = ["b"]
[second]
def = ["c"]
[global.actions]
hold-second = { layer-toggle = "second" }
ctrl-second = ["ctrl", { layer-toggle = "second" }]
pass-second = ["_", { layer-toggle = "second" }]
[global.remaps]
1 = "@hold-second"
2 = "@ctrl-second"
3 = "@pass-second"
`)
	out := new(recordingOutput)
	k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)
	a, b, c := key(keys.A), key(keys.B), key(keys.C)
	ctrl := key(keys.LeftCtrl)
	one, two, three := key(keys.Digit1), key(keys.Digit2), key(keys.Digit3)
	oneCode, twoCode, threeCode := keyboard.Code{Key: one}, keyboard.Code{Key: two}, keyboard.Code{Key: three}
	bCode, cCode, ctrlCode := keyboard.Code{Key: b}, keyboard.Code{Key: c}, keyboard.Code{Key: ctrl}

	pressA := func() {
		t.Helper()
		for _, up := range []bool{false, true} {
			if handled, err := k.Handle(inputEvent(a, up)); handled != keyboard.Consume || err != nil { // A
				t.Fatalf("Handle(A) = (%t, %v)", handled, err)
			}
		}
	}

	// Recovering a held layer-toggle (standalone or with passthrough) must not activate the toggle.
	if err := k.SyncPressed([]keyboard.InputKey{
		{Code: oneCode, Key: one},
		{Code: threeCode, Key: three},
	}); err != nil {
		t.Fatal(err)
	}
	pressA()
	if err := k.SyncPressed(nil); err != nil {
		t.Fatal(err)
	}

	// Pressing 1 activates second; SyncPressed(nil) reconciles away 1 and deactivates second.
	if handled, err := k.Handle(inputEvent(one, false)); handled != keyboard.Consume || err != nil { // 1 down
		t.Fatalf("Handle(1 down) = (%t, %v)", handled, err)
	}
	pressA()
	if err := k.SyncPressed(nil); err != nil {
		t.Fatal(err)
	}
	pressA()

	// Tapping standalone, keys+toggle, and passthrough+toggle leaves no active toggle afterward.
	for _, trigger := range []keyboard.InputKey{
		{Code: oneCode, Key: one},
		{Code: twoCode, Key: two},
		{Code: threeCode, Key: three},
	} {
		if handled, err := k.Handle(keyboard.InputEvent{InputKey: trigger, Kind: keyboard.Tap}); handled != keyboard.Consume || err != nil {
			t.Fatalf("Tap(%v) = (%t, %v)", trigger, handled, err)
		}
		pressA()
	}

	want := []keyboard.Event{
		{Code: threeCode},
		{Code: bCode},
		{Code: bCode, Kind: keyboard.Release},
		{Code: threeCode, Kind: keyboard.Release},
		{Code: cCode},
		{Code: cCode, Kind: keyboard.Release},
		{Code: bCode},
		{Code: bCode, Kind: keyboard.Release},
		{Code: bCode},
		{Code: bCode, Kind: keyboard.Release},
		{Code: ctrlCode},
		{Code: ctrlCode, Kind: keyboard.Release},
		{Code: bCode},
		{Code: bCode, Kind: keyboard.Release},
		{Code: threeCode},
		{Code: threeCode, Kind: keyboard.Release},
		{Code: bCode},
		{Code: bCode, Kind: keyboard.Release},
	}
	if !slices.Equal(out.events, want) {
		t.Errorf("events = %v, want %v", out.events, want)
	}
}

func TestLayerToggleForwardMode(t *testing.T) {
	cfg := parseConfig(t, `
[meta]
default = "first"
[src]
def = ["a"]
[first]
def = ["b"]
[second]
def = ["c"]
[global.actions]
hold-second = { layer-toggle = "second" }
[global.remaps]
1 = "@hold-second"
`)
	out := new(recordingOutput)
	k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Forward)
	a, b, c, one := key(keys.A), key(keys.B), key(keys.C), key(keys.Digit1)
	oneInput := keyboard.InputKey{Code: keyboard.Code{Key: one}, Key: one}

	for _, kind := range []keyboard.EventKind{keyboard.Press, keyboard.Repeat} {
		if handled, err := k.Handle(keyboard.InputEvent{InputKey: oneInput, Kind: kind}); handled != keyboard.Consume || err != nil { // 1
			t.Fatalf("Handle(%v) = (%t, %v), want Consume", kind, handled, err)
		}
	}
	for _, up := range []bool{false, true} {
		if handled, err := k.Handle(inputEvent(a, up)); handled != keyboard.Consume || err != nil { // A -> C
			t.Fatalf("Handle(A) while held = (%t, %v)", handled, err)
		}
	}
	for _, kind := range []keyboard.EventKind{keyboard.Release, keyboard.Tap} {
		if handled, err := k.Handle(keyboard.InputEvent{InputKey: oneInput, Kind: kind}); handled != keyboard.Consume || err != nil { // 1
			t.Fatalf("Handle(%v) = (%t, %v), want Consume", kind, handled, err)
		}
	}
	for _, up := range []bool{false, true} {
		if handled, err := k.Handle(inputEvent(a, up)); handled != keyboard.Consume || err != nil { // A -> B
			t.Fatalf("Handle(A) after release = (%t, %v)", handled, err)
		}
	}
	bCode, cCode := keyboard.Code{Key: b}, keyboard.Code{Key: c}
	want := []keyboard.Event{
		{Code: cCode},
		{Code: cCode, Kind: keyboard.Release},
		{Code: bCode},
		{Code: bCode, Kind: keyboard.Release},
	}
	if !slices.Equal(out.events, want) {
		t.Errorf("events = %v, want %v", out.events, want)
	}
}

func TestLayerToggleRepeatErrorRetainsToggleUntilRelease(t *testing.T) {
	tests := []struct {
		name   string
		action string
		failAt int
	}{
		{name: "send-keys with toggle", action: `[{ layer-toggle = "second" }, { send-keys = "x" }]`, failAt: 3},
		{name: "passthrough and send-keys with toggle", action: `[{ layer-toggle = "second" }, "_", { send-keys = "x" }]`, failAt: 4},
	}
	a, b, c, one := key(keys.A), key(keys.B), key(keys.C), key(keys.Digit1)
	bCode, cCode := keyboard.Code{Key: b}, keyboard.Code{Key: c}
	failure := errors.New("repeat send failed")

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			cfg := parseConfig(t, `
[meta]
default = "first"
[src]
def = ["a"]
[first]
def = ["b"]
[second]
def = ["c"]
[global.actions]
combo = `+test.action+`
[global.remaps]
1 = "@combo"
`)
			out := &rollbackOutput{failures: map[int]error{test.failAt: failure}}
			k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)
			tapA := func(label string) {
				t.Helper()
				for _, up := range []bool{false, true} {
					if handled, err := k.Handle(inputEvent(a, up)); handled != keyboard.Consume || err != nil { // A
						t.Fatalf("a %s = (%t, %v)", label, handled, err)
					}
				}
			}

			if handled, err := k.Handle(inputEvent(one, false)); handled != keyboard.Consume || err != nil { // 1 down
				t.Fatalf("press = (%t, %v)", handled, err)
			}
			repeat := inputEvent(one, false)
			repeat.Kind = keyboard.Repeat
			if handled, err := k.Handle(repeat); handled != keyboard.Consume || !errors.Is(err, failure) { // 1 repeat
				t.Fatalf("repeat = (%t, %v), want Consume with %v", handled, err, failure)
			}
			if !k.IsPressed(repeat.Code) {
				t.Fatal("trigger press dropped while layer-toggle remained active")
			}

			// Toggle stays active while 1 is held, then deactivates cleanly on release.
			out.events = nil
			out.failures = nil
			tapA("while held")
			if handled, err := k.Handle(inputEvent(one, true)); handled != keyboard.Consume || err != nil { // 1 up
				t.Fatalf("release = (%t, %v)", handled, err)
			}
			tapA("after release")
			want := []keyboard.Event{
				{Code: cCode},
				{Code: cCode, Kind: keyboard.Release},
				{Code: bCode},
				{Code: bCode, Kind: keyboard.Release},
			}
			if !slices.Equal(out.events, want) {
				t.Errorf("events = %v, want %v", out.events, want)
			}
		})
	}
}
