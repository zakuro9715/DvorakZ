package keyboard_test

import (
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/config/parser"
	"github.com/zakuro9715/DvorakZ/keyboard"
	"github.com/zakuro9715/DvorakZ/keys"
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

func TestZeroKeyPressReleasesSuppressedRemap(t *testing.T) {
	t.Parallel()

	cfg := parseConfig(t, `
[global.remaps]
C-a = "b"
`)
	ctrl, a, b := key(keys.LeftCtrl), key(keys.A), key(keys.B)
	failure := errors.New("release failed")
	for name, releaseErr := range map[string]error{
		"release":       nil,
		"release error": failure,
	} {
		t.Run(name, func(t *testing.T) {
			out := &recordingOutput{err: releaseErr, failAt: 3}
			k := keyboard.NewSimulatedKeyboard(cfg, out)
			if got, err := k.Handle(pressEvent(ctrl)); got != keyboard.PassThrough || err != nil {
				t.Fatalf("Ctrl press = (%t, %v), want PassThrough, nil", got, err)
			}
			if got, err := k.Handle(pressEvent(a)); got != keyboard.Consume || err != nil {
				t.Fatalf("Ctrl+A press = (%t, %v), want Consume, nil", got, err)
			}
			if got, err := k.Handle(pressEvent(keys.Key{})); got != keyboard.PassThrough || !errors.Is(err, releaseErr) {
				t.Fatalf("zero-key press = (%t, %v), want PassThrough, %v", got, err, releaseErr)
			}
			want := []keyboard.Event{releaseEvent(ctrl), pressEvent(b), releaseEvent(b), pressEvent(ctrl)}
			if !slices.Equal(out.events, want) {
				t.Fatalf("output = %v, want %v", out.events, want)
			}
		})
	}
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
	k := keyboard.NewSimulatedKeyboard(config.NewConfig("", config.NewLayer(nil, nil, nil, nil, nil), nil), out)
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

type testClockEntry struct {
	at     time.Duration
	seq    uint64
	fn     func()
	active bool
}

type testClockTimer struct {
	entry *testClockEntry
}

func (t *testClockTimer) Stop() bool {
	if !t.entry.active {
		return false
	}
	t.entry.active = false
	return true
}

type testClock struct {
	now     time.Duration
	nextSeq uint64
	entries []*testClockEntry
}

//nolint:ireturn // Matches keyboard.AfterFunc signature returning keyboard.Timer.
func (c *testClock) AfterFunc(d time.Duration, f func()) keyboard.Timer {
	c.nextSeq++
	entry := &testClockEntry{at: c.now + d, seq: c.nextSeq, fn: f, active: true}
	c.entries = append(c.entries, entry)
	return &testClockTimer{entry: entry}
}

func (c *testClock) Advance(d time.Duration) {
	target := c.now + d
	for {
		var next *testClockEntry
		for _, entry := range c.entries {
			if !entry.active || entry.at > target {
				continue
			}
			if next == nil || entry.at < next.at || (entry.at == next.at && entry.seq < next.seq) {
				next = entry
			}
		}
		if next == nil {
			break
		}
		next.active = false
		c.now = next.at
		next.fn()
	}
	c.entries = slices.DeleteFunc(c.entries, func(e *testClockEntry) bool { return !e.active })
	c.now = target
}

func TestDelayChainedTapHoldAndRepeat(t *testing.T) {
	t.Parallel()

	cfg := parseConfig(t, `
[global.actions]
seq = [{ send-keys = "a" }, "50ms", { send-keys = "b" }, "50ms", { send-keys = "c" }]
cooldown = [{ send-keys = "d" }, "40ms"]
only-delay = "30ms"

[global.remaps]
x = "@seq"
y = "@cooldown"
z = "@only-delay"
`)
	clock := new(testClock)
	out := new(recordingOutput)
	k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.WithAfterFunc(clock.AfterFunc))
	a, b, c, d := key(keys.A), key(keys.B), key(keys.C), key(keys.D)
	x, y, z := key(keys.X), key(keys.Y), key(keys.Z)

	// Quick tap on x completes all delayed steps after physical release.
	if got, err := k.Handle(pressEvent(x)); got != keyboard.Consume || err != nil {
		t.Fatalf("Handle(x down) = (%t, %v)", got, err)
	}
	if got, err := k.Handle(releaseEvent(x)); got != keyboard.Consume || err != nil {
		t.Fatalf("Handle(x up) = (%t, %v)", got, err)
	}
	clock.Advance(49 * time.Millisecond)
	if len(out.events) != 2 {
		t.Fatalf("before 50ms: events = %v, want only a tap", out.events)
	}
	clock.Advance(1 * time.Millisecond)
	if len(out.events) != 4 {
		t.Fatalf("at 50ms: events = %v, want a and b taps", out.events)
	}
	clock.Advance(50 * time.Millisecond)
	want := []keyboard.Event{
		{Key: a, Kind: keyboard.Press},
		{Key: a, Kind: keyboard.Release},
		{Key: b, Kind: keyboard.Press},
		{Key: b, Kind: keyboard.Release},
		{Key: c, Kind: keyboard.Press},
		{Key: c, Kind: keyboard.Release},
	}
	if !slices.Equal(out.events, want) {
		t.Fatalf("after 100ms: events = %v, want %v", out.events, want)
	}

	// Trailing delay ignores auto-repeats until delay completes, then triggers next repeat.
	out.events = nil
	if got, err := k.Handle(pressEvent(y)); got != keyboard.Consume || err != nil {
		t.Fatalf("Handle(y down) = (%t, %v)", got, err)
	}
	if got, err := k.Handle(pressEvent(y)); got != keyboard.Consume || err != nil {
		t.Fatalf("Handle(y repeat during delay) = (%t, %v)", got, err)
	}
	clock.Advance(40 * time.Millisecond)
	if got, err := k.Handle(pressEvent(y)); got != keyboard.Consume || err != nil {
		t.Fatalf("Handle(y repeat after delay) = (%t, %v)", got, err)
	}
	if got, err := k.Handle(releaseEvent(y)); got != keyboard.Consume || err != nil {
		t.Fatalf("Handle(y up) = (%t, %v)", got, err)
	}
	clock.Advance(40 * time.Millisecond)
	wantY := []keyboard.Event{
		{Key: d, Kind: keyboard.Press},
		{Key: d, Kind: keyboard.Release},
		{Key: d, Kind: keyboard.Press},
		{Key: d, Kind: keyboard.Release},
	}
	if !slices.Equal(out.events, wantY) {
		t.Errorf("y events = %v, want %v", out.events, wantY)
	}

	// Standalone delay consumes without output.
	out.events = nil
	if got, err := k.Handle(pressEvent(z)); got != keyboard.Consume || err != nil {
		t.Fatalf("Handle(z down) = (%t, %v)", got, err)
	}
	clock.Advance(30 * time.Millisecond)
	if got, err := k.Handle(releaseEvent(z)); got != keyboard.Consume || err != nil {
		t.Fatalf("Handle(z up) = (%t, %v)", got, err)
	}
	if len(out.events) != 0 {
		t.Errorf("standalone delay emitted %v, want none", out.events)
	}
}

func TestDelayKeysHoldAndLayersWithTapAndReload(t *testing.T) {
	t.Parallel()

	cfg := parseConfig(t, `
[meta]
default = "base"

[global.actions]
delayed-hold = ["50ms", "b"]
delayed-switch = ["50ms", { layer-switch = "alt" }]
delayed-toggle = ["50ms", { layer-toggle = "alt" }]

[base.remaps]
x = "@delayed-hold"
y = "@delayed-switch"
z = "@delayed-toggle"

[alt.remaps]
a = "c"
`)
	clock := new(testClock)
	out := new(recordingOutput)
	k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.WithAfterFunc(clock.AfterFunc))
	a, b, c := key(keys.A), key(keys.B), key(keys.C)
	x, y, z := key(keys.X), key(keys.Y), key(keys.Z)

	// 1. Delayed keys tapped: acquires b on timer fire and immediately releases it because releasePending is true.
	_, _ = k.Handle(pressEvent(x))
	_, _ = k.Handle(releaseEvent(x))
	clock.Advance(50 * time.Millisecond)
	wantTapHold := []keyboard.Event{
		{Key: b, Kind: keyboard.Press},
		{Key: b, Kind: keyboard.Release},
	}
	if !slices.Equal(out.events, wantTapHold) {
		t.Fatalf("tapped delayed hold = %v, want %v", out.events, wantTapHold)
	}

	// 2. Delayed keys held past delay: stays pressed until physical release.
	out.events = nil
	_, _ = k.Handle(pressEvent(x))
	clock.Advance(50 * time.Millisecond)
	if !slices.Equal(out.events, []keyboard.Event{{Key: b, Kind: keyboard.Press}}) {
		t.Fatalf("held delayed hold at 50ms = %v, want [b:down]", out.events)
	}
	_, _ = k.Handle(releaseEvent(x))
	if !slices.Equal(out.events, wantTapHold) {
		t.Fatalf("held delayed hold after release = %v, want [b:down b:up]", out.events)
	}

	// 3. Delayed layer-toggle tapped: skipped because trigger already released.
	out.events = nil
	_, _ = k.Handle(pressEvent(z))
	_, _ = k.Handle(releaseEvent(z))
	clock.Advance(50 * time.Millisecond)
	if got, _ := k.Handle(pressEvent(a)); got != keyboard.PassThrough {
		t.Fatalf("a after tapped layer-toggle = %t, want PassThrough", got)
	}
	_, _ = k.Handle(releaseEvent(a))

	// 4. Delayed layer-toggle held: activates alt when delay finishes, repeats prioritize it, physical up deactivates.
	_, _ = k.Handle(pressEvent(z))
	clock.Advance(50 * time.Millisecond)
	_, _ = k.Handle(pressEvent(z)) // repeat after delay completes
	_, _ = k.Handle(pressEvent(a))
	_, _ = k.Handle(releaseEvent(a))
	_, _ = k.Handle(releaseEvent(z))
	if got, _ := k.Handle(pressEvent(a)); got != keyboard.PassThrough {
		t.Fatalf("a after releasing layer-toggle = %t, want PassThrough", got)
	}
	_, _ = k.Handle(releaseEvent(a))
	if !slices.Equal(out.events, []keyboard.Event{{Key: c, Kind: keyboard.Press}, {Key: c, Kind: keyboard.Release}}) {
		t.Fatalf("held delayed toggle events = %v, want c tap", out.events)
	}

	// 5. Delayed layer-switch removed by ReplaceConfig mid-delay does not activate removed layer.
	_, _ = k.Handle(pressEvent(y))
	k.ReplaceConfig(parseConfig(t, `
[meta]
default = "base"
[base.remaps]
a = "b"
`))
	clock.Advance(50 * time.Millisecond)
	_, _ = k.Handle(releaseEvent(y))
	out.events = nil
	_, _ = k.Handle(pressEvent(a))
	_, _ = k.Handle(releaseEvent(a))
	if !slices.Equal(out.events, []keyboard.Event{{Key: b, Kind: keyboard.Press}, {Key: b, Kind: keyboard.Release}}) {
		t.Errorf("a after pruned layer-switch = %v, want [b:down b:up]", out.events)
	}

	// 6. Delayed layer-switch commits even when tapped before delay expires.
	k.ReplaceConfig(cfg)
	out.events = nil
	_, _ = k.Handle(pressEvent(y))
	_, _ = k.Handle(releaseEvent(y))
	clock.Advance(50 * time.Millisecond)
	_, _ = k.Handle(pressEvent(a))
	_, _ = k.Handle(releaseEvent(a))
	if !slices.Equal(out.events, []keyboard.Event{{Key: c, Kind: keyboard.Press}, {Key: c, Kind: keyboard.Release}}) {
		t.Errorf("a after tapped delayed layer-switch = %v, want [c:down c:up]", out.events)
	}
}

func TestDelayModifiersRolloverRapidDoubleTapAndReleaseAll(t *testing.T) {
	t.Parallel()

	cfg := parseConfig(t, `
[global.actions]
macro = [{ send-keys = "x" }, "100ms", { send-keys = "y" }]

[global.remaps]
C-a = "@macro"
C-b = "end"
z = "@macro"
`)
	clock := new(testClock)
	out := new(recordingOutput)
	k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.WithAfterFunc(clock.AfterFunc))
	ctrl := key(keys.LeftCtrl)
	a, b, c, x, y, z := key(keys.A), key(keys.B), key(keys.C), key(keys.X), key(keys.Y), key(keys.Z)
	end := keys.Key{ScanCode: keys.End, Extended: true}

	// Tap C-a: ctrl stays suppressed until delayed y finishes, then restores.
	_, _ = k.Handle(pressEvent(ctrl))
	_, _ = k.Handle(pressEvent(a))
	_, _ = k.Handle(releaseEvent(a))
	clock.Advance(100 * time.Millisecond)
	_, _ = k.Handle(releaseEvent(ctrl))
	wantTap := []keyboard.Event{
		{Key: ctrl, Kind: keyboard.Release},
		{Key: x, Kind: keyboard.Press},
		{Key: x, Kind: keyboard.Release},
		{Key: y, Kind: keyboard.Press},
		{Key: y, Kind: keyboard.Release},
		{Key: ctrl, Kind: keyboard.Press},
	}
	if !slices.Equal(out.events, wantTap) {
		t.Fatalf("tapped C-a events = %v, want %v", out.events, wantTap)
	}

	// Rollover while C-a is held cancels C-a's timer and restores ctrl before C-b runs.
	out.events = nil
	_, _ = k.Handle(pressEvent(ctrl))
	_, _ = k.Handle(pressEvent(a))
	_, _ = k.Handle(pressEvent(b))
	clock.Advance(100 * time.Millisecond) // canceled timer must not emit y
	_, _ = k.Handle(releaseEvent(a))
	_, _ = k.Handle(releaseEvent(b))
	_, _ = k.Handle(releaseEvent(ctrl))
	wantRollover := []keyboard.Event{
		{Key: ctrl, Kind: keyboard.Release},
		{Key: x, Kind: keyboard.Press},
		{Key: x, Kind: keyboard.Release},
		{Key: ctrl, Kind: keyboard.Press},
		{Key: ctrl, Kind: keyboard.Release},
		{Key: end, Kind: keyboard.Press},
		{Key: end, Kind: keyboard.Release},
		{Key: ctrl, Kind: keyboard.Press},
	}
	if !slices.Equal(out.events, wantRollover) {
		t.Fatalf("rollover events = %v, want %v", out.events, wantRollover)
	}

	// Tap C-a then press unmapped c during delay: restores ctrl before c passes through and cancels y.
	out.events = nil
	_, _ = k.Handle(pressEvent(ctrl))
	_, _ = k.Handle(pressEvent(a))
	_, _ = k.Handle(releaseEvent(a))
	clock.Advance(50 * time.Millisecond)
	if got, err := k.Handle(pressEvent(c)); got != keyboard.PassThrough || err != nil {
		t.Fatalf("Handle(c down during tapped C-a delay) = (%t, %v), want PassThrough", got, err)
	}
	if got, err := k.Handle(releaseEvent(c)); got != keyboard.PassThrough || err != nil {
		t.Fatalf("Handle(c up) = (%t, %v), want PassThrough", got, err)
	}
	clock.Advance(100 * time.Millisecond)
	_, _ = k.Handle(releaseEvent(ctrl))
	wantTappedRollover := []keyboard.Event{
		{Key: ctrl, Kind: keyboard.Release},
		{Key: x, Kind: keyboard.Press},
		{Key: x, Kind: keyboard.Release},
		{Key: ctrl, Kind: keyboard.Press},
	}
	if !slices.Equal(out.events, wantTappedRollover) {
		t.Fatalf("tapped C-a rollover events = %v, want %v", out.events, wantTappedRollover)
	}

	// Rapid double tap of z + ReleaseAll cancels both in-flight timers.
	out.events = nil
	_, _ = k.Handle(pressEvent(z))
	_, _ = k.Handle(releaseEvent(z))
	clock.Advance(20 * time.Millisecond)
	_, _ = k.Handle(pressEvent(z))
	_, _ = k.Handle(releaseEvent(z))
	if err := k.ReleaseAll(); err != nil {
		t.Fatalf("ReleaseAll() = %v", err)
	}
	clock.Advance(200 * time.Millisecond)
	wantDouble := []keyboard.Event{
		{Key: x, Kind: keyboard.Press},
		{Key: x, Kind: keyboard.Release},
		{Key: x, Kind: keyboard.Press},
		{Key: x, Kind: keyboard.Release},
	}
	if !slices.Equal(out.events, wantDouble) {
		t.Errorf("after ReleaseAll events = %v, want %v", out.events, wantDouble)
	}
}

func TestDelayAsyncErrorHandling(t *testing.T) {
	t.Parallel()

	cfg := parseConfig(t, `
[meta]
default = "base"

[global.actions]
seq = [{ send-keys = "a" }, "50ms", { send-keys = "b" }, { layer-switch = "alt" }]
hold = ["50ms", "a"]
hold-then-hold = ["a", "50ms", "b"]

[base.remaps]
x = "@seq"
y = "@hold"
z = "@hold-then-hold"

[alt.remaps]
a = "c"
`)
	clock := new(testClock)
	out := new(recordingOutput)
	var asyncErrors []error
	k := keyboard.NewSimulatedKeyboard(
		cfg,
		out,
		keyboard.WithAfterFunc(clock.AfterFunc),
		keyboard.WithErrorHandler(func(err error) {
			asyncErrors = append(asyncErrors, err)
		}),
	)
	a, b, x, y, z := key(keys.A), key(keys.B), key(keys.X), key(keys.Y), key(keys.Z)

	// Failure during releasePending async step reports error, cleans up, and does not switch layer.
	sendErr := errors.New("send failed")
	out.failures = map[int]error{3: sendErr}
	_, _ = k.Handle(pressEvent(x))
	_, _ = k.Handle(releaseEvent(x))
	clock.Advance(50 * time.Millisecond)
	if len(asyncErrors) != 1 || !errors.Is(asyncErrors[0], sendErr) {
		t.Fatalf("asyncErrors = %v, want [%v]", asyncErrors, sendErr)
	}
	if got, _ := k.Handle(pressEvent(a)); got != keyboard.PassThrough {
		t.Fatalf("a after failed delayed switch = %t, want PassThrough", got)
	}
	_, _ = k.Handle(releaseEvent(a))

	// Failure during releasePress after delay completion also reports via onError.
	asyncErrors = nil
	out.events = nil
	out.failures = map[int]error{2: sendErr}
	_, _ = k.Handle(pressEvent(y))
	_, _ = k.Handle(releaseEvent(y))
	clock.Advance(50 * time.Millisecond)
	if len(asyncErrors) != 1 || !errors.Is(asyncErrors[0], sendErr) {
		t.Fatalf("release error asyncErrors = %v, want [%v]", asyncErrors, sendErr)
	}

	// Failure during initial delayed hold while trigger remains held invalidates press so repeats do not leak unowned keys.
	asyncErrors = nil
	out.events = nil
	out.failures = map[int]error{1: sendErr}
	_, _ = k.Handle(pressEvent(y))
	clock.Advance(50 * time.Millisecond)
	if len(asyncErrors) != 1 || !errors.Is(asyncErrors[0], sendErr) {
		t.Fatalf("held delayed hold asyncErrors = %v, want [%v]", asyncErrors, sendErr)
	}
	out.failures = nil
	out.events = nil
	if got, err := k.Handle(pressEvent(y)); got != keyboard.Consume || err != nil {
		t.Fatalf("repeat after failed initial delayed hold = (%t, %v), want Consume/nil", got, err)
	}
	clock.Advance(50 * time.Millisecond)
	if got, err := k.Handle(releaseEvent(y)); got != keyboard.Consume || err != nil {
		t.Fatalf("release after failed initial delayed hold = (%t, %v), want Consume/nil", got, err)
	}
	if len(out.events) != 0 {
		t.Fatalf("repeat/release after failed initial delayed hold emitted %v, want none", out.events)
	}

	// Failure on second hold after delay releases already-held key before delay and ignores subsequent repeats.
	asyncErrors = nil
	out.events = nil
	out.failures = map[int]error{2: sendErr}
	_, _ = k.Handle(pressEvent(z))
	clock.Advance(50 * time.Millisecond)
	if len(asyncErrors) != 1 || !errors.Is(asyncErrors[0], sendErr) {
		t.Fatalf("hold-then-hold asyncErrors = %v, want [%v]", asyncErrors, sendErr)
	}
	out.failures = nil
	_, _ = k.Handle(pressEvent(z))
	_, _ = k.Handle(releaseEvent(z))
	wantHoldThenHold := []keyboard.Event{
		{Key: a, Kind: keyboard.Press},
		{Key: b, Kind: keyboard.Press}, // failed attempt recorded by recordingOutput
		{Key: a, Kind: keyboard.Release},
	}
	if !slices.Equal(out.events, wantHoldThenHold) {
		t.Fatalf("hold-then-hold events = %v, want %v", out.events, wantHoldThenHold)
	}

	// Repeat cycle async failure reports via onError, clears repeating, and allows subsequent repeats.
	asyncErrors = nil
	out.events = nil
	out.failures = nil
	_, _ = k.Handle(pressEvent(x))
	clock.Advance(50 * time.Millisecond)
	out.events = nil
	out.failures = map[int]error{3: sendErr}
	_, _ = k.Handle(pressEvent(x))
	clock.Advance(50 * time.Millisecond)
	if len(asyncErrors) != 1 || !errors.Is(asyncErrors[0], sendErr) {
		t.Fatalf("repeat asyncErrors = %v, want [%v]", asyncErrors, sendErr)
	}
	out.failures = nil
	_, _ = k.Handle(pressEvent(x))
	clock.Advance(50 * time.Millisecond)
	_, _ = k.Handle(releaseEvent(x))
	wantRepeat := []keyboard.Event{
		{Key: a, Kind: keyboard.Press},
		{Key: a, Kind: keyboard.Release},
		{Key: b, Kind: keyboard.Press}, // failed repeat attempt recorded by recordingOutput
		{Key: a, Kind: keyboard.Press},
		{Key: a, Kind: keyboard.Release},
		{Key: b, Kind: keyboard.Press},
		{Key: b, Kind: keyboard.Release},
	}
	if !slices.Equal(out.events, wantRepeat) {
		t.Fatalf("repeat async error events = %v, want %v", out.events, wantRepeat)
	}
}

type safeRecordingOutput struct {
	mu     sync.Mutex
	events []keyboard.Event
}

func (o *safeRecordingOutput) Send(event keyboard.Event) error {
	o.mu.Lock()
	o.events = append(o.events, event)
	o.mu.Unlock()
	return nil
}

func TestDelayRealTimerConcurrency(t *testing.T) {
	t.Parallel()

	cfg := parseConfig(t, `
[global.actions]
seq = [{ send-keys = "a" }, "5ms", { send-keys = "b" }]

[global.remaps]
x = "@seq"
`)
	out := new(safeRecordingOutput)
	k := keyboard.NewSimulatedKeyboard(cfg, out)
	x := key(keys.X)

	for range 5 {
		_, _ = k.Handle(pressEvent(x))
		_, _ = k.Handle(releaseEvent(x))
	}
	time.Sleep(30 * time.Millisecond)
	if err := k.ReleaseAll(); err != nil {
		t.Fatalf("ReleaseAll() = %v", err)
	}

	out.mu.Lock()
	count := len(out.events)
	out.mu.Unlock()
	if count == 0 {
		t.Error("expected real timer events to be emitted")
	}
}

type noopTimer struct{}

func (noopTimer) Stop() bool { return true }

func TestDelayStaleTimerCallbackIsIgnored(t *testing.T) {
	t.Parallel()

	cfg := parseConfig(t, `
[global.actions]
seq = [{ send-keys = "x" }, "50ms", { send-keys = "y" }]

[global.remaps]
C-a = "@seq"
C-b = "end"
z = "@seq"
`)
	var captured []func()
	out := new(recordingOutput)
	k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.WithAfterFunc(func(_ time.Duration, f func()) keyboard.Timer {
		captured = append(captured, f)
		return noopTimer{}
	}))
	ctrl := key(keys.LeftCtrl)
	a, b, x, z := key(keys.A), key(keys.B), key(keys.X), key(keys.Z)

	// 1. Stale callback after ReleaseAll is ignored (p.released == true).
	_, _ = k.Handle(pressEvent(z))
	_, _ = k.Handle(releaseEvent(z))
	if err := k.ReleaseAll(); err != nil {
		t.Fatalf("ReleaseAll() = %v", err)
	}
	if len(captured) != 1 {
		t.Fatalf("captured callbacks = %d, want 1", len(captured))
	}
	captured[0]()
	if !slices.Equal(out.events, []keyboard.Event{{Key: x, Kind: keyboard.Press}, {Key: x, Kind: keyboard.Release}}) {
		t.Fatalf("after ReleaseAll stale callback emitted %v, want only x tap", out.events)
	}

	// 2. Stale callback after rollover cancellation is ignored (p.released / timerGen mismatch).
	out.events = nil
	_, _ = k.Handle(pressEvent(ctrl))
	_, _ = k.Handle(pressEvent(a))
	_, _ = k.Handle(pressEvent(b))
	if len(captured) != 2 {
		t.Fatalf("captured callbacks = %d, want 2", len(captured))
	}
	captured[1]()
	_, _ = k.Handle(releaseEvent(a))
	_, _ = k.Handle(releaseEvent(b))
	_, _ = k.Handle(releaseEvent(ctrl))
	end := keys.Key{ScanCode: keys.End, Extended: true}
	want := []keyboard.Event{
		{Key: ctrl, Kind: keyboard.Release},
		{Key: x, Kind: keyboard.Press},
		{Key: x, Kind: keyboard.Release},
		{Key: ctrl, Kind: keyboard.Press},
		{Key: ctrl, Kind: keyboard.Release},
		{Key: end, Kind: keyboard.Press},
		{Key: end, Kind: keyboard.Release},
		{Key: ctrl, Kind: keyboard.Press},
	}
	if !slices.Equal(out.events, want) {
		t.Errorf("rollover stale callback events = %v, want %v", out.events, want)
	}
}

func TestDelayRepeatPrioritizesLayerToggle(t *testing.T) {
	t.Parallel()

	cfg := parseConfig(t, `
[meta]
default = "base"

[global.actions]
delayed-alt = ["50ms", { layer-toggle = "alt" }]
other-toggle = { layer-toggle = "other" }

[global.remaps]
z = "@delayed-alt"
w = "@other-toggle"

[base]

[alt.remaps]
a = "c"

[other.remaps]
a = "d"
`)
	clock := new(testClock)
	out := new(recordingOutput)
	k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.WithAfterFunc(clock.AfterFunc))
	a, c, d, w, z := key(keys.A), key(keys.C), key(keys.D), key(keys.W), key(keys.Z)

	_, _ = k.Handle(pressEvent(z))
	clock.Advance(50 * time.Millisecond)
	_, _ = k.Handle(pressEvent(w))
	_, _ = k.Handle(pressEvent(a))
	_, _ = k.Handle(releaseEvent(a))

	// Repeat on z pauses for 50ms, then promotes alt back to the top of toggledLayers.
	_, _ = k.Handle(pressEvent(z))
	clock.Advance(50 * time.Millisecond)
	_, _ = k.Handle(pressEvent(a))
	_, _ = k.Handle(releaseEvent(a))
	_, _ = k.Handle(releaseEvent(z))
	_, _ = k.Handle(releaseEvent(w))

	want := []keyboard.Event{
		{Key: d, Kind: keyboard.Press},
		{Key: d, Kind: keyboard.Release},
		{Key: c, Kind: keyboard.Press},
		{Key: c, Kind: keyboard.Release},
	}
	if !slices.Equal(out.events, want) {
		t.Errorf("events = %v, want %v", out.events, want)
	}
}

func TestToggleRepeatReportsTapFlushError(t *testing.T) {
	t.Parallel()

	cfg := parseConfig(t, `
[meta]
default = "first"

[global.remaps]
a = { layer-toggle = "first" }
b = { layer-toggle = "second" }
c = ["10ms", { layer-toggle = "first" }]

[first]

[second.taps]
"x x" = "y"
`)
	failure := errors.New("tap flush failed")
	for _, tc := range []struct {
		name  string
		key   keys.Key
		delay time.Duration
	}{
		{name: "immediate", key: key(keys.A)},
		{name: "delayed", key: key(keys.C), delay: 10 * time.Millisecond},
	} {
		t.Run(tc.name, func(t *testing.T) {
			clock := new(testClock)
			out := &recordingOutput{err: failure, failAt: 1}
			var asyncErr error
			k := keyboard.NewSimulatedKeyboard(cfg, out,
				keyboard.WithAfterFunc(clock.AfterFunc),
				keyboard.WithErrorHandler(func(err error) { asyncErr = err }),
			)
			if _, err := k.Handle(pressEvent(tc.key)); err != nil {
				t.Fatal(err)
			}
			clock.Advance(tc.delay)
			x := key(keys.X)
			for _, event := range []keyboard.Event{pressEvent(key(keys.B)), pressEvent(x), releaseEvent(x)} {
				if _, err := k.Handle(event); err != nil {
					t.Fatal(err)
				}
			}

			_, repeatErr := k.Handle(pressEvent(tc.key))
			clock.Advance(tc.delay)
			if tc.delay == 0 {
				if !errors.Is(repeatErr, failure) || asyncErr != nil {
					t.Fatalf("repeat error = %v, async error = %v, want %v, nil", repeatErr, asyncErr, failure)
				}
			} else if repeatErr != nil || !errors.Is(asyncErr, failure) {
				t.Fatalf("repeat error = %v, async error = %v, want nil, %v", repeatErr, asyncErr, failure)
			}
		})
	}
}

func TestResetRestoresDefaultLayer(t *testing.T) {
	t.Parallel()

	cfg := parseConfig(t, `
[meta]
default = "base"

[global.actions]
to-alt = { layer-switch = "alt" }

[global.remaps]
1 = "@to-alt"

[base.remaps]
a = "b"

[alt.remaps]
a = "c"
`)
	out := new(recordingOutput)
	k := keyboard.NewSimulatedKeyboard(cfg, out)
	a, b, c, one := key(keys.A), key(keys.B), key(keys.C), key(keys.Digit1)

	_, _ = k.Handle(pressEvent(one))
	_, _ = k.Handle(releaseEvent(one))
	_, _ = k.Handle(pressEvent(a))

	if err := k.Reset(); err != nil {
		t.Fatalf("Reset() error = %v", err)
	}

	_, _ = k.Handle(pressEvent(a))
	_, _ = k.Handle(releaseEvent(a))

	want := []keyboard.Event{
		{Key: c, Kind: keyboard.Press},
		{Key: c, Kind: keyboard.Release},
		{Key: b, Kind: keyboard.Press},
		{Key: b, Kind: keyboard.Release},
	}
	if !slices.Equal(out.events, want) {
		t.Errorf("events = %v, want %v", out.events, want)
	}
}

func TestExitAction(t *testing.T) {
	t.Parallel()

	cfg := parseConfig(t, `
[global.remaps]
a = "exit"
b = ["c", "10ms", "@quit", { send-keys = "d" }]
x = ["20ms", { send-keys = "y" }]
z = { send-keys = "w" }

[global.actions]
quit = "exit"
`)
	for _, tc := range []struct {
		name    string
		trigger keys.Key
		delayed bool
		tap     bool
		want    []keyboard.Event
	}{
		{name: "direct", trigger: key(keys.A)},
		{
			name:    "delayed macro",
			trigger: key(keys.B),
			delayed: true,
			want:    []keyboard.Event{pressEvent(key(keys.C)), releaseEvent(key(keys.C))},
		},
		{
			name:    "released before delayed exit",
			trigger: key(keys.B),
			delayed: true,
			tap:     true,
			want:    []keyboard.Event{pressEvent(key(keys.C)), releaseEvent(key(keys.C))},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			clock := new(testClock)
			out := new(recordingOutput)
			k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.WithAfterFunc(clock.AfterFunc))
			check := func(event keyboard.Event, want keyboard.Disposition) {
				t.Helper()
				if got, err := k.Handle(event); got != want || err != nil {
					t.Fatalf("Handle(%v) = (%t, %v), want (%t, nil)", event, got, err, want)
				}
			}

			check(pressEvent(key(keys.X)), keyboard.Consume)
			check(pressEvent(tc.trigger), keyboard.Consume)
			if tc.tap {
				check(releaseEvent(tc.trigger), keyboard.Consume)
			}
			if tc.delayed {
				select {
				case <-k.ExitRequested():
					t.Fatal("exit requested before delay elapsed")
				default:
				}
				clock.Advance(10 * time.Millisecond)
			}
			select {
			case <-k.ExitRequested():
			default:
				t.Fatal("exit was not requested")
			}

			if !tc.tap {
				check(pressEvent(tc.trigger), keyboard.Consume)
				check(releaseEvent(tc.trigger), keyboard.Consume)
			}
			check(pressEvent(key(keys.Z)), keyboard.PassThrough)
			clock.Advance(20 * time.Millisecond)
			if err := k.ReleaseAll(); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(out.events, tc.want) {
				t.Fatalf("output = %v, want %v", out.events, tc.want)
			}
		})
	}
}

func TestPauseKeepsPendingMacrosAndRestoresModifiersOnRelease(t *testing.T) {
	cfg := parseConfig(t, `
[global.remaps]
'C-x' = ["b", "1h", { send-keys = "c" }]
p = "pause"
'C-r' = "resume"
y = ["1h", { send-keys = "z" }]
`)
	out := new(recordingOutput)
	clock := new(testClock)
	k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.WithAfterFunc(clock.AfterFunc))
	ctrl, b, x, p, r := key(keys.LeftCtrl), key(keys.B), key(keys.X), key(keys.P), key(keys.R)
	for _, step := range []struct {
		event keyboard.Event
		want  keyboard.Disposition
	}{
		{pressEvent(key(keys.Y)), keyboard.Consume},
		{releaseEvent(key(keys.Y)), keyboard.Consume},
		{pressEvent(ctrl), keyboard.PassThrough},
		{pressEvent(x), keyboard.Consume},
		{pressEvent(p), keyboard.Consume},
		{releaseEvent(p), keyboard.Consume},
		{pressEvent(r), keyboard.Consume},
		{releaseEvent(r), keyboard.Consume},
		{releaseEvent(x), keyboard.Consume},
	} {
		if got, err := k.Handle(step.event); got != step.want || err != nil {
			t.Fatalf("Handle(%v) = (%t, %v), want (%t, nil)", step.event, got, err, step.want)
		}
	}
	clock.Advance(time.Hour)
	if got, err := k.Handle(releaseEvent(ctrl)); got != keyboard.PassThrough || err != nil {
		t.Fatalf("release ctrl = (%t, %v), want passed through without error", got, err)
	}
	want := []keyboard.Event{
		releaseEvent(ctrl), pressEvent(b),
		pressEvent(key(keys.Z)), releaseEvent(key(keys.Z)),
		pressEvent(key(keys.C)), releaseEvent(key(keys.C)),
		releaseEvent(b), pressEvent(ctrl),
	}
	if !slices.Equal(out.events, want) {
		t.Errorf("output = %v, want %v", out.events, want)
	}
}

func TestPauseKeepsOutputHeldUntilPhysicalRelease(t *testing.T) {
	cfg := parseConfig(t, `
[global.remaps]
a = "b"
p = "pause"
`)
	failure := errors.New("release failed")
	out := &recordingOutput{failAt: 2, err: failure}
	k := keyboard.NewSimulatedKeyboard(cfg, out)
	a, p := key(keys.A), key(keys.P)
	if got, err := k.Handle(pressEvent(a)); got != keyboard.Consume || err != nil {
		t.Fatalf("press a = (%t, %v), want consumed without error", got, err)
	}
	if got, err := k.Handle(pressEvent(p)); got != keyboard.Consume || err != nil {
		t.Fatalf("press p = (%t, %v), want consumed without error", got, err)
	}
	if got, err := k.Handle(releaseEvent(p)); got != keyboard.Consume || err != nil {
		t.Fatalf("release p = (%t, %v), want consumed without error", got, err)
	}
	if got, err := k.Handle(pressEvent(key(keys.C))); got != keyboard.PassThrough || err != nil {
		t.Fatalf("press c = (%t, %v), want passed through without error", got, err)
	}
	if got, err := k.Handle(releaseEvent(a)); got != keyboard.Consume || !errors.Is(err, failure) {
		t.Fatalf("release a = (%t, %v), want consumed with release error", got, err)
	}
}

func TestPauseRetainsBaseLayerAndUsesReloadedControls(t *testing.T) {
	const settings = `
[meta]
default = "base"

[global.remaps]
p = "pause"
q = "exit"
s = { layer-switch = "nav" }
t = { layer-toggle = "temp" }
%s

[global.actions]
start = "resume"

[base.remaps]
a = "b"

[nav.remaps]
a = "c"
m = "resume"

[temp.remaps]
a = "d"
`
	out := new(recordingOutput)
	k := keyboard.NewSimulatedKeyboard(parseConfig(t, fmt.Sprintf(settings, `r = "resume"`)), out)
	check := func(event keyboard.Event, want keyboard.Disposition) {
		t.Helper()
		if got, err := k.Handle(event); got != want || err != nil {
			t.Fatalf("Handle(%v) = (%t, %v), want (%t, nil)", event, got, err, want)
		}
	}
	tap := func(scan uint16, want keyboard.Disposition) {
		t.Helper()
		check(pressEvent(key(scan)), want)
		check(releaseEvent(key(scan)), want)
	}

	tap(keys.S, keyboard.Consume)
	check(pressEvent(key(keys.T)), keyboard.Consume)
	tap(keys.A, keyboard.Consume)
	tap(keys.P, keyboard.Consume)
	k.ReplaceConfig(parseConfig(t, fmt.Sprintf(settings, `n = "@start"`)))
	tap(keys.R, keyboard.PassThrough)
	tap(keys.M, keyboard.PassThrough)
	tap(keys.A, keyboard.PassThrough)
	tap(keys.N, keyboard.Consume)
	tap(keys.A, keyboard.Consume)
	check(releaseEvent(key(keys.T)), keyboard.Consume)
	tap(keys.A, keyboard.Consume)
	want := []keyboard.Event{
		pressEvent(key(keys.D)), releaseEvent(key(keys.D)),
		pressEvent(key(keys.D)), releaseEvent(key(keys.D)),
		pressEvent(key(keys.C)), releaseEvent(key(keys.C)),
	}
	if !slices.Equal(out.events, want) {
		t.Errorf("output = %v, want %v", out.events, want)
	}
	tap(keys.P, keyboard.Consume)
	tap(keys.Q, keyboard.Consume)
	select {
	case <-k.ExitRequested():
	default:
		t.Fatal("exit was not requested while paused")
	}
}

func TestPausedControlsUseChordPrecedenceAndPhysicalModifiers(t *testing.T) {
	cfg := parseConfig(t, `
[global.remaps]
p = "pause"
r = "resume"
'C-r' = "pause"
'C-S-r' = "b"
'S-ctrl' = "exit"
c = "d"
`)
	k := keyboard.NewSimulatedKeyboard(cfg, new(recordingOutput))
	for _, step := range []struct {
		event keyboard.Event
		want  keyboard.Disposition
	}{
		{pressEvent(key(keys.P)), keyboard.Consume},
		{releaseEvent(key(keys.P)), keyboard.Consume},
		{pressEvent(key(keys.LeftCtrl)), keyboard.PassThrough},
		{pressEvent(key(keys.LeftShift)), keyboard.PassThrough},
		{pressEvent(key(keys.R)), keyboard.Consume},
		{releaseEvent(key(keys.R)), keyboard.Consume},
		{releaseEvent(key(keys.LeftShift)), keyboard.PassThrough},
		{releaseEvent(key(keys.LeftCtrl)), keyboard.PassThrough},
		{pressEvent(key(keys.C)), keyboard.PassThrough},
		{releaseEvent(key(keys.C)), keyboard.PassThrough},
		{pressEvent(key(keys.R)), keyboard.Consume},
		{releaseEvent(key(keys.R)), keyboard.Consume},
		{pressEvent(key(keys.C)), keyboard.Consume},
	} {
		if got, err := k.Handle(step.event); got != step.want || err != nil {
			t.Fatalf("Handle(%v) = (%t, %v), want (%t, nil)", step.event, got, err, step.want)
		}
	}
	select {
	case <-k.ExitRequested():
		t.Fatal("exit triggered without the required modifier")
	default:
	}
}

func TestMacroReportsOutputFailureAfterDelayedPause(t *testing.T) {
	cfg := parseConfig(t, `
[global.remaps]
a = ["b", "10ms", "pause", { send-keys = "e" }]
c = "d"
`)
	failure := errors.New("release failed")
	out := &recordingOutput{failAt: 2, err: failure}
	clock := new(testClock)
	var asyncErr error
	k := keyboard.NewSimulatedKeyboard(cfg, out,
		keyboard.WithAfterFunc(clock.AfterFunc),
		keyboard.WithErrorHandler(func(err error) { asyncErr = err }),
	)
	if got, err := k.Handle(pressEvent(key(keys.A))); got != keyboard.Consume || err != nil {
		t.Fatalf("press a = (%t, %v), want consumed without error", got, err)
	}
	clock.Advance(10 * time.Millisecond)
	if !errors.Is(asyncErr, failure) {
		t.Fatalf("asynchronous error = %v, want %v", asyncErr, failure)
	}
	if got, err := k.Handle(pressEvent(key(keys.C))); got != keyboard.PassThrough || err != nil {
		t.Fatalf("press c = (%t, %v), want passed through without error", got, err)
	}
}

func TestMacroResumesRemappingAfterPause(t *testing.T) {
	cfg := parseConfig(t, `
[global.remaps]
a = ["pause", "10ms", "resume", { send-keys = "b" }]
c = "d"
`)
	out := new(recordingOutput)
	clock := new(testClock)
	k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.WithAfterFunc(clock.AfterFunc))
	for _, phase := range []struct {
		advance time.Duration
		event   keyboard.Event
		want    keyboard.Disposition
	}{
		{0, pressEvent(key(keys.A)), keyboard.Consume},
		{0, pressEvent(key(keys.C)), keyboard.PassThrough},
		{0, releaseEvent(key(keys.C)), keyboard.PassThrough},
		{10 * time.Millisecond, pressEvent(key(keys.C)), keyboard.Consume},
	} {
		clock.Advance(phase.advance)
		if got, err := k.Handle(phase.event); got != phase.want || err != nil {
			t.Fatalf("Handle(%v) = (%t, %v), want (%t, nil)", phase.event, got, err, phase.want)
		}
	}
	want := []keyboard.Event{pressEvent(key(keys.B)), releaseEvent(key(keys.B)), pressEvent(key(keys.D))}
	if !slices.Equal(out.events, want) {
		t.Errorf("output = %v, want %v", out.events, want)
	}
}

func TestPausedControlsUseConsumedPhysicalModifiersAndIgnoreSynthetic(t *testing.T) {
	cfg := parseConfig(t, `
[global.remaps]
ctrl = "noop"
a = "ctrl"
'C-p' = "pause"
'C-r' = "resume"
c = "d"
`)
	k := keyboard.NewSimulatedKeyboard(cfg, new(recordingOutput))
	for _, step := range []struct {
		event keyboard.Event
		want  keyboard.Disposition
	}{
		{pressEvent(key(keys.LeftCtrl)), keyboard.Consume},
		{pressEvent(key(keys.P)), keyboard.Consume},
		{releaseEvent(key(keys.P)), keyboard.Consume},
		{pressEvent(key(keys.C)), keyboard.PassThrough},
		{releaseEvent(key(keys.C)), keyboard.PassThrough},
		{pressEvent(key(keys.R)), keyboard.Consume},
		{releaseEvent(key(keys.R)), keyboard.Consume},
		{releaseEvent(key(keys.LeftCtrl)), keyboard.Consume},
		{pressEvent(key(keys.C)), keyboard.Consume},
		{releaseEvent(key(keys.C)), keyboard.Consume},
		{pressEvent(key(keys.A)), keyboard.Consume},
		{pressEvent(key(keys.P)), keyboard.Consume},
		{releaseEvent(key(keys.P)), keyboard.Consume},
		{pressEvent(key(keys.R)), keyboard.PassThrough},
		{releaseEvent(key(keys.R)), keyboard.PassThrough},
		{pressEvent(key(keys.C)), keyboard.PassThrough},
		{releaseEvent(key(keys.C)), keyboard.PassThrough},
		{releaseEvent(key(keys.A)), keyboard.Consume},
		{pressEvent(key(keys.LeftCtrl)), keyboard.PassThrough},
		{pressEvent(key(keys.R)), keyboard.Consume},
		{releaseEvent(key(keys.R)), keyboard.Consume},
		{releaseEvent(key(keys.LeftCtrl)), keyboard.PassThrough},
		{pressEvent(key(keys.C)), keyboard.Consume},
		{releaseEvent(key(keys.C)), keyboard.Consume},
	} {
		if got, err := k.Handle(step.event); got != step.want || err != nil {
			t.Fatalf("Handle(%v) = (%t, %v), want (%t, nil)", step.event, got, err, step.want)
		}
	}
}

func TestPausedPassthroughReleasesSuppressedModifiers(t *testing.T) {
	cfg := parseConfig(t, `
[global.remaps]
'C-x' = "b"
p = "pause"
`)
	out := new(recordingOutput)
	k := keyboard.NewSimulatedKeyboard(cfg, out)
	ctrl, shift := key(keys.LeftCtrl), key(keys.LeftShift)
	x, p, b, c := key(keys.X), key(keys.P), key(keys.B), key(keys.C)

	for _, step := range []struct {
		event keyboard.Event
		want  keyboard.Disposition
	}{
		{pressEvent(ctrl), keyboard.PassThrough},
		{pressEvent(x), keyboard.Consume},
		{pressEvent(p), keyboard.Consume},
		{releaseEvent(p), keyboard.Consume},
		{pressEvent(shift), keyboard.PassThrough},
		{releaseEvent(shift), keyboard.PassThrough},
	} {
		if got, err := k.Handle(step.event); got != step.want || err != nil {
			t.Fatalf("Handle(%v) = (%t, %v), want (%t, nil)", step.event, got, err, step.want)
		}
	}

	wantBeforeC := []keyboard.Event{releaseEvent(ctrl), pressEvent(b)}
	if !slices.Equal(out.events, wantBeforeC) {
		t.Fatalf("output before c = %v, want %v", out.events, wantBeforeC)
	}

	if got, err := k.Handle(pressEvent(c)); got != keyboard.PassThrough || err != nil {
		t.Fatalf("press c = (%t, %v), want passed through without error", got, err)
	}

	wantAfterC := []keyboard.Event{releaseEvent(ctrl), pressEvent(b), releaseEvent(b), pressEvent(ctrl)}
	if !slices.Equal(out.events, wantAfterC) {
		t.Fatalf("output after c = %v, want %v", out.events, wantAfterC)
	}

	for _, step := range []struct {
		event keyboard.Event
		want  keyboard.Disposition
	}{
		{releaseEvent(c), keyboard.PassThrough},
		{releaseEvent(x), keyboard.Consume},
		{releaseEvent(ctrl), keyboard.PassThrough},
	} {
		if got, err := k.Handle(step.event); got != step.want || err != nil {
			t.Fatalf("Handle(%v) = (%t, %v), want (%t, nil)", step.event, got, err, step.want)
		}
	}
	if !slices.Equal(out.events, wantAfterC) {
		t.Fatalf("final output = %v, want %v", out.events, wantAfterC)
	}
}

func TestPausedPassthroughReleaseError(t *testing.T) {
	cfg := parseConfig(t, `
[global.remaps]
'C-x' = "b"
p = "pause"
`)
	failure := errors.New("release failed")
	out := &recordingOutput{failAt: 3, err: failure}
	k := keyboard.NewSimulatedKeyboard(cfg, out)
	ctrl, x, p, c := key(keys.LeftCtrl), key(keys.X), key(keys.P), key(keys.C)

	for _, step := range []struct {
		event keyboard.Event
		want  keyboard.Disposition
	}{
		{pressEvent(ctrl), keyboard.PassThrough},
		{pressEvent(x), keyboard.Consume},
		{pressEvent(p), keyboard.Consume},
		{releaseEvent(p), keyboard.Consume},
	} {
		if got, err := k.Handle(step.event); got != step.want || err != nil {
			t.Fatalf("Handle(%v) = (%t, %v), want (%t, nil)", step.event, got, err, step.want)
		}
	}

	if got, err := k.Handle(pressEvent(c)); got != keyboard.PassThrough || !errors.Is(err, failure) {
		t.Fatalf("press c = (%t, %v), want (PassThrough, %v)", got, err, failure)
	}
	if got, err := k.Handle(releaseEvent(c)); got != keyboard.PassThrough || err != nil {
		t.Fatalf("release c = (%t, %v), want passed through without error", got, err)
	}
}

func TestExternalControlsShareKeyboardState(t *testing.T) {
	pause := key(keys.P)
	resume := key(keys.R)
	cfg := config.NewConfig("", config.NewLayer(nil, nil, config.Remaps{
		keys.NewChord(pause):  config.NewInlineActionBinding(config.NewPauseAction()),
		keys.NewChord(resume): config.NewInlineActionBinding(config.NewResumeAction()),
	}, nil, nil), nil)
	k := keyboard.NewSimulatedKeyboard(cfg, new(recordingOutput))
	if _, err := k.Handle(pressEvent(pause)); err != nil || !k.Paused() {
		t.Fatalf("configured pause: paused = %t, error = %v", k.Paused(), err)
	}
	k.SetPaused(false)
	if k.Paused() {
		t.Fatal("external resume left remapping paused")
	}
	k.SetPaused(true)
	if _, err := k.Handle(pressEvent(resume)); err != nil || k.Paused() {
		t.Fatalf("configured resume: paused = %t, error = %v", k.Paused(), err)
	}
	k.RequestExit()
	k.RequestExit()
	select {
	case <-k.ExitRequested():
	default:
		t.Fatal("external exit did not close the notification channel")
	}
}

func TestPauseChangedCoalescesNotifications(t *testing.T) {
	k := keyboard.NewSimulatedKeyboard(config.Config{}, nil)
	k.SetPaused(true)
	k.SetPaused(false)
	select {
	case <-k.PauseChanged():
		if k.Paused() {
			t.Fatal("remapping is paused after resuming")
		}
	default:
		t.Fatal("missing pause state notification")
	}

	k.SetPaused(false)
	select {
	case <-k.PauseChanged():
		t.Fatal("unexpected notification for unchanged state")
	default:
	}
}
