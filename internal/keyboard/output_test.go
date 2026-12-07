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
		{Code: keyboard.Code{Key: ctrl}, Kind: keyboard.Release},
		{Code: keyboard.Code{Key: a}},
		{Code: keyboard.Code{Key: a}, Kind: keyboard.Release},
		{Code: keyboard.Code{Key: shift}},
		{Code: keyboard.Code{Key: shift}, Kind: keyboard.Release},
	}
	wantErr := errors.New("send event")

	// After a failure, only releases for keys already acquired may follow.
	cleanup := [][]keyboard.Event{nil, {events[1]}, nil, {events[3]}, nil, {events[5]}}
	for index, name := range []string{"ctrl down", "ctrl up", "a down", "a up", "shift down", "shift up"} {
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

	// The sequence retries the failed release before shutdown.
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

func TestKeysActionPressRollbackOnFailure(t *testing.T) {
	cfg := parseConfig(t, `
[global.actions]
abc = "a b c"

[global.remaps]
x = "@abc"
`)
	wantErr := errors.New("send failed")
	out := &recordingOutput{err: wantErr, failAt: 3} // c:down fails after a:down, b:down
	k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)

	x := inputEvent(key(keys.X), false)
	if handled, err := k.Handle(x); handled != keyboard.PassThrough || !errors.Is(err, wantErr) {
		t.Fatalf("Handle(x down) = (%t, %v), want passthrough with %v", handled, err, wantErr)
	}
	aCode, bCode, cCode := keyboard.Code{Key: key(keys.A)}, keyboard.Code{Key: key(keys.B)}, keyboard.Code{Key: key(keys.C)}
	if k.IsPressed(x.Code) || k.IsOutputHeld(aCode) || k.IsOutputHeld(bCode) || k.IsOutputHeld(cCode) {
		t.Fatal("failed multi-key press left pressed or held state")
	}
	want := []keyboard.Event{
		{Code: aCode},
		{Code: bCode},
		{Code: cCode},
		{Code: bCode, Kind: keyboard.Release},
		{Code: aCode, Kind: keyboard.Release},
	}
	if !slices.Equal(out.events, want) {
		t.Errorf("events = %v, want %v", out.events, want)
	}
}

func TestMultiActionKeysActionRollbackOnSendFailure(t *testing.T) {
	cfg := parseConfig(t, `
[meta]
default = "first"
[src]
def = ["q"]
[first]
def = ["x"]
[second]
def = ["y"]
[global.actions]
combo = ["a b", { send-keys = "c" }, { layer-switch = "second" }]
[global.remaps]
1 = "@combo"
`)
	wantErr := errors.New("send failed")
	out := &recordingOutput{err: wantErr, failAt: 3} // c:down fails after a:down, b:down
	k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)

	one := key(keys.Digit1)
	if handled, err := k.Handle(inputEvent(one, false)); handled != keyboard.PassThrough || !errors.Is(err, wantErr) {
		t.Fatalf("Handle(1 down) = (%t, %v), want passthrough with %v", handled, err, wantErr)
	}
	aCode, bCode, cCode := keyboard.Code{Key: key(keys.A)}, keyboard.Code{Key: key(keys.B)}, keyboard.Code{Key: key(keys.C)}
	if k.IsPressed(keyboard.Code{Key: one}) || k.IsOutputHeld(aCode) || k.IsOutputHeld(bCode) {
		t.Fatal("failed multi-action left held keys")
	}
	want := []keyboard.Event{
		{Code: aCode},
		{Code: bCode},
		{Code: cCode},
		{Code: bCode, Kind: keyboard.Release},
		{Code: aCode, Kind: keyboard.Release},
	}
	if !slices.Equal(out.events, want) {
		t.Errorf("events = %v, want %v", out.events, want)
	}

	// Layer must remain "first" (q -> x).
	out.err = nil
	out.events = nil
	for _, up := range []bool{false, true} {
		if handled, err := k.Handle(inputEvent(key(keys.Q), up)); handled != keyboard.Consume || err != nil {
			t.Fatalf("Handle(q) = (%t, %v)", handled, err)
		}
	}
	xCode := keyboard.Code{Key: key(keys.X)}
	if !slices.Equal(out.events, []keyboard.Event{{Code: xCode}, {Code: xCode, Kind: keyboard.Release}}) {
		t.Errorf("post-failure layer events = %v, want x tap", out.events)
	}
}

func TestMultiActionCommitsLastLayerSwitch(t *testing.T) {
	cfg := parseConfig(t, `
[meta]
default = "first"
[src]
def = ["q"]
[first]
def = ["x"]
[second]
def = ["y"]
[third]
def = ["z"]
[global.actions]
combo = [{ layer-switch = "second" }, "a", { layer-switch = "third" }]
[global.remaps]
1 = "@combo"
`)
	releaseErr := errors.New("release failed")
	for _, tc := range []struct {
		name    string
		kind    keyboard.EventKind
		failAt  int
		wantErr error
		wantKey uint16
	}{
		{"press", keyboard.Press, 0, nil, keys.Z},
		{"tap", keyboard.Tap, 0, nil, keys.Z},
		{"tap cleanup failure", keyboard.Tap, 2, releaseErr, keys.X},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out := &recordingOutput{err: tc.wantErr, failAt: tc.failAt}
			k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)
			trigger := inputEvent(key(keys.Digit1), false)
			trigger.Kind = tc.kind
			if _, err := k.Handle(trigger); !errors.Is(err, tc.wantErr) {
				t.Fatalf("action error = %v, want %v", err, tc.wantErr)
			}
			if _, err := k.Handle(inputEvent(key(keys.Q), false)); err != nil {
				t.Fatal(err)
			}
			want := keyboard.Event{Code: keyboard.Code{Key: key(tc.wantKey)}, Kind: keyboard.Press}
			if got := out.events[len(out.events)-1]; got != want {
				t.Errorf("layer probe event = %v, want %v", got, want)
			}
		})
	}
}

type rollbackOutput struct {
	recordingOutput
	failures map[int]error
}

func (out *rollbackOutput) Send(event keyboard.Event) error {
	out.events = append(out.events, event)
	return out.failures[len(out.events)]
}

func TestFailedRollbackReleaseCanBeRetried(t *testing.T) {
	sendErr := errors.New("send failed")
	cleanupErr := errors.New("cleanup failed")
	for _, tc := range []struct {
		name     string
		action   string
		kind     keyboard.EventKind
		failures map[int]error
		sync     bool
	}{
		{"press rollback", `"ctrl a b"`, keyboard.Press, map[int]error{3: sendErr, 5: cleanupErr}, false},
		{"tap cleanup", `"ctrl a"`, keyboard.Tap, map[int]error{4: cleanupErr}, true},
		{"sequence cleanup", `{send-keys = "ctrl"}`, keyboard.Press, map[int]error{2: sendErr, 3: cleanupErr}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := parseConfig(t, "[global.remaps]\nx = '@combo'\n[global.actions]\ncombo = "+tc.action+"\n")
			out := &rollbackOutput{failures: tc.failures}
			k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)
			trigger := inputEvent(key(keys.X), false)
			trigger.Kind = tc.kind
			ctrl := keyboard.Code{Key: key(keys.LeftCtrl)}
			handled, err := k.Handle(trigger)
			if !errors.Is(err, cleanupErr) || (tc.kind == keyboard.Press && !errors.Is(err, sendErr)) {
				t.Fatalf("Handle error = %v, want cleanup failure and any press failure", err)
			}
			consumedPress := tc.kind == keyboard.Press && handled == keyboard.Consume
			if k.IsPressed(trigger.Code) != consumedPress || !k.IsOutputHeld(ctrl) {
				t.Fatal("failed operation must retain the pending Ctrl output and track a consumed press")
			}

			if tc.sync {
				err = k.SyncPressed(nil)
			} else {
				handled, releaseErr := k.Handle(inputEvent(trigger.Key, true))
				if handled != keyboard.Consume {
					t.Fatal("release of a consumed press must also be consumed")
				}
				err = releaseErr
			}
			if err != nil || k.IsOutputHeld(ctrl) {
				t.Fatalf("cleanup retry error = %v, ctrl held = %t", err, k.IsOutputHeld(ctrl))
			}
			if got, want := out.events[len(out.events)-1], (keyboard.Event{Code: ctrl, Kind: keyboard.Release}); got != want {
				t.Errorf("last event = %v, want %v", got, want)
			}
		})
	}
}

func TestRepeatRetriesPendingReleaseBeforeRunningTrackedAction(t *testing.T) {
	cfg := parseConfig(t, `[global.remaps]
x = "@combo"
[global.actions]
combo = ["ctrl", { send-keys = "a" }]`)
	releaseErr := errors.New("release failed")
	cleanupErr := errors.New("cleanup failed")
	out := &rollbackOutput{failures: map[int]error{6: releaseErr, 7: releaseErr, 8: cleanupErr}}
	k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)
	trigger := inputEvent(key(keys.X), false)
	if _, err := k.Handle(trigger); err != nil {
		t.Fatal(err)
	}
	trigger.Kind = keyboard.Repeat
	if _, err := k.Handle(trigger); !errors.Is(err, releaseErr) {
		t.Fatalf("first repeat error = %v, want %v", err, releaseErr)
	}
	if handled, err := k.Handle(trigger); handled != keyboard.Consume || !errors.Is(err, cleanupErr) {
		t.Fatalf("blocked repeat = (%t, %v), want consumed with %v", handled, err, cleanupErr)
	}
	if handled, err := k.Handle(trigger); handled != keyboard.Consume || err != nil {
		t.Fatalf("retried repeat = (%t, %v), want consumed without error", handled, err)
	}
	a, ctrl := keyboard.Code{Key: key(keys.A)}, keyboard.Code{Key: key(keys.LeftCtrl)}
	release := keyboard.Event{Code: a, Kind: keyboard.Release}
	want := []keyboard.Event{release, release, {Code: ctrl, Kind: keyboard.Repeat}, {Code: a}, release}
	if !slices.Equal(out.events[7:], want) {
		t.Errorf("events after initial repeat failure = %v, want %v", out.events[7:], want)
	}
}

func TestTapRetriesPendingReleaseBeforeSendingAnotherTap(t *testing.T) {
	cfg := parseConfig(t, "[global.remaps]\na = 'b'")
	releaseErr := errors.New("release failed")
	out := &rollbackOutput{failures: map[int]error{2: releaseErr, 3: releaseErr}}
	k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)
	tap := inputEvent(key(keys.A), false)
	tap.Kind = keyboard.Tap
	b := keyboard.Code{Key: key(keys.B)}
	if _, err := k.Handle(tap); !errors.Is(err, releaseErr) || !k.IsOutputHeld(b) {
		t.Fatalf("initial tap error = %v, B held = %t", err, k.IsOutputHeld(b))
	}
	if _, err := k.Handle(tap); !errors.Is(err, releaseErr) || !k.IsOutputHeld(b) {
		t.Fatalf("blocked tap error = %v, B held = %t", err, k.IsOutputHeld(b))
	}
	if handled, err := k.Handle(tap); handled != keyboard.Consume || err != nil || k.IsOutputHeld(b) {
		t.Fatalf("retried tap = (%t, %v), B held = %t", handled, err, k.IsOutputHeld(b))
	}
	press := keyboard.Event{Code: b, Kind: keyboard.Press}
	release := keyboard.Event{Code: b, Kind: keyboard.Release}
	want := []keyboard.Event{press, release, release, release, press, release}
	if !slices.Equal(out.events, want) {
		t.Errorf("attempted events = %v, want %v", out.events, want)
	}
}

func TestMappedReleaseFailureIsConsumedAndCanBeRetried(t *testing.T) {
	cfg := parseConfig(t, "[global.remaps]\na = 'b'")
	releaseErr := errors.New("release failed")
	out := &recordingOutput{err: releaseErr, failAt: 2}
	k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)
	press := inputEvent(key(keys.A), false)
	release := inputEvent(press.Key, true)
	if _, err := k.Handle(press); err != nil {
		t.Fatal(err)
	}
	if handled, err := k.Handle(release); handled != keyboard.Consume || !errors.Is(err, releaseErr) {
		t.Fatalf("release = (%t, %v), want consumed with %v", handled, err, releaseErr)
	}
	b := keyboard.Code{Key: key(keys.B)}
	if k.IsPressed(press.Code) || !k.IsOutputHeld(b) {
		t.Fatal("failed release should retain only the held output")
	}
	if handled, err := k.Handle(release); handled != keyboard.Consume || err != nil {
		t.Fatalf("release retry = (%t, %v), want consumed without error", handled, err)
	}
	if k.IsPressed(press.Code) || k.IsOutputHeld(b) {
		t.Fatal("successful retry left the input pressed or output held")
	}
}

func TestReappearingKeyReleasesOldChordBeforePress(t *testing.T) {
	cfg := parseConfig(t, `[global.remaps]
x = "@chord"
[global.actions]
chord = "a b"`)
	releaseErr := errors.New("release failed")
	press := inputEvent(key(keys.X), false)
	a, b := keyboard.Code{Key: key(keys.A)}, keyboard.Code{Key: key(keys.B)}
	for _, method := range []string{"press", "snapshot"} {
		t.Run(method, func(t *testing.T) {
			out := &rollbackOutput{failures: map[int]error{4: releaseErr, 5: releaseErr}}
			k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)
			if _, err := k.Handle(press); err != nil {
				t.Fatal(err)
			}
			if _, err := k.Handle(inputEvent(press.Key, true)); !errors.Is(err, releaseErr) {
				t.Fatalf("partial release error = %v, want %v", err, releaseErr)
			}
			reappear := func() error {
				if method == "snapshot" {
					return k.SyncPressed([]keyboard.InputKey{press.InputKey})
				}
				_, err := k.Handle(press)
				return err
			}
			if err := reappear(); !errors.Is(err, releaseErr) {
				t.Fatalf("reappearing key error = %v, want %v", err, releaseErr)
			}
			if err := reappear(); err != nil {
				t.Fatal(err)
			}
			if err := reappear(); err != nil {
				t.Fatal(err)
			}
			releaseA := keyboard.Event{Code: a, Kind: keyboard.Release}
			want := []keyboard.Event{
				{Code: a},
				{Code: b},
				{Code: b, Kind: keyboard.Release},
				releaseA, releaseA, releaseA,
				{Code: a},
				{Code: b},
			}
			if !slices.Equal(out.events, want) {
				t.Errorf("attempted events = %v, want %v", out.events, want)
			}
		})
	}
}

func TestRepeatAfterPartialReleaseDoesNotEmit(t *testing.T) {
	for _, tc := range []struct {
		name   string
		action string
		failAt int
	}{
		{"keys", `"a b a"`, 4},
		{"multi-action", `["a b", "a"]`, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := parseConfig(t, "[global.remaps]\nx = '@combo'\n[global.actions]\ncombo = "+tc.action+"\n")
			releaseErr := errors.New("release failed")
			out := &rollbackOutput{failures: map[int]error{tc.failAt: releaseErr}}
			k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)
			trigger := inputEvent(key(keys.X), false)
			release := inputEvent(trigger.Key, true)
			if _, err := k.Handle(trigger); err != nil {
				t.Fatal(err)
			}
			if handled, err := k.Handle(release); handled != keyboard.Consume || !errors.Is(err, releaseErr) {
				t.Fatalf("first release = (%t, %v), want consumed with %v", handled, err, releaseErr)
			}
			trigger.Kind = keyboard.Repeat
			if handled, err := k.Handle(trigger); handled != keyboard.Consume || err != nil {
				t.Fatalf("repeat = (%t, %v), want consumed without error", handled, err)
			}
			if _, err := k.Handle(release); err != nil {
				t.Fatal(err)
			}
			a, b := keyboard.Code{Key: key(keys.A)}, keyboard.Code{Key: key(keys.B)}
			want := []keyboard.Event{
				{Code: a},
				{Code: b},
				{Code: b, Kind: keyboard.Release},
				{Code: b, Kind: keyboard.Release},
				{Code: a, Kind: keyboard.Release},
			}
			if tc.failAt == 4 {
				want = slices.Insert(want, 2, keyboard.Event{Code: a, Kind: keyboard.Repeat})
			}
			if !slices.Equal(out.events, want) {
				t.Errorf("events = %v, want %v", out.events, want)
			}
		})
	}
}

func TestReleaseAllClearsToggledLayers(t *testing.T) {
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
	k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)
	a, b, one := key(keys.A), key(keys.B), key(keys.Digit1)

	if handled, err := k.Handle(inputEvent(one, false)); handled != keyboard.Consume || err != nil { // 1 down
		t.Fatalf("press = (%t, %v)", handled, err)
	}
	if err := k.ReleaseAll(); err != nil {
		t.Fatalf("ReleaseAll() error = %v", err)
	}
	for _, up := range []bool{false, true} {
		if handled, err := k.Handle(inputEvent(a, up)); handled != keyboard.Consume || err != nil { // A -> B
			t.Fatalf("Handle(A) = (%t, %v)", handled, err)
		}
	}
	bCode := keyboard.Code{Key: b}
	want := []keyboard.Event{{Code: bCode}, {Code: bCode, Kind: keyboard.Release}}
	if !slices.Equal(out.events, want) {
		t.Errorf("events = %v, want %v", out.events, want)
	}
}

func TestLayerToggleReleaseFailureAllowsFreshPress(t *testing.T) {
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
combo = ["ctrl", { layer-toggle = "second" }]
[global.remaps]
1 = "@combo"
`)
	releaseErr := errors.New("release failed")
	out := &rollbackOutput{failures: map[int]error{2: releaseErr}}
	k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)
	a, b, one := key(keys.A), key(keys.B), key(keys.Digit1)
	ctrlCode := keyboard.Code{Key: key(keys.LeftCtrl)}
	bCode, cCode := keyboard.Code{Key: b}, keyboard.Code{Key: key(keys.C)}

	if handled, err := k.Handle(inputEvent(one, false)); handled != keyboard.Consume || err != nil { // 1 down
		t.Fatalf("press = (%t, %v)", handled, err)
	}
	if handled, err := k.Handle(inputEvent(one, true)); handled != keyboard.Consume || !errors.Is(err, releaseErr) { // 1 up fails
		t.Fatalf("first release = (%t, %v), want Consume with %v", handled, err, releaseErr)
	}
	if !k.IsOutputHeld(ctrlCode) {
		t.Fatal("ctrl release should remain pending")
	}
	for _, up := range []bool{false, true} {
		if handled, err := k.Handle(inputEvent(a, up)); handled != keyboard.Consume || err != nil { // A -> B
			t.Fatalf("a before retry = (%t, %v)", handled, err)
		}
	}
	// Match the Windows hook's classification of the next physical down.
	next := inputEvent(one, false)
	if k.IsPressed(next.Code) {
		next.Kind = keyboard.Repeat
	}
	if k.IsOutputHeld(ctrlCode) {
		t.Fatal("unrelated input should have retried the Ctrl release")
	}
	if handled, err := k.Handle(next); handled != keyboard.Consume || err != nil {
		t.Fatalf("fresh press = (%t, %v)", handled, err)
	}
	for _, up := range []bool{false, true} {
		if handled, err := k.Handle(inputEvent(a, up)); handled != keyboard.Consume || err != nil { // A -> C
			t.Fatalf("a after fresh press = (%t, %v)", handled, err)
		}
	}
	if handled, err := k.Handle(inputEvent(one, true)); handled != keyboard.Consume || err != nil { // 1 up
		t.Fatalf("fresh release = (%t, %v)", handled, err)
	}
	if k.IsOutputHeld(ctrlCode) {
		t.Fatal("fresh release should release ctrl")
	}
	want := []keyboard.Event{
		{Code: ctrlCode},
		{Code: ctrlCode, Kind: keyboard.Release},
		{Code: ctrlCode, Kind: keyboard.Release},
		{Code: bCode},
		{Code: bCode, Kind: keyboard.Release},
		{Code: ctrlCode},
		{Code: cCode},
		{Code: cCode, Kind: keyboard.Release},
		{Code: ctrlCode, Kind: keyboard.Release},
	}
	if !slices.Equal(out.events, want) {
		t.Errorf("events = %v, want %v", out.events, want)
	}
}

func TestTapCleanupFailureDoesNotLeakLayerToggle(t *testing.T) {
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
combo = ["ctrl", { layer-toggle = "second" }]
[global.remaps]
1 = "@combo"
`)
	failure := errors.New("release failed")
	out := &recordingOutput{err: failure, failAt: 2}
	k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)
	one := inputEvent(key(keys.Digit1), false)
	one.Kind = keyboard.Tap

	if handled, err := k.Handle(one); handled != keyboard.Consume || !errors.Is(err, failure) {
		t.Fatalf("tap = (%t, %v), want Consume with %v", handled, err, failure)
	}
	out.err, out.failAt = nil, 0
	if handled, err := k.Handle(inputEvent(one.Key, true)); handled != keyboard.PassThrough || err != nil {
		t.Fatalf("cleanup = (%t, %v), want passthrough", handled, err)
	}
	out.events = nil
	a := key(keys.A)
	for _, up := range []bool{false, true} {
		if handled, err := k.Handle(inputEvent(a, up)); handled != keyboard.Consume || err != nil { // A -> B
			t.Fatalf("a after failed tap = (%t, %v)", handled, err)
		}
	}
	bCode := keyboard.Code{Key: key(keys.B)}
	want := []keyboard.Event{{Code: bCode}, {Code: bCode, Kind: keyboard.Release}}
	if !slices.Equal(out.events, want) {
		t.Errorf("events = %v, want %v", out.events, want)
	}
}

func TestFreshPressWaitsForPendingSequenceAndHeldOutput(t *testing.T) {
	cfg := parseConfig(t, `
[meta]
default = "base"
[src]
def = "b"
[base]
def = "c"
[overlay]
def = "d"
[global.remaps]
x = "@combo"
[global.actions]
combo = ["ctrl", { send-keys = "a" }, { layer-toggle = "overlay" }]
`)
	failure := errors.New("release failed")
	out := &rollbackOutput{failures: map[int]error{
		6: failure, 7: failure, // Sequence key-up and its immediate retry.
		8: failure, 9: failure, // Physical key-up retries the sequence and held output.
		10: failure, // The first fresh press still cannot release the sequence.
	}}
	k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)
	x := key(keys.X)
	press, release := inputEvent(x, false), inputEvent(x, true)
	repeat := press
	repeat.Kind = keyboard.Repeat
	handle := func(event keyboard.InputEvent, want error) {
		t.Helper()
		if handled, err := k.Handle(event); handled != keyboard.Consume || !errors.Is(err, want) {
			t.Fatalf("Handle(%v) = (%t, %v), want Consume with %v", event, handled, err, want)
		}
	}
	handle(press, nil)
	handle(repeat, failure)
	handle(release, failure)
	if k.IsPressed(press.Code) {
		t.Fatal("the Windows hook would classify the next key-down as Repeat")
	}

	handle(press, failure)
	a, ctrl := keyboard.Code{Key: key(keys.A)}, keyboard.Code{Key: key(keys.LeftCtrl)}
	if !k.IsOutputHeld(a) || !k.IsOutputHeld(ctrl) {
		t.Fatal("failed cleanup should retain both outputs for retry")
	}
	handle(press, nil)
	want := []keyboard.Event{
		{Code: a, Kind: keyboard.Release},
		{Code: a, Kind: keyboard.Release},
		{Code: ctrl, Kind: keyboard.Release},
		{Code: ctrl, Kind: keyboard.Press},
		{Code: a, Kind: keyboard.Press},
		{Code: a, Kind: keyboard.Release},
	}
	if !slices.Equal(out.events[9:], want) {
		t.Fatalf("events from fresh presses = %v, want %v", out.events[9:], want)
	}

	b := key(keys.B)
	handle(inputEvent(b, false), nil)
	if got := out.events[len(out.events)-1]; got != (keyboard.Event{Code: keyboard.Code{Key: key(keys.D)}, Kind: keyboard.Press}) {
		t.Errorf("fresh binding did not activate the overlay: %v", got)
	}
	handle(inputEvent(b, true), nil)
	handle(release, nil)
}

func TestPressForwardedDuringCleanupStaysPassthrough(t *testing.T) {
	cfg := parseConfig(t, `
[global.remaps]
x = "@sequence"
[global.actions]
sequence = { send-keys = "a" }
`)
	failure := errors.New("release failed")
	out := &rollbackOutput{failures: map[int]error{2: failure, 3: failure, 4: failure, 5: failure}}
	k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)
	x := key(keys.X)
	down, up := inputEvent(x, false), inputEvent(x, true)
	handle := func(event keyboard.InputEvent, want keyboard.Disposition, wantErr error) {
		t.Helper()
		if got, err := k.Handle(event); got != want || !errors.Is(err, wantErr) {
			t.Fatalf("Handle(%v) = (%t, %v), want (%t, %v)", event, got, err, want, wantErr)
		}
	}
	handle(down, keyboard.PassThrough, failure)
	handle(up, keyboard.PassThrough, failure)
	handle(down, keyboard.PassThrough, failure)

	// Match the Windows hook's classification of a down while X is still held.
	repeat := down
	if k.IsPressed(down.Code) {
		repeat.Kind = keyboard.Repeat
	}
	handle(repeat, keyboard.PassThrough, nil)
	handle(up, keyboard.PassThrough, nil)
	a := keyboard.Code{Key: key(keys.A)}
	if len(out.events) != 6 || out.events[5] != (keyboard.Event{Code: a, Kind: keyboard.Release}) {
		t.Fatalf("events = %v, want only the pending key-up retried", out.events)
	}
	if k.IsPressed(down.Code) || k.IsOutputHeld(a) {
		t.Fatal("key-up should clear the passthrough gesture and leave no held output")
	}

	handle(down, keyboard.Consume, nil)
	handle(up, keyboard.Consume, nil)
	want := []keyboard.Event{
		{Code: a, Kind: keyboard.Press},
		{Code: a, Kind: keyboard.Release},
	}
	if !slices.Equal(out.events[6:], want) {
		t.Errorf("new gesture output = %v, want %v", out.events[6:], want)
	}
}

func TestCleanupFallbackRespectsSharedOutputOwnership(t *testing.T) {
	cfg := parseConfig(t, `
[global.remaps]
x = "@sequence"
[global.actions]
sequence = { send-keys = "a" }
`)
	failure := errors.New("release failed")
	out := &rollbackOutput{failures: map[int]error{2: failure, 3: failure, 4: failure, 6: failure}}
	k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)
	x, b := key(keys.X), key(keys.B)
	handle := func(event keyboard.InputEvent, want keyboard.Disposition, wantErr error) {
		t.Helper()
		if got, err := k.Handle(event); got != want || !errors.Is(err, wantErr) {
			t.Fatalf("Handle(%v) = (%t, %v), want (%t, %v)", event, got, err, want, wantErr)
		}
	}
	handle(inputEvent(x, false), keyboard.PassThrough, failure)
	handle(inputEvent(x, true), keyboard.PassThrough, failure)
	k.ReplaceConfig(parseConfig(t, "[global.remaps]\nb = 'x'"))
	handle(inputEvent(b, false), keyboard.Consume, nil)
	handle(inputEvent(x, false), keyboard.Consume, failure)
	handle(inputEvent(x, true), keyboard.Consume, nil)

	a, shared := keyboard.Code{Key: key(keys.A)}, keyboard.Code{Key: x}
	if k.IsOutputHeld(a) || !k.IsOutputHeld(shared) {
		t.Fatal("cleanup should release A while B still owns X")
	}
	handle(inputEvent(b, true), keyboard.Consume, nil)
	want := []keyboard.Event{
		{Code: a, Kind: keyboard.Release},
		{Code: shared, Kind: keyboard.Release},
	}
	if !slices.Equal(out.events[6:], want) || k.IsOutputHeld(shared) {
		t.Errorf("final events = %v, want %v and no held X", out.events[6:], want)
	}
}

func TestSecondModifierSuppressionFailureRollsBack(t *testing.T) {
	failure := errors.New("send failed")
	ctrl, shift, one, x := key(keys.LeftCtrl), key(keys.LeftShift), key(keys.Digit1), key(keys.X)
	ctrlCode, shiftCode := keyboard.Code{Key: ctrl}, keyboard.Code{Key: shift}
	cfg := parseConfig(t, `[global.remaps]
C-S-1 = "b"`)
	// Events: 1=ctrl:down (flush), 2=shift:down (flush), 3=ctrl:up, 4=shift:up (fails) -> rollback 5=ctrl:down.
	out := &rollbackOutput{failures: map[int]error{4: failure}}
	k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)
	if _, err := k.Handle(inputEvent(ctrl, false)); err != nil {
		t.Fatal(err)
	}
	if _, err := k.Handle(inputEvent(shift, false)); err != nil {
		t.Fatal(err)
	}
	for _, up := range []bool{false, true} {
		if _, err := k.Handle(inputEvent(x, up)); err != nil {
			t.Fatal(err)
		}
	}
	if handled, err := k.Handle(inputEvent(one, false)); handled != keyboard.PassThrough || !errors.Is(err, failure) {
		t.Fatalf("Handle(1 down) = (%t, %v), want PassThrough with %v", handled, err, failure)
	}
	if k.IsPressed(keyboard.Code{Key: one}) {
		t.Fatal("failed combo left trigger pressed")
	}
	want := []keyboard.Event{
		{Code: ctrlCode, Kind: keyboard.Press},
		{Code: shiftCode, Kind: keyboard.Press},
		{Code: ctrlCode, Kind: keyboard.Release},
		{Code: shiftCode, Kind: keyboard.Release},
		{Code: ctrlCode, Kind: keyboard.Press},
	}
	if !slices.Equal(out.events, want) {
		t.Errorf("events = %v, want %v", out.events, want)
	}
}

func TestDestinationPressFailureRollsBackSuppressedModifier(t *testing.T) {
	failure := errors.New("send failed")
	ctrl, one, b := key(keys.LeftCtrl), key(keys.Digit1), key(keys.B)
	ctrlCode, bCode := keyboard.Code{Key: ctrl}, keyboard.Code{Key: b}
	cfg := parseConfig(t, `[global.remaps]
C-1 = "b"`)
	out := &rollbackOutput{failures: map[int]error{1: failure}}
	k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)
	if _, err := k.Handle(inputEvent(ctrl, false)); err != nil {
		t.Fatal(err)
	}
	if handled, err := k.Handle(inputEvent(one, false)); handled != keyboard.PassThrough || !errors.Is(err, failure) {
		t.Fatalf("Handle(1 down) = (%t, %v), want PassThrough with %v", handled, err, failure)
	}
	if k.IsPressed(keyboard.Code{Key: one}) || k.IsOutputHeld(bCode) {
		t.Fatal("failed destination left pressed or held state")
	}
	if _, err := k.Handle(inputEvent(ctrl, true)); err != nil {
		t.Fatal(err)
	}
	want := []keyboard.Event{
		{Code: bCode, Kind: keyboard.Press},
		{Code: ctrlCode, Kind: keyboard.Press},
		{Code: ctrlCode, Kind: keyboard.Release},
	}
	if !slices.Equal(out.events, want) {
		t.Errorf("events = %v, want %v", out.events, want)
	}
}

func TestActionSendFailureRollsBackFlushedModifier(t *testing.T) {
	failure := errors.New("send failed")
	ctrl, one, b, x := key(keys.LeftCtrl), key(keys.Digit1), key(keys.B), key(keys.X)
	ctrlCode, bCode := keyboard.Code{Key: ctrl}, keyboard.Code{Key: b}
	cfg := parseConfig(t, `[global.actions]
emit = { send-keys = "b" }
[global.remaps]
C-1 = "@emit"`)
	out := &rollbackOutput{failures: map[int]error{3: failure}}
	k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)
	if _, err := k.Handle(inputEvent(ctrl, false)); err != nil {
		t.Fatal(err)
	}
	for _, up := range []bool{false, true} {
		if _, err := k.Handle(inputEvent(x, up)); err != nil {
			t.Fatal(err)
		}
	}
	if handled, err := k.Handle(inputEvent(one, false)); handled != keyboard.PassThrough || !errors.Is(err, failure) {
		t.Fatalf("Handle(1 down) = (%t, %v), want PassThrough with %v", handled, err, failure)
	}
	want := []keyboard.Event{
		{Code: ctrlCode, Kind: keyboard.Press},
		{Code: ctrlCode, Kind: keyboard.Release},
		{Code: bCode, Kind: keyboard.Press},
		{Code: ctrlCode, Kind: keyboard.Press},
	}
	if !slices.Equal(out.events, want) {
		t.Errorf("events = %v, want %v", out.events, want)
	}
}

func TestModifierRollbackFailureDoesNotDeadlock(t *testing.T) {
	cfg := parseConfig(t, `[global.remaps]
C-1 = "b"`)
	sendErr := errors.New("send failed")
	restoreErr := errors.New("restore failed")
	out := &rollbackOutput{failures: map[int]error{3: sendErr, 4: restoreErr}}
	k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)
	ctrl, one, x, b := key(keys.LeftCtrl), key(keys.Digit1), key(keys.X), key(keys.B)
	ctrlCode, bCode := keyboard.Code{Key: ctrl}, keyboard.Code{Key: b}

	if _, err := k.Handle(inputEvent(ctrl, false)); err != nil {
		t.Fatal(err)
	}
	for _, up := range []bool{false, true} {
		if _, err := k.Handle(inputEvent(x, up)); err != nil {
			t.Fatal(err)
		}
	}
	if handled, err := k.Handle(inputEvent(one, false)); handled != keyboard.PassThrough || !errors.Is(err, restoreErr) {
		t.Fatalf("Handle(1 down) = (%t, %v), want PassThrough with %v", handled, err, restoreErr)
	}
	if handled, err := k.Handle(inputEvent(ctrl, true)); handled != keyboard.Consume || err != nil {
		t.Fatalf("Handle(ctrl up) = (%t, %v), want Consume and nil", handled, err)
	}
	if k.IsOutputHeld(ctrlCode) || k.IsOutputHeld(bCode) {
		t.Fatal("ctrl or b remained held")
	}
}

func TestDeferredTapReleaseFailureRetriesCleanly(t *testing.T) {
	failure := errors.New("send failed")
	ctrl := key(keys.LeftCtrl)
	ctrlCode := keyboard.Code{Key: ctrl}
	cfg := parseConfig(t, `[global.remaps]
C-1 = "b"`)
	out := &rollbackOutput{failures: map[int]error{2: failure, 3: failure}}
	k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Forward)
	if _, err := k.Handle(inputEvent(ctrl, false)); err != nil {
		t.Fatal(err)
	}
	if handled, err := k.Handle(inputEvent(ctrl, true)); handled != keyboard.Consume || !errors.Is(err, failure) {
		t.Fatalf("Handle(ctrl up) = (%t, %v), want Consume with %v", handled, err, failure)
	}
	if !k.IsOutputHeld(ctrlCode) {
		t.Fatal("ctrl must remain held until pending release retry succeeds")
	}
	x, y := key(keys.X), key(keys.Y)
	if handled, err := k.Handle(inputEvent(x, false)); handled != keyboard.Consume || !errors.Is(err, failure) {
		t.Fatalf("Handle(x down) = (%t, %v), want Consume with %v", handled, err, failure)
	}
	if !k.IsOutputHeld(ctrlCode) {
		t.Fatal("ctrl must remain held after failed retry")
	}
	if handled, err := k.Handle(inputEvent(y, false)); handled != keyboard.Consume || err != nil {
		t.Fatalf("Handle(y down) = (%t, %v), want Consume and nil", handled, err)
	}
	if handled, err := k.Handle(inputEvent(x, true)); handled != keyboard.Consume || err != nil {
		t.Fatalf("Handle(x up) = (%t, %v), want Consume and nil", handled, err)
	}
	if k.IsOutputHeld(ctrlCode) {
		t.Fatal("ctrl remained held after retry")
	}
	want := []keyboard.Event{
		{Code: ctrlCode, Kind: keyboard.Press},
		{Code: ctrlCode, Kind: keyboard.Release},
		{Code: ctrlCode, Kind: keyboard.Release},
		{Code: ctrlCode, Kind: keyboard.Release},
		{Code: keyboard.Code{Key: y}, Kind: keyboard.Press},
	}
	if !slices.Equal(out.events, want) {
		t.Errorf("events = %v, want %v", out.events, want)
	}
}

func TestFlushedModifierReleaseFailureRetriesCleanly(t *testing.T) {
	failure := errors.New("send failed")
	ctrl := key(keys.LeftCtrl)
	ctrlCode := keyboard.Code{Key: ctrl}
	cfg := parseConfig(t, `[global.remaps]
C-1 = "b"`)
	out := &rollbackOutput{failures: map[int]error{2: failure}}
	k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)
	if _, err := k.Handle(inputEvent(ctrl, false)); err != nil {
		t.Fatal(err)
	}
	for _, up := range []bool{false, true} {
		if _, err := k.Handle(inputEvent(key(keys.X), up)); err != nil {
			t.Fatal(err)
		}
	}
	if handled, err := k.Handle(inputEvent(ctrl, true)); handled != keyboard.Consume || !errors.Is(err, failure) {
		t.Fatalf("Handle(ctrl up) = (%t, %v), want Consume with %v", handled, err, failure)
	}
	if !k.IsOutputHeld(ctrlCode) {
		t.Fatal("ctrl must remain held after release failure")
	}
	if handled, err := k.Handle(inputEvent(key(keys.Y), false)); handled != keyboard.PassThrough || err != nil {
		t.Fatalf("Handle(y down) = (%t, %v), want PassThrough and nil", handled, err)
	}
	if k.IsOutputHeld(ctrlCode) || out.events[len(out.events)-1] != (keyboard.Event{Code: ctrlCode, Kind: keyboard.Release}) {
		t.Fatalf("expected Ctrl-up before forwarding Y, got %v", out.events)
	}
}

func TestDeferredModifierRepeatDoesNotEmit(t *testing.T) {
	ctrl := key(keys.LeftCtrl)
	ctrlCode := keyboard.Code{Key: ctrl}
	cfg := parseConfig(t, `[global.remaps]
C-1 = "b"`)
	out := new(recordingOutput)
	k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)
	if _, err := k.Handle(inputEvent(ctrl, false)); err != nil {
		t.Fatal(err)
	}
	rep := inputEvent(ctrl, false)
	rep.Kind = keyboard.Repeat
	if handled, err := k.Handle(rep); handled != keyboard.Consume || err != nil {
		t.Fatalf("Handle(ctrl repeat) = (%t, %v), want Consume and nil", handled, err)
	}
	if len(out.events) != 0 {
		t.Errorf("events = %v, want none while deferred", out.events)
	}
	if _, err := k.Handle(inputEvent(ctrl, true)); err != nil {
		t.Fatal(err)
	}
	want := []keyboard.Event{
		{Code: ctrlCode, Kind: keyboard.Press},
		{Code: ctrlCode, Kind: keyboard.Release},
	}
	if !slices.Equal(out.events, want) {
		t.Errorf("events = %v, want %v", out.events, want)
	}
}

func TestModifiedTapWithHeldModifier(t *testing.T) {
	cfg := parseConfig(t, `
[global.actions]
emit = { send-keys = "c" }
[global.remaps]
caps = "ctrl"
C-1 = "b"
C-2 = "@emit"
`)
	out := new(recordingOutput)
	k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)
	ctrl, caps, one, two := key(keys.LeftCtrl), key(keys.CapsLock), key(keys.Digit1), key(keys.Digit2)
	bCode, cCode := keyboard.Code{Key: key(keys.B)}, keyboard.Code{Key: key(keys.C)}

	if _, err := k.Handle(inputEvent(ctrl, false)); err != nil {
		t.Fatal(err)
	}
	for _, kTarget := range []keys.Key{one, two} {
		tap := inputEvent(kTarget, false)
		tap.Kind = keyboard.Tap
		if handled, err := k.Handle(tap); handled != keyboard.Consume || err != nil {
			t.Fatalf("Tap(%v) = (%t, %v)", kTarget, handled, err)
		}
	}
	if _, err := k.Handle(inputEvent(ctrl, true)); err != nil {
		t.Fatal(err)
	}

	// Hold caps (-> ctrl), suppress via 1:down, release caps early, then tap ctrl while suppressed.
	if _, err := k.Handle(inputEvent(caps, false)); err != nil {
		t.Fatal(err)
	}
	if _, err := k.Handle(inputEvent(one, false)); err != nil {
		t.Fatal(err)
	}
	if _, err := k.Handle(inputEvent(caps, true)); err != nil {
		t.Fatal(err)
	}
	ctrlTap := inputEvent(ctrl, false)
	ctrlTap.Kind = keyboard.Tap
	if handled, err := k.Handle(ctrlTap); handled != keyboard.Consume || err != nil {
		t.Fatalf("ctrl tap while suppressed = (%t, %v)", handled, err)
	}
	if _, err := k.Handle(inputEvent(one, true)); err != nil {
		t.Fatal(err)
	}

	want := []keyboard.Event{
		{Code: bCode, Kind: keyboard.Press},
		{Code: bCode, Kind: keyboard.Release},
		{Code: cCode, Kind: keyboard.Press},
		{Code: cCode, Kind: keyboard.Release},
		{Code: bCode, Kind: keyboard.Press},
		{Code: bCode, Kind: keyboard.Release},
	}
	if !slices.Equal(out.events, want) {
		t.Errorf("events = %v, want %v", out.events, want)
	}
}

func TestModifiedRemapForwardModeAndEarlyRelease(t *testing.T) {
	cfg := parseConfig(t, `[global.remaps]
C-1 = "b"`)
	out := new(recordingOutput)
	k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Forward)
	ctrl, one, b := key(keys.LeftCtrl), key(keys.Digit1), key(keys.B)
	bCode := keyboard.Code{Key: b}

	for _, ev := range []keyboard.InputEvent{
		inputEvent(ctrl, false),
		inputEvent(one, false),
		inputEvent(ctrl, true),
		inputEvent(one, true),
	} {
		if handled, err := k.Handle(ev); handled != keyboard.Consume || err != nil {
			t.Fatalf("Handle(%v) = (%t, %v)", ev, handled, err)
		}
	}
	want := []keyboard.Event{
		{Code: bCode, Kind: keyboard.Press},
		{Code: bCode, Kind: keyboard.Release},
	}
	if !slices.Equal(out.events, want) {
		t.Errorf("events = %v, want %v", out.events, want)
	}
}

func TestReleaseAllWithDeferredAndFlushedModifiers(t *testing.T) {
	cfg := parseConfig(t, `[global.remaps]
C-1 = "b"`)
	ctrl, one, x := key(keys.LeftCtrl), key(keys.Digit1), key(keys.X)
	ctrlCode, bCode := keyboard.Code{Key: ctrl}, keyboard.Code{Key: key(keys.B)}

	t.Run("deferred modifier is cleared without emitting release", func(t *testing.T) {
		out := new(recordingOutput)
		k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)
		if _, err := k.Handle(inputEvent(ctrl, false)); err != nil {
			t.Fatal(err)
		}
		if _, err := k.Handle(inputEvent(one, false)); err != nil {
			t.Fatal(err)
		}
		if err := k.ReleaseAll(); err != nil {
			t.Fatal(err)
		}
		want := []keyboard.Event{
			{Code: bCode, Kind: keyboard.Press},
			{Code: bCode, Kind: keyboard.Release},
		}
		if !slices.Equal(out.events, want) {
			t.Errorf("events = %v, want %v", out.events, want)
		}
	})

	t.Run("flushed modifier is released by ReleaseAll", func(t *testing.T) {
		out := new(recordingOutput)
		k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)
		if _, err := k.Handle(inputEvent(ctrl, false)); err != nil {
			t.Fatal(err)
		}
		for _, up := range []bool{false, true} {
			if _, err := k.Handle(inputEvent(x, up)); err != nil {
				t.Fatal(err)
			}
		}
		if err := k.ReleaseAll(); err != nil {
			t.Fatal(err)
		}
		want := []keyboard.Event{
			{Code: ctrlCode, Kind: keyboard.Press},
			{Code: ctrlCode, Kind: keyboard.Release},
		}
		if !slices.Equal(out.events, want) {
			t.Errorf("events = %v, want %v", out.events, want)
		}
	})
}

func TestSyncPressedWithSuppressedModifiers(t *testing.T) {
	cfg := parseConfig(t, `[global.remaps]
C-1 = "b"`)
	out := new(recordingOutput)
	k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)
	ctrl, one := key(keys.LeftCtrl), key(keys.Digit1)
	ctrlCode, bCode := keyboard.Code{Key: ctrl}, keyboard.Code{Key: key(keys.B)}

	if _, err := k.Handle(inputEvent(ctrl, false)); err != nil {
		t.Fatal(err)
	}
	if _, err := k.Handle(inputEvent(one, false)); err != nil {
		t.Fatal(err)
	}
	if err := k.SyncPressed([]keyboard.InputKey{{Code: ctrlCode, Key: ctrl}}); err != nil {
		t.Fatal(err)
	}
	if err := k.SyncPressed(nil); err != nil {
		t.Fatal(err)
	}
	want := []keyboard.Event{
		{Code: bCode, Kind: keyboard.Press},
		{Code: bCode, Kind: keyboard.Release},
	}
	if !slices.Equal(out.events, want) {
		t.Errorf("events = %v, want %v", out.events, want)
	}
}

func TestOverrideHeldOnSuppressedModifier(t *testing.T) {
	cfg := parseConfig(t, `
[global.actions]
seq = { send-keys = "ctrl c" }
hold-copy = "ctrl c"
[global.remaps]
C-1 = "b"
C-2 = "@seq"
C-3 = "@hold-copy"
a = "C-x"
`)
	out := new(recordingOutput)
	k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)
	ctrl, one, two, a := key(keys.LeftCtrl), key(keys.Digit1), key(keys.Digit2), key(keys.A)
	ctrlCode := keyboard.Code{Key: ctrl}
	bCode, cCode, xCode := keyboard.Code{Key: key(keys.B)}, keyboard.Code{Key: key(keys.C)}, keyboard.Code{Key: key(keys.X)}

	// Hold Ctrl+1 (Ctrl is now suppressed while 1->b is held), then press a (which remaps to C-x while Ctrl is suppressed).
	if _, err := k.Handle(inputEvent(ctrl, false)); err != nil {
		t.Fatal(err)
	}
	if _, err := k.Handle(inputEvent(one, false)); err != nil {
		t.Fatal(err)
	}
	// Pressing a while Ctrl is held and suppressed triggers plain a = "C-x" via overrideHeld.
	if _, err := k.Handle(inputEvent(a, false)); err != nil {
		t.Fatal(err)
	}
	if _, err := k.Handle(inputEvent(a, true)); err != nil {
		t.Fatal(err)
	}
	// Release 1 -> restores Ctrl.
	if _, err := k.Handle(inputEvent(one, true)); err != nil {
		t.Fatal(err)
	}
	// Press C-2 -> send-keys "ctrl c" while C-2 suppressed Ctrl -> uses overrideHeld.
	if _, err := k.Handle(inputEvent(two, false)); err != nil {
		t.Fatal(err)
	}
	if _, err := k.Handle(inputEvent(two, true)); err != nil {
		t.Fatal(err)
	}
	if _, err := k.Handle(inputEvent(ctrl, true)); err != nil {
		t.Fatal(err)
	}

	want := []keyboard.Event{
		{Code: bCode, Kind: keyboard.Press},
		{Code: ctrlCode, Kind: keyboard.Press},
		{Code: xCode, Kind: keyboard.Press},
		{Code: xCode, Kind: keyboard.Release},
		{Code: ctrlCode, Kind: keyboard.Release},
		{Code: bCode, Kind: keyboard.Release},
		{Code: ctrlCode, Kind: keyboard.Press},
		{Code: ctrlCode, Kind: keyboard.Release},
		{Code: cCode, Kind: keyboard.Press},
		{Code: cCode, Kind: keyboard.Release},
	}
	if !slices.Equal(out.events, want) {
		t.Errorf("events = %v, want %v", out.events, want)
	}
}

func TestOverlappingSuppressedAndOverrideHeldModifiers(t *testing.T) {
	cfg := parseConfig(t, `
[global.remaps]
caps = "ctrl"
C-1 = "a"
C-2 = "b"
C-3 = "C-x"
C-4 = "C-y"
`)
	ctrl, caps := key(keys.LeftCtrl), key(keys.CapsLock)
	one, two, three, four := key(keys.Digit1), key(keys.Digit2), key(keys.Digit3), key(keys.Digit4)
	ctrlCode := keyboard.Code{Key: ctrl}
	aCode, bCode, xCode, yCode := keyboard.Code{Key: key(keys.A)}, keyboard.Code{Key: key(keys.B)}, keyboard.Code{Key: key(keys.X)}, keyboard.Code{Key: key(keys.Y)}

	t.Run("overlapping suppression", func(t *testing.T) {
		out := new(recordingOutput)
		k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)
		for _, ev := range []keyboard.InputEvent{
			inputEvent(ctrl, false),
			inputEvent(one, false),
			inputEvent(two, false),
			inputEvent(one, true),
			inputEvent(two, true),
			inputEvent(ctrl, true),
		} {
			if handled, err := k.Handle(ev); handled != keyboard.Consume || err != nil {
				t.Fatalf("Handle(%v) = (%t, %v)", ev, handled, err)
			}
		}
		want := []keyboard.Event{
			{Code: aCode, Kind: keyboard.Press},
			{Code: bCode, Kind: keyboard.Press},
			{Code: aCode, Kind: keyboard.Release},
			{Code: bCode, Kind: keyboard.Release},
		}
		if !slices.Equal(out.events, want) {
			t.Errorf("events = %v, want %v", out.events, want)
		}
	})

	t.Run("nested overrideHeld", func(t *testing.T) {
		out := new(recordingOutput)
		k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)
		for _, ev := range []keyboard.InputEvent{
			inputEvent(ctrl, false),
			inputEvent(one, false),
			inputEvent(three, false),
			inputEvent(four, false),
			inputEvent(three, true),
			inputEvent(four, true),
			inputEvent(one, true),
			inputEvent(ctrl, true),
		} {
			if handled, err := k.Handle(ev); handled != keyboard.Consume || err != nil {
				t.Fatalf("Handle(%v) = (%t, %v)", ev, handled, err)
			}
		}
		want := []keyboard.Event{
			{Code: aCode, Kind: keyboard.Press},
			{Code: ctrlCode, Kind: keyboard.Press},
			{Code: xCode, Kind: keyboard.Press},
			{Code: yCode, Kind: keyboard.Press},
			{Code: xCode, Kind: keyboard.Release},
			{Code: yCode, Kind: keyboard.Release},
			{Code: ctrlCode, Kind: keyboard.Release},
			{Code: aCode, Kind: keyboard.Release},
		}
		if !slices.Equal(out.events, want) {
			t.Errorf("events = %v, want %v", out.events, want)
		}
	})

	t.Run("shared deferred modifier held count", func(t *testing.T) {
		out := new(recordingOutput)
		k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)
		for _, ev := range []keyboard.InputEvent{
			inputEvent(ctrl, false),
			inputEvent(caps, false),
			inputEvent(caps, true),
			inputEvent(one, false),
			inputEvent(one, true),
			inputEvent(ctrl, true),
		} {
			if handled, err := k.Handle(ev); handled != keyboard.Consume || err != nil {
				t.Fatalf("Handle(%v) = (%t, %v)", ev, handled, err)
			}
		}
		want := []keyboard.Event{
			{Code: aCode, Kind: keyboard.Press},
			{Code: aCode, Kind: keyboard.Release},
		}
		if !slices.Equal(out.events, want) {
			t.Errorf("events = %v, want %v", out.events, want)
		}
	})
}

func TestOverrideHeldAcquireAndReleaseErrors(t *testing.T) {
	failure := errors.New("send failed")
	ctrl, a, one := key(keys.LeftCtrl), key(keys.A), key(keys.Digit1)
	cfg := parseConfig(t, `
[global.remaps]
C-1 = "a"
a = "C-x"
`)
	// Events: 1=a:down (1:down), 2=ctrl:down (a:down fails), 3=ctrl:down, 4=x:down, 5=x:up, 6=ctrl:up (a:up fails), 7=ctrl:up (retry), 8=a:up.
	out := &rollbackOutput{failures: map[int]error{2: failure, 6: failure}}
	k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)
	if _, err := k.Handle(inputEvent(ctrl, false)); err != nil {
		t.Fatal(err)
	}
	if _, err := k.Handle(inputEvent(one, false)); err != nil {
		t.Fatal(err)
	}
	if handled, err := k.Handle(inputEvent(a, false)); handled != keyboard.PassThrough || !errors.Is(err, failure) {
		t.Fatalf("first a:down = (%t, %v), want PassThrough with %v", handled, err, failure)
	}
	if k.IsPressed(keyboard.Code{Key: a}) {
		t.Fatal("failed override press left trigger pressed")
	}
	if handled, err := k.Handle(inputEvent(a, false)); handled != keyboard.Consume || err != nil {
		t.Fatalf("second a:down = (%t, %v)", handled, err)
	}
	if handled, err := k.Handle(inputEvent(a, true)); handled != keyboard.Consume || !errors.Is(err, failure) {
		t.Fatalf("first a:up = (%t, %v), want Consume with %v", handled, err, failure)
	}
	if handled, err := k.Handle(inputEvent(a, true)); handled != keyboard.Consume || err != nil {
		t.Fatalf("retry a:up = (%t, %v), want Consume and nil", handled, err)
	}
	if _, err := k.Handle(inputEvent(one, true)); err != nil {
		t.Fatal(err)
	}
	if _, err := k.Handle(inputEvent(ctrl, true)); err != nil {
		t.Fatal(err)
	}
}

func TestFlushDeferredErrors(t *testing.T) {
	failure := errors.New("send failed")
	ctrl, a, x, e := key(keys.LeftCtrl), key(keys.A), key(keys.X), key(keys.E)
	ctrlCode := keyboard.Code{Key: ctrl}
	cfg := parseConfig(t, `
[global.actions]
emit = { send-keys = "c" }
[global.remaps]
C-1 = "b"
a = "d"
e = "@emit"
`)
	out := new(recordingOutput)
	k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)
	if _, err := k.Handle(inputEvent(ctrl, false)); err != nil {
		t.Fatal(err)
	}

	out.err = failure
	if handled, err := k.Handle(inputEvent(x, false)); handled != keyboard.PassThrough || !errors.Is(err, failure) {
		t.Fatalf("unmapped press flush error = (%t, %v)", handled, err)
	}
	for _, ev := range []keyboard.InputEvent{
		{Code: keyboard.Code{Key: x}, Key: x, Kind: keyboard.Tap},
		{Code: keyboard.Code{Key: a}, Key: a, Kind: keyboard.Tap},
		inputEvent(e, false),
		{Code: keyboard.Code{Key: e}, Key: e, Kind: keyboard.Tap},
	} {
		if handled, err := k.Handle(ev); handled != keyboard.PassThrough || !errors.Is(err, failure) {
			t.Fatalf("Handle(%v) = (%t, %v), want PassThrough with %v", ev, handled, err, failure)
		}
	}

	// Clearing error lets ctrl flush/release cleanly.
	out.err = nil
	out.events = nil
	if _, err := k.Handle(inputEvent(ctrl, true)); err != nil {
		t.Fatal(err)
	}
	want := []keyboard.Event{
		{Code: ctrlCode, Kind: keyboard.Press},
		{Code: ctrlCode, Kind: keyboard.Release},
	}
	if !slices.Equal(out.events, want) {
		t.Errorf("events after clear = %v, want %v", out.events, want)
	}
}

func TestSuppressModifiersErrors(t *testing.T) {
	failure := errors.New("send failed")
	ctrl, one, two, x := key(keys.LeftCtrl), key(keys.Digit1), key(keys.Digit2), key(keys.X)
	cfg := parseConfig(t, `
[global.actions]
emit = { send-keys = "c" }
[global.remaps]
C-1 = "b"
C-2 = "@emit"
`)
	out := new(recordingOutput)
	k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)
	if _, err := k.Handle(inputEvent(ctrl, false)); err != nil {
		t.Fatal(err)
	}
	// Flush ctrl via unmapped x.
	for _, up := range []bool{false, true} {
		if _, err := k.Handle(inputEvent(x, up)); err != nil {
			t.Fatal(err)
		}
	}

	out.err = failure
	for _, ev := range []keyboard.InputEvent{
		{Code: keyboard.Code{Key: one}, Key: one, Kind: keyboard.Tap},
		inputEvent(two, false),
		{Code: keyboard.Code{Key: two}, Key: two, Kind: keyboard.Tap},
	} {
		if handled, err := k.Handle(ev); handled != keyboard.PassThrough || !errors.Is(err, failure) {
			t.Fatalf("Handle(%v) = (%t, %v), want PassThrough with %v", ev, handled, err, failure)
		}
	}

	out.err = nil
	if _, err := k.Handle(inputEvent(ctrl, true)); err != nil {
		t.Fatal(err)
	}
}

func TestTapAcquireDestinationsRollback(t *testing.T) {
	failure := errors.New("send failed")
	ctrl, one, x := key(keys.LeftCtrl), key(keys.Digit1), key(keys.X)
	ctrlCode := keyboard.Code{Key: ctrl}
	cfg := parseConfig(t, `[global.remaps]
C-1 = "b"`)
	// 1=ctrl:down (flush), 2=ctrl:up (suppress), 3=b:down (fails), 4=ctrl:down (rollback)
	out := &rollbackOutput{failures: map[int]error{3: failure}}
	k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)
	if _, err := k.Handle(inputEvent(ctrl, false)); err != nil {
		t.Fatal(err)
	}
	for _, up := range []bool{false, true} {
		if _, err := k.Handle(inputEvent(x, up)); err != nil {
			t.Fatal(err)
		}
	}
	oneTap := inputEvent(one, false)
	oneTap.Kind = keyboard.Tap
	if handled, err := k.Handle(oneTap); handled != keyboard.PassThrough || !errors.Is(err, failure) {
		t.Fatalf("tap acquire error = (%t, %v)", handled, err)
	}
	if out.events[len(out.events)-1] != (keyboard.Event{Code: ctrlCode, Kind: keyboard.Press}) {
		t.Errorf("last event = %v, want ctrl rollback press", out.events)
	}
}

func TestRollbackSuppressedNestedCount(t *testing.T) {
	failure := errors.New("send failed")
	ctrl, a, one, two := key(keys.LeftCtrl), key(keys.A), key(keys.Digit1), key(keys.Digit2)
	cfg := parseConfig(t, `
[global.remaps]
C-1 = "a"
C-2 = "b"
`)
	// 1=a:down, 2=b:down (fails -> rolls back second suppress count on ctrl without emitting ctrl:down).
	out := &rollbackOutput{failures: map[int]error{2: failure}}
	k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)
	if _, err := k.Handle(inputEvent(ctrl, false)); err != nil {
		t.Fatal(err)
	}
	if _, err := k.Handle(inputEvent(one, false)); err != nil {
		t.Fatal(err)
	}
	if handled, err := k.Handle(inputEvent(two, false)); handled != keyboard.PassThrough || !errors.Is(err, failure) {
		t.Fatalf("second press = (%t, %v), want PassThrough with %v", handled, err, failure)
	}
	if _, err := k.Handle(inputEvent(one, true)); err != nil {
		t.Fatal(err)
	}
	if _, err := k.Handle(inputEvent(ctrl, true)); err != nil {
		t.Fatal(err)
	}
	aCode, bCode := keyboard.Code{Key: a}, keyboard.Code{Key: key(keys.B)}
	want := []keyboard.Event{
		{Code: aCode, Kind: keyboard.Press},
		{Code: bCode, Kind: keyboard.Press},
		{Code: aCode, Kind: keyboard.Release},
	}
	if !slices.Equal(out.events, want) {
		t.Errorf("events = %v, want %v", out.events, want)
	}
}

func TestUnflushedModifierReleasePressError(t *testing.T) {
	failure := errors.New("send failed")
	ctrl := key(keys.LeftCtrl)
	ctrlCode := keyboard.Code{Key: ctrl}
	cfg := parseConfig(t, `[global.remaps]
C-1 = "b"`)
	out := &recordingOutput{err: failure, failAt: 1}
	k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)
	if _, err := k.Handle(inputEvent(ctrl, false)); err != nil {
		t.Fatal(err)
	}
	if handled, err := k.Handle(inputEvent(ctrl, true)); handled != keyboard.Consume || !errors.Is(err, failure) {
		t.Fatalf("ctrl release = (%t, %v), want Consume with %v", handled, err, failure)
	}
	if k.IsOutputHeld(ctrlCode) {
		t.Fatal("ctrl remained held after synthetic press failure")
	}
}

func TestRepeatAndDuplicateAcquireErrors(t *testing.T) {
	failure := errors.New("send failed")
	ctrl, a, one, two := key(keys.LeftCtrl), key(keys.A), key(keys.Digit1), key(keys.Digit2)
	cfg := parseConfig(t, `
[global.actions]
emit = { send-keys = "c" }
dup = "b b"
[global.remaps]
1 = "b"
C-2 = "@emit"
a = "@dup"
`)
	out := new(recordingOutput)
	k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)

	// Unknown event kind returns PassThrough without error.
	if handled, err := k.Handle(keyboard.InputEvent{Kind: keyboard.EventKind(99)}); handled != keyboard.PassThrough || err != nil {
		t.Fatalf("unknown kind = (%t, %v), want (false, nil)", handled, err)
	}

	// Remapped key repeat failure.
	if _, err := k.Handle(inputEvent(one, false)); err != nil {
		t.Fatal(err)
	}
	out.err = failure
	rep1 := inputEvent(one, false)
	rep1.Kind = keyboard.Repeat
	if handled, err := k.Handle(rep1); handled != keyboard.Consume || !errors.Is(err, failure) {
		t.Fatalf("remap repeat = (%t, %v), want Consume with %v", handled, err, failure)
	}
	out.err = nil
	if _, err := k.Handle(inputEvent(one, true)); err != nil {
		t.Fatal(err)
	}

	// Held non-holding action repeat failure clears pressed and releases suppressed modifier.
	if _, err := k.Handle(inputEvent(ctrl, false)); err != nil {
		t.Fatal(err)
	}
	if _, err := k.Handle(inputEvent(two, false)); err != nil {
		t.Fatal(err)
	}
	out.err = failure
	rep2 := inputEvent(two, false)
	rep2.Kind = keyboard.Repeat
	if handled, err := k.Handle(rep2); handled != keyboard.PassThrough || !errors.Is(err, failure) {
		t.Fatalf("action repeat = (%t, %v), want PassThrough with %v", handled, err, failure)
	}
	if k.IsPressed(keyboard.Code{Key: two}) {
		t.Fatal("failed non-holding action repeat left key pressed")
	}
	out.err = nil
	if _, err := k.Handle(inputEvent(ctrl, true)); err != nil {
		t.Fatal(err)
	}

	// Duplicate key in KeysAction ("b b") fails on Repeat emit and rolls back first b.
	out.events = nil
	out.failAt = 2
	out.err = failure
	if handled, err := k.Handle(inputEvent(a, false)); handled != keyboard.PassThrough || !errors.Is(err, failure) {
		t.Fatalf("dup press = (%t, %v), want PassThrough with %v", handled, err, failure)
	}
	bCode := keyboard.Code{Key: key(keys.B)}
	want := []keyboard.Event{
		{Code: bCode, Kind: keyboard.Press},
		{Code: bCode, Kind: keyboard.Repeat},
		{Code: bCode, Kind: keyboard.Release},
	}
	if !slices.Equal(out.events, want) {
		t.Errorf("dup failure events = %v, want %v", out.events, want)
	}
}

func TestSyncPressedRestoresRecoveredSuppressedModifier(t *testing.T) {
	cfg := parseConfig(t, `[global.remaps]
C-1 = "b"`)
	out := new(recordingOutput)
	k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Forward)
	ctrl, one, x := key(keys.LeftCtrl), key(keys.Digit1), key(keys.X)
	handle := func(key keys.Key, up bool) {
		t.Helper()
		if _, err := k.Handle(inputEvent(key, up)); err != nil {
			t.Fatal(err)
		}
	}
	handle(ctrl, false)
	handle(one, false)
	handle(ctrl, true)
	if err := k.SyncPressed([]keyboard.InputKey{inputEvent(ctrl, false).InputKey, inputEvent(one, false).InputKey}); err != nil {
		t.Fatal(err)
	}
	handle(one, true)
	handle(x, false)
	handle(x, true)
	handle(ctrl, true)

	ctrlCode, bCode, xCode := keyboard.Code{Key: ctrl}, keyboard.Code{Key: key(keys.B)}, keyboard.Code{Key: x}
	want := []keyboard.Event{
		{Code: bCode, Kind: keyboard.Press},
		{Code: bCode, Kind: keyboard.Release},
		{Code: ctrlCode, Kind: keyboard.Press},
		{Code: xCode, Kind: keyboard.Press},
		{Code: xCode, Kind: keyboard.Release},
		{Code: ctrlCode, Kind: keyboard.Release},
	}
	if !slices.Equal(out.events, want) {
		t.Errorf("events = %v, want %v", out.events, want)
	}
}

func TestModifierRollbackFailureDefersRestoration(t *testing.T) {
	cfg := parseConfig(t, `[global.remaps]
C-1 = "b"`)
	sendErr := errors.New("destination press failed")
	restoreErr := errors.New("modifier restore failed")
	for _, nextKey := range []bool{true, false} {
		name := "release ends pending restoration"
		if nextKey {
			name = "next input restores modifier"
		}
		t.Run(name, func(t *testing.T) {
			out := &rollbackOutput{failures: map[int]error{2: sendErr, 3: restoreErr}}
			k := keyboard.NewSimulatedKeyboard(parseConfig(t, ""), out, keyboard.Intercept)
			ctrl, one, x := key(keys.LeftCtrl), key(keys.Digit1), key(keys.X)
			if _, err := k.Handle(inputEvent(ctrl, false)); err != nil {
				t.Fatal(err)
			}
			k.ReplaceConfig(cfg)
			if _, err := k.Handle(inputEvent(one, false)); !errors.Is(err, sendErr) || !errors.Is(err, restoreErr) {
				t.Fatalf("remap error = %v, want both send errors", err)
			}
			ctrlCode := keyboard.Code{Key: ctrl}
			want := []keyboard.Event{
				{Code: ctrlCode, Kind: keyboard.Release},
				{Code: keyboard.Code{Key: key(keys.B)}, Kind: keyboard.Press},
				{Code: ctrlCode, Kind: keyboard.Press},
			}
			if nextKey {
				if _, err := k.Handle(inputEvent(x, false)); err != nil {
					t.Fatal(err)
				}
				want = append(want, keyboard.Event{Code: ctrlCode, Kind: keyboard.Press})
			}
			if _, err := k.Handle(inputEvent(ctrl, true)); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(out.events, want) || k.IsOutputHeld(ctrlCode) {
				t.Fatalf("events = %v, want %v and no remaining Ctrl hold", out.events, want)
			}
		})
	}
}

func TestReleaseModifierRestoredAfterConfigReload(t *testing.T) {
	out := new(recordingOutput)
	k := keyboard.NewSimulatedKeyboard(parseConfig(t, ""), out, keyboard.Intercept)
	ctrl, one, x := key(keys.LeftCtrl), key(keys.Digit1), key(keys.X)
	handle := func(key keys.Key, up bool, want keyboard.Disposition) {
		t.Helper()
		if handled, err := k.Handle(inputEvent(key, up)); handled != want || err != nil {
			t.Fatalf("Handle(%v, up=%t) = (%t, %v), want %t", key, up, handled, err, want)
		}
	}
	handle(ctrl, false, keyboard.PassThrough)
	k.ReplaceConfig(parseConfig(t, `[global.remaps]
C-1 = "b"`))
	handle(one, false, keyboard.Consume)
	handle(x, false, keyboard.PassThrough)
	handle(x, true, keyboard.PassThrough)
	handle(ctrl, true, keyboard.Consume)

	ctrlCode := keyboard.Code{Key: ctrl}
	want := []keyboard.Event{
		{Code: ctrlCode, Kind: keyboard.Release},
		{Code: keyboard.Code{Key: key(keys.B)}, Kind: keyboard.Press},
		{Code: ctrlCode, Kind: keyboard.Press},
		{Code: ctrlCode, Kind: keyboard.Release},
	}
	if !slices.Equal(out.events, want) || k.IsOutputHeld(ctrlCode) {
		t.Fatalf("events = %v, want %v and no remaining Ctrl hold", out.events, want)
	}
}

func TestRetryRestoredModifierReleaseAfterSuppressionEnds(t *testing.T) {
	failure := errors.New("release failed")
	out := &rollbackOutput{failures: map[int]error{4: failure}}
	k := keyboard.NewSimulatedKeyboard(parseConfig(t, ""), out, keyboard.Intercept)
	ctrl, one, x, y := key(keys.LeftCtrl), key(keys.Digit1), key(keys.X), key(keys.Y)
	if _, err := k.Handle(inputEvent(ctrl, false)); err != nil {
		t.Fatal(err)
	}
	k.ReplaceConfig(parseConfig(t, `[global.remaps]
C-1 = "b"`))
	for _, event := range []keyboard.InputEvent{inputEvent(one, false), inputEvent(x, false), inputEvent(x, true)} {
		if _, err := k.Handle(event); err != nil {
			t.Fatal(err)
		}
	}
	if handled, err := k.Handle(inputEvent(ctrl, true)); handled != keyboard.Consume || !errors.Is(err, failure) {
		t.Fatalf("Ctrl release = (%t, %v), want Consume with %v", handled, err, failure)
	}
	if _, err := k.Handle(inputEvent(one, true)); err != nil {
		t.Fatal(err)
	}
	if handled, err := k.Handle(inputEvent(y, false)); handled != keyboard.PassThrough || err != nil {
		t.Fatalf("Y press = (%t, %v), want PassThrough and nil", handled, err)
	}
	ctrlCode := keyboard.Code{Key: ctrl}
	want := []keyboard.Event{
		{Code: keyboard.Code{Key: key(keys.B)}, Kind: keyboard.Release},
		{Code: ctrlCode, Kind: keyboard.Release},
	}
	if !slices.Equal(out.events[4:], want) || k.IsOutputHeld(ctrlCode) {
		t.Fatalf("events after failed release = %v, want %v and no remaining Ctrl hold", out.events[4:], want)
	}
}

func TestFailedDestinationModifierAcquisitionRetriesBeforeUnrelatedInput(t *testing.T) {
	failure := errors.New("send failed")
	out := &rollbackOutput{failures: map[int]error{2: failure, 3: failure, 4: failure}}
	cfg := parseConfig(t, `[global.remaps]
a = "C-x"`)
	k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Forward)
	a, y, z := key(keys.A), key(keys.Y), key(keys.Z)
	ctrlCode := keyboard.Code{Key: key(keys.LeftCtrl)}
	if _, err := k.Handle(inputEvent(a, false)); !errors.Is(err, failure) {
		t.Fatalf("A press error = %v, want %v", err, failure)
	}
	if k.IsPressed(keyboard.Code{Key: a}) || !k.IsOutputHeld(ctrlCode) {
		t.Fatal("failed chord should retain only its pending Ctrl output")
	}
	if _, err := k.Handle(inputEvent(y, false)); !errors.Is(err, failure) {
		t.Fatalf("Y press error = %v, want failed Ctrl cleanup", err)
	}
	if _, err := k.Handle(inputEvent(z, false)); err != nil {
		t.Fatal(err)
	}
	want := []keyboard.Event{
		{Code: ctrlCode, Kind: keyboard.Press},
		{Code: keyboard.Code{Key: key(keys.X)}, Kind: keyboard.Press},
		{Code: ctrlCode, Kind: keyboard.Release},
		{Code: ctrlCode, Kind: keyboard.Release},
		{Code: ctrlCode, Kind: keyboard.Release},
		{Code: keyboard.Code{Key: z}, Kind: keyboard.Press},
	}
	if !slices.Equal(out.events, want) || k.IsOutputHeld(ctrlCode) {
		t.Fatalf("events = %v, want %v and no remaining Ctrl hold", out.events, want)
	}
}

func TestFailedChordBaseReleaseRetriesBeforeUnrelatedInput(t *testing.T) {
	failure := errors.New("X release failed")
	out := &rollbackOutput{failures: map[int]error{3: failure}}
	k := keyboard.NewSimulatedKeyboard(parseConfig(t, `[global.remaps]
a = "C-x"`), out, keyboard.Forward)
	a, x, y := key(keys.A), key(keys.X), key(keys.Y)
	if _, err := k.Handle(inputEvent(a, false)); err != nil {
		t.Fatal(err)
	}
	if _, err := k.Handle(inputEvent(a, true)); !errors.Is(err, failure) {
		t.Fatalf("A release error = %v, want %v", err, failure)
	}
	if _, err := k.Handle(inputEvent(y, false)); err != nil {
		t.Fatal(err)
	}
	ctrlCode := keyboard.Code{Key: key(keys.LeftCtrl)}
	want := []keyboard.Event{
		{Code: keyboard.Code{Key: x}, Kind: keyboard.Release},
		{Code: ctrlCode, Kind: keyboard.Release},
		{Code: keyboard.Code{Key: y}, Kind: keyboard.Press},
	}
	if !slices.Equal(out.events[3:], want) || k.IsOutputHeld(ctrlCode) {
		t.Fatalf("events after failure = %v, want %v and no remaining Ctrl hold", out.events[3:], want)
	}
}

func TestFailedChordAcquisitionConsumesOriginalInput(t *testing.T) {
	failure := errors.New("send failed")
	cfg := parseConfig(t, `[global.remaps]
a = "C-x"`)
	a, y := key(keys.A), key(keys.Y)
	for _, kind := range []keyboard.EventKind{keyboard.Press, keyboard.Tap} {
		out := &rollbackOutput{failures: map[int]error{2: failure, 3: failure}}
		k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)
		event := inputEvent(a, false)
		event.Kind = kind
		if handled, err := k.Handle(event); handled != keyboard.Consume || !errors.Is(err, failure) {
			t.Fatalf("A event kind %v = (%t, %v), want Consume with %v", kind, handled, err, failure)
		}
		if handled, err := k.Handle(inputEvent(y, false)); handled != keyboard.PassThrough || err != nil {
			t.Fatalf("Y press = (%t, %v), want PassThrough and nil", handled, err)
		}
		if kind == keyboard.Press {
			if handled, err := k.Handle(inputEvent(a, true)); handled != keyboard.Consume || err != nil {
				t.Fatalf("A release = (%t, %v), want Consume and nil", handled, err)
			}
		}
	}
}

func TestFailedSendKeysModifierReleaseBlocksInputUntilCleanup(t *testing.T) {
	failure := errors.New("Ctrl release failed")
	out := &rollbackOutput{failures: map[int]error{2: failure, 3: failure, 4: failure}}
	cfg := parseConfig(t, `[global.remaps]
a = "@emit"
[global.actions]
emit = { send-keys = "ctrl" }`)
	k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)
	a, y, z := key(keys.A), key(keys.Y), key(keys.Z)
	for _, code := range []keys.Key{a, y} {
		if handled, err := k.Handle(inputEvent(code, false)); handled != keyboard.Consume || !errors.Is(err, failure) {
			t.Fatalf("key %v = (%t, %v), want Consume with %v", code, handled, err, failure)
		}
	}
	if handled, err := k.Handle(inputEvent(z, false)); handled != keyboard.PassThrough || err != nil {
		t.Fatalf("Z press = (%t, %v), want PassThrough and nil", handled, err)
	}
	repeat := inputEvent(y, false)
	repeat.Kind = keyboard.Repeat
	for _, event := range []keyboard.InputEvent{repeat, inputEvent(y, true), inputEvent(a, true)} {
		if handled, err := k.Handle(event); handled != keyboard.Consume || err != nil {
			t.Fatalf("event %v = (%t, %v), want Consume and nil", event, handled, err)
		}
	}
	ctrlCode := keyboard.Code{Key: key(keys.LeftCtrl)}
	if k.IsOutputHeld(ctrlCode) || len(out.events) != 5 || out.events[4] != (keyboard.Event{Code: ctrlCode, Kind: keyboard.Release}) {
		t.Fatalf("events = %v, want four Ctrl-up attempts and no remaining Ctrl hold", out.events)
	}
}

func TestPhysicalModifierPassesThroughUntilChordSuppressesIt(t *testing.T) {
	cfg := parseConfig(t, `[global.remaps]
C-1 = "b"
S-h = "bspc"`)
	for _, tc := range []struct {
		name                      string
		modifier, trigger, output uint16
	}{
		{"Ctrl", keys.LeftCtrl, keys.Digit1, keys.B},
		{"left Shift", keys.LeftShift, keys.H, keys.Backspace},
		{"right Shift", keys.RightShift, keys.H, keys.Backspace},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out := new(recordingOutput)
			k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)
			modifier, trigger := key(tc.modifier), key(tc.trigger)
			event := inputEvent(modifier, false)
			event.ImmediateModifier = true
			if handled, err := k.Handle(event); handled != keyboard.PassThrough || err != nil || len(out.events) != 0 {
				t.Fatalf("modifier down = (%t, %v), output = %v, want native modifier down", handled, err, out.events)
			}
			for _, event := range []keyboard.InputEvent{inputEvent(trigger, false), inputEvent(trigger, true)} {
				if handled, err := k.Handle(event); handled != keyboard.Consume || err != nil {
					t.Fatalf("Handle(%v) = (%t, %v), want Consume and nil", event, handled, err)
				}
			}
			output := keyboard.Code{Key: key(tc.output)}
			want := []keyboard.Event{
				{Code: keyboard.Code{Key: modifier}, Kind: keyboard.Release},
				{Code: output, Kind: keyboard.Press},
				{Code: output, Kind: keyboard.Release},
				{Code: keyboard.Code{Key: modifier}, Kind: keyboard.Press},
			}
			if !slices.Equal(out.events, want) {
				t.Fatalf("events = %v, want %v", out.events, want)
			}
			if handled, err := k.Handle(inputEvent(modifier, true)); handled != keyboard.PassThrough || err != nil {
				t.Fatalf("modifier release = (%t, %v), want PassThrough and nil", handled, err)
			}
		})
	}
}

func TestSuppressedPhysicalModifierAfterReloadIsFlushed(t *testing.T) {
	out := new(recordingOutput)
	cfg := parseConfig(t, `[global.remaps]
caps = "ctrl"
C-1 = "b"`)
	k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)
	ctrl, caps, one, x := key(keys.LeftCtrl), key(keys.CapsLock), key(keys.Digit1), key(keys.X)
	for _, event := range []keyboard.InputEvent{inputEvent(caps, false), inputEvent(one, false), inputEvent(caps, true)} {
		if _, err := k.Handle(event); err != nil {
			t.Fatal(err)
		}
	}
	k.ReplaceConfig(parseConfig(t, ""))
	for _, event := range []keyboard.InputEvent{inputEvent(ctrl, false), inputEvent(one, true)} {
		if handled, err := k.Handle(event); handled != keyboard.Consume || err != nil {
			t.Fatalf("Handle(%v) = (%t, %v), want Consume and nil", event, handled, err)
		}
	}
	if handled, err := k.Handle(inputEvent(x, false)); handled != keyboard.PassThrough || err != nil {
		t.Fatalf("X down = (%t, %v), want PassThrough and nil", handled, err)
	}
	want := []keyboard.Event{
		{Code: keyboard.Code{Key: key(keys.B)}, Kind: keyboard.Press},
		{Code: keyboard.Code{Key: key(keys.B)}, Kind: keyboard.Release},
		{Code: keyboard.Code{Key: ctrl}, Kind: keyboard.Press},
	}
	if !slices.Equal(out.events, want) {
		t.Fatalf("events = %v, want %v", out.events, want)
	}
}

func TestPhysicalModifierRestoresAfterLastSuppression(t *testing.T) {
	out := new(recordingOutput)
	cfg := parseConfig(t, `[global.remaps]
C-1 = "b"
C-2 = "c"`)
	k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)
	ctrl, one, two := key(keys.LeftCtrl), key(keys.Digit1), key(keys.Digit2)
	handle := func(event keyboard.InputEvent) {
		t.Helper()
		if _, err := k.Handle(event); err != nil {
			t.Fatal(err)
		}
	}
	event := inputEvent(ctrl, false)
	event.ImmediateModifier = true
	handle(event)
	handle(inputEvent(one, false))
	handle(inputEvent(two, false))
	handle(inputEvent(one, true))
	if len(out.events) != 4 {
		t.Fatalf("events while 2 still suppresses Ctrl = %v, want no Ctrl restoration", out.events)
	}
	handle(inputEvent(two, true))
	tap := inputEvent(one, false)
	tap.Kind = keyboard.Tap
	handle(tap)
	ctrlCode, bCode, cCode := keyboard.Code{Key: ctrl}, keyboard.Code{Key: key(keys.B)}, keyboard.Code{Key: key(keys.C)}
	want := []keyboard.Event{
		{Code: ctrlCode, Kind: keyboard.Release},
		{Code: bCode, Kind: keyboard.Press},
		{Code: cCode, Kind: keyboard.Press},
		{Code: bCode, Kind: keyboard.Release},
		{Code: cCode, Kind: keyboard.Release},
		{Code: ctrlCode, Kind: keyboard.Press},
		{Code: ctrlCode, Kind: keyboard.Release},
		{Code: bCode, Kind: keyboard.Press},
		{Code: bCode, Kind: keyboard.Release},
		{Code: ctrlCode, Kind: keyboard.Press},
	}
	if !slices.Equal(out.events, want) {
		t.Fatalf("events = %v, want %v", out.events, want)
	}
}

func TestModifierReleaseRetryRestoresPhysicalControl(t *testing.T) {
	failure := errors.New("B release failed")
	cfg := parseConfig(t, `[global.remaps]
C-1 = "M-b"
z = "@idle"

[global.actions]
idle = "noop"`)
	for _, pointer := range []bool{false, true} {
		out := &rollbackOutput{failures: map[int]error{4: failure}}
		k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)
		ctrl, one := key(keys.LeftCtrl), key(keys.Digit1)
		down := inputEvent(ctrl, false)
		down.ImmediateModifier = true
		if _, err := k.Handle(down); err != nil {
			t.Fatal(err)
		}
		if _, err := k.Handle(inputEvent(one, false)); err != nil {
			t.Fatal(err)
		}
		if _, err := k.Handle(inputEvent(one, true)); !errors.Is(err, failure) {
			t.Fatalf("release = %v, want %v", err, failure)
		}
		if pointer {
			if attempted, err := k.PreparePointerInput(); !attempted || err != nil {
				t.Fatalf("pointer cleanup = (%t, %v), want successful cleanup", attempted, err)
			}
			if attempted, err := k.PreparePointerInput(); attempted || err != nil {
				t.Fatalf("next pointer cleanup = (%t, %v), want no cleanup", attempted, err)
			}
		} else if _, err := k.Handle(inputEvent(key(keys.Z), false)); err != nil {
			t.Fatal(err)
		}
		want := []keyboard.Event{
			{Code: keyboard.Code{Key: key(keys.B)}, Kind: keyboard.Release},
			{Code: keyboard.Code{Key: key(keys.LeftAlt)}, Kind: keyboard.Release},
			{Code: keyboard.Code{Key: ctrl}, Kind: keyboard.Press},
		}
		if !slices.Equal(out.events[4:], want) {
			t.Fatalf("pointer=%t: events after failure = %v, want %v", pointer, out.events[4:], want)
		}
	}
}

func TestTapRetriesFailedReleaseForSameTrigger(t *testing.T) {
	failure := errors.New("X release failed")
	out := &rollbackOutput{failures: map[int]error{3: failure}}
	cfg := parseConfig(t, `[global.remaps]
a = "C-x"`)
	k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Forward)
	a := key(keys.A)
	if _, err := k.Handle(inputEvent(a, false)); err != nil {
		t.Fatal(err)
	}
	if _, err := k.Handle(inputEvent(a, true)); !errors.Is(err, failure) {
		t.Fatalf("release = %v, want %v", err, failure)
	}
	tap := inputEvent(a, false)
	tap.Kind = keyboard.Tap
	if _, err := k.Handle(tap); err != nil {
		t.Fatal(err)
	}
	ctrl, x := keyboard.Code{Key: key(keys.LeftCtrl)}, keyboard.Code{Key: key(keys.X)}
	want := []keyboard.Event{
		{Code: x, Kind: keyboard.Release},
		{Code: ctrl, Kind: keyboard.Release},
		{Code: ctrl, Kind: keyboard.Press},
		{Code: x, Kind: keyboard.Press},
		{Code: x, Kind: keyboard.Release},
		{Code: ctrl, Kind: keyboard.Release},
	}
	if !slices.Equal(out.events[3:], want) {
		t.Fatalf("events after failure = %v, want %v", out.events[3:], want)
	}
}

func TestPointerRetriesFailedModifierRestoration(t *testing.T) {
	failure := errors.New("send failed")
	cfg := parseConfig(t, `[global.remaps]
C-1 = "M-b"`)
	for _, tc := range []struct {
		name       string
		failedCall map[int]error
		release    bool
	}{
		{"after a successful release", map[int]error{6: failure}, false},
		{"after retrying a release", map[int]error{4: failure, 7: failure}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out := &rollbackOutput{failures: tc.failedCall}
			k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)
			ctrl, one := key(keys.LeftCtrl), key(keys.Digit1)
			down := inputEvent(ctrl, false)
			down.ImmediateModifier = true
			for _, event := range []keyboard.InputEvent{down, inputEvent(one, false)} {
				if _, err := k.Handle(event); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := k.Handle(inputEvent(one, true)); !errors.Is(err, failure) {
				t.Fatalf("release = %v, want %v", err, failure)
			}
			if tc.release {
				if attempted, err := k.PreparePointerInput(); !attempted || !errors.Is(err, failure) {
					t.Fatalf("first pointer cleanup = (%t, %v), want failed restoration", attempted, err)
				}
			}
			if attempted, err := k.PreparePointerInput(); !attempted || err != nil {
				t.Fatalf("pointer restore retry = (%t, %v), want successful restoration", attempted, err)
			}
			if want := (keyboard.Event{Code: keyboard.Code{Key: ctrl}, Kind: keyboard.Press}); out.events[len(out.events)-1] != want {
				t.Fatalf("events = %v, want final Ctrl down", out.events)
			}
			if attempted, err := k.PreparePointerInput(); attempted || err != nil {
				t.Fatalf("next pointer cleanup = (%t, %v), want no cleanup", attempted, err)
			}
		})
	}
}
