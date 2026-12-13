package keyboard_test

import (
	"slices"
	"testing"

	"github.com/zakuro9715/DvorakZ/internal/config"
	"github.com/zakuro9715/DvorakZ/internal/config/parser"
	"github.com/zakuro9715/DvorakZ/internal/keyboard"
	"github.com/zakuro9715/DvorakZ/internal/keys"
)

type recordingOutput struct {
	events   []keyboard.Event
	err      error
	failAt   int
	failures map[int]error
}

func (output *recordingOutput) Send(event keyboard.Event) error {
	output.events = append(output.events, event)
	if output.failures != nil {
		return output.failures[len(output.events)]
	}
	if output.failAt != 0 && len(output.events) != output.failAt {
		return nil
	}
	return output.err
}

func key(scanCode uint16) keys.Key {
	return keys.Key{ScanCode: scanCode}
}

func pressEvent(k keys.Key) keyboard.Event {
	return keyboard.Event{Key: k, Kind: keyboard.Press}
}

func releaseEvent(k keys.Key) keyboard.Event {
	return keyboard.Event{Key: k, Kind: keyboard.Release}
}

func parseConfig(t *testing.T, text string) config.Config {
	t.Helper()
	cfg, err := parser.Parse([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func TestBasicRemapRepeatUnpressedAndUnknownEvents(t *testing.T) {
	t.Parallel()

	cfg := parseConfig(t, `
[global.remaps]
a = "b"
c = "c"
`)
	out := new(recordingOutput)
	k := keyboard.NewSimulatedKeyboard(cfg, out)
	a, b, c, d := key(keys.A), key(keys.B), key(keys.C), key(keys.D)

	steps := []struct {
		event keyboard.Event
		want  keyboard.Disposition
	}{
		{releaseEvent(a), keyboard.PassThrough},
		{pressEvent(a), keyboard.Consume},
		{pressEvent(a), keyboard.Consume}, // Repeat while held.
		{releaseEvent(a), keyboard.Consume},
		{pressEvent(c), keyboard.PassThrough}, // Identity remap passes through.
		{pressEvent(c), keyboard.PassThrough},
		{releaseEvent(c), keyboard.PassThrough},
		{pressEvent(d), keyboard.PassThrough}, // Unmapped key passes through.
		{pressEvent(d), keyboard.PassThrough},
		{releaseEvent(d), keyboard.PassThrough},
		{keyboard.Event{Key: keys.Key{}, Kind: keyboard.Press}, keyboard.PassThrough},
		{keyboard.Event{Key: keys.Key{}, Kind: keyboard.Release}, keyboard.PassThrough},
		{keyboard.Event{Key: a, Kind: keyboard.EventKind(99)}, keyboard.PassThrough},
	}

	for _, step := range steps {
		got, err := k.Handle(step.event)
		if got != step.want || err != nil {
			t.Fatalf("Handle(%v) = (%t, %v), want (%t, nil)", step.event, got, err, step.want)
		}
	}

	want := []keyboard.Event{
		{Key: b, Kind: keyboard.Press},
		{Key: b, Kind: keyboard.Press},
		{Key: b, Kind: keyboard.Release},
	}
	if !slices.Equal(out.events, want) {
		t.Errorf("events = %v, want %v", out.events, want)
	}
	if err := k.ReleaseAll(); err != nil || len(out.events) != len(want) {
		t.Errorf("ReleaseAll() = %v, events = %v, want no extra releases", err, out.events)
	}
}

func TestHeldPassthroughStaysPassthroughAcrossReload(t *testing.T) {
	t.Parallel()

	out := new(recordingOutput)
	k := keyboard.NewSimulatedKeyboard(config.NewConfig("", config.NewLayer(nil, nil, nil), nil), out)
	a := key(keys.A)

	if got, err := k.Handle(pressEvent(a)); got != keyboard.PassThrough || err != nil {
		t.Fatalf("initial press = (%t, %v)", got, err)
	}
	k.ReplaceConfig(parseConfig(t, `[global.remaps]
a = "b"`))

	for _, ev := range []keyboard.Event{pressEvent(a), releaseEvent(a)} {
		if got, err := k.Handle(ev); got != keyboard.PassThrough || err != nil {
			t.Fatalf("held passthrough Handle(%v) = (%t, %v), want PassThrough", ev, got, err)
		}
	}
	if len(out.events) != 0 {
		t.Errorf("events = %v, want none", out.events)
	}
}

func TestKeysActionSingleIdentityAndMultiRepeat(t *testing.T) {
	t.Parallel()

	cfg := parseConfig(t, `
[global.actions]
self-a = "a"
single-b = { keys = "b" }
abc = "a b c"
dup = "a a"

[global.remaps]
a = "@self-a"
w = "@single-b"
x = "@abc"
y = "@dup"
`)
	out := new(recordingOutput)
	k := keyboard.NewSimulatedKeyboard(cfg, out)
	a, b, c, w, x, y := key(keys.A), key(keys.B), key(keys.C), key(keys.W), key(keys.X), key(keys.Y)

	// Single-key identity action passes through.
	for _, ev := range []keyboard.Event{pressEvent(a), pressEvent(a), releaseEvent(a)} {
		if got, err := k.Handle(ev); got != keyboard.PassThrough || err != nil {
			t.Fatalf("self-a Handle(%v) = (%t, %v), want PassThrough", ev, got, err)
		}
	}

	// Single-key non-identity keys action remaps press, repeat, release.
	for _, ev := range []keyboard.Event{pressEvent(w), pressEvent(w), releaseEvent(w)} {
		if got, err := k.Handle(ev); got != keyboard.Consume || err != nil {
			t.Fatalf("single-b Handle(%v) = (%t, %v), want Consume", ev, got, err)
		}
	}

	// Multi-key action presses in order, repeats in order, and releases in reverse order.
	for _, ev := range []keyboard.Event{pressEvent(x), pressEvent(x), releaseEvent(x)} {
		if got, err := k.Handle(ev); got != keyboard.Consume || err != nil {
			t.Fatalf("abc Handle(%v) = (%t, %v), want Consume", ev, got, err)
		}
	}

	// Duplicate keys inside one keys action emit Press for subsequent occurrences and single Release.
	for _, ev := range []keyboard.Event{pressEvent(y), releaseEvent(y)} {
		if got, err := k.Handle(ev); got != keyboard.Consume || err != nil {
			t.Fatalf("dup Handle(%v) = (%t, %v), want Consume", ev, got, err)
		}
	}

	want := []keyboard.Event{
		{Key: b, Kind: keyboard.Press},
		{Key: b, Kind: keyboard.Press},
		{Key: b, Kind: keyboard.Release},
		{Key: a, Kind: keyboard.Press},
		{Key: b, Kind: keyboard.Press},
		{Key: c, Kind: keyboard.Press},
		{Key: a, Kind: keyboard.Press},
		{Key: b, Kind: keyboard.Press},
		{Key: c, Kind: keyboard.Press},
		{Key: c, Kind: keyboard.Release},
		{Key: b, Kind: keyboard.Release},
		{Key: a, Kind: keyboard.Release},
		{Key: a, Kind: keyboard.Press},
		{Key: a, Kind: keyboard.Press},
		{Key: a, Kind: keyboard.Release},
	}
	if !slices.Equal(out.events, want) {
		t.Errorf("events = %v, want %v", out.events, want)
	}
}

func TestPassthroughStandaloneAndRemapped(t *testing.T) {
	t.Parallel()

	cfg := parseConfig(t, `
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
`)
	out := new(recordingOutput)
	k := keyboard.NewSimulatedKeyboard(cfg, out)
	a, c, d := key(keys.A), key(keys.C), key(keys.D)

	// Direct passthrough lets OS deliver A.
	for _, ev := range []keyboard.Event{pressEvent(a), pressEvent(a), releaseEvent(a)} {
		if got, err := k.Handle(ev); got != keyboard.PassThrough || err != nil {
			t.Fatalf("Handle(A, %v) = (%t, %v), want PassThrough", ev.Kind, got, err)
		}
	}

	// Earlier-stage remap (C -> D) followed by passthrough consumes C and emits D.
	for _, ev := range []keyboard.Event{pressEvent(c), pressEvent(c), releaseEvent(c)} {
		if got, err := k.Handle(ev); got != keyboard.Consume || err != nil {
			t.Fatalf("Handle(C, %v) = (%t, %v), want Consume", ev.Kind, got, err)
		}
	}

	want := []keyboard.Event{
		{Key: d, Kind: keyboard.Press},
		{Key: d, Kind: keyboard.Press},
		{Key: d, Kind: keyboard.Release},
	}
	if !slices.Equal(out.events, want) {
		t.Errorf("events = %v, want %v", out.events, want)
	}
}

func TestMultiActionCompoundStepsAndLayers(t *testing.T) {
	t.Parallel()

	cfg := parseConfig(t, `
[meta]
default = "first"
[src]
def = ["a"]
[first]
def = ["x"]
[second]
def = ["y"]
[third]
def = ["z"]
[global.actions]
combo = ["_", "ctrl", { send-keys = "k" }, { layer-switch = "second" }, { layer-switch = "third" }]
hold-second = ["ctrl", { layer-toggle = "second" }]
hold-third = { layer-toggle = "third" }
nop = "noop"
[global.remaps]
1 = "@combo"
2 = "@hold-second"
3 = "@hold-third"
4 = "@nop"
`)
	out := new(recordingOutput)
	k := keyboard.NewSimulatedKeyboard(cfg, out)
	one, two, three, four := key(keys.Digit1), key(keys.Digit2), key(keys.Digit3), key(keys.Digit4)
	a, ctrl, kKey := key(keys.A), key(keys.LeftCtrl), key(keys.K)
	y, z := key(keys.Y), key(keys.Z)

	for _, ev := range []keyboard.Event{
		pressEvent(four),
		pressEvent(four),
		releaseEvent(four),
		pressEvent(one),
		pressEvent(one),
		releaseEvent(one),
		pressEvent(a),
		releaseEvent(a),
		pressEvent(two),
		pressEvent(three),
		pressEvent(two), // Re-prioritizes "second" above "third".
		pressEvent(a),
		releaseEvent(a),
		releaseEvent(two),
		pressEvent(a),
		releaseEvent(a),
		releaseEvent(three),
		pressEvent(a),
		releaseEvent(a),
	} {
		if got, err := k.Handle(ev); got != keyboard.Consume || err != nil {
			t.Fatalf("Handle(%v) = (%t, %v), want Consume", ev, got, err)
		}
	}

	want := []keyboard.Event{
		// 1:down -> passthrough 1, hold ctrl, send k, switch to third (last layer-switch wins).
		{Key: one, Kind: keyboard.Press},
		{Key: ctrl, Kind: keyboard.Press},
		{Key: kKey, Kind: keyboard.Press},
		{Key: kKey, Kind: keyboard.Release},
		// 1:repeat -> repeat 1, repeat ctrl, send k.
		{Key: one, Kind: keyboard.Press},
		{Key: ctrl, Kind: keyboard.Press},
		{Key: kKey, Kind: keyboard.Press},
		{Key: kKey, Kind: keyboard.Release},
		// 1:up -> release ctrl, release 1.
		{Key: ctrl, Kind: keyboard.Release},
		{Key: one, Kind: keyboard.Release},
		// A on third -> Z.
		{Key: z, Kind: keyboard.Press},
		{Key: z, Kind: keyboard.Release},
		// 2:down -> ctrl, toggle second; 3:down -> toggle third; 2:repeat -> repeat ctrl, prioritize second; A -> Y.
		{Key: ctrl, Kind: keyboard.Press},
		{Key: ctrl, Kind: keyboard.Press},
		{Key: y, Kind: keyboard.Press},
		{Key: y, Kind: keyboard.Release},
		// 2:up -> release ctrl, deactivate second; A -> Z (third).
		{Key: ctrl, Kind: keyboard.Release},
		{Key: z, Kind: keyboard.Press},
		{Key: z, Kind: keyboard.Release},
		// 3:up -> deactivate third; A -> Z (base third).
		{Key: z, Kind: keyboard.Press},
		{Key: z, Kind: keyboard.Release},
	}
	if !slices.Equal(out.events, want) {
		t.Errorf("events = %v, want %v", out.events, want)
	}
}

func TestConsumedNonOutputModifierMatchesChordWithoutSpuriousOutput(t *testing.T) {
	t.Parallel()

	cfg := parseConfig(t, `
[global.actions]
nop = "noop"
[global.remaps]
ctrl = "@nop"
C-a = "home"
`)
	out := new(recordingOutput)
	k := keyboard.NewSimulatedKeyboard(cfg, out)
	ctrl, a := key(keys.LeftCtrl), key(keys.A)
	home := keys.Key{ScanCode: keys.Home, Extended: true}

	for _, ev := range []keyboard.Event{pressEvent(ctrl), pressEvent(a), releaseEvent(a), releaseEvent(ctrl)} {
		if got, err := k.Handle(ev); got != keyboard.Consume || err != nil {
			t.Fatalf("Handle(%v) = (%t, %v), want Consume", ev, got, err)
		}
	}
	// After ctrl release, 'a' passes through unchanged.
	for _, ev := range []keyboard.Event{pressEvent(a), releaseEvent(a)} {
		if got, err := k.Handle(ev); got != keyboard.PassThrough || err != nil {
			t.Fatalf("Handle(%v) after release = (%t, %v), want PassThrough", ev, got, err)
		}
	}
	// ReleaseAll also clears held non-output modifiers.
	if got, err := k.Handle(pressEvent(ctrl)); got != keyboard.Consume || err != nil {
		t.Fatalf("Handle(ctrl down) = (%t, %v)", got, err)
	}
	if err := k.ReleaseAll(); err != nil {
		t.Fatalf("ReleaseAll() = %v", err)
	}
	for _, ev := range []keyboard.Event{pressEvent(a), releaseEvent(a)} {
		if got, err := k.Handle(ev); got != keyboard.PassThrough || err != nil {
			t.Fatalf("Handle(%v) after ReleaseAll = (%t, %v), want PassThrough", ev, got, err)
		}
	}

	want := []keyboard.Event{
		{Key: home, Kind: keyboard.Press},
		{Key: home, Kind: keyboard.Release},
	}
	if !slices.Equal(out.events, want) {
		t.Errorf("events = %v, want %v", out.events, want)
	}
}
