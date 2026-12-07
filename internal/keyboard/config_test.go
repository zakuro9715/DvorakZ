package keyboard_test

import (
	"errors"
	"slices"
	"sync"
	"testing"

	"github.com/zakuro9715/DvorakZ/internal/config"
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
	cfg.Global.Actions["emit"].Keys[0] = c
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

func TestProgrammaticRemapDestinationMatchesNextStage(t *testing.T) {
	cfg := parseConfig(t, `[meta]
default = "base"
[global.remaps]
a = "b"
[base.remaps]
C-b = "c"`)
	destination, err := keys.ParseChord("C-b")
	if err != nil {
		t.Fatal(err)
	}
	a, c := key(keys.A), key(keys.C)
	cfg.Global.Remaps[keys.Chord{Key: a}] = config.Binding{Kind: config.RemapKey, Destination: destination}

	out := new(recordingOutput)
	k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)
	for _, up := range []bool{false, true} {
		if handled, err := k.Handle(inputEvent(a, up)); err != nil || !handled {
			t.Fatalf("Handle(A, up=%t) = %v, %v", up, handled, err)
		}
	}
	want := []keyboard.Event{
		{Code: keyboard.Code{Key: c}, Kind: keyboard.Press},
		{Code: keyboard.Code{Key: c}, Kind: keyboard.Release},
	}
	if !slices.Equal(out.events, want) {
		t.Errorf("events = %v, want %v", out.events, want)
	}
}

func TestActionBindingDisposition(t *testing.T) {
	t.Parallel()

	a, b, c := key(keys.A), key(keys.B), key(keys.C)
	tests := []struct {
		name    string
		actions config.Actions
		want    keyboard.Disposition
	}{
		{
			name: "missing action lets the original key through",
			want: keyboard.PassThrough,
		},
		{
			name:    "noop consumes the original key",
			actions: config.Actions{"stop": {Kind: config.NoopAction}},
			want:    keyboard.Consume,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			cfg := config.Config{
				DefaultLayer: "base",
				Global: config.Layer{
					Remaps:  config.Bindings{{Key: a}: {Kind: config.RemapKey, Destination: keys.Chord{Key: b}}},
					Actions: test.actions,
				},
				Layers: map[string]config.Layer{
					"base": {
						Definition: config.Bindings{{Key: b}: {Kind: config.ActionReference, ActionName: "stop"}},
						Remaps:     config.Bindings{{Key: b}: {Kind: config.RemapKey, Destination: keys.Chord{Key: c}}},
					},
				},
			}
			out := new(recordingOutput)
			k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)

			// The action reference stops resolution after A maps to B, so neither B nor C is emitted.
			for _, up := range []bool{false, true} {
				if got, err := k.Handle(inputEvent(a, up)); got != test.want || err != nil {
					t.Fatalf("Handle(A, up=%t) = (%t, %v), want (%t, nil)", up, got, err, test.want)
				}
			}
			if len(out.events) != 0 {
				t.Errorf("events = %v, want none", out.events)
			}
		})
	}
}

func TestUnnamedInputForwardsNativeCode(t *testing.T) {
	t.Parallel()

	cfg := parseConfig(t, "[global.remaps]\na = 'b'\n")
	out := new(recordingOutput)
	k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Forward)
	code := keyboard.Code{Native: 1} // Opaque backend code for an unnamed key.

	// Forward mode emits the original native code when the input has no configurable key name.
	event := keyboard.InputEvent{Code: code, Kind: keyboard.Tap}
	if got, err := k.Handle(event); got != keyboard.Consume || err != nil {
		t.Fatalf("Handle(unnamed tap) = (%t, %v), want Consume", got, err)
	}
	want := []keyboard.Event{{Code: code, Kind: keyboard.Press}, {Code: code, Kind: keyboard.Release}}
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
	cfg := parseConfig(t, `[src]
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

func TestLayerSwitchReload(t *testing.T) {
	initial := `
[meta]
default = "base"
[src]
def = ["a"]
[base]
def = ["b"]
[other]
def = ["c"]
[global.actions]
to-other = { layer-switch = "other" }
[global.remaps]
1 = "@to-other"
`
	tests := []struct {
		name   string
		reload string
	}{
		{
			name: "preserves active layer when still present",
			reload: `
[meta]
default = "base"
[src]
def = ["a"]
[base]
def = ["b"]
[other]
def = ["d"]
`,
		},
		{
			name: "falls back to new default when active layer is removed",
			reload: `
[src]
def = ["a"]
[fresh]
def = ["d"]
`,
		},
		{
			name: "falls back to global bindings when all layers are removed",
			reload: `
[global.remaps]
a = "d"
`,
		},
	}
	a, one, d := key(keys.A), key(keys.Digit1), key(keys.D)
	want := []keyboard.Event{{Code: keyboard.Code{Key: d}}, {Code: keyboard.Code{Key: d}, Kind: keyboard.Release}}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			out := new(recordingOutput)
			k := keyboard.NewSimulatedKeyboard(parseConfig(t, initial), out, keyboard.Intercept)

			// Switch to "other", then reload the configuration and verify the active layer resolution.
			for _, up := range []bool{false, true} {
				if handled, err := k.Handle(inputEvent(one, up)); handled != keyboard.Consume || err != nil { // 1
					t.Fatalf("switch handle = (%t, %v)", handled, err)
				}
			}
			k.ReplaceConfig(parseConfig(t, test.reload))
			for _, up := range []bool{false, true} {
				if handled, err := k.Handle(inputEvent(a, up)); handled != keyboard.Consume || err != nil { // A
					t.Fatalf("a handle = (%t, %v)", handled, err)
				}
			}
			if !slices.Equal(out.events, want) {
				t.Errorf("events = %v, want %v", out.events, want)
			}
		})
	}
}

func TestLayerSwitchMissingLayerPassesThrough(t *testing.T) {
	a, one := key(keys.A), key(keys.Digit1)
	for _, target := range []string{"", "missing"} {
		cfg := config.Config{
			DefaultLayer: "base",
			Global: config.Layer{
				Remaps:  config.Bindings{{Key: one}: {Kind: config.ActionReference, ActionName: "sw"}},
				Actions: config.Actions{"sw": {Kind: config.LayerSwitchAction, Layer: target}},
			},
			Layers: map[string]config.Layer{
				"base": {Definition: config.Bindings{{Key: a}: {Kind: config.RemapKey, Destination: keys.Chord{Key: key(keys.B)}}}},
			},
		}
		out := new(recordingOutput)
		k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)
		// Invalid programmatic layer-switch targets pass through without changing the active layer.
		for _, up := range []bool{false, true} {
			if handled, err := k.Handle(inputEvent(one, up)); handled != keyboard.PassThrough || err != nil { // 1
				t.Fatalf("target=%q handle = (%t, %v), want passthrough", target, handled, err)
			}
		}
	}
}

func TestReloadAppliesChangedDefaultLayer(t *testing.T) {
	out := new(recordingOutput)
	k := keyboard.NewSimulatedKeyboard(parseConfig(t, `
[meta]
default = "base"
[src]
def = ["a"]
[base]
def = ["b"]
[other]
def = ["c"]
[temp]
def = ["d"]
[global.actions]
to-temp = { layer-switch = "temp" }
[global.remaps]
1 = "@to-temp"
`), out, keyboard.Intercept)

	a, b, c, one := key(keys.A), key(keys.B), key(keys.C), key(keys.Digit1)
	pressA := func() {
		t.Helper()
		for _, up := range []bool{false, true} {
			if handled, err := k.Handle(inputEvent(a, up)); handled != keyboard.Consume || err != nil { // A
				t.Fatalf("a handle = (%t, %v)", handled, err)
			}
		}
	}

	// Using the inherited default must not pin activeLayer across a default change.
	pressA()
	k.ReplaceConfig(parseConfig(t, `
[meta]
default = "other"
[src]
def = ["a"]
[base]
def = ["b"]
[other]
def = ["c"]
[temp]
def = ["d"]
[global.actions]
to-temp = { layer-switch = "temp" }
[global.remaps]
1 = "@to-temp"
`))
	pressA()

	// Explicitly switch to "temp", then reload without "temp" to fall back to "base" without pinning it.
	for _, up := range []bool{false, true} {
		if handled, err := k.Handle(inputEvent(one, up)); handled != keyboard.Consume || err != nil { // 1
			t.Fatalf("switch handle = (%t, %v)", handled, err)
		}
	}
	k.ReplaceConfig(parseConfig(t, `
[meta]
default = "base"
[src]
def = ["a"]
[base]
def = ["b"]
[other]
def = ["c"]
`))
	pressA()

	// Changing default after fallback must still take effect because activeLayer was cleared.
	k.ReplaceConfig(parseConfig(t, `
[meta]
default = "other"
[src]
def = ["a"]
[base]
def = ["b"]
[other]
def = ["c"]
`))
	pressA()

	want := []keyboard.Event{
		{Code: keyboard.Code{Key: b}},
		{Code: keyboard.Code{Key: b}, Kind: keyboard.Release},
		{Code: keyboard.Code{Key: c}},
		{Code: keyboard.Code{Key: c}, Kind: keyboard.Release},
		{Code: keyboard.Code{Key: b}},
		{Code: keyboard.Code{Key: b}, Kind: keyboard.Release},
		{Code: keyboard.Code{Key: c}},
		{Code: keyboard.Code{Key: c}, Kind: keyboard.Release},
	}
	if !slices.Equal(out.events, want) {
		t.Errorf("events = %v, want %v", out.events, want)
	}
}

func TestReloadInvalidatesRemovedLayerImmediately(t *testing.T) {
	initial := `
[meta]
default = "base"
[src]
def = ["a"]
[base]
def = ["b"]
[other]
def = ["c"]
[global.actions]
to-other = { layer-switch = "other" }
[global.remaps]
1 = "@to-other"
`
	out := new(recordingOutput)
	k := keyboard.NewSimulatedKeyboard(parseConfig(t, initial), out, keyboard.Intercept)

	a, b, one := key(keys.A), key(keys.B), key(keys.Digit1)
	// Select "other", remove it via reload, then restore it before any key press.
	for _, up := range []bool{false, true} {
		if handled, err := k.Handle(inputEvent(one, up)); handled != keyboard.Consume || err != nil { // 1
			t.Fatalf("switch handle = (%t, %v)", handled, err)
		}
	}
	k.ReplaceConfig(parseConfig(t, `
[src]
def = ["a"]
[base]
def = ["b"]
`))
	k.ReplaceConfig(parseConfig(t, initial))

	for _, up := range []bool{false, true} {
		if handled, err := k.Handle(inputEvent(a, up)); handled != keyboard.Consume || err != nil { // A
			t.Fatalf("a handle = (%t, %v)", handled, err)
		}
	}
	want := []keyboard.Event{
		{Code: keyboard.Code{Key: b}},
		{Code: keyboard.Code{Key: b}, Kind: keyboard.Release},
	}
	if !slices.Equal(out.events, want) {
		t.Errorf("events = %v, want %v", out.events, want)
	}
}

func TestLayerSwitchConcurrentReload(t *testing.T) {
	configs := []config.Config{
		parseConfig(t, `
[meta]
default = "base"
[src]
def = ["a"]
[base]
def = ["b"]
[other]
def = ["c"]
[global.actions]
to-other = { layer-switch = "other" }
[global.remaps]
1 = "@to-other"
`),
		parseConfig(t, `
[src]
def = ["a"]
[base]
def = ["b"]
`),
		parseConfig(t, `
[meta]
default = "base"
[src]
def = ["a"]
[base]
def = ["b"]
[other]
def = ["c"]
`),
	}

	out := new(recordingOutput)
	k := keyboard.NewSimulatedKeyboard(configs[0], out, keyboard.Intercept)

	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() {
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			default:
				k.ReplaceConfig(configs[i%len(configs)])
			}
		}
	})

	a, one := key(keys.A), key(keys.Digit1)
	// Concurrently reload configs while pressing, releasing, and tapping switch and remapped keys.
	for range 200 {
		for _, event := range []keyboard.InputEvent{
			inputEvent(one, false), // 1 down
			inputEvent(one, true),  // 1 up
			{Code: keyboard.Code{Key: one}, Key: one, Kind: keyboard.Tap},
			inputEvent(a, false), // A down
			inputEvent(a, true),  // A up
		} {
			if _, err := k.Handle(event); err != nil {
				close(stop)
				wg.Wait()
				t.Fatalf("Handle(%v) error = %v", event, err)
			}
		}
	}
	close(stop)
	wg.Wait()
}

func TestMultiActionReload(t *testing.T) {
	cfg := parseConfig(t, `[global.remaps]
a = "@combo"
[global.actions]
combo = [ { send-keys = "b" }, { send-keys = "c" } ]`)
	out := new(recordingOutput)
	k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)
	a, b, c, d := key(keys.A), key(keys.B), key(keys.C), key(keys.D)

	// Mutating nested multi-action slices must not affect the active snapshot until ReplaceConfig is called.
	cfg.Global.Actions["combo"].Actions[0].Keys[0] = d
	for _, up := range []bool{false, true} {
		if handled, err := k.Handle(inputEvent(a, up)); handled != keyboard.Consume || err != nil { // A
			t.Fatalf("handle before reload = (%t, %v)", handled, err)
		}
	}
	k.ReplaceConfig(cfg)
	for _, up := range []bool{false, true} {
		if handled, err := k.Handle(inputEvent(a, up)); handled != keyboard.Consume || err != nil { // A
			t.Fatalf("handle after reload = (%t, %v)", handled, err)
		}
	}
	want := []keyboard.Event{
		{Code: keyboard.Code{Key: b}},
		{Code: keyboard.Code{Key: b}, Kind: keyboard.Release},
		{Code: keyboard.Code{Key: c}},
		{Code: keyboard.Code{Key: c}, Kind: keyboard.Release},
		{Code: keyboard.Code{Key: d}},
		{Code: keyboard.Code{Key: d}, Kind: keyboard.Release},
		{Code: keyboard.Code{Key: c}},
		{Code: keyboard.Code{Key: c}, Kind: keyboard.Release},
	}
	if !slices.Equal(out.events, want) {
		t.Errorf("events = %v, want %v", out.events, want)
	}
}

func TestMultiActionUnsupportedDestinationDoesNotSwitchLayer(t *testing.T) {
	cfg := parseConfig(t, `
[meta]
default = "base"
[src]
def = ["a"]
[base]
def = ["b"]
[other]
def = ["c"]
[global.actions]
switch-and-emit = [ { layer-switch = "other" }, { send-keys = "d" } ]
[global.remaps]
1 = "@switch-and-emit"
`)
	out := &restrictedOutput{unavailable: key(keys.D)}
	k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)
	a, b, one := key(keys.A), key(keys.B), key(keys.Digit1)

	// When a later send-keys step cannot be resolved, the whole multi-action passes through without switching layers.
	for _, up := range []bool{false, true} {
		if handled, err := k.Handle(inputEvent(one, up)); handled != keyboard.PassThrough || err != nil { // 1
			t.Fatalf("handle 1 = (%t, %v), want passthrough", handled, err)
		}
	}
	for _, up := range []bool{false, true} {
		if handled, err := k.Handle(inputEvent(a, up)); handled != keyboard.Consume || err != nil { // A
			t.Fatalf("handle a = (%t, %v)", handled, err)
		}
	}
	want := []keyboard.Event{{Code: keyboard.Code{Key: b}}, {Code: keyboard.Code{Key: b}, Kind: keyboard.Release}}
	if !slices.Equal(out.events, want) {
		t.Errorf("events = %v, want %v", out.events, want)
	}
}

func TestProgrammaticInvalidMultiActionPassesThrough(t *testing.T) {
	a, b, one := key(keys.A), key(keys.B), key(keys.Digit1)
	tests := []struct {
		name   string
		action config.Action
	}{
		{
			name:   "empty multi action",
			action: config.Action{Kind: config.MultiAction},
		},
		{
			name: "unknown sub-action kind",
			action: config.Action{
				Kind:    config.MultiAction,
				Actions: []config.Action{{Kind: config.SendKeysAction, Keys: []keys.Key{b}}, {}},
			},
		},
		{
			name: "missing layer in later step",
			action: config.Action{
				Kind: config.MultiAction,
				Actions: []config.Action{
					{Kind: config.SendKeysAction, Keys: []keys.Key{b}},
					{Kind: config.LayerSwitchAction, Layer: "missing"},
				},
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			cfg := config.Config{
				DefaultLayer: "base",
				Global: config.Layer{
					Remaps:  config.Bindings{{Key: one}: {Kind: config.ActionReference, ActionName: "bad"}},
					Actions: config.Actions{"bad": test.action},
				},
				Layers: map[string]config.Layer{
					"base": {Definition: config.Bindings{{Key: a}: {Kind: config.RemapKey, Destination: keys.Chord{Key: b}}}},
				},
			}
			out := new(recordingOutput)
			k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)
			// Invalid programmatic multi-actions pass through without emitting earlier steps.
			for _, up := range []bool{false, true} {
				if handled, err := k.Handle(inputEvent(one, up)); handled != keyboard.PassThrough || err != nil { // 1
					t.Fatalf("Handle(1) = (%t, %v), want passthrough", handled, err)
				}
			}
			if len(out.events) != 0 {
				t.Errorf("events = %v, want none", out.events)
			}
		})
	}
}

type reloadOnResolveOutput struct {
	recordingOutput
	reload func()
}

func (out *reloadOnResolveOutput) Resolve(key keys.Key) (keyboard.Code, bool) {
	if out.reload != nil {
		reload := out.reload
		out.reload = nil
		reload()
	}
	return out.recordingOutput.Resolve(key)
}

func TestMultiActionAbortsLayerSwitch(t *testing.T) {
	cfg := parseConfig(t, `
[meta]
default = "base"
[src]
def = ["a"]
[base]
def = ["b"]
[other]
def = ["c"]
[global.actions]
switch-and-emit = [{ layer-switch = "other" }, { send-keys = "d" }]
[global.remaps]
1 = "@switch-and-emit"
`)
	a, b, one := key(keys.A), key(keys.B), key(keys.Digit1)
	failure := errors.New("send failed")
	for _, test := range []struct {
		name string
		err  error
	}{
		{name: "send fails", err: failure},
		{name: "reload removes target"},
	} {
		t.Run(test.name, func(t *testing.T) {
			out := new(reloadOnResolveOutput)
			k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)
			wantSends := 0
			if test.err != nil {
				out.err, out.failAt = test.err, 1
				wantSends = 1
			} else {
				out.reload = func() {
					k.ReplaceConfig(config.Config{DefaultLayer: "base", Layers: map[string]config.Layer{"base": cfg.Layers["base"]}})
				}
			}

			// A failed or stale action passes through and leaves the base mapping active.
			if got, err := k.Handle(inputEvent(one, false)); got != keyboard.PassThrough || !errors.Is(err, test.err) {
				t.Fatalf("Handle(1 down) = (%t, %v), want passthrough with %v", got, err, test.err)
			}
			if got, err := k.Handle(inputEvent(one, true)); got != keyboard.PassThrough || err != nil {
				t.Fatalf("Handle(1 up) = (%t, %v), want passthrough", got, err)
			}
			if len(out.events) != wantSends {
				t.Fatalf("output events = %v, want %d send attempts", out.events, wantSends)
			}
			if got, err := k.Handle(inputEvent(a, false)); got != keyboard.Consume || err != nil {
				t.Fatalf("Handle(A down) = (%t, %v), want consume", got, err)
			}
			if want := (keyboard.Event{Code: keyboard.Code{Key: b}}); out.events[wantSends] != want {
				t.Errorf("last event = %v, want %v", out.events[wantSends], want)
			}
		})
	}
}

func TestKeysActionReloadWhileHeld(t *testing.T) {
	cfg := parseConfig(t, `
[global.actions]
combo = "a b"

[global.remaps]
1 = "@combo"
`)
	out := new(recordingOutput)
	k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)
	one, a, b, c := key(keys.Digit1), key(keys.A), key(keys.B), key(keys.C)

	// Mutating cfg before ReplaceConfig must not affect the installed snapshot, and held presses keep their old keys.
	cfg.Global.Actions["combo"].Keys[1] = c
	if handled, err := k.Handle(inputEvent(one, false)); handled != keyboard.Consume || err != nil {
		t.Fatalf("press before reload = (%t, %v)", handled, err)
	}
	k.ReplaceConfig(cfg)
	if handled, err := k.Handle(inputEvent(one, true)); handled != keyboard.Consume || err != nil {
		t.Fatalf("release after reload = (%t, %v)", handled, err)
	}
	for _, up := range []bool{false, true} {
		if handled, err := k.Handle(inputEvent(one, up)); handled != keyboard.Consume || err != nil {
			t.Fatalf("next press after reload = (%t, %v)", handled, err)
		}
	}
	aCode, bCode, cCode := keyboard.Code{Key: a}, keyboard.Code{Key: b}, keyboard.Code{Key: c}
	want := []keyboard.Event{
		{Code: aCode},
		{Code: bCode},
		{Code: bCode, Kind: keyboard.Release},
		{Code: aCode, Kind: keyboard.Release},
		{Code: aCode},
		{Code: cCode},
		{Code: cCode, Kind: keyboard.Release},
		{Code: aCode, Kind: keyboard.Release},
	}
	if !slices.Equal(out.events, want) {
		t.Errorf("events = %v, want %v", out.events, want)
	}
}

func TestKeysActionUnsupportedAndEmptyPassThrough(t *testing.T) {
	cfg := parseConfig(t, `
[global.actions]
single-bad = "d"
multi-bad = "c d"
combo-bad = ["c", "d"]

[global.remaps]
1 = "@single-bad"
2 = "@multi-bad"
3 = "@combo-bad"
`)
	out := &restrictedOutput{unavailable: key(keys.D)}
	k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)

	for _, sc := range []uint16{keys.Digit1, keys.Digit2, keys.Digit3} {
		for _, up := range []bool{false, true} {
			ev := inputEvent(key(sc), up)
			if handled, err := k.Handle(ev); handled != keyboard.PassThrough || err != nil {
				t.Fatalf("Handle(%v) = (%t, %v), want passthrough", ev, handled, err)
			}
		}
	}
	if len(out.events) != 0 {
		t.Errorf("unsupported keys action emitted output: %v", out.events)
	}

	// Programmatic empty KeysAction (standalone and inside MultiAction) also passes through.
	emptyCfg := config.Config{
		Global: config.Layer{
			Remaps: config.Bindings{
				{Key: key(keys.Digit1)}: {Kind: config.ActionReference, ActionName: "empty"},
				{Key: key(keys.Digit2)}: {Kind: config.ActionReference, ActionName: "empty-multi"},
			},
			Actions: config.Actions{
				"empty": {Kind: config.KeysAction},
				"empty-multi": {
					Kind:    config.MultiAction,
					Actions: []config.Action{{Kind: config.KeysAction}},
				},
			},
		},
	}
	k.ReplaceConfig(emptyCfg)
	for _, sc := range []uint16{keys.Digit1, keys.Digit2} {
		for _, up := range []bool{false, true} {
			ev := inputEvent(key(sc), up)
			if handled, err := k.Handle(ev); handled != keyboard.PassThrough || err != nil {
				t.Fatalf("empty Handle(%v) = (%t, %v), want passthrough", ev, handled, err)
			}
		}
	}
}

func TestMultiActionPassthroughOrder(t *testing.T) {
	a, b, c := key(keys.A), key(keys.B), key(keys.C)
	bCode, cCode := keyboard.Code{Key: b}, keyboard.Code{Key: c}
	bTap := []keyboard.Event{{Code: bCode}, {Code: bCode, Kind: keyboard.Release}}
	cTap := []keyboard.Event{{Code: cCode}, {Code: cCode, Kind: keyboard.Release}}
	for _, test := range []struct {
		name string
		mode keyboard.Mode
		body string
		want []keyboard.Event
	}{
		{"intercept passthrough first", keyboard.Intercept, `["_", { send-keys = "c" }]`, slices.Concat(bTap, cTap)},
		{"intercept passthrough last", keyboard.Intercept, `[{ send-keys = "c" }, "_"]`, slices.Concat(cTap, bTap)},
		{"forward passthrough first", keyboard.Forward, `["_", { send-keys = "c" }]`, slices.Concat(bTap, cTap)},
		{"forward passthrough last", keyboard.Forward, `[{ send-keys = "c" }, "_"]`, slices.Concat(cTap, bTap)},
	} {
		t.Run(test.name, func(t *testing.T) {
			cfg := parseConfig(t, `
[meta]
default = "base"
[global.remaps]
a = "b"
[src]
def = ["b"]
[base]
def = ["@combo"]
[base.actions]
combo = `+test.body+`
[base.remaps]
b = "d"
`)
			out := new(recordingOutput)
			k := keyboard.NewSimulatedKeyboard(cfg, out, test.mode)
			// A tap emits the earlier stage's B at the passthrough step, skipping the later remap to D.
			event := inputEvent(a, false)
			event.Kind = keyboard.Tap
			if got, err := k.Handle(event); got != keyboard.Consume || err != nil {
				t.Fatalf("Handle(A tap) = (%t, %v), want Consume", got, err)
			}
			if !slices.Equal(out.events, test.want) {
				t.Errorf("events = %v, want %v", out.events, test.want)
			}
		})
	}
}

func TestMultiActionPassthroughHeldKey(t *testing.T) {
	cfg := parseConfig(t, `
[global.actions]
combo = ["_", { send-keys = "b" }]
[global.remaps]
a = "@combo"
`)
	a, b := key(keys.A), key(keys.B)
	aCode, bCode := keyboard.Code{Key: a}, keyboard.Code{Key: b}
	out := new(recordingOutput)
	k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)
	// Recover A without sending B, then repeat the action and release A after reloading.
	if err := k.SyncPressed([]keyboard.InputKey{{Code: aCode, Key: a}}); err != nil {
		t.Fatal(err)
	}
	k.ReplaceConfig(config.Config{})
	for _, kind := range []keyboard.EventKind{keyboard.Repeat, keyboard.Release} {
		event := keyboard.InputEvent{Code: aCode, Key: a, Kind: kind}
		if got, err := k.Handle(event); got != keyboard.Consume || err != nil {
			t.Fatalf("Handle(A, %v) = (%t, %v), want Consume", kind, got, err)
		}
	}
	want := []keyboard.Event{
		{Code: aCode},
		{Code: aCode, Kind: keyboard.Repeat},
		{Code: bCode},
		{Code: bCode, Kind: keyboard.Release},
		{Code: aCode, Kind: keyboard.Release},
	}
	if !slices.Equal(out.events, want) {
		t.Errorf("events = %v, want %v", out.events, want)
	}
}

func TestMultiActionPassthroughCleansUpAfterError(t *testing.T) {
	cfg := parseConfig(t, `
[global.actions]
combo = ["_", { send-keys = "b" }]
[global.remaps]
a = "@combo"
`)
	a := key(keys.A)
	aCode := keyboard.Code{Key: a}
	wantErr := errors.New("send failed")
	out := &recordingOutput{err: wantErr, failAt: 2}
	k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)
	// A has already been emitted when B fails, so consume physical A and release the synthetic key.
	if got, err := k.Handle(inputEvent(a, false)); got != keyboard.Consume || !errors.Is(err, wantErr) {
		t.Fatalf("Handle(A down) = (%t, %v), want Consume with %v", got, err, wantErr)
	}
	if got, err := k.Handle(inputEvent(a, true)); got != keyboard.Consume || err != nil {
		t.Fatalf("Handle(A up) = (%t, %v), want Consume", got, err)
	}
	if k.IsOutputHeld(aCode) || out.events[len(out.events)-1] != (keyboard.Event{Code: aCode, Kind: keyboard.Release}) {
		t.Errorf("A was not released: %v", out.events)
	}
}

func TestLayerToggleReload(t *testing.T) {
	initial := `
[meta]
default = "base"
[src]
def = ["a"]
[base]
def = ["b"]
[other]
def = ["c"]
[global.actions]
hold-other = { layer-toggle = "other" }
[global.remaps]
1 = "@hold-other"
`
	a, one := key(keys.A), key(keys.Digit1)
	bCode, dCode := keyboard.Code{Key: key(keys.B)}, keyboard.Code{Key: key(keys.D)}

	tests := []struct {
		name      string
		reloads   []string
		wantWhile keyboard.Code
		wantAfter keyboard.Code
	}{
		{
			name: "preserves toggled layer while held when still present",
			reloads: []string{`
[meta]
default = "base"
[src]
def = ["a"]
[base]
def = ["b"]
[other]
def = ["d"]
`},
			wantWhile: dCode,
			wantAfter: bCode,
		},
		{
			name: "invalidates removed toggled layer immediately even if restored before release",
			reloads: []string{
				`
[meta]
default = "base"
[src]
def = ["a"]
[base]
def = ["b"]
`,
				initial,
			},
			wantWhile: bCode,
			wantAfter: bCode,
		},
		{
			name: "falls back to new default when toggled layer is removed",
			reloads: []string{`
[meta]
default = "fresh"
[src]
def = ["a"]
[fresh]
def = ["d"]
`},
			wantWhile: dCode,
			wantAfter: dCode,
		},
		{
			name: "falls back to global bindings when all layers are removed",
			reloads: []string{`
[global.remaps]
a = "d"
`},
			wantWhile: dCode,
			wantAfter: dCode,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			out := new(recordingOutput)
			k := keyboard.NewSimulatedKeyboard(parseConfig(t, initial), out, keyboard.Intercept)
			tapA := func(label string) {
				t.Helper()
				for _, up := range []bool{false, true} {
					if handled, err := k.Handle(inputEvent(a, up)); handled != keyboard.Consume || err != nil { // A
						t.Fatalf("a %s = (%t, %v)", label, handled, err)
					}
				}
			}

			if handled, err := k.Handle(inputEvent(one, false)); handled != keyboard.Consume || err != nil { // 1 down
				t.Fatalf("toggle press = (%t, %v)", handled, err)
			}
			for _, reload := range test.reloads {
				k.ReplaceConfig(parseConfig(t, reload))
			}
			tapA("while held")
			if handled, err := k.Handle(inputEvent(one, true)); handled != keyboard.Consume || err != nil { // 1 up
				t.Fatalf("toggle release = (%t, %v)", handled, err)
			}
			tapA("after release")
			want := []keyboard.Event{
				{Code: test.wantWhile},
				{Code: test.wantWhile, Kind: keyboard.Release},
				{Code: test.wantAfter},
				{Code: test.wantAfter, Kind: keyboard.Release},
			}
			if !slices.Equal(out.events, want) {
				t.Errorf("events = %v, want %v", out.events, want)
			}
		})
	}
}

func TestLayerToggleConcurrentReload(t *testing.T) {
	configs := []config.Config{
		parseConfig(t, `
[meta]
default = "base"
[src]
def = ["a"]
[base]
def = ["b"]
[other]
def = ["c"]
[global.actions]
hold-other = { layer-toggle = "other" }
to-other = { layer-switch = "other" }
[global.remaps]
1 = "@hold-other"
2 = "@to-other"
`),
		parseConfig(t, `
[meta]
default = "base"
[src]
def = ["a"]
[base]
def = ["b"]
`),
		parseConfig(t, `
[meta]
default = "base"
[src]
def = ["a"]
[base]
def = ["b"]
[other]
def = ["c"]
`),
	}

	out := new(recordingOutput)
	k := keyboard.NewSimulatedKeyboard(configs[0], out, keyboard.Intercept)

	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() {
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			default:
				k.ReplaceConfig(configs[i%len(configs)])
			}
		}
	})

	a, one, two := key(keys.A), key(keys.Digit1), key(keys.Digit2)
	for range 200 {
		for _, event := range []keyboard.InputEvent{
			inputEvent(one, false), // 1 down
			inputEvent(two, false), // 2 down
			inputEvent(two, true),  // 2 up
			inputEvent(a, false),   // A down
			inputEvent(a, true),    // A up
			inputEvent(one, true),  // 1 up
			{Code: keyboard.Code{Key: one}, Key: one, Kind: keyboard.Tap},
		} {
			if _, err := k.Handle(event); err != nil {
				close(stop)
				wg.Wait()
				t.Fatalf("Handle(%v) error = %v", event, err)
			}
		}
	}
	close(stop)
	wg.Wait()
}

func TestLayerToggleMissingLayerPassesThrough(t *testing.T) {
	a, b, one := key(keys.A), key(keys.B), key(keys.Digit1)
	tests := []struct {
		name   string
		action config.Action
	}{
		{
			name:   "empty layer",
			action: config.Action{Kind: config.LayerToggleAction},
		},
		{
			name:   "missing layer",
			action: config.Action{Kind: config.LayerToggleAction, Layer: "missing"},
		},
		{
			name: "missing layer in multi-action",
			action: config.Action{
				Kind: config.MultiAction,
				Actions: []config.Action{
					{Kind: config.SendKeysAction, Keys: []keys.Key{b}},
					{Kind: config.LayerToggleAction, Layer: "missing"},
				},
			},
		},
	}
	assertPassthrough := func(t *testing.T, action config.Action) {
		t.Helper()
		cfg := config.Config{
			DefaultLayer: "base",
			Global: config.Layer{
				Remaps:  config.Bindings{{Key: one}: {Kind: config.ActionReference, ActionName: "tg"}},
				Actions: config.Actions{"tg": action},
			},
			Layers: map[string]config.Layer{
				"base": {Definition: config.Bindings{{Key: a}: {Kind: config.RemapKey, Destination: keys.Chord{Key: b}}}},
			},
		}
		out := new(recordingOutput)
		k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)
		for _, up := range []bool{false, true} {
			if handled, err := k.Handle(inputEvent(one, up)); handled != keyboard.PassThrough || err != nil { // 1
				t.Fatalf("Handle(1) = (%t, %v), want passthrough", handled, err)
			}
		}
		if len(out.events) != 0 {
			t.Errorf("events = %v, want none", out.events)
		}
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			assertPassthrough(t, test.action)
		})
	}
}

func TestMultiActionAbortsLayerToggle(t *testing.T) {
	cfg := parseConfig(t, `
[meta]
default = "base"
[src]
def = ["a"]
[base]
def = ["b"]
[other]
def = ["c"]
[global.actions]
toggle-and-emit = [{ layer-toggle = "other" }, { send-keys = "d" }]
[global.remaps]
1 = "@toggle-and-emit"
`)
	a, b, one := key(keys.A), key(keys.B), key(keys.Digit1)
	failure := errors.New("send failed")
	for _, test := range []struct {
		name string
		err  error
	}{
		{name: "send fails", err: failure},
		{name: "reload removes target"},
	} {
		t.Run(test.name, func(t *testing.T) {
			out := new(reloadOnResolveOutput)
			k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)
			wantSends := 0
			if test.err != nil {
				out.err, out.failAt = test.err, 1
				wantSends = 1
			} else {
				out.reload = func() {
					k.ReplaceConfig(config.Config{DefaultLayer: "base", Layers: map[string]config.Layer{"base": cfg.Layers["base"]}})
				}
			}

			if got, err := k.Handle(inputEvent(one, false)); got != keyboard.PassThrough || !errors.Is(err, test.err) { // 1 down
				t.Fatalf("Handle(1 down) = (%t, %v), want passthrough with %v", got, err, test.err)
			}
			// While 1 is not active, pressing A still uses "base" (a -> b).
			out.err, out.failAt = nil, 0
			if got, err := k.Handle(inputEvent(a, false)); got != keyboard.Consume || err != nil { // A down
				t.Fatalf("Handle(A down) = (%t, %v), want consume", got, err)
			}
			if got, err := k.Handle(inputEvent(a, true)); got != keyboard.Consume || err != nil { // A up
				t.Fatalf("Handle(A up) = (%t, %v), want consume", got, err)
			}
			if got, err := k.Handle(inputEvent(one, true)); got != keyboard.PassThrough || err != nil { // 1 up
				t.Fatalf("Handle(1 up) = (%t, %v), want passthrough", got, err)
			}
			if want := (keyboard.Event{Code: keyboard.Code{Key: b}}); len(out.events) <= wantSends || out.events[wantSends] != want {
				t.Errorf("events = %v, want %v at index %d", out.events, want, wantSends)
			}
		})
	}
}

func TestLayerToggleRepeatPriority(t *testing.T) {
	cfg := parseConfig(t, `
[meta]
default = "base"
[src]
def = ["a"]
[base]
def = ["x"]
[second]
def = ["y"]
[third]
def = ["z"]
[global.actions]
hold-second = { layer-toggle = "second" }
hold-third = { layer-toggle = "third" }
[global.remaps]
1 = "@hold-second"
2 = "@hold-third"
`)
	out := new(recordingOutput)
	k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)
	one, two, a := key(keys.Digit1), key(keys.Digit2), key(keys.A)
	repeat := inputEvent(one, false)
	repeat.Kind = keyboard.Repeat

	for _, event := range []keyboard.InputEvent{
		inputEvent(one, false), inputEvent(two, false),
		repeat, repeat,
		inputEvent(a, false), inputEvent(a, true),
		inputEvent(one, true),
		inputEvent(a, false), inputEvent(a, true),
		inputEvent(two, true),
		inputEvent(a, false), inputEvent(a, true),
	} {
		if handled, err := k.Handle(event); handled != keyboard.Consume || err != nil {
			t.Fatalf("Handle(%v) = (%t, %v), want Consume and nil", event, handled, err)
		}
	}

	y, z, x := keyboard.Code{Key: key(keys.Y)}, keyboard.Code{Key: key(keys.Z)}, keyboard.Code{Key: key(keys.X)}
	want := []keyboard.Event{
		{Code: y, Kind: keyboard.Press},
		{Code: y, Kind: keyboard.Release},
		{Code: z, Kind: keyboard.Press},
		{Code: z, Kind: keyboard.Release},
		{Code: x, Kind: keyboard.Press},
		{Code: x, Kind: keyboard.Release},
	}
	if !slices.Equal(out.events, want) {
		t.Errorf("events = %v, want %v", out.events, want)
	}
}

func TestSingleKeyActionRemapsPressAndRelease(t *testing.T) {
	a, b := key(keys.A), key(keys.B)
	cfg := parseConfig(t, `
[global.remaps]
a = "@one"
[global.actions]
one = { keys = "b" }
`)
	out := new(recordingOutput)
	k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)
	for _, up := range []bool{false, true} {
		if handled, err := k.Handle(inputEvent(a, up)); handled != keyboard.Consume || err != nil {
			t.Fatalf("Handle(a, up=%t) = (%t, %v), want Consume and nil", up, handled, err)
		}
	}
	code := keyboard.Code{Key: b}
	want := []keyboard.Event{
		{Code: code, Kind: keyboard.Press},
		{Code: code, Kind: keyboard.Release},
	}
	if !slices.Equal(out.events, want) {
		t.Errorf("events = %v, want %v", out.events, want)
	}
}

func TestCompoundActionPressFailureRollsBack(t *testing.T) {
	failure := errors.New("second press failed")
	for _, action := range []string{`["b", "_"]`, `["b", "c"]`} {
		t.Run(action, func(t *testing.T) {
			cfg := parseConfig(t, `
[global.remaps]
a = "@combo"
[global.actions]
combo = `+action)
			out := &rollbackOutput{failures: map[int]error{2: failure}}
			k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)
			event := inputEvent(key(keys.A), false)
			if handled, err := k.Handle(event); handled != keyboard.PassThrough || !errors.Is(err, failure) {
				t.Fatalf("Handle(a) = (%t, %v), want PassThrough and %v", handled, err, failure)
			}
			b := keyboard.Code{Key: key(keys.B)}
			if len(out.events) != 3 || out.events[2] != (keyboard.Event{Code: b, Kind: keyboard.Release}) {
				t.Errorf("events = %v, want the third event to release b", out.events)
			}
			if k.IsPressed(event.Code) || k.IsOutputHeld(b) {
				t.Error("failed action left a press or output held")
			}
		})
	}
}

func TestInvalidCompoundPassthroughPassesThrough(t *testing.T) {
	for _, duplicate := range []bool{false, true} {
		name := "unavailable remapped key"
		if duplicate {
			name = "duplicate passthrough"
		}
		t.Run(name, func(t *testing.T) {
			a, b := key(keys.A), key(keys.B)
			steps := []config.Action{{Kind: config.PassthroughAction}}
			out := &restrictedOutput{unavailable: b}
			if duplicate {
				steps = append(steps, steps[0])
				out.unavailable = keys.Key{}
			}
			cfg := config.Config{Global: config.Layer{
				Definition: config.Bindings{{Key: a}: {Kind: config.RemapKey, Destination: keys.Chord{Key: b}}},
				Remaps:     config.Bindings{{Key: b}: {Kind: config.ActionReference, ActionName: "combo"}},
				Actions:    config.Actions{"combo": {Kind: config.MultiAction, Actions: steps}},
			}}
			k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)
			for _, up := range []bool{false, true} {
				if handled, err := k.Handle(inputEvent(a, up)); handled != keyboard.PassThrough || err != nil {
					t.Fatalf("Handle(a, up=%t) = (%t, %v), want PassThrough and nil", up, handled, err)
				}
			}
			if len(out.events) != 0 {
				t.Errorf("events = %v, want none", out.events)
			}
		})
	}
}

func TestModifiedUnsupportedDestinationPassesThroughWithoutSuppressing(t *testing.T) {
	cfg := parseConfig(t, `
[global.actions]
emit = { send-keys = "c d" }
[global.remaps]
C-1 = "S-d"
C-2 = "@emit"
1 = "S-a"
`)
	// First verify C-1 and C-2 with unavailable D flush deferred Ctrl and pass through.
	out := &restrictedOutput{unavailable: key(keys.D)}
	k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)
	ctrl := key(keys.LeftCtrl)
	ctrlCode := keyboard.Code{Key: ctrl}
	if handled, err := k.Handle(inputEvent(ctrl, false)); handled != keyboard.Consume || err != nil {
		t.Fatalf("ctrl down = (%t, %v)", handled, err)
	}
	for _, sc := range []uint16{keys.Digit1, keys.Digit2} {
		for _, up := range []bool{false, true} {
			if handled, err := k.Handle(inputEvent(key(sc), up)); handled != keyboard.PassThrough || err != nil {
				t.Fatalf("Handle(%d, up=%t) = (%t, %v), want PassThrough", sc, up, handled, err)
			}
		}
	}
	if handled, err := k.Handle(inputEvent(ctrl, true)); handled != keyboard.Consume || err != nil {
		t.Fatalf("ctrl up = (%t, %v)", handled, err)
	}
	want := []keyboard.Event{
		{Code: ctrlCode, Kind: keyboard.Press},
		{Code: ctrlCode, Kind: keyboard.Release},
	}
	if !slices.Equal(out.events, want) {
		t.Errorf("events = %v, want %v", out.events, want)
	}

	// Verify 1 = "S-a" when Shift is unavailable also passes through.
	outShift := &restrictedOutput{unavailable: key(keys.LeftShift)}
	kShift := keyboard.NewSimulatedKeyboard(cfg, outShift, keyboard.Intercept)
	for _, up := range []bool{false, true} {
		if handled, err := kShift.Handle(inputEvent(key(keys.Digit1), up)); handled != keyboard.PassThrough || err != nil {
			t.Fatalf("Handle(1 with unavailable shift) = (%t, %v), want PassThrough", handled, err)
		}
	}
}

func TestModifiedRemapReloadWhileHeld(t *testing.T) {
	cfg := parseConfig(t, `
[global.remaps]
C-h = "bspc"
`)
	out := new(recordingOutput)
	k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)
	ctrl, h, bspc := key(keys.LeftCtrl), key(keys.H), key(keys.Backspace)
	bspcCode := keyboard.Code{Key: bspc}

	if _, err := k.Handle(inputEvent(ctrl, false)); err != nil {
		t.Fatal(err)
	}
	if handled, err := k.Handle(inputEvent(h, false)); handled != keyboard.Consume || err != nil {
		t.Fatalf("h down = (%t, %v)", handled, err)
	}
	k.ReplaceConfig(parseConfig(t, `
[global.remaps]
C-h = "del"
`))
	if handled, err := k.Handle(inputEvent(h, true)); handled != keyboard.Consume || err != nil {
		t.Fatalf("h up = (%t, %v)", handled, err)
	}
	if _, err := k.Handle(inputEvent(ctrl, true)); err != nil {
		t.Fatal(err)
	}
	want := []keyboard.Event{
		{Code: bspcCode, Kind: keyboard.Press},
		{Code: bspcCode, Kind: keyboard.Release},
	}
	if !slices.Equal(out.events, want) {
		t.Errorf("events = %v, want %v", out.events, want)
	}
}

func TestModifiedMultiActionStaleSnapshotRestoresModifier(t *testing.T) {
	cfg := parseConfig(t, `
[meta]
default = "base"
[src]
def = ["a"]
[base]
def = ["b"]
[other]
def = ["c"]
[global.actions]
switch-and-emit = [{ layer-switch = "other" }, { send-keys = "d" }]
[global.remaps]
C-1 = "@switch-and-emit"
`)
	ctrl, one, x := key(keys.LeftCtrl), key(keys.Digit1), key(keys.X)
	ctrlCode := keyboard.Code{Key: ctrl}

	t.Run("deferred modifier rolls back consumed state", func(t *testing.T) {
		out := new(reloadOnResolveOutput)
		k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)
		out.reload = func() {
			k.ReplaceConfig(config.Config{DefaultLayer: "base", Layers: map[string]config.Layer{"base": cfg.Layers["base"]}})
		}
		if _, err := k.Handle(inputEvent(ctrl, false)); err != nil {
			t.Fatal(err)
		}
		if got, err := k.Handle(inputEvent(one, false)); got != keyboard.PassThrough || err != nil {
			t.Fatalf("Handle(1 down) = (%t, %v), want PassThrough and nil", got, err)
		}
		if got, err := k.Handle(inputEvent(one, true)); got != keyboard.PassThrough || err != nil {
			t.Fatalf("Handle(1 up) = (%t, %v), want PassThrough and nil", got, err)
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
	})

	t.Run("flushed modifier restores press on abort", func(t *testing.T) {
		out := new(reloadOnResolveOutput)
		k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)
		if _, err := k.Handle(inputEvent(ctrl, false)); err != nil {
			t.Fatal(err)
		}
		// Flush ctrl to OS via an unmapped key before triggering the stale action.
		for _, up := range []bool{false, true} {
			if _, err := k.Handle(inputEvent(x, up)); err != nil {
				t.Fatal(err)
			}
		}
		out.reload = func() {
			k.ReplaceConfig(config.Config{DefaultLayer: "base", Layers: map[string]config.Layer{"base": cfg.Layers["base"]}})
		}
		if got, err := k.Handle(inputEvent(one, false)); got != keyboard.PassThrough || err != nil {
			t.Fatalf("Handle(1 down) = (%t, %v), want PassThrough and nil", got, err)
		}
		if got, err := k.Handle(inputEvent(one, true)); got != keyboard.PassThrough || err != nil {
			t.Fatalf("Handle(1 up) = (%t, %v), want PassThrough and nil", got, err)
		}
		if _, err := k.Handle(inputEvent(ctrl, true)); err != nil {
			t.Fatal(err)
		}
		want := []keyboard.Event{
			{Code: ctrlCode, Kind: keyboard.Press},
			{Code: ctrlCode, Kind: keyboard.Release},
			{Code: ctrlCode, Kind: keyboard.Press},
			{Code: ctrlCode, Kind: keyboard.Release},
		}
		if !slices.Equal(out.events, want) {
			t.Errorf("events = %v, want %v", out.events, want)
		}
	})
}

func TestActionBoundPhysicalModifiersMatchModifiedRemaps(t *testing.T) {
	cfg := parseConfig(t, `
[meta]
default = "base"
[src]
def = "5"
[base]
[layer1]
def = "a"
[layer2]
def = "x"
[global.actions]
no = "noop"
tg = { layer-toggle = "layer2" }
sw = { layer-switch = "layer1" }
[global.remaps]
ctrl = "@tg"
alt = "@no"
shift = "q"
C-1 = "@sw"
M-2 = "b"
S-3 = "c"
`)
	out := new(recordingOutput)
	k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)
	ctrl, alt, shift := key(keys.LeftCtrl), key(keys.LeftAlt), key(keys.LeftShift)
	one, two, three, five := key(keys.Digit1), key(keys.Digit2), key(keys.Digit3), key(keys.Digit5)
	aCode, bCode, xCode, qCode := keyboard.Code{Key: key(keys.A)}, keyboard.Code{Key: key(keys.B)}, keyboard.Code{Key: key(keys.X)}, keyboard.Code{Key: key(keys.Q)}

	// ctrl bound to layer-toggle toggles layer2 (5 -> x) and triggers C-1 (@sw -> layer1).
	if _, err := k.Handle(inputEvent(ctrl, false)); err != nil {
		t.Fatal(err)
	}
	for _, up := range []bool{false, true} {
		if _, err := k.Handle(inputEvent(five, up)); err != nil {
			t.Fatal(err)
		}
		if _, err := k.Handle(inputEvent(one, up)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := k.Handle(inputEvent(ctrl, true)); err != nil {
		t.Fatal(err)
	}
	for _, up := range []bool{false, true} {
		if _, err := k.Handle(inputEvent(five, up)); err != nil {
			t.Fatal(err)
		}
	}

	// alt bound to noop still triggers M-2 -> b without emitting alt.
	if _, err := k.Handle(inputEvent(alt, false)); err != nil {
		t.Fatal(err)
	}
	for _, up := range []bool{false, true} {
		if _, err := k.Handle(inputEvent(two, up)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := k.Handle(inputEvent(alt, true)); err != nil {
		t.Fatal(err)
	}

	// shift remapped to non-modifier key q does NOT trigger S-3 -> c; 3 passes through.
	if _, err := k.Handle(inputEvent(shift, false)); err != nil {
		t.Fatal(err)
	}
	for _, up := range []bool{false, true} {
		if handled, err := k.Handle(inputEvent(three, up)); handled != keyboard.PassThrough || err != nil {
			t.Fatalf("Handle(3, up=%t) = (%t, %v), want PassThrough and nil", up, handled, err)
		}
	}
	if _, err := k.Handle(inputEvent(shift, true)); err != nil {
		t.Fatal(err)
	}

	want := []keyboard.Event{
		{Code: xCode, Kind: keyboard.Press},
		{Code: xCode, Kind: keyboard.Release},
		{Code: aCode, Kind: keyboard.Press},
		{Code: aCode, Kind: keyboard.Release},
		{Code: bCode, Kind: keyboard.Press},
		{Code: bCode, Kind: keyboard.Release},
		{Code: qCode, Kind: keyboard.Press},
		{Code: qCode, Kind: keyboard.Release},
	}
	if !slices.Equal(out.events, want) {
		t.Errorf("events = %v, want %v", out.events, want)
	}
}

func TestMultiStageDestModsWithActions(t *testing.T) {
	cfg := parseConfig(t, `
[meta]
default = "main"

[global.actions]
pair = "x y"
shift-x = "shift x"
ctrl-x = "ctrl x"
seq = { send-keys = "z" }
no = "noop"

[global.remaps]
1 = "S-a"
2 = "S-b"
3 = "C-c"
4 = "S-d"
C-5 = "@ctrl-x"

[main.remaps]
a = "@pair"
b = "@shift-x"
c = "@seq"
d = "@no"
`)
	out := new(recordingOutput)
	k := keyboard.NewSimulatedKeyboard(cfg, out, keyboard.Intercept)
	ctrl := key(keys.LeftCtrl)
	one, two, three, four, five := key(keys.Digit1), key(keys.Digit2), key(keys.Digit3), key(keys.Digit4), key(keys.Digit5)
	ctrlCode := keyboard.Code{Key: ctrl}
	shiftCode := keyboard.Code{Key: key(keys.LeftShift)}
	xCode, yCode, zCode := keyboard.Code{Key: key(keys.X)}, keyboard.Code{Key: key(keys.Y)}, keyboard.Code{Key: key(keys.Z)}

	for _, sc := range []keys.Key{one, two, three, four} {
		for _, up := range []bool{false, true} {
			if handled, err := k.Handle(inputEvent(sc, up)); handled != keyboard.Consume || err != nil {
				t.Fatalf("Handle(%v, up=%t) = (%t, %v)", sc, up, handled, err)
			}
		}
	}
	if _, err := k.Handle(inputEvent(ctrl, false)); err != nil {
		t.Fatal(err)
	}
	for _, up := range []bool{false, true} {
		if handled, err := k.Handle(inputEvent(five, up)); handled != keyboard.Consume || err != nil {
			t.Fatalf("Handle(5, up=%t) = (%t, %v)", up, handled, err)
		}
	}
	if _, err := k.Handle(inputEvent(ctrl, true)); err != nil {
		t.Fatal(err)
	}

	want := []keyboard.Event{
		// 1 -> S-a -> @pair ("x y"): shift held around x y
		{Code: shiftCode},
		{Code: xCode},
		{Code: yCode},
		{Code: yCode, Kind: keyboard.Release},
		{Code: xCode, Kind: keyboard.Release},
		{Code: shiftCode, Kind: keyboard.Release},
		// 2 -> S-b -> @shift-x ("shift x"): deduplicated shift
		{Code: shiftCode},
		{Code: xCode},
		{Code: xCode, Kind: keyboard.Release},
		{Code: shiftCode, Kind: keyboard.Release},
		// 3 -> C-c -> @seq ({ send-keys = "z" }): stepHoldKeys prepends ctrl
		{Code: ctrlCode},
		{Code: zCode},
		{Code: zCode, Kind: keyboard.Release},
		{Code: ctrlCode, Kind: keyboard.Release},
		// 4 -> S-d -> @no: no events emitted
		// C-5 -> @ctrl-x ("ctrl x"): ctrl preserved without suppress/release flicker
		{Code: ctrlCode},
		{Code: xCode},
		{Code: xCode, Kind: keyboard.Release},
		{Code: ctrlCode, Kind: keyboard.Release},
	}
	if !slices.Equal(out.events, want) {
		t.Errorf("events = %v, want %v", out.events, want)
	}

	t.Run("unavailable destMods on action passes through", func(t *testing.T) {
		badCfg := parseConfig(t, `
[meta]
default = "main"
[global.actions]
seq = { send-keys = "z" }
[global.remaps]
1 = "S-a"
[main.remaps]
a = "@seq"
`)
		badOut := &restrictedOutput{unavailable: key(keys.LeftShift)}
		bk := keyboard.NewSimulatedKeyboard(badCfg, badOut, keyboard.Intercept)
		for _, up := range []bool{false, true} {
			if handled, err := bk.Handle(inputEvent(one, up)); handled != keyboard.PassThrough || err != nil {
				t.Fatalf("Handle(1, up=%t) = (%t, %v), want PassThrough", up, handled, err)
			}
		}
		if len(badOut.events) != 0 {
			t.Errorf("events = %v, want none", badOut.events)
		}
	})
}
