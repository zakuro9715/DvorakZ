package keyboard_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/zakuro9715/DvorakZ/keyboard"
	"github.com/zakuro9715/DvorakZ/keys"
)

func TestPressOutputFailurePassesThroughWithoutPressedState(t *testing.T) {
	t.Parallel()

	wantErr := errors.New("send failed")
	a := key(keys.A)

	t.Run("remap", func(t *testing.T) {
		cfg := parseConfig(t, `[global.remaps]
a = "b"`)
		out := &recordingOutput{err: wantErr}
		k := keyboard.NewSimulatedKeyboard(cfg, out)

		if got, err := k.Handle(pressEvent(a), time.Time{}); got != keyboard.PassThrough || !errors.Is(err, wantErr) {
			t.Fatalf("Handle(a down) = (%t, %v), want PassThrough with %v", got, err, wantErr)
		}
		if got, err := k.Handle(releaseEvent(a), time.Time{}); got != keyboard.PassThrough || err != nil {
			t.Fatalf("Handle(a up) = (%t, %v), want PassThrough", got, err)
		}
		if err := k.ReleaseAll(); err != nil || len(out.events) != 1 {
			t.Fatalf("ReleaseAll() = %v, events = %v", err, out.events)
		}
	})

	t.Run("send-keys", func(t *testing.T) {
		cfg := parseConfig(t, `[global.remaps]
a = "@emit"
[global.actions]
emit = { send-keys = "b" }`)
		out := &recordingOutput{err: wantErr}
		k := keyboard.NewSimulatedKeyboard(cfg, out)

		if got, err := k.Handle(pressEvent(a), time.Time{}); got != keyboard.PassThrough || !errors.Is(err, wantErr) {
			t.Fatalf("Handle(a down) = (%t, %v), want PassThrough with %v", got, err, wantErr)
		}
		if got, err := k.Handle(releaseEvent(a), time.Time{}); got != keyboard.PassThrough || err != nil {
			t.Fatalf("Handle(a up) = (%t, %v), want PassThrough", got, err)
		}
	})
}

func TestSendSequenceStopsAtFailedEventAndSharesHeldModifiers(t *testing.T) {
	t.Parallel()

	ctrl, a, shift := key(keys.LeftCtrl), key(keys.A), key(keys.LeftShift)
	b, c := key(keys.B), key(keys.C)
	wantErr := errors.New("send event")

	t.Run("stops at first failure", func(t *testing.T) {
		cfg := parseConfig(t, `[global.remaps]
b = "@sequence"
[global.actions]
sequence = { send-keys = "ctrl a shift" }`)
		sequenceEvents := []keyboard.Event{
			{Key: ctrl, Kind: keyboard.Press},
			{Key: ctrl, Kind: keyboard.Release},
			{Key: a, Kind: keyboard.Press},
			{Key: a, Kind: keyboard.Release},
			{Key: shift, Kind: keyboard.Press},
			{Key: shift, Kind: keyboard.Release},
		}
		for i := range sequenceEvents {
			out := &recordingOutput{err: wantErr, failAt: i + 1}
			k := keyboard.NewSimulatedKeyboard(cfg, out)
			if got, err := k.Handle(pressEvent(b), time.Time{}); got != keyboard.PassThrough || !errors.Is(err, wantErr) {
				t.Fatalf("step %d: Handle = (%t, %v), want PassThrough with %v", i, got, err, wantErr)
			}
			if !slices.Equal(out.events, sequenceEvents[:i+1]) {
				t.Errorf("step %d: events = %v, want %v", i, out.events, sequenceEvents[:i+1])
			}
		}
	})

	t.Run("shares held modifier", func(t *testing.T) {
		cfg := parseConfig(t, `[global.remaps]
a = "ctrl"
b = "@emit"
[global.actions]
emit = { send-keys = "ctrl c" }`)
		out := new(recordingOutput)
		k := keyboard.NewSimulatedKeyboard(cfg, out)

		for _, ev := range []keyboard.Event{pressEvent(a), pressEvent(b), releaseEvent(b), releaseEvent(a)} {
			if got, err := k.Handle(ev, time.Time{}); got != keyboard.Consume || err != nil {
				t.Fatalf("Handle(%v) = (%t, %v)", ev, got, err)
			}
		}
		want := []keyboard.Event{
			{Key: ctrl, Kind: keyboard.Press},
			{Key: c, Kind: keyboard.Press},
			{Key: c, Kind: keyboard.Release},
			{Key: ctrl, Kind: keyboard.Release},
		}
		if !slices.Equal(out.events, want) {
			t.Errorf("events = %v, want %v", out.events, want)
		}
	})
}

func TestPressRollbackMultiKeyAction(t *testing.T) {
	t.Parallel()

	sendErr := errors.New("send failed")
	cfg := parseConfig(t, `
[global.actions]
abc = "a b c"
[global.remaps]
x = "@abc"
`)
	out := &recordingOutput{failures: map[int]error{3: sendErr}} // c:down fails after a:down, b:down
	k := keyboard.NewSimulatedKeyboard(cfg, out)
	x, a, b := key(keys.X), key(keys.A), key(keys.B)

	if got, err := k.Handle(pressEvent(x), time.Time{}); got != keyboard.PassThrough || !errors.Is(err, sendErr) {
		t.Fatalf("Handle(x down) = (%t, %v), want PassThrough with %v", got, err, sendErr)
	}
	want := []keyboard.Event{
		{Key: a, Kind: keyboard.Press},
		{Key: b, Kind: keyboard.Press},
		{Key: key(keys.C), Kind: keyboard.Press},
		{Key: b, Kind: keyboard.Release},
		{Key: a, Kind: keyboard.Release},
	}
	if !slices.Equal(out.events, want) {
		t.Errorf("events = %v, want %v", out.events, want)
	}
	if got, err := k.Handle(releaseEvent(x), time.Time{}); got != keyboard.PassThrough || err != nil {
		t.Fatalf("Handle(x up) = (%t, %v), want PassThrough", got, err)
	}
	if err := k.ReleaseAll(); err != nil || len(out.events) != len(want) {
		t.Errorf("ReleaseAll() = %v, events = %v, want no held keys", err, out.events)
	}
}

func TestPressRollbackDuplicateKeyInAction(t *testing.T) {
	t.Parallel()

	sendErr := errors.New("send failed")
	cfg := parseConfig(t, `
[global.actions]
aa = "a a"
[global.remaps]
x = "@aa"
`)
	out := &recordingOutput{failures: map[int]error{2: sendErr}} // 1=a:down, 2=a:press fails
	k := keyboard.NewSimulatedKeyboard(cfg, out)
	x := key(keys.X)

	if got, err := k.Handle(pressEvent(x), time.Time{}); got != keyboard.PassThrough || !errors.Is(err, sendErr) {
		t.Fatalf("Handle(x down) = (%t, %v), want PassThrough with %v", got, err, sendErr)
	}
	if got, err := k.Handle(releaseEvent(x), time.Time{}); got != keyboard.PassThrough || err != nil {
		t.Fatalf("Handle(x up) = (%t, %v), want PassThrough", got, err)
	}
	if err := k.ReleaseAll(); err != nil || len(out.events) != 3 {
		t.Errorf("ReleaseAll() = %v, events = %v, want 3 events (a:down, a:press, a:up)", err, out.events)
	}
}

func TestCompoundFailureRollsBackAndAbortsLayerChange(t *testing.T) {
	t.Parallel()

	sendErr := errors.New("send failed")
	cleanupErr := errors.New("cleanup failed")
	cfg := parseConfig(t, `
default = "first"
[src]
def = ["q"]
[first]
def = ["x"]
[second]
def = ["y"]
[global.actions]
combo = [{ layer-switch = "second" }, { layer-toggle = "second" }, "a b", { send-keys = "c" }]
[global.remaps]
1 = "@combo"
`)
	out := &recordingOutput{failures: map[int]error{3: sendErr, 4: cleanupErr}} // c:down fails; b:up fails during rollback
	k := keyboard.NewSimulatedKeyboard(cfg, out)
	one, q, b, x := key(keys.Digit1), key(keys.Q), key(keys.B), key(keys.X)

	if got, err := k.Handle(pressEvent(one), time.Time{}); got != keyboard.PassThrough || !errors.Is(err, sendErr) || !errors.Is(err, cleanupErr) {
		t.Fatalf("Handle(1 down) = (%t, %v), want PassThrough with joined errors", got, err)
	}

	// Layer must still be "first" (q -> x).
	out.failures = nil
	out.events = nil
	for _, ev := range []keyboard.Event{pressEvent(q), releaseEvent(q)} {
		if got, err := k.Handle(ev, time.Time{}); got != keyboard.Consume || err != nil {
			t.Fatalf("Handle(q) = (%t, %v)", got, err)
		}
	}
	want := []keyboard.Event{{Key: x, Kind: keyboard.Press}, {Key: x, Kind: keyboard.Release}}
	if !slices.Equal(out.events, want) {
		t.Errorf("post-failure events = %v, want %v", out.events, want)
	}

	// ReleaseAll recovers the key whose rollback release failed.
	if err := k.ReleaseAll(); err != nil {
		t.Fatal(err)
	}
	if got := out.events[len(out.events)-1]; got != (keyboard.Event{Key: b, Kind: keyboard.Release}) {
		t.Errorf("last ReleaseAll event = %v, want b:up", got)
	}
}

func TestRepeatErrorRetainsPressedAndToggledLayerUntilRelease(t *testing.T) {
	t.Parallel()

	cfg := parseConfig(t, `
default = "first"
[src]
def = ["a"]
[first]
def = ["b"]
[second]
def = ["c"]
[global.actions]
combo = ["ctrl", { send-keys = "x" }, { layer-toggle = "second" }]
[global.remaps]
1 = "@combo"
`)
	failure := errors.New("repeat failed")
	for _, failAt := range []int{4, 5} {
		// 1=ctrl:down, 2=x:down, 3=x:up, 4=ctrl:press, 5=x:down
		out := &recordingOutput{failures: map[int]error{failAt: failure}}
		k := keyboard.NewSimulatedKeyboard(cfg, out)
		one, a, b, c, ctrl := key(keys.Digit1), key(keys.A), key(keys.B), key(keys.C), key(keys.LeftCtrl)

		if got, err := k.Handle(pressEvent(one), time.Time{}); got != keyboard.Consume || err != nil {
			t.Fatalf("press = (%t, %v)", got, err)
		}
		if got, err := k.Handle(pressEvent(one), time.Time{}); got != keyboard.Consume || !errors.Is(err, failure) {
			t.Fatalf("repeat(failAt=%d) = (%t, %v), want Consume with %v", failAt, got, err, failure)
		}

		// Toggle remains active until release.
		out.failures = nil
		out.events = nil
		for _, ev := range []keyboard.Event{pressEvent(a), releaseEvent(a), releaseEvent(one), pressEvent(a), releaseEvent(a)} {
			if got, err := k.Handle(ev, time.Time{}); got != keyboard.Consume || err != nil {
				t.Fatalf("Handle(%v) = (%t, %v)", ev, got, err)
			}
		}
		want := []keyboard.Event{
			{Key: c, Kind: keyboard.Press},
			{Key: c, Kind: keyboard.Release},
			{Key: ctrl, Kind: keyboard.Release},
			{Key: b, Kind: keyboard.Press},
			{Key: b, Kind: keyboard.Release},
		}
		if !slices.Equal(out.events, want) {
			t.Errorf("failAt=%d events = %v, want %v", failAt, out.events, want)
		}
	}
}

func TestReleaseBestEffortAndReleaseAllRecovery(t *testing.T) {
	t.Parallel()

	t.Run("release continues releasing all remaining keys on partial failure", func(t *testing.T) {
		cfg := parseConfig(t, `
[global.actions]
abc = "a b c"
[global.remaps]
x = "@abc"
`)
		releaseErr := errors.New("b release failed")
		// 1=a:down, 2=b:down, 3=c:down, 4=c:up, 5=b:up (fails), 6=a:up
		out := &recordingOutput{failures: map[int]error{5: releaseErr}}
		k := keyboard.NewSimulatedKeyboard(cfg, out)
		x, a, b, c := key(keys.X), key(keys.A), key(keys.B), key(keys.C)

		if _, err := k.Handle(pressEvent(x), time.Time{}); err != nil {
			t.Fatal(err)
		}
		if got, err := k.Handle(releaseEvent(x), time.Time{}); got != keyboard.Consume || !errors.Is(err, releaseErr) {
			t.Fatalf("release = (%t, %v), want Consume with %v", got, err, releaseErr)
		}
		want := []keyboard.Event{
			{Key: a, Kind: keyboard.Press},
			{Key: b, Kind: keyboard.Press},
			{Key: c, Kind: keyboard.Press},
			{Key: c, Kind: keyboard.Release},
			{Key: b, Kind: keyboard.Release},
			{Key: a, Kind: keyboard.Release},
		}
		if !slices.Equal(out.events, want) {
			t.Fatalf("events = %v, want %v", out.events, want)
		}

		// Failed b:up remains tracked in emitted and is retried by ReleaseAll.
		out.failures = nil
		if err := k.ReleaseAll(); err != nil {
			t.Fatal(err)
		}
		if got := out.events[len(out.events)-1]; got != (keyboard.Event{Key: b, Kind: keyboard.Release}) {
			t.Errorf("last ReleaseAll event = %v, want b:up", got)
		}
	})

	t.Run("ReleaseAll clears toggled layers and retries failed releases", func(t *testing.T) {
		cfg := parseConfig(t, `
default = "first"
[src]
def = ["a"]
[first]
def = ["b"]
[second]
def = ["c"]
[global.actions]
hold-second = ["x", { layer-toggle = "second" }]
[global.remaps]
1 = "@hold-second"
`)
		failure := errors.New("release failed")
		out := &recordingOutput{failures: map[int]error{2: failure}}
		k := keyboard.NewSimulatedKeyboard(cfg, out)
		one, a, b, x := key(keys.Digit1), key(keys.A), key(keys.B), key(keys.X)

		if _, err := k.Handle(pressEvent(one), time.Time{}); err != nil {
			t.Fatal(err)
		}
		if err := k.ReleaseAll(); !errors.Is(err, failure) {
			t.Fatalf("first ReleaseAll = %v, want %v", err, failure)
		}
		// Toggled layer is cleared immediately even if ReleaseAll failed to emit x:up.
		out.failures = nil
		if err := k.ReleaseAll(); err != nil {
			t.Fatal(err)
		}
		if err := k.ReleaseAll(); err != nil {
			t.Fatal(err)
		}
		for _, ev := range []keyboard.Event{pressEvent(a), releaseEvent(a)} {
			if _, err := k.Handle(ev, time.Time{}); err != nil {
				t.Fatal(err)
			}
		}
		want := []keyboard.Event{
			{Key: x, Kind: keyboard.Press},
			{Key: x, Kind: keyboard.Release},
			{Key: x, Kind: keyboard.Release},
			{Key: b, Kind: keyboard.Press},
			{Key: b, Kind: keyboard.Release},
		}
		if !slices.Equal(out.events, want) {
			t.Errorf("events = %v, want %v", out.events, want)
		}
	})
}

func TestSuppressFailureRollsBackFirstModifier(t *testing.T) {
	t.Parallel()

	ctrl, shift := key(keys.LeftCtrl), key(keys.LeftShift)
	a := key(keys.A)
	sendErr := errors.New("send failed")
	cfg := parseConfig(t, `
[global.remaps]
C-S-a = "home"
`)
	// 1=ctrl:up (ok), 2=shift:up (fails), rollback restores ctrl:down
	out := &recordingOutput{failures: map[int]error{2: sendErr}}
	k := keyboard.NewSimulatedKeyboard(cfg, out)

	for _, ev := range []keyboard.Event{pressEvent(ctrl), pressEvent(shift)} {
		if got, err := k.Handle(ev, time.Time{}); got != keyboard.PassThrough || err != nil {
			t.Fatalf("Handle(%v) = (%t, %v)", ev, got, err)
		}
	}
	if got, err := k.Handle(pressEvent(a), time.Time{}); got != keyboard.PassThrough || !errors.Is(err, sendErr) {
		t.Fatalf("Handle(a down) = (%t, %v), want PassThrough with %v", got, err, sendErr)
	}
	want := []keyboard.Event{
		{Key: ctrl, Kind: keyboard.Release},
		{Key: shift, Kind: keyboard.Release},
		{Key: ctrl, Kind: keyboard.Press},
	}
	if !slices.Equal(out.events, want) {
		t.Errorf("events = %v, want %v", out.events, want)
	}
}

func TestStepFailureAfterSuppressRestoresModifiers(t *testing.T) {
	t.Parallel()

	ctrl, a := key(keys.LeftCtrl), key(keys.A)
	home := keys.Key{ScanCode: keys.Home, Extended: true}
	sendErr := errors.New("send failed")
	cfg := parseConfig(t, `
[global.remaps]
C-a = "home"
`)
	// 1=ctrl:up (ok), 2=home:down (fails), rollback restores ctrl:down
	out := &recordingOutput{failures: map[int]error{2: sendErr}}
	k := keyboard.NewSimulatedKeyboard(cfg, out)

	if _, err := k.Handle(pressEvent(ctrl), time.Time{}); err != nil {
		t.Fatal(err)
	}
	if got, err := k.Handle(pressEvent(a), time.Time{}); got != keyboard.PassThrough || !errors.Is(err, sendErr) {
		t.Fatalf("Handle(a down) = (%t, %v), want PassThrough with %v", got, err, sendErr)
	}
	want := []keyboard.Event{
		{Key: ctrl, Kind: keyboard.Release},
		{Key: home, Kind: keyboard.Press},
		{Key: ctrl, Kind: keyboard.Press},
	}
	if !slices.Equal(out.events, want) {
		t.Errorf("events = %v, want %v", out.events, want)
	}
	// ReleaseAll cleans up the restored ctrl.
	out.failures = nil
	if err := k.ReleaseAll(); err != nil {
		t.Fatal(err)
	}
	if got := out.events[len(out.events)-1]; got != releaseEvent(ctrl) {
		t.Errorf("last ReleaseAll event = %v, want ctrl:up", got)
	}
}

func TestSuppressedPhysicalModifierStaysConsumed(t *testing.T) {
	t.Parallel()

	ctrl, a, caps := key(keys.LeftCtrl), key(keys.A), key(keys.CapsLock)
	home := keys.Key{ScanCode: keys.Home, Extended: true}
	cfg := parseConfig(t, `
[global.remaps]
C-a = "home"
caps = "ctrl"
`)
	out := new(recordingOutput)
	k := keyboard.NewSimulatedKeyboard(cfg, out)

	// Press caps (-> ctrl:down), then a (-> ctrl:up home:down), then physical ctrl:down and repeat.
	steps := []struct {
		event keyboard.Event
		want  keyboard.Disposition
	}{
		{pressEvent(caps), keyboard.Consume},
		{pressEvent(a), keyboard.Consume},
		{pressEvent(ctrl), keyboard.Consume},
		{pressEvent(ctrl), keyboard.Consume},
		{releaseEvent(a), keyboard.Consume},
		{releaseEvent(caps), keyboard.Consume},
		{releaseEvent(ctrl), keyboard.PassThrough},
	}
	for _, step := range steps {
		if got, err := k.Handle(step.event, time.Time{}); got != step.want || err != nil {
			t.Fatalf("Handle(%v) = (%t, %v), want (%t, nil)", step.event, got, err, step.want)
		}
	}

	want := []keyboard.Event{
		{Key: ctrl, Kind: keyboard.Press},
		{Key: ctrl, Kind: keyboard.Release},
		{Key: home, Kind: keyboard.Press},
		{Key: home, Kind: keyboard.Release},
		{Key: ctrl, Kind: keyboard.Press},
	}
	if !slices.Equal(out.events, want) {
		t.Errorf("events = %v, want %v", out.events, want)
	}
}

func TestSuppressedSyntheticModifierRepeatStaysSuppressed(t *testing.T) {
	t.Parallel()

	ctrl, a, caps := key(keys.LeftCtrl), key(keys.A), key(keys.CapsLock)
	home := keys.Key{ScanCode: keys.Home, Extended: true}
	cfg := parseConfig(t, `
[global.remaps]
caps = "ctrl"
C-a = "home"
`)
	out := new(recordingOutput)
	k := keyboard.NewSimulatedKeyboard(cfg, out)

	for _, ev := range []keyboard.Event{
		pressEvent(caps),
		pressEvent(a),
		pressEvent(caps), // synthetic repeat while ctrl is suppressed
		pressEvent(a),    // destination repeat
		releaseEvent(a),
		releaseEvent(caps),
	} {
		if got, err := k.Handle(ev, time.Time{}); got != keyboard.Consume || err != nil {
			t.Fatalf("Handle(%v) = (%t, %v), want Consume", ev, got, err)
		}
	}

	want := []keyboard.Event{
		{Key: ctrl, Kind: keyboard.Press},
		{Key: ctrl, Kind: keyboard.Release},
		{Key: home, Kind: keyboard.Press},
		{Key: home, Kind: keyboard.Press},
		{Key: home, Kind: keyboard.Release},
		{Key: ctrl, Kind: keyboard.Press},
		{Key: ctrl, Kind: keyboard.Release},
	}
	if !slices.Equal(out.events, want) {
		t.Errorf("events = %v, want %v", out.events, want)
	}
}

func TestRolloverAutoReleaseFailureRecovers(t *testing.T) {
	t.Parallel()

	ctrl, a, b := key(keys.LeftCtrl), key(keys.A), key(keys.B)
	home := keys.Key{ScanCode: keys.Home, Extended: true}
	end := keys.Key{ScanCode: keys.End, Extended: true}
	releaseErr := errors.New("release failed")
	cfg := parseConfig(t, `
[global.remaps]
C-a = "home"
C-b = "end"
`)
	// 1=ctrl:up, 2=home:down, 3=home:up (fails during rollover auto-release), 4=ctrl:down
	out := &recordingOutput{failures: map[int]error{3: releaseErr}}
	k := keyboard.NewSimulatedKeyboard(cfg, out)

	if got, err := k.Handle(pressEvent(ctrl), time.Time{}); got != keyboard.PassThrough || err != nil {
		t.Fatalf("ctrl down = (%t, %v)", got, err)
	}
	if got, err := k.Handle(pressEvent(a), time.Time{}); got != keyboard.Consume || err != nil {
		t.Fatalf("a down = (%t, %v)", got, err)
	}
	if got, err := k.Handle(pressEvent(b), time.Time{}); got != keyboard.PassThrough || !errors.Is(err, releaseErr) {
		t.Fatalf("b down = (%t, %v), want PassThrough with %v", got, err, releaseErr)
	}
	// b was recorded as passthrough, so transient recovery keeps repeats and release in passthrough mode.
	out.failures = nil
	if got, err := k.Handle(pressEvent(b), time.Time{}); got != keyboard.PassThrough || err != nil {
		t.Fatalf("b repeat = (%t, %v), want PassThrough", got, err)
	}
	if got, err := k.Handle(releaseEvent(b), time.Time{}); got != keyboard.PassThrough || err != nil {
		t.Fatalf("b up = (%t, %v), want PassThrough", got, err)
	}
	// End was never emitted; ReleaseAll recovers the failed home:up and restored ctrl:down.
	if err := k.ReleaseAll(); err != nil {
		t.Fatal(err)
	}
	for _, ev := range out.events {
		if ev.Key == end {
			t.Fatalf("unexpected end event %v in %v", ev, out.events)
		}
	}
	wantPrefix := []keyboard.Event{
		{Key: ctrl, Kind: keyboard.Release},
		{Key: home, Kind: keyboard.Press},
		{Key: home, Kind: keyboard.Release},
		{Key: ctrl, Kind: keyboard.Press},
	}
	if !slices.Equal(out.events[:4], wantPrefix) {
		t.Errorf("events prefix = %v, want %v", out.events[:4], wantPrefix)
	}
}

func TestSendSequenceEmitsSuppressedModifierTap(t *testing.T) {
	t.Parallel()

	ctrl, a, c := key(keys.LeftCtrl), key(keys.A), key(keys.C)
	cfg := parseConfig(t, `
[global.actions]
seq = { send-keys = "ctrl c" }
[global.remaps]
C-a = "@seq"
`)
	out := new(recordingOutput)
	k := keyboard.NewSimulatedKeyboard(cfg, out)

	if got, err := k.Handle(pressEvent(ctrl), time.Time{}); got != keyboard.PassThrough || err != nil {
		t.Fatalf("Handle(ctrl down) = (%t, %v)", got, err)
	}
	for _, ev := range []keyboard.Event{pressEvent(a), pressEvent(a), releaseEvent(a)} {
		if got, err := k.Handle(ev, time.Time{}); got != keyboard.Consume || err != nil {
			t.Fatalf("Handle(%v) = (%t, %v)", ev, got, err)
		}
	}
	if got, err := k.Handle(releaseEvent(ctrl), time.Time{}); got != keyboard.PassThrough || err != nil {
		t.Fatalf("Handle(ctrl up) = (%t, %v)", got, err)
	}

	want := []keyboard.Event{
		{Key: ctrl, Kind: keyboard.Release}, // suppress ctrl
		{Key: ctrl, Kind: keyboard.Press},   // tap ctrl down
		{Key: ctrl, Kind: keyboard.Release}, // tap ctrl up
		{Key: c, Kind: keyboard.Press},
		{Key: c, Kind: keyboard.Release},
		{Key: ctrl, Kind: keyboard.Press},   // repeat tap ctrl down
		{Key: ctrl, Kind: keyboard.Release}, // repeat tap ctrl up
		{Key: c, Kind: keyboard.Press},
		{Key: c, Kind: keyboard.Release},
		{Key: ctrl, Kind: keyboard.Press}, // restore ctrl
	}
	if !slices.Equal(out.events, want) {
		t.Errorf("events = %v, want %v", out.events, want)
	}
}

func TestSendSequenceSuppressedModifierFailures(t *testing.T) {
	t.Parallel()

	ctrl, a := key(keys.LeftCtrl), key(keys.A)
	cfg := parseConfig(t, `
[global.actions]
seq = { send-keys = "ctrl c" }
[global.remaps]
C-a = "@seq"
`)

	t.Run("press failure rolls back suppression", func(t *testing.T) {
		sendErr := errors.New("press failed")
		// 1=ctrl:up (suppress), 2=ctrl:down (suppressed tap press fails)
		out := &recordingOutput{err: sendErr, failAt: 2}
		k := keyboard.NewSimulatedKeyboard(cfg, out)

		if got, err := k.Handle(pressEvent(ctrl), time.Time{}); got != keyboard.PassThrough || err != nil {
			t.Fatalf("Handle(ctrl down) = (%t, %v)", got, err)
		}
		if got, err := k.Handle(pressEvent(a), time.Time{}); got != keyboard.PassThrough || !errors.Is(err, sendErr) {
			t.Fatalf("Handle(a down) = (%t, %v), want PassThrough with %v", got, err, sendErr)
		}
		want := []keyboard.Event{
			{Key: ctrl, Kind: keyboard.Release},
			{Key: ctrl, Kind: keyboard.Press},
			{Key: ctrl, Kind: keyboard.Press}, // rollback restores ctrl
		}
		if !slices.Equal(out.events, want) {
			t.Errorf("events = %v, want %v", out.events, want)
		}
	})

	t.Run("release failure tracks emitted for ReleaseAll", func(t *testing.T) {
		releaseErr := errors.New("release failed")
		// 1..5=initial press (ctrl:up, ctrl:down, ctrl:up, c:down, c:up)
		// 6=repeat ctrl:down, 7=repeat ctrl:up (fails)
		out := &recordingOutput{failures: map[int]error{7: releaseErr}}
		k := keyboard.NewSimulatedKeyboard(cfg, out)

		if _, err := k.Handle(pressEvent(ctrl), time.Time{}); err != nil {
			t.Fatal(err)
		}
		if got, err := k.Handle(pressEvent(a), time.Time{}); got != keyboard.Consume || err != nil {
			t.Fatalf("Handle(a down) = (%t, %v)", got, err)
		}
		if got, err := k.Handle(pressEvent(a), time.Time{}); got != keyboard.Consume || !errors.Is(err, releaseErr) {
			t.Fatalf("Handle(a repeat) = (%t, %v), want Consume with %v", got, err, releaseErr)
		}
		out.failures = nil
		if err := k.ReleaseAll(); err != nil {
			t.Fatal(err)
		}
		if got := out.events[len(out.events)-1]; got != (keyboard.Event{Key: ctrl, Kind: keyboard.Release}) {
			t.Errorf("last ReleaseAll event = %v, want ctrl:up", got)
		}
	})
}

func TestMultiActionRestoresSuppressedModifierAtHoldStep(t *testing.T) {
	t.Parallel()

	ctrl := key(keys.LeftCtrl)
	a, c, x := key(keys.A), key(keys.C), key(keys.X)
	cfg := parseConfig(t, `
[global.actions]
macro = [{ send-keys = "x" }, "ctrl c"]
[global.remaps]
C-a = "@macro"
`)
	out := new(recordingOutput)
	k := keyboard.NewSimulatedKeyboard(cfg, out)

	if got, err := k.Handle(pressEvent(ctrl), time.Time{}); got != keyboard.PassThrough || err != nil {
		t.Fatalf("Handle(ctrl down) = (%t, %v)", got, err)
	}
	for _, ev := range []keyboard.Event{pressEvent(a), releaseEvent(a)} {
		if got, err := k.Handle(ev, time.Time{}); got != keyboard.Consume || err != nil {
			t.Fatalf("Handle(%v) = (%t, %v)", ev, got, err)
		}
	}
	if got, err := k.Handle(releaseEvent(ctrl), time.Time{}); got != keyboard.PassThrough || err != nil {
		t.Fatalf("Handle(ctrl up) = (%t, %v)", got, err)
	}

	want := []keyboard.Event{
		{Key: ctrl, Kind: keyboard.Release}, // suppress ctrl before x tap
		{Key: x, Kind: keyboard.Press},
		{Key: x, Kind: keyboard.Release},
		{Key: ctrl, Kind: keyboard.Press}, // restore ctrl right before holding ctrl+c
		{Key: c, Kind: keyboard.Press},
		{Key: c, Kind: keyboard.Release},
	}
	if !slices.Equal(out.events, want) {
		t.Errorf("events = %v, want %v", out.events, want)
	}
}

func TestMultiActionKeepsUnrequestedSuppressedModifierUntilRelease(t *testing.T) {
	t.Parallel()

	ctrl, shift := key(keys.LeftCtrl), key(keys.LeftShift)
	a, c, x := key(keys.A), key(keys.C), key(keys.X)
	cfg := parseConfig(t, `
[global.actions]
macro = [{ send-keys = "x" }, "ctrl c"]
[global.remaps]
C-S-a = "@macro"
`)
	out := new(recordingOutput)
	k := keyboard.NewSimulatedKeyboard(cfg, out)

	for _, ev := range []keyboard.Event{pressEvent(ctrl), pressEvent(shift)} {
		if got, err := k.Handle(ev, time.Time{}); got != keyboard.PassThrough || err != nil {
			t.Fatalf("Handle(%v) = (%t, %v)", ev, got, err)
		}
	}
	for _, ev := range []keyboard.Event{pressEvent(a), releaseEvent(a)} {
		if got, err := k.Handle(ev, time.Time{}); got != keyboard.Consume || err != nil {
			t.Fatalf("Handle(%v) = (%t, %v)", ev, got, err)
		}
	}
	for _, ev := range []keyboard.Event{releaseEvent(shift), releaseEvent(ctrl)} {
		if got, err := k.Handle(ev, time.Time{}); got != keyboard.PassThrough || err != nil {
			t.Fatalf("Handle(%v) = (%t, %v)", ev, got, err)
		}
	}

	want := []keyboard.Event{
		{Key: ctrl, Kind: keyboard.Release},
		{Key: shift, Kind: keyboard.Release},
		{Key: x, Kind: keyboard.Press},
		{Key: x, Kind: keyboard.Release},
		{Key: ctrl, Kind: keyboard.Press}, // only ctrl restored before ctrl+c
		{Key: c, Kind: keyboard.Press},
		{Key: c, Kind: keyboard.Release},
		{Key: shift, Kind: keyboard.Press}, // shift restored on a:up
	}
	if !slices.Equal(out.events, want) {
		t.Errorf("events = %v, want %v", out.events, want)
	}
}

func TestMultiActionRestoreFailureRollsBackRemainingSuppressed(t *testing.T) {
	t.Parallel()

	ctrl, shift := key(keys.LeftCtrl), key(keys.LeftShift)
	a := key(keys.A)
	restoreErr := errors.New("restore failed")
	cfg := parseConfig(t, `
[global.actions]
macro = [{ send-keys = "x" }, "ctrl c"]
[global.remaps]
C-S-a = "@macro"
`)
	// 1=ctrl:up, 2=shift:up, 3=x:down, 4=x:up, 5=ctrl:down (fails in unsuppressForKeys)
	out := &recordingOutput{failures: map[int]error{5: restoreErr}}
	k := keyboard.NewSimulatedKeyboard(cfg, out)

	for _, ev := range []keyboard.Event{pressEvent(ctrl), pressEvent(shift)} {
		if got, err := k.Handle(ev, time.Time{}); got != keyboard.PassThrough || err != nil {
			t.Fatalf("Handle(%v) = (%t, %v)", ev, got, err)
		}
	}
	if got, err := k.Handle(pressEvent(a), time.Time{}); got != keyboard.PassThrough || !errors.Is(err, restoreErr) {
		t.Fatalf("Handle(a down) = (%t, %v), want PassThrough with %v", got, err, restoreErr)
	}
	// Rollback restored shift:down and never acquired c:down.
	if got := out.events[len(out.events)-1]; got != (keyboard.Event{Key: shift, Kind: keyboard.Press}) {
		t.Errorf("last rollback event = %v, want shift:down", got)
	}
	if got, err := k.Handle(releaseEvent(a), time.Time{}); got != keyboard.PassThrough || err != nil {
		t.Fatalf("Handle(a up) = (%t, %v), want PassThrough", got, err)
	}
	if err := k.ReleaseAll(); err != nil {
		t.Fatal(err)
	}
}

func TestPressOutputFailureKeepsPassthroughUntilRelease(t *testing.T) {
	t.Parallel()

	wantErr := errors.New("send failed")
	a, b := key(keys.A), key(keys.B)
	cfg := parseConfig(t, `
[global.remaps]
a = "b"
`)
	out := &recordingOutput{err: wantErr}
	k := keyboard.NewSimulatedKeyboard(cfg, out)

	if got, err := k.Handle(pressEvent(a), time.Time{}); got != keyboard.PassThrough || !errors.Is(err, wantErr) {
		t.Fatalf("Handle(a down) = (%t, %v), want PassThrough with %v", got, err, wantErr)
	}
	// Even after the output error clears, autorepeat and release stay passthrough.
	out.err = nil
	if got, err := k.Handle(pressEvent(a), time.Time{}); got != keyboard.PassThrough || err != nil {
		t.Fatalf("Handle(a repeat) = (%t, %v), want PassThrough", got, err)
	}
	if got, err := k.Handle(releaseEvent(a), time.Time{}); got != keyboard.PassThrough || err != nil {
		t.Fatalf("Handle(a up) = (%t, %v), want PassThrough", got, err)
	}
	// A fresh press after release uses the remap normally.
	if got, err := k.Handle(pressEvent(a), time.Time{}); got != keyboard.Consume || err != nil {
		t.Fatalf("Handle(second a down) = (%t, %v), want Consume", got, err)
	}
	if got, err := k.Handle(releaseEvent(a), time.Time{}); got != keyboard.Consume || err != nil {
		t.Fatalf("Handle(second a up) = (%t, %v), want Consume", got, err)
	}
	want := []keyboard.Event{
		{Key: b, Kind: keyboard.Press}, // failed initial attempt
		{Key: b, Kind: keyboard.Press}, // second fresh press
		{Key: b, Kind: keyboard.Release},
	}
	if !slices.Equal(out.events, want) {
		t.Errorf("events = %v, want %v", out.events, want)
	}
}

func TestPhysicalModifierReleaseWhileSyntheticallyHeld(t *testing.T) {
	t.Parallel()

	ctrl, caps := key(keys.LeftCtrl), key(keys.CapsLock)
	cfg := parseConfig(t, `
[global.remaps]
caps = "ctrl"
`)
	out := new(recordingOutput)
	k := keyboard.NewSimulatedKeyboard(cfg, out)

	if got, err := k.Handle(pressEvent(ctrl), time.Time{}); got != keyboard.PassThrough || err != nil {
		t.Fatalf("Handle(ctrl down) = (%t, %v)", got, err)
	}
	for _, ev := range []keyboard.Event{pressEvent(caps), releaseEvent(ctrl)} {
		if got, err := k.Handle(ev, time.Time{}); got != keyboard.Consume || err != nil {
			t.Fatalf("Handle(%v) = (%t, %v), want Consume", ev, got, err)
		}
	}
	if len(out.events) != 0 {
		t.Fatalf("events before ReleaseAll = %v, want empty", out.events)
	}
	if err := k.ReleaseAll(); err != nil {
		t.Fatal(err)
	}
	want := []keyboard.Event{{Key: ctrl, Kind: keyboard.Release}}
	if !slices.Equal(out.events, want) {
		t.Errorf("events after ReleaseAll = %v, want %v", out.events, want)
	}
}

func TestPhysicalModifierReleaseWhileSuppressed(t *testing.T) {
	t.Parallel()

	ctrl, a := key(keys.LeftCtrl), key(keys.A)
	home := keys.Key{ScanCode: keys.Home, Extended: true}
	cfg := parseConfig(t, `
[global.remaps]
C-a = "home"
`)
	out := new(recordingOutput)
	k := keyboard.NewSimulatedKeyboard(cfg, out)

	if got, err := k.Handle(pressEvent(ctrl), time.Time{}); got != keyboard.PassThrough || err != nil {
		t.Fatalf("Handle(ctrl down) = (%t, %v)", got, err)
	}
	for _, ev := range []keyboard.Event{pressEvent(a), releaseEvent(ctrl), releaseEvent(a)} {
		if got, err := k.Handle(ev, time.Time{}); got != keyboard.Consume || err != nil {
			t.Fatalf("Handle(%v) = (%t, %v), want Consume", ev, got, err)
		}
	}
	want := []keyboard.Event{
		{Key: ctrl, Kind: keyboard.Release},
		{Key: home, Kind: keyboard.Press},
		{Key: home, Kind: keyboard.Release},
	}
	if !slices.Equal(out.events, want) {
		t.Errorf("events = %v, want %v", out.events, want)
	}
}

func TestRolloverAutoReleaseConsumesSubsequentRepeatsAndRelease(t *testing.T) {
	t.Parallel()

	ctrl, a, b, c := key(keys.LeftCtrl), key(keys.A), key(keys.B), key(keys.C)
	home := keys.Key{ScanCode: keys.Home, Extended: true}
	cfg := parseConfig(t, `
[global.remaps]
C-a = "home"
C-b = "C-c"
`)
	out := new(recordingOutput)
	k := keyboard.NewSimulatedKeyboard(cfg, out)

	if got, err := k.Handle(pressEvent(ctrl), time.Time{}); got != keyboard.PassThrough || err != nil {
		t.Fatalf("Handle(ctrl down) = (%t, %v)", got, err)
	}
	for _, ev := range []keyboard.Event{pressEvent(a), pressEvent(b), pressEvent(a), releaseEvent(a), releaseEvent(b)} {
		if got, err := k.Handle(ev, time.Time{}); got != keyboard.Consume || err != nil {
			t.Fatalf("Handle(%v) = (%t, %v), want Consume", ev, got, err)
		}
	}
	if got, err := k.Handle(releaseEvent(ctrl), time.Time{}); got != keyboard.PassThrough || err != nil {
		t.Fatalf("Handle(ctrl up) = (%t, %v)", got, err)
	}
	want := []keyboard.Event{
		{Key: ctrl, Kind: keyboard.Release},
		{Key: home, Kind: keyboard.Press},
		{Key: home, Kind: keyboard.Release},
		{Key: ctrl, Kind: keyboard.Press},
		{Key: c, Kind: keyboard.Press},
		{Key: c, Kind: keyboard.Release},
	}
	if !slices.Equal(out.events, want) {
		t.Errorf("events = %v, want %v", out.events, want)
	}
}

func TestRepeatSkipsMouseButton(t *testing.T) {
	t.Parallel()

	f, a := key(keys.F), key(keys.A)
	left := keys.Key{VirtualKeyCode: keys.VirtualKeyMouseLeft}
	cfg := parseConfig(t, `
[global.actions]
hold = "a mouseleft"
[global.remaps]
f = "@hold"
`)
	out := new(recordingOutput)
	k := keyboard.NewSimulatedKeyboard(cfg, out)

	for _, ev := range []keyboard.Event{pressEvent(f), pressEvent(f), pressEvent(f), releaseEvent(f)} {
		if got, err := k.Handle(ev, time.Time{}); got != keyboard.Consume || err != nil {
			t.Fatalf("Handle(%v) = (%t, %v), want Consume", ev, got, err)
		}
	}
	want := []keyboard.Event{
		{Key: a, Kind: keyboard.Press},
		{Key: left, Kind: keyboard.Press},
		{Key: a, Kind: keyboard.Press},
		{Key: a, Kind: keyboard.Press},
		{Key: left, Kind: keyboard.Release},
		{Key: a, Kind: keyboard.Release},
	}
	if !slices.Equal(out.events, want) {
		t.Errorf("events = %v, want %v", out.events, want)
	}
}

func TestRepeatContinuesMouseWheel(t *testing.T) {
	t.Parallel()

	u := key(keys.U)
	up := keys.Key{Wheel: keys.WheelUp}
	cfg := parseConfig(t, `
[global.remaps]
u = "wheelup"
`)
	out := new(recordingOutput)
	k := keyboard.NewSimulatedKeyboard(cfg, out)

	for _, ev := range []keyboard.Event{pressEvent(u), pressEvent(u), releaseEvent(u)} {
		if got, err := k.Handle(ev, time.Time{}); got != keyboard.Consume || err != nil {
			t.Fatalf("Handle(%v) = (%t, %v), want Consume", ev, got, err)
		}
	}
	want := []keyboard.Event{
		{Key: up, Kind: keyboard.Press},
		{Key: up, Kind: keyboard.Press},
		{Key: up, Kind: keyboard.Release},
	}
	if !slices.Equal(out.events, want) {
		t.Errorf("events = %v, want %v", out.events, want)
	}
}

func TestWheelActionExecutionAndErrors(t *testing.T) {
	t.Parallel()

	ctrl, a, j, kKey := key(keys.LeftCtrl), key(keys.A), key(keys.J), key(keys.K)
	down := keys.Key{Wheel: keys.WheelDown}
	up := keys.Key{Wheel: keys.WheelUp}

	t.Run("suppresses modifier and repeats custom delta", func(t *testing.T) {
		cfg := parseConfig(t, `
[global.actions]
combo = [{ send-keys = "ctrl a" }, { wheel = "up 3" }]
[global.remaps]
C-j = { wheel = "down 0.5" }
C-k = "@combo"
`)
		out := new(recordingOutput)
		k := keyboard.NewSimulatedKeyboard(cfg, out)

		if got, err := k.Handle(pressEvent(ctrl), time.Time{}); got != keyboard.PassThrough || err != nil {
			t.Fatalf("ctrl down = (%t, %v)", got, err)
		}
		for _, ev := range []keyboard.Event{
			pressEvent(j), pressEvent(j), releaseEvent(j),
			pressEvent(kKey), releaseEvent(kKey),
		} {
			if got, err := k.Handle(ev, time.Time{}); got != keyboard.Consume || err != nil {
				t.Fatalf("Handle(%v) = (%t, %v)", ev, got, err)
			}
		}
		if got, err := k.Handle(releaseEvent(ctrl), time.Time{}); got != keyboard.PassThrough || err != nil {
			t.Fatalf("ctrl up = (%t, %v)", got, err)
		}

		want := []keyboard.Event{
			{Key: ctrl, Kind: keyboard.Release},
			{Key: down, Kind: keyboard.Press, Delta: 60},
			{Key: down, Kind: keyboard.Press, Delta: 60},
			{Key: ctrl, Kind: keyboard.Press},
			{Key: ctrl, Kind: keyboard.Release},
			{Key: ctrl, Kind: keyboard.Press},
			{Key: ctrl, Kind: keyboard.Release},
			{Key: a, Kind: keyboard.Press},
			{Key: a, Kind: keyboard.Release},
			{Key: up, Kind: keyboard.Press, Delta: 360},
			{Key: ctrl, Kind: keyboard.Press},
		}
		if !slices.Equal(out.events, want) {
			t.Errorf("events = %v, want %v", out.events, want)
		}
	})

	t.Run("suppress failure and send failure roll back", func(t *testing.T) {
		cfg := parseConfig(t, `
[global.remaps]
C-j = { wheel = "down 0.5" }
`)
		wantErr := errors.New("boom")

		// 1=ctrl:up fails in suppressPendingExcept inside runWheelStep.
		out := &recordingOutput{failAt: 1, err: wantErr}
		k := keyboard.NewSimulatedKeyboard(cfg, out)
		if _, err := k.Handle(pressEvent(ctrl), time.Time{}); err != nil {
			t.Fatal(err)
		}
		if got, err := k.Handle(pressEvent(j), time.Time{}); got != keyboard.PassThrough || !errors.Is(err, wantErr) {
			t.Fatalf("Handle(j) suppress error = (%t, %v), want PassThrough with %v", got, err, wantErr)
		}

		// 1=ctrl:up ok, 2=wheel down fails -> rollback restores ctrl:down.
		out = &recordingOutput{failAt: 2, err: wantErr}
		k = keyboard.NewSimulatedKeyboard(cfg, out)
		if _, err := k.Handle(pressEvent(ctrl), time.Time{}); err != nil {
			t.Fatal(err)
		}
		if got, err := k.Handle(pressEvent(j), time.Time{}); got != keyboard.PassThrough || !errors.Is(err, wantErr) {
			t.Fatalf("Handle(j) send error = (%t, %v), want PassThrough with %v", got, err, wantErr)
		}
		want := []keyboard.Event{
			{Key: ctrl, Kind: keyboard.Release},
			{Key: down, Kind: keyboard.Press, Delta: 60},
			{Key: ctrl, Kind: keyboard.Press},
		}
		if !slices.Equal(out.events, want) {
			t.Errorf("rollback events = %v, want %v", out.events, want)
		}
	})
}
