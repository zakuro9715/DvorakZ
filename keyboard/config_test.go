package keyboard_test

import (
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/keyboard"
	"github.com/zakuro9715/DvorakZ/keys"
)

func TestConfigSnapshotImmutabilityAndHeldKeysAcrossReload(t *testing.T) {
	t.Parallel()

	cfg := parseConfig(t, `
[global.remaps]
a = "b"
c = "@combo"
[global.actions]
combo = ["d", { send-keys = "e" }]
`)
	out := new(recordingOutput)
	k := keyboard.NewSimulatedKeyboard(cfg, out)
	a, b, c, d, e, f := key(keys.A), key(keys.B), key(keys.C), key(keys.D), key(keys.E), key(keys.F)

	// Mutating caller-owned maps/slices after installation must not affect the snapshot.
	cfg.Global.Remaps[keys.NewChord(a)] = config.NewKeyBinding(f)
	cfg.Global.Actions["combo"].Actions[0].Keys[0] = keys.NewChord(f)
	cfg.Global.Actions["combo"].Actions[1].Keys[0] = keys.NewChord(f)

	if got, err := k.Handle(pressEvent(a), time.Time{}); got != keyboard.Consume || err != nil {
		t.Fatalf("Handle(a down) = (%t, %v)", got, err)
	}
	if got, err := k.Handle(pressEvent(c), time.Time{}); got != keyboard.Consume || err != nil {
		t.Fatalf("Handle(c down) = (%t, %v)", got, err)
	}

	// Reload while A and C are held; held keys keep their original destinations/steps.
	k.ReplaceConfig(cfg)
	for _, ev := range []keyboard.Event{pressEvent(c), releaseEvent(a), releaseEvent(c), pressEvent(a), releaseEvent(a), pressEvent(c), releaseEvent(c)} {
		if got, err := k.Handle(ev, time.Time{}); got != keyboard.Consume || err != nil {
			t.Fatalf("Handle(%v) = (%t, %v)", ev, got, err)
		}
	}

	want := []keyboard.Event{
		{Key: b, Kind: keyboard.Press},
		{Key: d, Kind: keyboard.Press},
		{Key: e, Kind: keyboard.Press},
		{Key: e, Kind: keyboard.Release},
		{Key: d, Kind: keyboard.Press},
		{Key: e, Kind: keyboard.Press},
		{Key: e, Kind: keyboard.Release},
		{Key: b, Kind: keyboard.Release},
		{Key: d, Kind: keyboard.Release},
		{Key: f, Kind: keyboard.Press},
		{Key: f, Kind: keyboard.Release},
		{Key: f, Kind: keyboard.Press},
		{Key: f, Kind: keyboard.Release},
	}
	if !slices.Equal(out.events, want) {
		t.Errorf("events = %v, want %v", out.events, want)
	}
}

func TestInlineActionSnapshotImmutability(t *testing.T) {
	t.Parallel()

	cfg := parseConfig(t, `
default = "base"
[src]
def = ["a"]
[base]
def = [{ keys = "x" }]
[global.remaps]
h = ["g", { send-keys = "x" }]
`)
	out := new(recordingOutput)
	k := keyboard.NewSimulatedKeyboard(cfg, out)
	a, g, h, x, y, z := key(keys.A), key(keys.G), key(keys.H), key(keys.X), key(keys.Y), key(keys.Z)

	// Mutating inline action slices in caller-owned config must not affect compiled snapshot.
	cfg.Global.Remaps[keys.NewChord(h)].Action.Actions[0].Keys[0] = keys.NewChord(y)
	cfg.Global.Remaps[keys.NewChord(h)].Action.Actions[1].Keys[0] = keys.NewChord(z)
	cfg.Layers["base"].Definition[a].Action.Keys[0] = keys.NewChord(z)

	for _, ev := range []keyboard.Event{pressEvent(h), releaseEvent(h), pressEvent(a), releaseEvent(a)} {
		if got, err := k.Handle(ev, time.Time{}); got != keyboard.Consume || err != nil {
			t.Fatalf("Handle(%v) = (%t, %v)", ev, got, err)
		}
	}
	want := []keyboard.Event{
		{Key: g, Kind: keyboard.Press},
		{Key: x, Kind: keyboard.Press},
		{Key: x, Kind: keyboard.Release},
		{Key: g, Kind: keyboard.Release},
		{Key: x, Kind: keyboard.Press},
		{Key: x, Kind: keyboard.Release},
	}
	if !slices.Equal(out.events, want) {
		t.Errorf("events = %v, want %v", out.events, want)
	}
}

func TestLayerSwitchReloadBehavior(t *testing.T) {
	t.Parallel()

	initial := `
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
	a, b, c, d, one := key(keys.A), key(keys.B), key(keys.C), key(keys.D), key(keys.Digit1)

	tapA := func(t *testing.T, k *keyboard.SimulatedKeyboard) {
		t.Helper()
		for _, ev := range []keyboard.Event{pressEvent(a), releaseEvent(a)} {
			if got, err := k.Handle(ev, time.Time{}); got != keyboard.Consume || err != nil {
				t.Fatalf("Handle(A) = (%t, %v)", got, err)
			}
		}
	}

	t.Run("preserves active layer and follows default changes when unpinned", func(t *testing.T) {
		out := new(recordingOutput)
		k := keyboard.NewSimulatedKeyboard(parseConfig(t, initial), out)

		// Inherited default tracks default changes until an explicit switch occurs.
		tapA(t, k)
		k.ReplaceConfig(parseConfig(t, `
default = "other"
[src]
def = ["a"]
[base]
def = ["b"]
[other]
def = ["c"]
`))
		tapA(t, k)

		// Reload preserving "other" retains explicit activeLayer.
		k.ReplaceConfig(parseConfig(t, initial))
		for _, ev := range []keyboard.Event{pressEvent(one), releaseEvent(one)} {
			if got, err := k.Handle(ev, time.Time{}); got != keyboard.Consume || err != nil {
				t.Fatalf("switch = (%t, %v)", got, err)
			}
		}
		k.ReplaceConfig(parseConfig(t, `
default = "base"
[src]
def = ["a"]
[base]
def = ["b"]
[other]
def = ["d"]
`))
		tapA(t, k)

		want := []keyboard.Event{
			{Key: b, Kind: keyboard.Press},
			{Key: b, Kind: keyboard.Release},
			{Key: c, Kind: keyboard.Press},
			{Key: c, Kind: keyboard.Release},
			{Key: d, Kind: keyboard.Press},
			{Key: d, Kind: keyboard.Release},
		}
		if !slices.Equal(out.events, want) {
			t.Errorf("events = %v, want %v", out.events, want)
		}
	})

	t.Run("immediately invalidates removed active layer even if restored later", func(t *testing.T) {
		out := new(recordingOutput)
		k := keyboard.NewSimulatedKeyboard(parseConfig(t, initial), out)

		for _, ev := range []keyboard.Event{pressEvent(one), releaseEvent(one)} {
			if got, err := k.Handle(ev, time.Time{}); got != keyboard.Consume || err != nil {
				t.Fatalf("switch = (%t, %v)", got, err)
			}
		}
		k.ReplaceConfig(parseConfig(t, `
[src]
def = ["a"]
[base]
def = ["b"]
`))
		k.ReplaceConfig(parseConfig(t, initial))
		tapA(t, k)

		want := []keyboard.Event{
			{Key: b, Kind: keyboard.Press},
			{Key: b, Kind: keyboard.Release},
		}
		if !slices.Equal(out.events, want) {
			t.Errorf("events = %v, want %v", out.events, want)
		}
	})

	t.Run("falls back to global bindings when all layers are removed", func(t *testing.T) {
		out := new(recordingOutput)
		k := keyboard.NewSimulatedKeyboard(parseConfig(t, initial), out)
		k.ReplaceConfig(parseConfig(t, `
[global.remaps]
a = "d"
`))
		tapA(t, k)

		want := []keyboard.Event{
			{Key: d, Kind: keyboard.Press},
			{Key: d, Kind: keyboard.Release},
		}
		if !slices.Equal(out.events, want) {
			t.Errorf("events = %v, want %v", out.events, want)
		}
	})
}

func TestLayerToggleReloadBehavior(t *testing.T) {
	t.Parallel()

	initial := `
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
	b, d := key(keys.B), key(keys.D)

	tests := []struct {
		name      string
		reloads   []string
		wantWhile keys.Key
		wantAfter keys.Key
	}{
		{
			name: "preserves toggled layer when still present",
			reloads: []string{`
default = "base"
[src]
def = ["a"]
[base]
def = ["b"]
[other]
def = ["d"]
`},
			wantWhile: d,
			wantAfter: b,
		},
		{
			name: "invalidates removed toggle immediately even if restored",
			reloads: []string{
				`
default = "base"
[src]
def = ["a"]
[base]
def = ["b"]
`,
				initial,
			},
			wantWhile: b,
			wantAfter: b,
		},
		{
			name: "falls back to global when all layers removed",
			reloads: []string{`
[global.remaps]
a = "d"
`},
			wantWhile: d,
			wantAfter: d,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			out := new(recordingOutput)
			k := keyboard.NewSimulatedKeyboard(parseConfig(t, initial), out)

			if got, err := k.Handle(pressEvent(one), time.Time{}); got != keyboard.Consume || err != nil {
				t.Fatalf("toggle press = (%t, %v)", got, err)
			}
			for _, reload := range tc.reloads {
				k.ReplaceConfig(parseConfig(t, reload))
			}
			for _, ev := range []keyboard.Event{pressEvent(a), releaseEvent(a), releaseEvent(one), pressEvent(a), releaseEvent(a)} {
				if got, err := k.Handle(ev, time.Time{}); got != keyboard.Consume || err != nil {
					t.Fatalf("Handle(%v) = (%t, %v)", ev, got, err)
				}
			}

			want := []keyboard.Event{
				{Key: tc.wantWhile, Kind: keyboard.Press},
				{Key: tc.wantWhile, Kind: keyboard.Release},
				{Key: tc.wantAfter, Kind: keyboard.Press},
				{Key: tc.wantAfter, Kind: keyboard.Release},
			}
			if !slices.Equal(out.events, want) {
				t.Errorf("events = %v, want %v", out.events, want)
			}
		})
	}
}

func TestConcurrentReloadAndHandle(t *testing.T) {
	t.Parallel()

	configs := []config.Config{
		parseConfig(t, `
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
default = "base"
[src]
def = ["a"]
[base]
def = ["b"]
`),
		parseConfig(t, `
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
	k := keyboard.NewSimulatedKeyboard(configs[0], out)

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
		for _, ev := range []keyboard.Event{
			pressEvent(one),
			pressEvent(one),
			pressEvent(two),
			releaseEvent(two),
			pressEvent(a),
			releaseEvent(a),
			releaseEvent(one),
		} {
			if _, err := k.Handle(ev, time.Time{}); err != nil {
				close(stop)
				wg.Wait()
				t.Fatalf("Handle(%v) error = %v", ev, err)
			}
		}
	}
	close(stop)
	wg.Wait()
}

func TestInvalidProgrammaticConfigPassesThrough(t *testing.T) {
	t.Parallel()

	a, b, one := key(keys.A), key(keys.B), key(keys.Digit1)
	tests := []struct {
		name    string
		binding config.Binding
		actions config.Actions
	}{
		{
			name:    "unknown binding kind",
			binding: config.Binding{Kind: config.BindingKind(99)},
		},
		{
			name:    "chord destination with empty key",
			binding: config.NewChordBinding(keys.NewChord(keys.Key{}, keys.ModLeftCtrl)),
		},
		{
			name:    "missing action reference",
			binding: config.NewActionBinding("missing"),
		},
		{
			name:    "empty keys action",
			binding: config.NewActionBinding("bad"),
			actions: config.Actions{"bad": config.NewKeysAction()},
		},
		{
			name:    "empty multi action",
			binding: config.NewActionBinding("bad"),
			actions: config.Actions{"bad": config.NewMultiAction()},
		},
		{
			name:    "unknown action kind",
			binding: config.NewActionBinding("bad"),
			actions: config.Actions{"bad": {Kind: config.ActionKind(99)}},
		},
		{
			name:    "empty layer-switch target",
			binding: config.NewActionBinding("bad"),
			actions: config.Actions{"bad": config.NewLayerSwitchAction("")},
		},
		{
			name:    "missing layer-switch target",
			binding: config.NewActionBinding("bad"),
			actions: config.Actions{"bad": config.NewLayerSwitchAction("missing")},
		},
		{
			name:    "missing layer-toggle target",
			binding: config.NewActionBinding("bad"),
			actions: config.Actions{"bad": config.NewLayerToggleAction("missing")},
		},
		{
			name:    "duplicate passthrough in multi action",
			binding: config.NewActionBinding("bad"),
			actions: config.Actions{"bad": config.NewMultiAction(
				config.NewPassthroughAction(),
				config.NewPassthroughAction(),
			)},
		},
		{
			name:    "invalid sub-action in multi action",
			binding: config.NewActionBinding("bad"),
			actions: config.Actions{"bad": config.NewMultiAction(
				config.NewSendKeysAction(keys.NewChord(b)),
				config.NewKeysAction(),
			)},
		},
		{
			name:    "invalid inline action",
			binding: config.NewInlineActionBinding(config.NewKeysAction()),
		},
		{
			name: "invalid inline multi action",
			binding: config.NewInlineActionBinding(config.NewMultiAction(
				config.NewPassthroughAction(),
				config.NewPassthroughAction(),
			)),
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg := config.NewConfig(
				"base",
				config.NewLayer(tc.actions, nil, config.Remaps{keys.NewChord(one): tc.binding}, nil, nil),
				map[string]config.Layer{
					"base": config.NewLayer(nil, config.Bindings{a: tc.binding}, nil, nil, nil),
				},
			)
			out := new(recordingOutput)
			k := keyboard.NewSimulatedKeyboard(cfg, out)
			for _, ev := range []keyboard.Event{pressEvent(one), releaseEvent(one)} {
				if got, err := k.Handle(ev, time.Time{}); got != keyboard.PassThrough || err != nil {
					t.Fatalf("Handle(%v) = (%t, %v), want PassThrough", ev, got, err)
				}
			}
			if len(out.events) != 0 {
				t.Errorf("events = %v, want none", out.events)
			}
		})
	}
}

func TestShiftedDefinitionSnapshotImmutabilityAndReload(t *testing.T) {
	t.Parallel()

	cfg := parseConfig(t, `
default = "base"
[src]
def = "a"
[base]
def = "b"
def-ctrl = [{ keys = "x" }]
def-0 = "y"
`)
	out := new(recordingOutput)
	k := keyboard.NewSimulatedKeyboard(cfg, out)
	a, x, z, zero, ctrl := key(keys.A), key(keys.X), key(keys.Z), key(keys.Digit0), key(keys.LeftCtrl)

	// Mutating caller-owned ShiftedDefinitions after compilation must not affect snapshot.
	ctrlCond := keys.Chord{Modifiers: keys.ModCtrl}
	cfg.Layers["base"].ShiftedDefinitions[ctrlCond][a].Action.Keys[0] = keys.NewChord(z)
	cfg.Layers["base"].ShiftedDefinitions[keys.NewChord(zero)] = config.Bindings{a: config.NewKeyBinding(z)}

	for _, ev := range []keyboard.Event{
		pressEvent(a), releaseEvent(a),
		pressEvent(ctrl), pressEvent(a), releaseEvent(a), releaseEvent(ctrl),
		pressEvent(zero), pressEvent(a), releaseEvent(a), releaseEvent(zero),
	} {
		if _, err := k.Handle(ev, time.Time{}); err != nil {
			t.Fatalf("Handle(%v) error = %v", ev, err)
		}
	}
	want := []keyboard.Event{
		{Key: key(keys.B), Kind: keyboard.Press},
		{Key: key(keys.B), Kind: keyboard.Release},
		{Key: ctrl, Kind: keyboard.Release},
		{Key: x, Kind: keyboard.Press},
		{Key: x, Kind: keyboard.Release},
		{Key: ctrl, Kind: keyboard.Press},
		{Key: key(keys.Y), Kind: keyboard.Press},
		{Key: key(keys.Y), Kind: keyboard.Release},
	}
	if !slices.Equal(out.events, want) {
		t.Errorf("events = %v, want %v", out.events, want)
	}

	// ReplaceConfig picks up the mutated config.
	k.ReplaceConfig(cfg)
	out.events = nil
	for _, ev := range []keyboard.Event{pressEvent(zero), pressEvent(a), releaseEvent(a), releaseEvent(zero)} {
		if _, err := k.Handle(ev, time.Time{}); err != nil {
			t.Fatalf("Handle(%v) after reload error = %v", ev, err)
		}
	}
	wantAfterReload := []keyboard.Event{
		{Key: z, Kind: keyboard.Press},
		{Key: z, Kind: keyboard.Release},
	}
	if !slices.Equal(out.events, wantAfterReload) {
		t.Errorf("events after reload = %v, want %v", out.events, wantAfterReload)
	}
}

func TestApplicationLayerReload(t *testing.T) {
	t.Parallel()

	const layers = `
default = "base"
[global.remaps]
1 = { layer-switch = "other" }
[base]
[firefox]
[other]
`
	const rule = `
[[app]]
exe = "firefox.exe"
layer = "firefox"
`
	for _, tc := range []struct {
		name, initial, reload string
		manual                bool
		want                  string
	}{
		{"added rule applies to the focused application", layers, layers + rule, false, "firefox"},
		{"removed rule restores the base layer", layers + rule, layers, false, "base"},
		{"changed rule replaces a manual switch", layers + rule, layers + strings.Replace(rule, `"firefox"`, `"base"`, 1), true, "base"},
		{"removed manual layer selects the application layer", layers + rule, "default = \"base\"\n[base]\n[firefox]\n" + rule, true, "firefox"},
		{"unchanged rule keeps a manual switch", layers + rule, layers + rule + "[extra]\n", true, "other"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			k := keyboard.NewSimulatedKeyboard(parseConfig(t, tc.initial), new(recordingOutput))
			if err := k.SetApplication(config.Window{Exe: `C:\Apps\Firefox.exe`}, time.Time{}); err != nil {
				t.Fatal(err)
			}
			if tc.manual {
				if _, err := k.Handle(pressEvent(key(keys.Digit1)), time.Time{}); err != nil {
					t.Fatal(err)
				}
			}
			k.ReplaceConfig(parseConfig(t, tc.reload))
			if got := k.State().ActiveLayer; got != tc.want {
				t.Errorf("active layer = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestApplicationLayerReloadWhilePending(t *testing.T) {
	t.Parallel()

	const layers = `
default = "base"
[global.remaps]
1 = { layer-switch = "other" }
[base]
[note]
[edge]
[other]
[frame]
`
	const rules = `
[[app]]
exe = "note.exe"
layer = "note"
`
	const frameRule = `
[[app]]
class = "Frame"
layer = "frame"
`
	for _, tc := range []struct {
		name, reload, wantPending, want string
	}{
		{"unchanged rule keeps a manual switch", layers + rules + "[extra]\n", "other", "other"},
		{"changed rule replaces a manual switch", layers + strings.Replace(rules, `"note"`, `"edge"`, 1), "other", "edge"},
		{"added rule applies to the pending window", layers + rules + frameRule, "frame", "other"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			k := keyboard.NewSimulatedKeyboard(parseConfig(t, layers+rules), new(recordingOutput))
			focus := func(window config.Window) {
				if err := k.SetApplication(window, time.Time{}); err != nil {
					t.Fatal(err)
				}
			}
			focus(config.Window{Handle: 1, Exe: "note.exe"})
			if _, err := k.Handle(pressEvent(key(keys.Digit1)), time.Time{}); err != nil {
				t.Fatal(err)
			}
			focus(config.Window{Handle: 2, Class: "Frame", Pending: true})
			k.ReplaceConfig(parseConfig(t, tc.reload))
			if got := k.State().ActiveLayer; got != tc.wantPending {
				t.Errorf("active layer of the pending window = %q, want %q", got, tc.wantPending)
			}
			focus(config.Window{Handle: 1, Exe: "note.exe"})
			if got := k.State().ActiveLayer; got != tc.want {
				t.Errorf("active layer = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestApplicationLayerReloadKeepsStartOfPending(t *testing.T) {
	t.Parallel()

	const cfg = `
default = "base"
[global.remaps]
1 = [{ delay = "100ms" }, { layer-switch = "other" }]
[base]
[note]
[frame]
[other]
[[app]]
exe = "note.exe"
layer = "note"
`
	k := keyboard.NewSimulatedKeyboard(parseConfig(t, cfg), new(recordingOutput))
	var now time.Time
	focus := func(window config.Window) {
		if err := k.SetApplication(window, now); err != nil {
			t.Fatal(err)
		}
	}
	focus(config.Window{Handle: 1, Exe: "note.exe"})
	focus(config.Window{Handle: 2, Class: "Frame", Pending: true})
	if _, err := k.Handle(pressEvent(key(keys.Digit1)), now); err != nil {
		t.Fatal(err)
	}
	k.ReplaceConfig(parseConfig(t, cfg+"[[app]]\nclass = \"Frame\"\nlayer = \"frame\"\n"))
	now = now.Add(100 * time.Millisecond)
	if err := k.Tick(now); err != nil {
		t.Fatal(err)
	}
	focus(config.Window{Handle: 1, Exe: "note.exe"})
	if got := k.State().ActiveLayer; got != "note" {
		t.Errorf("active layer = %q, want note", got)
	}
}

func TestReloadRemovingHiddenBaseKeepsDelayedLayerSwitch(t *testing.T) {
	t.Parallel()

	const cfg = `
default = "base"
[global.remaps]
1 = [{ delay = "100ms" }, { layer-switch = "manual" }]
[base]
[note]
[frame]
[manual]
[[app]]
exe = "note.exe"
layer = "note"
[[app]]
class = "Frame"
layer = "frame"
`
	for _, tc := range []struct {
		name       string
		window     config.Window
		wantBefore string
	}{
		{"identified application", config.Window{Handle: 1, Exe: "note.exe"}, "note"},
		{"pending application", config.Window{Handle: 1, Class: "Frame", Pending: true}, "frame"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			initial := strings.Replace(cfg, "[base]\n", "2 = { layer-switch = \"old\" }\n[base]\n[old]\n", 1)
			k := keyboard.NewSimulatedKeyboard(parseConfig(t, initial), new(recordingOutput))
			var now time.Time
			if _, err := k.Handle(pressEvent(key(keys.Digit2)), now); err != nil {
				t.Fatal(err)
			}
			if err := k.SetApplication(tc.window, now); err != nil {
				t.Fatal(err)
			}
			if _, err := k.Handle(pressEvent(key(keys.Digit1)), now); err != nil {
				t.Fatal(err)
			}
			k.ReplaceConfig(parseConfig(t, cfg))
			if got := k.State().ActiveLayer; got != tc.wantBefore {
				t.Errorf("active layer before the delay = %q, want %q", got, tc.wantBefore)
			}
			if err := k.Tick(now.Add(100 * time.Millisecond)); err != nil {
				t.Fatal(err)
			}
			if got := k.State().ActiveLayer; got != "manual" {
				t.Errorf("active layer after the delay = %q, want manual", got)
			}
		})
	}
}

func TestReloadRemovingManualLayerOfPending(t *testing.T) {
	t.Parallel()

	const cfg = `
default = "base"
[base]
[frame]
[[app]]
class = "Frame"
layer = "frame"
`
	k := keyboard.NewSimulatedKeyboard(parseConfig(t, cfg+"[old]\n[global.remaps]\n1 = { layer-switch = \"old\" }\n"), new(recordingOutput))
	if err := k.SetApplication(config.Window{Handle: 1, Class: "Frame", Pending: true}, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if _, err := k.Handle(pressEvent(key(keys.Digit1)), time.Time{}); err != nil {
		t.Fatal(err)
	}
	if got := k.State().ActiveLayer; got != "old" {
		t.Errorf("active layer before the reload = %q, want old", got)
	}
	k.ReplaceConfig(parseConfig(t, cfg))
	if got := k.State().ActiveLayer; got != "frame" {
		t.Errorf("active layer after the reload = %q, want frame", got)
	}
}

func TestReloadRemovingManualLayerKeptByPending(t *testing.T) {
	t.Parallel()

	const cfg = `
default = "base"
[base]
[frame]
[[app]]
class = "Frame"
layer = "frame"
`
	k := keyboard.NewSimulatedKeyboard(parseConfig(t, cfg+"[old]\n[global.remaps]\n1 = { layer-switch = \"old\" }\n"), new(recordingOutput))
	focus := func(window config.Window) {
		if err := k.SetApplication(window, time.Time{}); err != nil {
			t.Fatal(err)
		}
	}
	expectLayer := func(when, want string) {
		t.Helper()
		if got := k.State().ActiveLayer; got != want {
			t.Errorf("active layer %s = %q, want %q", when, got, want)
		}
	}
	focus(config.Window{Handle: 1, Exe: "a.exe", Class: "Frame"})
	if _, err := k.Handle(pressEvent(key(keys.Digit1)), time.Time{}); err != nil {
		t.Fatal(err)
	}
	focus(config.Window{Handle: 2, Class: "Frame", Pending: true})
	expectLayer("before the reload", "old")
	k.ReplaceConfig(parseConfig(t, cfg))
	expectLayer("after the reload", "frame")
	focus(config.Window{Handle: 2, Exe: "b.exe", Class: "Frame"})
	expectLayer("after identification", "frame")
}

func TestApplicationLayerIgnoresInvalidEntries(t *testing.T) {
	t.Parallel()

	cfg := parseConfig(t, "default = 'base'\n[base]\n[other]\n")
	cfg.Apps = []config.App{
		{Any: []config.Conditions{{Exe: config.Condition{Pattern: "firefox.exe"}}}, Layer: "missing"},
		{Layer: "other"},
		{
			Any:   []config.Conditions{{Exe: config.Condition{Pattern: "firefox.exe"}}},
			Not:   []config.Conditions{{}},
			Layer: "other",
		},
		{Any: []config.Conditions{{Title: config.Condition{Pattern: "(", Regex: true}}}, Layer: "other"},
	}
	k := keyboard.NewSimulatedKeyboard(cfg, new(recordingOutput))
	if err := k.SetApplication(config.Window{Exe: "firefox.exe"}, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if got := k.State().ActiveLayer; got != "base" {
		t.Errorf("active layer = %q, want base", got)
	}
}

func TestSetApplicationWithPartialWindowInformation(t *testing.T) {
	t.Parallel()

	cfg := parseConfig(t, `
default = "base"
[base]
[typing]
[frame]

[[app]]
class = "Frame"
layer = "frame"

[[app]]
not = { class = "Console" }
layer = "typing"
`)
	for _, tc := range []struct {
		window config.Window
		layer  string
	}{
		{config.Window{}, "base"},
		{config.Window{Handle: 1}, "typing"},
		{config.Window{Class: "Frame", Pending: true}, "frame"},
	} {
		k := keyboard.NewSimulatedKeyboard(cfg, new(recordingOutput))
		if err := k.SetApplication(tc.window, time.Time{}); err != nil {
			t.Fatal(err)
		}
		if got := k.State().ActiveLayer; got != tc.layer {
			t.Errorf("active layer for window %+v = %q, want %q", tc.window, got, tc.layer)
		}
	}
}

func TestSetApplicationAfterExit(t *testing.T) {
	t.Parallel()

	k := keyboard.NewSimulatedKeyboard(parseConfig(t, `
default = "base"
[base]
[firefox]
[[app]]
exe = "firefox.exe"
layer = "firefox"
`), new(recordingOutput))
	k.RequestExit()
	if err := k.SetApplication(config.Window{Exe: "firefox.exe"}, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if got := k.State().ActiveLayer; got != "base" {
		t.Errorf("active layer = %q, want base", got)
	}
}
