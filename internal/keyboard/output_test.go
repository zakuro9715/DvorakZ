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
			_, err := k.Handle(trigger)
			if !errors.Is(err, cleanupErr) || (tc.kind == keyboard.Press && !errors.Is(err, sendErr)) {
				t.Fatalf("Handle error = %v, want cleanup failure and any press failure", err)
			}
			if k.IsPressed(trigger.Code) || !k.IsOutputHeld(ctrl) {
				t.Fatal("failed operation must leave only the pending output held")
			}

			if tc.sync {
				err = k.SyncPressed(nil)
			} else {
				handled, releaseErr := k.Handle(inputEvent(trigger.Key, true))
				if handled != keyboard.PassThrough {
					t.Fatal("release of a failed press must pass through")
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
	stale := next
	stale.Kind = keyboard.Repeat
	if handled, err := k.Handle(stale); handled != keyboard.Consume || err != nil {
		t.Fatalf("stale repeat = (%t, %v), want Consume and nil", handled, err)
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
		{Code: bCode},
		{Code: bCode, Kind: keyboard.Release},
		{Code: ctrlCode, Kind: keyboard.Release},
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

	if handled, err := k.Handle(one); handled != keyboard.PassThrough || !errors.Is(err, failure) {
		t.Fatalf("tap = (%t, %v), want passthrough with %v", handled, err, failure)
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
	out := &rollbackOutput{failures: map[int]error{2: failure}}
	k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)
	if _, err := k.Handle(inputEvent(ctrl, false)); err != nil {
		t.Fatal(err)
	}
	if handled, err := k.Handle(inputEvent(ctrl, true)); handled != keyboard.Consume || !errors.Is(err, failure) {
		t.Fatalf("Handle(ctrl up) = (%t, %v), want Consume with %v", handled, err, failure)
	}
	if !k.IsOutputHeld(ctrlCode) {
		t.Fatal("ctrl must remain held until pending release retry succeeds")
	}
	if handled, err := k.Handle(inputEvent(ctrl, true)); handled != keyboard.PassThrough || err != nil {
		t.Fatalf("Handle(ctrl up) retry = (%t, %v), want PassThrough and nil", handled, err)
	}
	if k.IsOutputHeld(ctrlCode) {
		t.Fatal("ctrl remained held after retry")
	}
	want := []keyboard.Event{
		{Code: ctrlCode, Kind: keyboard.Press},
		{Code: ctrlCode, Kind: keyboard.Release},
		{Code: ctrlCode, Kind: keyboard.Release},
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
	if handled, err := k.Handle(inputEvent(ctrl, false)); handled != keyboard.Consume || err != nil {
		t.Fatalf("Handle(ctrl down) = (%t, %v), want Consume and nil", handled, err)
	}
	if handled, err := k.Handle(inputEvent(ctrl, true)); handled != keyboard.Consume || err != nil {
		t.Fatalf("Handle(ctrl up) = (%t, %v), want Consume and nil", handled, err)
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
