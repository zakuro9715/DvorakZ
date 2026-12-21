package keyboard

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/keys"
)

func TestCompileTapsAndHelpers(t *testing.T) {
	t.Parallel()

	a := keys.Key{ScanCode: keys.A}
	b := keys.Key{ScanCode: keys.B}
	c := keys.Key{ScanCode: keys.C}

	if got := compileTaps(nil, nil, nil, config.ActionScope{}); got != nil {
		t.Fatalf("compileTaps(nil, nil) = %#v, want nil", got)
	}
	if got := compileTaps(config.Taps{
		config.NewTapBinding([]keys.Chord{keys.NewChord(a)}, config.NewKeyBinding(b), 0),
		config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(keys.Key{})}, config.NewKeyBinding(b), 0),
	}, nil, nil, config.ActionScope{}); got != nil {
		t.Fatalf("compileTaps(invalid) = %#v, want nil", got)
	}

	// Duplicate sequences overwrite, non-positive timeout defaults, edges sort by specificity.
	root := compileTaps(config.Taps{
		{Sequence: []keys.Chord{keys.NewChord(a), keys.NewChord(b)}, Target: config.NewKeyBinding(c), Timeout: 0},
		{Sequence: []keys.Chord{keys.NewChord(a), keys.NewChord(b)}, Target: config.NewKeyBinding(a), Timeout: 100 * time.Millisecond},
		config.NewTapBinding([]keys.Chord{keys.NewChord(a, keys.ModCtrl), keys.NewChord(b)}, config.NewKeyBinding(c), 150*time.Millisecond),
		config.NewTapBinding([]keys.Chord{keys.NewChord(a, keys.ModLeftCtrl), keys.NewChord(b)}, config.NewKeyBinding(c), 150*time.Millisecond),
		config.NewTapBinding([]keys.Chord{keys.NewChord(a, keys.ModLeftShift), keys.NewChord(b)}, config.NewKeyBinding(c), 150*time.Millisecond),
		config.NewTapBinding([]keys.Chord{keys.NewChord(a, keys.ModCtrl, keys.ModShift), keys.NewChord(b)}, config.NewKeyBinding(c), 150*time.Millisecond),
	}, nil, nil, config.ActionScope{})
	if root == nil || len(root.children[a]) != 5 {
		t.Fatalf("root.children[a] = %#v, want 5 sorted edges", root)
	}
	edges := root.children[a]
	wantMods := []keys.Modifiers{
		keys.ModCtrl | keys.ModShift,
		keys.ModLeftCtrl,
		keys.ModLeftShift,
		keys.ModCtrl,
		0,
	}
	for i, mod := range wantMods {
		if edges[i].modifiers != mod {
			t.Errorf("edges[%d].modifiers = %#x, want %#x", i, edges[i].modifiers, mod)
		}
	}
	if edges[4].child.children[b][0].child.rule.timeout != 100*time.Millisecond {
		t.Errorf("overwritten rule timeout = %v, want 100ms", edges[4].child.children[b][0].child.rule.timeout)
	}

	if root.isModifierForNextEdge(a, 0, 0) {
		t.Error("non-modifier key should return false in isModifierForNextEdge")
	}
	if root.isModifierForNextEdge(keys.Key{ScanCode: keys.LeftAlt}, 0, 0) {
		t.Error("unrelated modifier should return false in isModifierForNextEdge")
	}
}

func TestTapTrackerStaleTimeoutCancelAndChainedReplay(t *testing.T) {
	t.Parallel()

	a := keys.Key{ScanCode: keys.A}
	b := keys.Key{ScanCode: keys.B}
	c := keys.Key{ScanCode: keys.C}
	d := keys.Key{ScanCode: keys.D}
	x := keys.Key{ScanCode: keys.X}
	y := keys.Key{ScanCode: keys.Y}
	z := keys.Key{ScanCode: keys.Z}
	shift := keys.Key{ScanCode: keys.LeftShift}

	var now time.Time
	cfg := config.NewConfig("", config.NewLayer(nil, nil, nil, config.Taps{
		config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(b), keys.NewChord(c)}, config.NewKeyBinding(x), 150*time.Millisecond),
		config.NewTapBinding([]keys.Chord{keys.NewChord(b), keys.NewChord(d)}, config.NewKeyBinding(y), 200*time.Millisecond),
		config.NewTapBinding([]keys.Chord{keys.NewChord(c), keys.NewChord(z)}, config.NewKeyBinding(z), 150*time.Millisecond),
		config.NewTapBinding([]keys.Chord{keys.NewChord(d), keys.NewChord(a, keys.ModShift)}, config.NewKeyBinding(x), 200*time.Millisecond),
		config.NewTapBinding([]keys.Chord{keys.NewChord(shift), keys.NewChord(shift)}, config.NewKeyBinding(x), 200*time.Millisecond),
	}, nil), nil)

	out := &testOutput{}
	k := NewSimulatedKeyboard(cfg, out)

	// 1. Shift press passes through transparently while waiting for S-a edge (within 50ms), and shift self-tap matches direct child.
	if _, err := k.Handle(Event{Key: d, Kind: Press}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := k.Handle(Event{Key: d, Kind: Release}, now); err != nil {
		t.Fatal(err)
	}
	now = now.Add(50 * time.Millisecond)
	if _, err := k.Handle(Event{Key: shift, Kind: Press}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := k.Handle(Event{Key: shift, Kind: Release}, now); err != nil {
		t.Fatal(err)
	}
	now = now.Add(200 * time.Millisecond)
	if err := k.Tick(now); err != nil {
		t.Fatalf("unexpected Tick error: %v", err)
	}
	// Direct child modifier tap: "shift shift" -> x (exercises isModifierForNextEdge direct match).
	if _, err := k.Handle(Event{Key: shift, Kind: Press}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := k.Handle(Event{Key: shift, Kind: Release}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := k.Handle(Event{Key: shift, Kind: Press}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := k.Handle(Event{Key: shift, Kind: Release}, now); err != nil {
		t.Fatal(err)
	}

	// 2. Chained timeout: a at t=0, b at t=100ms, tick at t=250ms -> a flushes, b still has 50ms remaining!
	now = time.Time{}
	out.events = nil
	for _, ev := range []Event{{Key: a, Kind: Press}, {Key: a, Kind: Release}} {
		if _, err := k.Handle(ev, now); err != nil {
			t.Fatal(err)
		}
	}
	now = now.Add(100 * time.Millisecond)
	for _, ev := range []Event{{Key: b, Kind: Press}, {Key: b, Kind: Release}} {
		if _, err := k.Handle(ev, now); err != nil {
			t.Fatal(err)
		}
	}
	now = now.Add(150 * time.Millisecond) // t = 250ms
	if err := k.Tick(now); err != nil {
		t.Fatal(err)
	}
	if want := []Event{{Key: a, Kind: Press}, {Key: a, Kind: Release}}; !slices.Equal(out.events, want) {
		t.Fatalf("after 1st timeout events = %v, want %v", out.events, want)
	}
	now = now.Add(60 * time.Millisecond) // t = 310ms
	if err := k.Tick(now); err != nil {
		t.Fatal(err)
	}
	if want := []Event{{Key: a, Kind: Press}, {Key: a, Kind: Release}, {Key: b, Kind: Press}, {Key: b, Kind: Release}}; !slices.Equal(out.events, want) {
		t.Fatalf("after 2nd timeout events = %v, want %v", out.events, want)
	}

	// 3. Stale deadline cleared after ReplaceConfig while key held in globalTap.
	if _, err := k.Handle(Event{Key: a, Kind: Press}, now); err != nil {
		t.Fatal(err)
	}
	k.ReplaceConfig(cfg) // Cancels tracker and marks held key released.
	if _, ok := k.NextDeadline(); ok {
		t.Fatal("expected no deadline after ReplaceConfig")
	}
	if err := k.Tick(now.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if disp, err := k.Handle(Event{Key: a, Kind: Release}, now); disp != Consume || err != nil {
		t.Fatalf("release after ReplaceConfig = (%t, %v), want (Consume, nil)", disp, err)
	}
}

func TestTapTrackerCancelImmediate(t *testing.T) {
	t.Parallel()

	a := keys.Key{ScanCode: keys.A}
	b := keys.Key{ScanCode: keys.B}
	c := keys.Key{ScanCode: keys.C}
	z := keys.Key{ScanCode: keys.Z}
	var now time.Time
	cfg := config.NewConfig("", config.NewLayer(nil, nil, nil, config.Taps{
		config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(b)}, config.NewKeyBinding(c), 200*time.Millisecond),
	}, config.TapDances{
		config.NewTapDanceBinding([]keys.Chord{keys.NewChord(c), keys.NewChord(c)}, []config.Binding{config.NewKeyBinding(c), config.NewKeyBinding(z)}, 150*time.Millisecond),
	}), nil)
	k := NewSimulatedKeyboard(cfg, new(testOutput))

	// cancelImmediateTapTrackers does NOT cancel a buffered tap tracker when another key repeats.
	if _, err := k.Handle(Event{Key: z, Kind: Press}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := k.Handle(Event{Key: a, Kind: Press}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := k.Handle(Event{Key: a, Kind: Release}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := k.Handle(Event{Key: z, Kind: Press}, now); err != nil {
		t.Fatal(err)
	}
	if k.taps[tapStageGlobal].node == nil {
		t.Fatal("buffered tap tracker should not be canceled by repeating another key")
	}
	if _, err := k.Handle(Event{Key: z, Kind: Release}, now); err != nil {
		t.Fatal(err)
	}
	if err := k.ReleaseAll(); err != nil {
		t.Fatal(err)
	}

	// cancelImmediateTapTrackers DOES cancel an immediate tap-dance tracker when another held key repeats.
	if _, err := k.Handle(Event{Key: z, Kind: Press}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := k.Handle(Event{Key: c, Kind: Press}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := k.Handle(Event{Key: c, Kind: Release}, now); err != nil {
		t.Fatal(err)
	}
	if k.taps[tapStageGlobal].node == nil {
		t.Fatal("expected immediate c tracker to be active")
	}
	if _, err := k.Handle(Event{Key: z, Kind: Press}, now); err != nil {
		t.Fatal(err)
	}
	if k.taps[tapStageGlobal].node != nil {
		t.Fatal("expected immediate tracker to be canceled by repeating another key")
	}
	if _, err := k.Handle(Event{Key: z, Kind: Release}, now); err != nil {
		t.Fatal(err)
	}
}

func TestTapReplayAndExpiredEdgeBranches(t *testing.T) {
	t.Parallel()

	a := keys.Key{ScanCode: keys.A}
	b := keys.Key{ScanCode: keys.B}
	c := keys.Key{ScanCode: keys.C}
	d := keys.Key{ScanCode: keys.D}
	e := keys.Key{ScanCode: keys.E}
	x := keys.Key{ScanCode: keys.X}
	y := keys.Key{ScanCode: keys.Y}

	// Replay chain: "a b d" + "b b c" -> input a, b, b, a (with 10ms gaps), then timeout.
	var now time.Time
	cfg := config.NewConfig("", config.NewLayer(nil, nil, nil, config.Taps{
		config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(b), keys.NewChord(d)}, config.NewKeyBinding(x), 100*time.Millisecond),
		config.NewTapBinding([]keys.Chord{keys.NewChord(b), keys.NewChord(b), keys.NewChord(c)}, config.NewKeyBinding(y), 100*time.Millisecond),
	}, nil), nil)
	out := &testOutput{}
	k := NewSimulatedKeyboard(cfg, out)

	for _, item := range []struct {
		key keys.Key
		dt  time.Duration
	}{
		{a, 0},
		{b, 10 * time.Millisecond},
		{b, 10 * time.Millisecond},
		{a, 10 * time.Millisecond},
	} {
		now = now.Add(item.dt)
		if _, err := k.Handle(Event{Key: item.key, Kind: Press}, now); err != nil {
			t.Fatal(err)
		}
		if _, err := k.Handle(Event{Key: item.key, Kind: Release}, now); err != nil {
			t.Fatal(err)
		}
	}
	now = now.Add(200 * time.Millisecond)
	if err := k.Tick(now); err != nil {
		t.Fatal(err)
	}

	// Force flush when tail is already expired.
	out.events = nil
	now = time.Time{}
	for _, ev := range []Event{{Key: a, Kind: Press}, {Key: a, Kind: Release}} {
		if _, err := k.Handle(ev, now); err != nil {
			t.Fatal(err)
		}
	}
	now = now.Add(50 * time.Millisecond)
	for _, ev := range []Event{{Key: b, Kind: Press}, {Key: b, Kind: Release}} {
		if _, err := k.Handle(ev, now); err != nil {
			t.Fatal(err)
		}
	}
	now = now.Add(120 * time.Millisecond)
	if err := k.flushAllTapTrackers(now); err != nil {
		t.Fatal(err)
	}
	want := []Event{
		{Key: a, Kind: Press},
		{Key: a, Kind: Release},
		{Key: b, Kind: Press},
		{Key: b, Kind: Release},
	}
	if !slices.Equal(out.events, want) {
		t.Errorf("forced flush events = %v, want %v", out.events, want)
	}

	// Skip expired edge in matchChild and chained replay mismatch error propagation.
	cfgEdge := config.NewConfig("", config.NewLayer(nil, nil, nil, config.Taps{
		config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(b), keys.NewChord(c)}, config.NewKeyBinding(x), 200*time.Millisecond),
		config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(b), keys.NewChord(a, keys.ModLeftCtrl)}, config.NewKeyBinding(x), 50*time.Millisecond),
		config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(b), keys.NewChord(x, keys.ModLeftCtrl)}, config.NewKeyBinding(x), 200*time.Millisecond),
		config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(b), keys.NewChord(a)}, config.NewKeyBinding(y), 200*time.Millisecond),
	}, nil), nil)
	kEdge := NewSimulatedKeyboard(cfgEdge, new(testOutput))
	now = time.Time{}
	ctrl := keys.Key{ScanCode: keys.LeftCtrl}
	_, _ = kEdge.Handle(Event{Key: a, Kind: Press}, now)
	_, _ = kEdge.Handle(Event{Key: a, Kind: Release}, now)
	now = now.Add(100 * time.Millisecond)
	_, _ = kEdge.Handle(Event{Key: b, Kind: Press}, now)
	_, _ = kEdge.Handle(Event{Key: b, Kind: Release}, now)
	now = now.Add(10 * time.Millisecond)
	_, _ = kEdge.Handle(Event{Key: ctrl, Kind: Press}, now)
	_, _ = kEdge.Handle(Event{Key: a, Kind: Press}, now)
	_, _ = kEdge.Handle(Event{Key: a, Kind: Release}, now)
	_, _ = kEdge.Handle(Event{Key: ctrl, Kind: Release}, now)
	_ = kEdge.flushAllTapTrackers(now)

	// Chained replay mismatch error and success paths.
	cfgChain := config.NewConfig("", config.NewLayer(nil, nil, nil, config.Taps{
		config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(b), keys.NewChord(c), keys.NewChord(d)}, config.NewKeyBinding(x), 200*time.Millisecond),
		config.NewTapBinding([]keys.Chord{keys.NewChord(b), keys.NewChord(d)}, config.NewKeyBinding(y), 200*time.Millisecond),
	}, nil), nil)
	outChainErr := &testOutput{failAt: 3, err: errors.New("chain fail")}
	kChainErr := NewSimulatedKeyboard(cfgChain, outChainErr)
	now = time.Time{}
	for _, key := range []keys.Key{a, b, c} {
		_, _ = kChainErr.Handle(Event{Key: key, Kind: Press}, now)
		_, _ = kChainErr.Handle(Event{Key: key, Kind: Release}, now)
	}
	if _, err := kChainErr.Handle(Event{Key: e, Kind: Press}, now); err == nil {
		t.Fatal("expected error during chained replay mismatch")
	}

	kChainOK := NewSimulatedKeyboard(cfgChain, new(testOutput))
	for _, key := range []keys.Key{a, b, c, e} {
		_, _ = kChainOK.Handle(Event{Key: key, Kind: Press}, now)
		_, _ = kChainOK.Handle(Event{Key: key, Kind: Release}, now)
	}

	// Terminal match error inside feedTapStageReplay.
	cfgReplayTermErr := config.NewConfig("", config.NewLayer(nil, nil, nil, config.Taps{
		config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(b), keys.NewChord(c), keys.NewChord(d)}, config.NewKeyBinding(x), 200*time.Millisecond),
		config.NewTapBinding([]keys.Chord{keys.NewChord(b), keys.NewChord(c)}, config.NewKeyBinding(y), 200*time.Millisecond),
	}, nil), nil)
	outRTE := &testOutput{failAt: 3, err: errors.New("replay terminal fail")}
	kRTE := NewSimulatedKeyboard(cfgReplayTermErr, outRTE)
	for _, key := range []keys.Key{a, b, c} {
		_, _ = kRTE.Handle(Event{Key: key, Kind: Press}, now)
		_, _ = kRTE.Handle(Event{Key: key, Kind: Release}, now)
	}
	if _, err := kRTE.Handle(Event{Key: e, Kind: Press}, now); err == nil {
		t.Fatal("expected error from terminal match inside feedTapStageReplay")
	}
}

func TestTapGlobalShortCircuitErrors(t *testing.T) {
	t.Parallel()

	a := keys.Key{ScanCode: keys.A}
	b := keys.Key{ScanCode: keys.B}
	c := keys.Key{ScanCode: keys.C}
	d := keys.Key{ScanCode: keys.D}
	e := keys.Key{ScanCode: keys.E}
	f := keys.Key{ScanCode: keys.F}
	ctrl := keys.Key{ScanCode: keys.LeftCtrl}
	sendErr := errors.New("send failed")

	// 1. handleGlobalShortCircuit flush error + activeModifiers change after globalTap flush.
	{
		cfg := config.NewConfig("", config.NewLayer(
			config.Actions{"act": config.NewSendKeysAction(keys.NewChord(d))},
			nil,
			config.Remaps{
				keys.NewChord(b):                   config.NewActionBinding("act"),
				keys.NewChord(c, keys.ModLeftCtrl): config.NewKeyBinding(d),
				keys.NewChord(c):                   config.NewKeyBinding(e),
			},
			config.Taps{
				config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(a)}, config.NewInlineActionBinding(config.NewKeysAction(keys.NewChord(ctrl))), 200*time.Millisecond),
			},
			nil,
		), nil)

		// Flush error during live global short-circuit.
		outErr := &testOutput{failAt: 1, err: sendErr}
		kErr := NewSimulatedKeyboard(cfg, outErr)
		_, _ = kErr.Handle(Event{Key: a, Kind: Press}, time.Time{})
		_, _ = kErr.Handle(Event{Key: a, Kind: Release}, time.Time{})
		if disp, err := kErr.Handle(Event{Key: b, Kind: Press}, time.Time{}); disp != PassThrough || !errors.Is(err, sendErr) {
			t.Fatalf("short-circuit flush err = (%t, %v), want (PassThrough, sendErr)", disp, err)
		}

		// Flush globalTap ("a a" -> hold ctrl) changes activeModifiers for c -> C-c = d!
		cfgOverlap := config.NewConfig("", config.NewLayer(
			config.Actions{"act": config.NewSendKeysAction(keys.NewChord(d))},
			nil,
			config.Remaps{
				keys.NewChord(c, keys.ModLeftCtrl): config.NewActionBinding("act"),
			},
			config.Taps{
				config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(a)}, config.NewInlineActionBinding(config.NewKeysAction(keys.NewChord(ctrl))), 200*time.Millisecond),
				config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(a), keys.NewChord(a)}, config.NewKeyBinding(e), 200*time.Millisecond),
			},
			nil,
		), nil)
		out2 := &testOutput{}
		k2 := NewSimulatedKeyboard(cfgOverlap, out2)
		for _, ev := range []Event{
			{Key: a, Kind: Press},
			{Key: a, Kind: Release},
			{Key: a, Kind: Press}, // buffered as lastMatchLen=2
			{Key: c, Kind: Press}, // short-circuit in global? No, C-c wasn't matched initially because ctrl wasn't held yet; if c itself is short-circuit or not:
		} {
			if _, err := k2.Handle(ev, time.Time{}); err != nil {
				t.Fatal(err)
			}
		}
		// Now test c when c has global remap "c = @act" AND "C-c = e":
		cfgShort := config.NewConfig("", config.NewLayer(
			config.Actions{
				"act1": config.NewSendKeysAction(keys.NewChord(d)),
				"act2": config.NewSendKeysAction(keys.NewChord(e)),
			},
			nil,
			config.Remaps{
				keys.NewChord(c):                   config.NewActionBinding("act1"),
				keys.NewChord(c, keys.ModLeftCtrl): config.NewActionBinding("act2"),
			},
			config.Taps{
				config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(a)}, config.NewInlineActionBinding(config.NewKeysAction(keys.NewChord(ctrl))), 200*time.Millisecond),
				config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(a), keys.NewChord(a)}, config.NewKeyBinding(f), 200*time.Millisecond),
			},
			nil,
		), nil)
		out3 := &testOutput{}
		k3 := NewSimulatedKeyboard(cfgShort, out3)
		for _, ev := range []Event{
			{Key: a, Kind: Press},
			{Key: a, Kind: Release},
			{Key: a, Kind: Press},
			{Key: c, Kind: Press},
		} {
			if _, err := k3.Handle(ev, time.Time{}); err != nil {
				t.Fatal(err)
			}
		}
		want := []Event{{Key: ctrl, Kind: Press}, {Key: ctrl, Kind: Release}, {Key: e, Kind: Press}, {Key: e, Kind: Release}}
		if !slices.Equal(out3.events, want) {
			t.Errorf("events = %v, want %v", out3.events, want)
		}
	}

	// 2. Re-resolve a global short circuit to a plain key after the flush.
	{
		cfg := config.NewConfig("", config.NewLayer(
			config.Actions{"act": config.NewSendKeysAction(keys.NewChord(d))},
			nil,
			config.Remaps{
				keys.NewChord(c):                   config.NewActionBinding("act"),
				keys.NewChord(c, keys.ModLeftCtrl): config.NewKeyBinding(e),
			},
			config.Taps{
				config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(a)}, config.NewInlineActionBinding(config.NewKeysAction(keys.NewChord(ctrl))), 200*time.Millisecond),
				config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(a), keys.NewChord(a)}, config.NewKeyBinding(f), 200*time.Millisecond),
			},
			nil,
		), nil)
		out := &testOutput{}
		k := NewSimulatedKeyboard(cfg, out)
		for _, ev := range []Event{
			{Key: a, Kind: Press},
			{Key: a, Kind: Release},
			{Key: a, Kind: Press},
			{Key: c, Kind: Press},
			{Key: c, Kind: Release},
			{Key: a, Kind: Release},
		} {
			if _, err := k.Handle(ev, time.Time{}); err != nil {
				t.Fatal(err)
			}
		}
		want := []Event{{Key: ctrl, Kind: Press}, {Key: ctrl, Kind: Release}, {Key: e, Kind: Press}, {Key: e, Kind: Release}, {Key: ctrl, Kind: Press}, {Key: ctrl, Kind: Release}}
		if !slices.Equal(out.events, want) {
			t.Errorf("events = %v, want %v", out.events, want)
		}
	}
}

func TestTapFlushErrorDetachesHeldPress(t *testing.T) {
	t.Parallel()

	a := keys.Key{ScanCode: keys.A}
	b := keys.Key{ScanCode: keys.B}
	c := keys.Key{ScanCode: keys.C}
	action := config.NewInlineActionBinding(config.NewSendKeysAction(keys.NewChord(c)))
	sendErr := errors.New("tap flush failed")
	for name, target := range map[string]config.Binding{
		"global action": action,
		"layer action":  config.NewKeyBinding(c),
	} {
		t.Run(name, func(t *testing.T) {
			global := config.NewLayer(nil, nil, nil, config.Taps{
				config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(a)}, target, 100*time.Millisecond),
				config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(a), keys.NewChord(a)}, config.NewKeyBinding(c), 100*time.Millisecond),
			})
			base := config.NewLayer(nil, nil, config.Remaps{keys.NewChord(c): action}, config.Taps{
				config.NewTapBinding([]keys.Chord{keys.NewChord(b), keys.NewChord(b)}, config.NewKeyBinding(c), time.Second),
			})
			cfg := config.NewConfig("base", global, map[string]config.Layer{"base": base})
			var now time.Time
			out := &testOutput{failAt: 1, err: sendErr}
			k := NewSimulatedKeyboard(cfg, out)
			for _, ev := range []Event{
				{Key: b, Kind: Press},
				{Key: b, Kind: Release},
				{Key: a, Kind: Press},
				{Key: a, Kind: Release},
				{Key: a, Kind: Press},
			} {
				if _, err := k.Handle(ev, now); err != nil {
					t.Fatal(err)
				}
			}
			now = now.Add(100 * time.Millisecond)
			if err := k.Tick(now); !errors.Is(err, sendErr) {
				t.Fatalf("timeout error = %v, want %v", err, sendErr)
			}
			if p := k.pressed[a]; p == nil || p.tapEntry != nil || !p.released {
				t.Fatalf("failed tap retained a buffered press: %+v", p)
			}
			for _, kind := range []EventKind{Press, Release} {
				if disp, err := k.Handle(Event{Key: a, Kind: kind}, time.Time{}); disp != Consume || err != nil {
					t.Fatalf("Handle(%v) = (%t, %v), want Consume, nil", kind, disp, err)
				}
			}
			if len(out.events) != 1 {
				t.Fatalf("output = %v, want only the failed send", out.events)
			}
		})
	}
}

func TestRepeatStopsWhenBufferedPressCannotAdvance(t *testing.T) {
	t.Parallel()

	k := NewSimulatedKeyboard(config.Config{}, new(testOutput))
	a := keys.Key{ScanCode: keys.A}
	p := &keyPress{tapStage: tapStageGlobal}
	p.tapEntry = &bufferedTap{res: keyResolution{trigger: a}, press: p}
	k.pressed[a] = p

	if disp, err := k.Handle(Event{Key: a, Kind: Press}, time.Time{}); disp != Consume || err != nil {
		t.Fatalf("repeat = (%t, %v), want Consume, nil", disp, err)
	}
}

func TestTapLayerTransitionsAndAsyncErrors(t *testing.T) {
	t.Parallel()

	a := keys.Key{ScanCode: keys.A}
	b := keys.Key{ScanCode: keys.B}
	c := keys.Key{ScanCode: keys.C}
	d := keys.Key{ScanCode: keys.D}
	e := keys.Key{ScanCode: keys.E}
	f := keys.Key{ScanCode: keys.F}
	g := keys.Key{ScanCode: keys.G}
	sendErr := errors.New("send failed")

	// 3. Layer short-circuit flush error, layer change after flush, and release/commitLayers flush errors.
	{
		cfg := config.NewConfig("base", config.NewLayer(
			config.Actions{
				"toggle-nav": config.NewLayerToggleAction("nav"),
				"switch-nav": config.NewLayerSwitchAction("nav"),
			},
			nil,
			config.Remaps{
				keys.NewChord(g): config.NewActionBinding("toggle-nav"),
			},
			nil,
			nil,
		), map[string]config.Layer{
			"base": config.NewLayer(nil, nil, config.Remaps{
				keys.NewChord(f): config.NewActionBinding("switch-nav"),
			}, nil, nil),
			"nav": config.NewLayer(
				config.Actions{"act": config.NewSendKeysAction(keys.NewChord(d))},
				nil,
				config.Remaps{
					keys.NewChord(b): config.NewActionBinding("act"),
				},
				config.Taps{
					config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(a)}, config.NewInlineActionBinding(config.NewLayerSwitchAction("base")), 200*time.Millisecond),
					config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(a), keys.NewChord(a)}, config.NewKeyBinding(e), 200*time.Millisecond),
					config.NewTapBinding([]keys.Chord{keys.NewChord(c), keys.NewChord(c)}, config.NewKeyBinding(e), 200*time.Millisecond),
				},
				nil,
			),
		})

		// Layer switch inside layerTap flush changes resolvedLayerName during handleLayerShortCircuit.
		out := &testOutput{}
		k := NewSimulatedKeyboard(cfg, out)
		for _, ev := range []Event{
			{Key: f, Kind: Press},
			{Key: f, Kind: Release}, // Switch base -> nav (no toggle held).
			{Key: a, Kind: Press},
			{Key: a, Kind: Release},
			{Key: a, Kind: Press},
			{Key: a, Kind: Release},
		} {
			if _, err := k.Handle(ev, time.Time{}); err != nil {
				t.Fatal(err)
			}
		}
		// b is @act on nav, but flushing "a a" switches to base where b is PassThrough.
		if disp, err := k.Handle(Event{Key: b, Kind: Press}, time.Time{}); disp != PassThrough || err != nil {
			t.Fatalf("b after layer switch = (%t, %v), want (PassThrough, nil)", disp, err)
		}
		if _, err := k.Handle(Event{Key: b, Kind: Release}, time.Time{}); err != nil {
			t.Fatal(err)
		}
		if len(out.events) != 0 {
			t.Errorf("events = %v, want none", out.events)
		}

		// Flush error on toggle release and on handleLayerShortCircuit.
		outFail := &testOutput{failAt: 1, err: sendErr}
		kFail := NewSimulatedKeyboard(cfg, outFail)
		_, _ = kFail.Handle(Event{Key: g, Kind: Press}, time.Time{})
		_, _ = kFail.Handle(Event{Key: c, Kind: Press}, time.Time{})
		_, _ = kFail.Handle(Event{Key: c, Kind: Release}, time.Time{})
		if _, err := kFail.Handle(Event{Key: b, Kind: Press}, time.Time{}); !errors.Is(err, sendErr) {
			t.Fatalf("handleLayerShortCircuit flush err = %v, want sendErr", err)
		}

		outFailRel := &testOutput{failAt: 1, err: sendErr}
		kFailRel := NewSimulatedKeyboard(cfg, outFailRel)
		_, _ = kFailRel.Handle(Event{Key: g, Kind: Press}, time.Time{})
		_, _ = kFailRel.Handle(Event{Key: c, Kind: Press}, time.Time{})
		_, _ = kFailRel.Handle(Event{Key: c, Kind: Release}, time.Time{})
		if _, err := kFailRel.Handle(Event{Key: g, Kind: Release}, time.Time{}); !errors.Is(err, sendErr) {
			t.Fatalf("toggle release flush err = %v, want sendErr", err)
		}

		// commitLayers error on executeLivePlan (switch to nav fails or switch back when layerTap active).
		outFailCommit := &testOutput{failAt: 1, err: sendErr}
		kFailCommit := NewSimulatedKeyboard(cfg, outFailCommit)
		_, _ = kFailCommit.Handle(Event{Key: g, Kind: Press}, time.Time{})
		_, _ = kFailCommit.Handle(Event{Key: c, Kind: Press}, time.Time{})
		_, _ = kFailCommit.Handle(Event{Key: c, Kind: Release}, time.Time{})
		if _, err := kFailCommit.Handle(Event{Key: f, Kind: Press}, time.Time{}); !errors.Is(err, sendErr) {
			t.Fatalf("commitLayers flush err = %v, want sendErr", err)
		}
		// Now layerTap wasn't cleared if flush failed? Actually resetTapTracker ran before flush error, so check continueToLayerStage layer mismatch path separately if needed.
	}

	// 4. executeSyntheticPlan errors, Tick timeout error, repeat flush error, global->layer flush error, PauseAction error.
	{
		ctrl := keys.Key{ScanCode: keys.LeftCtrl}
		var now time.Time
		cfg := config.NewConfig("", config.NewLayer(
			config.Actions{
				"pause-act": config.NewPauseAction(),
				"delayed": config.NewMultiAction(
					config.NewDelayAction(10*time.Millisecond),
					config.NewSendKeysAction(keys.NewChord(d)),
				),
				"switch": config.NewLayerSwitchAction("other"),
			},
			nil,
			config.Remaps{
				keys.NewChord(a, keys.ModLeftCtrl): config.NewKeyBinding(e),
				keys.NewChord(b):                   config.NewKeyBinding(c),
			},
			config.Taps{
				config.NewTapBinding([]keys.Chord{keys.NewChord(c, keys.ModLeftCtrl), keys.NewChord(c)}, config.NewKeyBinding(d), 100*time.Millisecond),
				config.NewTapBinding([]keys.Chord{keys.NewChord(d), keys.NewChord(d)}, config.NewActionBinding("delayed"), 100*time.Millisecond),
				config.NewTapBinding([]keys.Chord{keys.NewChord(e), keys.NewChord(e)}, config.NewActionBinding("switch"), 100*time.Millisecond),
			},
			nil,
		), map[string]config.Layer{
			"other": config.NewLayer(nil, nil, nil, config.Taps{
				config.NewTapBinding([]keys.Chord{keys.NewChord(f), keys.NewChord(f)}, config.NewKeyBinding(g), 100*time.Millisecond),
			}, nil),
		})

		// Timeout Send error returns from Tick.
		outTimeoutErr := &testOutput{err: sendErr}
		kTimeout := NewSimulatedKeyboard(cfg, outTimeoutErr)
		_, _ = kTimeout.Handle(Event{Key: ctrl, Kind: Press}, now)
		_, _ = kTimeout.Handle(Event{Key: c, Kind: Press}, now)
		_, _ = kTimeout.Handle(Event{Key: c, Kind: Release}, now)
		_, _ = kTimeout.Handle(Event{Key: ctrl, Kind: Release}, now)
		now = now.Add(150 * time.Millisecond)
		if err := kTimeout.Tick(now); !errors.Is(err, sendErr) {
			t.Fatalf("Tick timeout err = %v, want sendErr", err)
		}

		// Repeat flush error when key held in tapTracker.
		outRepErr := &testOutput{err: sendErr}
		kRep := NewSimulatedKeyboard(cfg, outRepErr)
		_, _ = kRep.Handle(Event{Key: d, Kind: Press}, now)
		if _, err := kRep.Handle(Event{Key: d, Kind: Press}, now); !errors.Is(err, sendErr) {
			t.Fatalf("repeat flush err = %v, want sendErr", err)
		}

		// ReleaseAll during pending tap and PauseAction flush error.
		cfgPause := config.NewConfig("", config.NewLayer(
			config.Actions{"pause-after": config.NewMultiAction(config.NewDelayAction(10*time.Millisecond), config.NewPauseAction())},
			nil,
			config.Remaps{keys.NewChord(b): config.NewActionBinding("pause-after")},
			config.Taps{
				config.NewTapBinding([]keys.Chord{keys.NewChord(d), keys.NewChord(d)}, config.NewKeyBinding(e), 100*time.Millisecond),
			},
			nil,
		), nil)
		outPauseErr := &testOutput{err: sendErr}
		kPause := NewSimulatedKeyboard(cfgPause, outPauseErr)
		now = time.Time{}
		_, _ = kPause.Handle(Event{Key: b, Kind: Press}, now)
		now = now.Add(5 * time.Millisecond)
		_, _ = kPause.Handle(Event{Key: d, Kind: Press}, now)
		_, _ = kPause.Handle(Event{Key: d, Kind: Release}, now)
		now = now.Add(5 * time.Millisecond)
		if err := kPause.Tick(now); !errors.Is(err, sendErr) {
			t.Fatalf("PauseAction flush err = %v, want sendErr", err)
		}
	}
}

func TestTapSyntheticFailureAndDelayBranches(t *testing.T) {
	t.Parallel()

	a := keys.Key{ScanCode: keys.A}
	b := keys.Key{ScanCode: keys.B}
	c := keys.Key{ScanCode: keys.C}
	d := keys.Key{ScanCode: keys.D}
	e := keys.Key{ScanCode: keys.E}
	f := keys.Key{ScanCode: keys.F}
	g := keys.Key{ScanCode: keys.G}
	ctrl := keys.Key{ScanCode: keys.LeftCtrl}
	sendErr := errors.New("send failed")

	// 5. executeSyntheticPlan failure branches: suppressModifiers, acquireKeys(extraModKeys), runStepsFrom, releaseSuppressedPresses, stillHeld delay.
	{
		var now time.Time
		// Trigger synthetic C-c timeout with ctrl released while C-c maps to "e" in global.remaps?
		// Wait: if "c c" is in global.taps and "C-c = e" in layer.remaps, then flushing "c" (with remainingMod=ModLeftCtrl) runs layer.remaps C-c = e (suppressMods=ModLeftCtrl)!
		cfg := config.NewConfig("base", config.NewLayer(
			config.Actions{
				"delayed": config.NewMultiAction(config.NewDelayAction(10*time.Millisecond), config.NewSendKeysAction(keys.NewChord(g))),
			},
			nil,
			nil,
			config.Taps{
				config.NewTapBinding([]keys.Chord{keys.NewChord(c, keys.ModLeftCtrl), keys.NewChord(c)}, config.NewKeyBinding(d), 100*time.Millisecond),
				config.NewTapBinding([]keys.Chord{keys.NewChord(e), keys.NewChord(e)}, config.NewActionBinding("delayed"), 100*time.Millisecond),
				config.NewTapBinding([]keys.Chord{keys.NewChord(e), keys.NewChord(e), keys.NewChord(e)}, config.NewKeyBinding(f), 100*time.Millisecond),
				config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(a)}, config.NewKeyBinding(f), 100*time.Millisecond),
			},
			nil,
		), map[string]config.Layer{
			"base": config.NewLayer(nil, nil, config.Remaps{
				keys.NewChord(c, keys.ModLeftCtrl): config.NewKeyBinding(e),
			}, nil, nil),
		})

		// suppressModifiers error in executeSyntheticPlan when ctrl is held and C-c flushes (1: ctrl:up inside suppressModifiers).
		outSup := &testOutput{failAt: 1, err: sendErr}
		kSup := NewSimulatedKeyboard(cfg, outSup)
		_, _ = kSup.Handle(Event{Key: ctrl, Kind: Press}, now)
		_, _ = kSup.Handle(Event{Key: c, Kind: Press}, now)
		if _, err := kSup.Handle(Event{Key: a, Kind: Press}, now); !errors.Is(err, sendErr) {
			t.Fatalf("suppressModifiers err = %v, want sendErr", err)
		}

		// runStepsFrom error in executeSyntheticPlan (fail on step key press).
		outStep := &testOutput{failAt: 1, err: sendErr}
		kStep := NewSimulatedKeyboard(cfg, outStep)
		_, _ = kStep.Handle(Event{Key: a, Kind: Press}, now)
		if _, err := kStep.Handle(Event{Key: b, Kind: Press}, now); !errors.Is(err, sendErr) {
			t.Fatalf("runStepsFrom synthetic err = %v, want sendErr", err)
		}

		// acquireKeys(extraModKeys) error when flushing released C-c with unknown/unmapped C-c.
		cfgModErr := config.NewConfig("", config.NewLayer(nil, nil, nil, config.Taps{
			config.NewTapBinding([]keys.Chord{keys.NewChord(c, keys.ModLeftCtrl), keys.NewChord(c)}, config.NewKeyBinding(d), 100*time.Millisecond),
		}, nil), nil)
		outModErr := &testOutput{failAt: 3, err: sendErr} // 1: ctrl down (passthrough), 2: ctrl up (passthrough), 3: ctrl down (extraModKeys)
		kModErr := NewSimulatedKeyboard(cfgModErr, outModErr)
		_, _ = kModErr.Handle(Event{Key: ctrl, Kind: Press}, now)
		_, _ = kModErr.Handle(Event{Key: c, Kind: Press}, now)
		_, _ = kModErr.Handle(Event{Key: c, Kind: Release}, now)
		_, _ = kModErr.Handle(Event{Key: ctrl, Kind: Release}, now)
		if _, err := kModErr.Handle(Event{Key: b, Kind: Press}, now); !errors.Is(err, sendErr) {
			t.Fatalf("acquireKeys(extraModKeys) err = %v, want sendErr", err)
		}

		// releaseSuppressedPresses error in executeSyntheticPlan: hold C-c (suppresses ctrl via layer.remaps C-c=e? Wait: C-a isn't suppressing; put C-b=d in base.remaps).
		cfgRoll := config.NewConfig("base", config.NewLayer(nil, nil, nil, config.Taps{
			config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(a)}, config.NewKeyBinding(f), 100*time.Millisecond),
		}, nil), map[string]config.Layer{
			"base": config.NewLayer(nil, nil, config.Remaps{
				keys.NewChord(b, keys.ModLeftCtrl): config.NewKeyBinding(d),
			}, nil, nil),
		})
		outRoll := &testOutput{failAt: 3, err: sendErr} // 1: ctrl:up, 2: d:down, 3: d:up (releaseSuppressedPresses on flush of a)
		kRoll := NewSimulatedKeyboard(cfgRoll, outRoll)
		_, _ = kRoll.Handle(Event{Key: ctrl, Kind: Press}, now)
		_, _ = kRoll.Handle(Event{Key: b, Kind: Press}, now)
		_, _ = kRoll.Handle(Event{Key: ctrl, Kind: Release}, now)
		_, _ = kRoll.Handle(Event{Key: a, Kind: Press}, now)
		if _, err := kRoll.Handle(Event{Key: c, Kind: Press}, now); !errors.Is(err, sendErr) {
			t.Fatalf("releaseSuppressedPresses synthetic err = %v, want sendErr", err)
		}

		// Delayed action fired while 2nd tap already released (`!stillHeld && waiting`).
		outDelayRel := &testOutput{}
		kDelayRel := NewSimulatedKeyboard(cfg, outDelayRel)
		now = time.Time{}
		_, _ = kDelayRel.Handle(Event{Key: e, Kind: Press}, now)
		_, _ = kDelayRel.Handle(Event{Key: e, Kind: Release}, now)
		_, _ = kDelayRel.Handle(Event{Key: e, Kind: Press}, now)
		_, _ = kDelayRel.Handle(Event{Key: e, Kind: Release}, now)
		now = now.Add(150 * time.Millisecond)
		_ = kDelayRel.Tick(now) // Fires "e e" -> delayed while already released (`releasePending = true`)!
		now = now.Add(20 * time.Millisecond)
		_ = kDelayRel.Tick(now) // Delay finishes and releases cleanly.
		if want := []Event{{Key: g, Kind: Press}, {Key: g, Kind: Release}}; !slices.Equal(outDelayRel.events, want) {
			t.Errorf("released delayed events = %v, want %v", outDelayRel.events, want)
		}

		// Delayed action fired while 2nd tap still held (`stillHeld && waiting`).
		outDelay := &testOutput{}
		kDelay := NewSimulatedKeyboard(cfg, outDelay)
		now = time.Time{}
		_, _ = kDelay.Handle(Event{Key: e, Kind: Press}, now)
		_, _ = kDelay.Handle(Event{Key: e, Kind: Release}, now)
		_, _ = kDelay.Handle(Event{Key: e, Kind: Press}, now)
		now = now.Add(150 * time.Millisecond)
		_ = kDelay.Tick(now) // Fires "e e" -> delayed while e is still held!
		now = now.Add(20 * time.Millisecond)
		_ = kDelay.Tick(now) // Delay finishes while e held.
		if _, err := kDelay.Handle(Event{Key: e, Kind: Release}, now); err != nil {
			t.Fatal(err)
		}
		if want := []Event{{Key: g, Kind: Press}, {Key: g, Kind: Release}}; !slices.Equal(outDelay.events, want) {
			t.Errorf("stillHeld delayed events = %v, want %v", outDelay.events, want)
		}

		// Global.taps -> global.taps RemapKey target fired via timeout (isLive=false, !shortCircuit).
		cfgRemapTap := config.NewConfig("", config.NewLayer(nil, nil, nil, config.Taps{
			config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(a)}, config.NewKeyBinding(f), 100*time.Millisecond),
			config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(a), keys.NewChord(a)}, config.NewKeyBinding(g), 100*time.Millisecond),
		}, nil), nil)
		outRemap := &testOutput{}
		kRemap := NewSimulatedKeyboard(cfgRemapTap, outRemap)
		now = time.Time{}
		for _, ev := range []Event{
			{Key: a, Kind: Press},
			{Key: a, Kind: Release},
			{Key: a, Kind: Press},
			{Key: a, Kind: Release},
		} {
			if _, err := kRemap.Handle(ev, now); err != nil {
				t.Fatal(err)
			}
		}
		now = now.Add(150 * time.Millisecond)
		_ = kRemap.Tick(now)
		if want := []Event{{Key: f, Kind: Press}, {Key: f, Kind: Release}}; !slices.Equal(outRemap.events, want) {
			t.Errorf("timeout RemapKey target events = %v, want %v", outRemap.events, want)
		}

		// Global.taps short-circuit flushing layerTap with error.
		cfgGlobalOverLayer := config.NewConfig("base", config.NewLayer(
			config.Actions{"act": config.NewSendKeysAction(keys.NewChord(g))},
			nil,
			nil,
			config.Taps{
				config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(a)}, config.NewActionBinding("act"), 100*time.Millisecond),
			},
			nil,
		), map[string]config.Layer{
			"base": config.NewLayer(nil, nil, nil, config.Taps{
				config.NewTapBinding([]keys.Chord{keys.NewChord(b), keys.NewChord(b)}, config.NewKeyBinding(f), 100*time.Millisecond),
			}, nil),
		})
		outGL := &testOutput{failAt: 1, err: sendErr}
		kGL := NewSimulatedKeyboard(cfgGlobalOverLayer, outGL)
		_, _ = kGL.Handle(Event{Key: b, Kind: Press}, now)
		_, _ = kGL.Handle(Event{Key: b, Kind: Release}, now)
		_, _ = kGL.Handle(Event{Key: a, Kind: Press}, now)
		_, _ = kGL.Handle(Event{Key: a, Kind: Release}, now)
		if _, err := kGL.Handle(Event{Key: a, Kind: Press}, now); !errors.Is(err, sendErr) {
			t.Fatalf("global.taps flush layerTap err = %v, want sendErr", err)
		}
	}
}

func TestTapCrossStageAndDelayedSwitchBranches(t *testing.T) {
	t.Parallel()

	a := keys.Key{ScanCode: keys.A}
	b := keys.Key{ScanCode: keys.B}
	c := keys.Key{ScanCode: keys.C}
	d := keys.Key{ScanCode: keys.D}
	e := keys.Key{ScanCode: keys.E}
	f := keys.Key{ScanCode: keys.F}
	g := keys.Key{ScanCode: keys.G}
	sendErr := errors.New("send failed")

	// 6. Additional branches: global->layer held press re-attach, repeat marked released, resumePress layer-switch flushing layerTap, fallbackOrConsume synthetic error.
	{
		var now time.Time
		// global.taps "a b", layer.taps "a c" -> holding a, tapping x flushes a (stillHeld!) into layer.taps "a c" (`entry.press != nil` in attachBufferedPress).
		cfgCross := config.NewConfig("base", config.NewLayer(
			config.Actions{
				"delayed-switch": config.NewMultiAction(config.NewDelayAction(10*time.Millisecond), config.NewLayerSwitchAction("nav")),
			},
			nil,
			config.Remaps{keys.NewChord(f): config.NewActionBinding("delayed-switch")},
			config.Taps{
				config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(b)}, config.NewKeyBinding(g), 200*time.Millisecond),
				config.NewTapBinding([]keys.Chord{keys.NewChord(d), keys.NewChord(d)}, config.NewKeyBinding(e), 200*time.Millisecond),
				config.NewTapBinding([]keys.Chord{keys.NewChord(d), keys.NewChord(d), keys.NewChord(d)}, config.NewKeyBinding(g), 200*time.Millisecond),
			},
			nil,
		), map[string]config.Layer{
			"base": config.NewLayer(nil, nil, nil, config.Taps{
				config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(c)}, config.NewKeyBinding(e), 200*time.Millisecond),
				config.NewTapBinding([]keys.Chord{keys.NewChord(d), keys.NewChord(d)}, config.NewKeyBinding(e), 200*time.Millisecond),
			}, nil),
			"nav": config.NewLayer(nil, nil, nil, nil, nil),
		})
		outCross := &testOutput{}
		kCross := NewSimulatedKeyboard(cfgCross, outCross)
		_, _ = kCross.Handle(Event{Key: a, Kind: Press}, now)
		_, _ = kCross.Handle(Event{Key: c, Kind: Press}, now) // Mismatch in globalTap -> flushes a (still held!) -> enters layerTap "a c" -> matches c -> outputs e!
		_, _ = kCross.Handle(Event{Key: c, Kind: Release}, now)
		_, _ = kCross.Handle(Event{Key: a, Kind: Release}, now)
		if want := []Event{{Key: e, Kind: Press}, {Key: e, Kind: Release}}; !slices.Equal(outCross.events, want) {
			t.Errorf("cross-stage held press events = %v, want %v", outCross.events, want)
		}

		// Repeat on 1st held tap when 2nd tap is ALSO held as part of overlapping prefix ("d d" + "d d d"):
		// Wait: "d" 1st press cannot stay in k.pressed with same key if 2nd "d" is pressed without releasing 1st "d" (different physical key needed: e.g. "a b" + "a b c"!).
		cfgTwoKeys := config.NewConfig("", config.NewLayer(nil, nil, nil, config.Taps{
			config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(b)}, config.NewKeyBinding(e), 200*time.Millisecond),
			config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(b), keys.NewChord(c)}, config.NewKeyBinding(f), 200*time.Millisecond),
		}, nil), nil)
		kTwo := NewSimulatedKeyboard(cfgTwoKeys, new(testOutput))
		_, _ = kTwo.Handle(Event{Key: a, Kind: Press}, now)
		_, _ = kTwo.Handle(Event{Key: b, Kind: Press}, now)
		// Repeat a while both a and b are buffered (lastMatchLen=2 -> "a b" commits and marks 'a' released!).
		if disp, err := kTwo.Handle(Event{Key: a, Kind: Press}, now); disp != Consume || err != nil {
			t.Fatalf("repeat a after rollover match = (%t, %v)", disp, err)
		}
		_, _ = kTwo.Handle(Event{Key: a, Kind: Release}, now)
		_, _ = kTwo.Handle(Event{Key: b, Kind: Release}, now)

		// Repeat on 1st held tap in layer.taps (exercises trackerFor(tapStageLayer) and normal repeat continuation after flush).
		cfgLayerRep := config.NewConfig("base", config.NewLayer(nil, nil, nil, nil, nil), map[string]config.Layer{
			"base": config.NewLayer(nil, nil, nil, config.Taps{
				config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(a)}, config.NewKeyBinding(e), 200*time.Millisecond),
			}, nil),
		})
		outLR2 := &testOutput{}
		kLR2 := NewSimulatedKeyboard(cfgLayerRep, outLR2)
		_, _ = kLR2.Handle(Event{Key: a, Kind: Press}, now)
		if _, err := kLR2.Handle(Event{Key: a, Kind: Press}, now); err != nil {
			t.Fatal(err)
		}
		_, _ = kLR2.Handle(Event{Key: a, Kind: Release}, now)
		if want := []Event{{Key: a, Kind: Press}, {Key: a, Kind: Press}, {Key: a, Kind: Release}}; !slices.Equal(outLR2.events, want) {
			t.Errorf("layer tap repeat flush events = %v, want %v", outLR2.events, want)
		}

		// Global.taps (mute=true) held key repeats -> flushes globalTap into layerTap ("a c") -> nextP.tapEntry != nil -> flushes layerTap too!
		cfgGlobalToLayerRepeat := config.NewConfig("base", config.NewLayer(nil, nil, nil, config.Taps{
			config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(b)}, config.NewKeyBinding(e), 200*time.Millisecond),
		}, nil), map[string]config.Layer{
			"base": config.NewLayer(nil, nil, nil, config.Taps{
				config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(c)}, config.NewKeyBinding(f), 200*time.Millisecond),
			}, nil),
		})
		outGTLR := &testOutput{}
		kGTLR := NewSimulatedKeyboard(cfgGlobalToLayerRepeat, outGTLR)
		_, _ = kGTLR.Handle(Event{Key: a, Kind: Press}, now)
		if _, err := kGTLR.Handle(Event{Key: a, Kind: Press}, now); err != nil {
			t.Fatal(err)
		}
		_, _ = kGTLR.Handle(Event{Key: a, Kind: Release}, now)
		if want := []Event{{Key: a, Kind: Press}, {Key: a, Kind: Press}, {Key: a, Kind: Release}}; !slices.Equal(outGTLR.events, want) {
			t.Errorf("global->layer tap repeat flush events = %v, want %v", outGTLR.events, want)
		}

		// resumePress commitLayers flush of layerTap (error).
		cfgLayerResume := config.NewConfig("base", config.NewLayer(
			config.Actions{"delayed-switch": config.NewMultiAction(config.NewDelayAction(10*time.Millisecond), config.NewLayerSwitchAction("nav"))},
			nil,
			config.Remaps{keys.NewChord(f): config.NewActionBinding("delayed-switch")},
			nil,
			nil,
		), map[string]config.Layer{
			"base": config.NewLayer(nil, nil, nil, config.Taps{
				config.NewTapBinding([]keys.Chord{keys.NewChord(c), keys.NewChord(c)}, config.NewKeyBinding(e), 200*time.Millisecond),
			}, nil),
			"nav": config.NewLayer(nil, nil, nil, nil, nil),
		})
		outLR := &testOutput{failAt: 1, err: sendErr}
		kLR := NewSimulatedKeyboard(cfgLayerResume, outLR)
		now = time.Time{}
		_, _ = kLR.Handle(Event{Key: f, Kind: Press}, now)
		now = now.Add(5 * time.Millisecond)
		_, _ = kLR.Handle(Event{Key: c, Kind: Press}, now)
		_, _ = kLR.Handle(Event{Key: c, Kind: Release}, now)
		now = now.Add(5 * time.Millisecond)
		if err := kLR.Tick(now); !errors.Is(err, sendErr) {
			t.Fatalf("resumePress commitLayers flush err = %v, want sendErr", err)
		}

		// stillHeld && !waiting with layer-switch inside executeSyntheticPlan, and fallbackOrConsume(isLive=false).
		cfgStillSwitch := config.NewConfig("base", config.NewLayer(nil, nil, nil, config.Taps{
			config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(a)}, config.NewInlineActionBinding(config.NewLayerSwitchAction("nav")), 200*time.Millisecond),
			config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(a), keys.NewChord(a)}, config.NewKeyBinding(e), 200*time.Millisecond),
		}, nil), map[string]config.Layer{
			"base": config.NewLayer(nil, nil, config.Remaps{keys.NewChord(b): config.NewActionBinding("missing")}, nil, nil),
			"nav":  config.NewLayer(nil, nil, nil, nil, nil),
		})
		kSS := NewSimulatedKeyboard(cfgStillSwitch, new(testOutput))
		now = time.Time{}
		_, _ = kSS.Handle(Event{Key: a, Kind: Press}, now)
		_, _ = kSS.Handle(Event{Key: a, Kind: Release}, now)
		_, _ = kSS.Handle(Event{Key: a, Kind: Press}, now)
		now = now.Add(250 * time.Millisecond)
		_ = kSS.Tick(now) // Executes stillHeld && !waiting layer-switch!
		if kSS.activeLayerName() != "nav" {
			t.Errorf("activeLayerName = %q, want nav", kSS.activeLayerName())
		}
		_, _ = kSS.Handle(Event{Key: a, Kind: Release}, now)

		// fallbackOrConsume(isLive=false): layerTap flush error when globalTap flushes an entry into handleLayerShortCircuit.
		cfgSynFallback := config.NewConfig("base", config.NewLayer(nil, nil, nil, config.Taps{
			config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(c)}, config.NewKeyBinding(e), 200*time.Millisecond),
		}, nil), map[string]config.Layer{
			"base": config.NewLayer(
				config.Actions{"act": config.NewSendKeysAction(keys.NewChord(g))},
				nil,
				config.Remaps{keys.NewChord(a): config.NewActionBinding("act")},
				config.Taps{
					config.NewTapBinding([]keys.Chord{keys.NewChord(b), keys.NewChord(b)}, config.NewKeyBinding(e), 200*time.Millisecond),
				},
				nil,
			),
		})
		outSF := &testOutput{failAt: 1, err: sendErr}
		kSF := NewSimulatedKeyboard(cfgSynFallback, outSF)
		_, _ = kSF.Handle(Event{Key: b, Kind: Press}, now)
		_, _ = kSF.Handle(Event{Key: b, Kind: Release}, now) // buffered in layerTap
		_, _ = kSF.Handle(Event{Key: a, Kind: Press}, now)
		_, _ = kSF.Handle(Event{Key: a, Kind: Release}, now) // buffered in globalTap
		// Flush globalTap ('a') -> forwards 'a' (isLive=false!) into base.remaps short-circuit -> handleLayerShortCircuit fails flushing 'b'!
		if _, err := kSF.Handle(Event{Key: d, Kind: Press}, now); !errors.Is(err, sendErr) {
			t.Fatalf("synthetic fallback err = %v, want sendErr", err)
		}

		// handleLayerShortCircuit when layerTap flush succeeds WITHOUT changing layer.
		outLayerOK := &testOutput{}
		kLayerOK := NewSimulatedKeyboard(cfgSynFallback, outLayerOK)
		_, _ = kLayerOK.Handle(Event{Key: b, Kind: Press}, now)
		_, _ = kLayerOK.Handle(Event{Key: b, Kind: Release}, now)
		_, _ = kLayerOK.Handle(Event{Key: a, Kind: Press}, now)
		_, _ = kLayerOK.Handle(Event{Key: a, Kind: Release}, now)
		if _, err := kLayerOK.Handle(Event{Key: d, Kind: Press}, now); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCompileTapDances(t *testing.T) {
	t.Parallel()

	a := keys.Key{ScanCode: keys.A}
	b := keys.Key{ScanCode: keys.B}
	c := keys.Key{ScanCode: keys.C}
	d := keys.Key{ScanCode: keys.D}

	// Invalid tap-dance bindings only -> returns nil.
	if got := compileTaps(nil, config.TapDances{
		config.NewTapDanceBinding([]keys.Chord{keys.NewChord(a)}, []config.Binding{config.NewKeyBinding(b)}, 0),
		config.NewTapDanceBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(a)}, []config.Binding{config.NewKeyBinding(b)}, 0),
		config.NewTapDanceBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(keys.Key{})}, []config.Binding{config.NewKeyBinding(b), config.NewKeyBinding(c)}, 0),
	}, nil, config.ActionScope{}); got != nil {
		t.Fatalf("compileTaps(invalid tapDances) = %#v, want nil", got)
	}

	// Duplicate/conflicting root edges are skipped; distinct modifiers on same key are allowed; non-positive timeout defaults.
	root := compileTaps(
		config.Taps{
			config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(b)}, config.NewKeyBinding(c), 150*time.Millisecond),
		},
		config.TapDances{
			// Conflicts with tap rule starting with plain 'a' -> skipped.
			{Sequence: []keys.Chord{keys.NewChord(a), keys.NewChord(c)}, Targets: []config.Binding{config.NewKeyBinding(b), config.NewKeyBinding(c)}, Timeout: 100 * time.Millisecond},
			// Valid tap-dance starting with C-a; non-positive timeout falls back to DefaultTapTimeout.
			{Sequence: []keys.Chord{keys.NewChord(a, keys.ModCtrl), keys.NewChord(a, keys.ModCtrl)}, Targets: []config.Binding{config.NewKeyBinding(b), config.NewKeyBinding(c)}, Timeout: 0},
			// Conflicts with previous tap-dance starting with C-a -> skipped.
			{Sequence: []keys.Chord{keys.NewChord(a, keys.ModCtrl), keys.NewChord(d)}, Targets: []config.Binding{config.NewKeyBinding(c), config.NewKeyBinding(d)}, Timeout: 100 * time.Millisecond},
		},
		nil,
		config.ActionScope{},
	)
	if root == nil || len(root.children[a]) != 2 {
		t.Fatalf("root.children[a] = %#v, want 2 edges (plain a from taps, C-a from tap-dance)", root)
	}
	var ctrlNode *tapNode
	for _, edge := range root.children[a] {
		if edge.modifiers == keys.ModCtrl {
			ctrlNode = edge.child
		}
	}
	if ctrlNode == nil || ctrlNode.rule == nil || !ctrlNode.rule.immediate || ctrlNode.rule.timeout != config.DefaultTapTimeout {
		t.Fatalf("ctrlNode = %#v, want immediate rule with DefaultTapTimeout", ctrlNode)
	}
}

func TestTapDanceImmediateRuntimeAndReplay(t *testing.T) {
	t.Parallel()

	a := keys.Key{ScanCode: keys.A}
	b := keys.Key{ScanCode: keys.B}
	c := keys.Key{ScanCode: keys.C}
	d := keys.Key{ScanCode: keys.D}
	e := keys.Key{ScanCode: keys.E}
	x := keys.Key{ScanCode: keys.X}
	y := keys.Key{ScanCode: keys.Y}
	z := keys.Key{ScanCode: keys.Z}
	sendErr := errors.New("send failed")

	// 1. Live tap-dance execution, timeout reset, interrupt reset, wrap-around, and error return.
	{
		var now time.Time
		cfg := config.NewConfig("", config.NewLayer(nil, nil, nil, nil, config.TapDances{
			config.NewTapDanceBinding(
				[]keys.Chord{keys.NewChord(a), keys.NewChord(a), keys.NewChord(a)},
				[]config.Binding{config.NewKeyBinding(x), config.NewKeyBinding(y), config.NewKeyBinding(z)},
				150*time.Millisecond,
			),
		}), nil)
		out := &testOutput{}
		k := NewSimulatedKeyboard(cfg, out)

		// Tap 1 -> x immediately; tap 2 within 100ms -> y immediately; timeout -> resets.
		_, _ = k.Handle(Event{Key: a, Kind: Press}, now)
		_, _ = k.Handle(Event{Key: a, Kind: Release}, now)
		now = now.Add(100 * time.Millisecond)
		_, _ = k.Handle(Event{Key: a, Kind: Press}, now)
		_, _ = k.Handle(Event{Key: a, Kind: Release}, now)
		if want := []Event{{Key: x, Kind: Press}, {Key: x, Kind: Release}, {Key: y, Kind: Press}, {Key: y, Kind: Release}}; !slices.Equal(out.events, want) {
			t.Fatalf("after 2 taps events = %v, want %v", out.events, want)
		}
		now = now.Add(200 * time.Millisecond)
		_ = k.Tick(now) // Resolves empty entries cleanly; next tap starts from x again.
		_, _ = k.Handle(Event{Key: a, Kind: Press}, now)
		_, _ = k.Handle(Event{Key: a, Kind: Release}, now)
		now = now.Add(50 * time.Millisecond)
		_, _ = k.Handle(Event{Key: a, Kind: Press}, now)
		_, _ = k.Handle(Event{Key: a, Kind: Release}, now)
		now = now.Add(50 * time.Millisecond)
		_, _ = k.Handle(Event{Key: a, Kind: Press}, now)
		_, _ = k.Handle(Event{Key: a, Kind: Release}, now)
		if k.taps[tapStageGlobal].node != nil {
			t.Fatal("expected terminal tap-dance step to reset tracker")
		}
		want := []Event{
			{Key: x, Kind: Press},
			{Key: x, Kind: Release},
			{Key: y, Kind: Press},
			{Key: y, Kind: Release},
			{Key: x, Kind: Press},
			{Key: x, Kind: Release},
			{Key: y, Kind: Press},
			{Key: y, Kind: Release},
			{Key: z, Kind: Press},
			{Key: z, Kind: Release},
		}
		if !slices.Equal(out.events, want) {
			t.Fatalf("events = %v, want %v", out.events, want)
		}

		// Error during advanceImmediateTapStep.
		outErr := &testOutput{failAt: 1, err: sendErr}
		kErr := NewSimulatedKeyboard(cfg, outErr)
		if _, err := kErr.Handle(Event{Key: a, Kind: Press}, now); !errors.Is(err, sendErr) {
			t.Fatalf("advanceImmediateTapStep err = %v, want sendErr", err)
		}
	}

	// 2. Replay from muted `taps` into `tap-dance` (remaining > 0 and remaining <= 0) and from unmuted `taps` (non-terminal and terminal).
	{
		var now time.Time
		// Muted "x a d" (timeout 300ms) + tap-dance "a b c" = [y, z, d] (timeout 100ms).
		cfgMuted := config.NewConfig("", config.NewLayer(
			nil,
			nil,
			nil,
			config.Taps{
				config.NewTapBinding([]keys.Chord{keys.NewChord(x), keys.NewChord(a), keys.NewChord(d)}, config.NewKeyBinding(e), 300*time.Millisecond),
			},
			config.TapDances{
				config.NewTapDanceBinding(
					[]keys.Chord{keys.NewChord(a), keys.NewChord(b), keys.NewChord(c)},
					[]config.Binding{config.NewKeyBinding(y), config.NewKeyBinding(z), config.NewKeyBinding(d)},
					100*time.Millisecond,
				),
			},
		), nil)

		// (a) remaining > 0: x(0), a(20ms), e(40ms) -> flushes x, replays muted a (remaining=80ms > 0) -> executes y, then e interrupts (PassThrough) and resets tap-dance.
		outPos := &testOutput{}
		kPos := NewSimulatedKeyboard(cfgMuted, outPos)
		_, _ = kPos.Handle(Event{Key: x, Kind: Press}, now)
		_, _ = kPos.Handle(Event{Key: x, Kind: Release}, now)
		now = now.Add(20 * time.Millisecond)
		_, _ = kPos.Handle(Event{Key: a, Kind: Press}, now)
		_, _ = kPos.Handle(Event{Key: a, Kind: Release}, now)
		now = now.Add(20 * time.Millisecond)
		if disp, err := kPos.Handle(Event{Key: e, Kind: Press}, now); disp != PassThrough || err != nil {
			t.Fatalf("interrupting e press = (%t, %v), want (PassThrough, nil)", disp, err)
		}
		if disp, err := kPos.Handle(Event{Key: e, Kind: Release}, now); disp != PassThrough || err != nil {
			t.Fatalf("interrupting e release = (%t, %v), want (PassThrough, nil)", disp, err)
		}
		wantPos := []Event{
			{Key: x, Kind: Press},
			{Key: x, Kind: Release},
			{Key: y, Kind: Press},
			{Key: y, Kind: Release},
		}
		if !slices.Equal(outPos.events, wantPos) {
			t.Errorf("muted replay remaining>0 events = %v, want %v", outPos.events, wantPos)
		}

		// (b) remaining <= 0: x(0), a(50ms), wait 300ms (past 300ms timeout) -> flushes x, replays muted a (now-at=300ms >= 100ms) -> executes y AND resets tracker!
		outExp := &testOutput{}
		kExp := NewSimulatedKeyboard(cfgMuted, outExp)
		now = time.Time{}
		_, _ = kExp.Handle(Event{Key: x, Kind: Press}, now)
		_, _ = kExp.Handle(Event{Key: x, Kind: Release}, now)
		now = now.Add(50 * time.Millisecond)
		_, _ = kExp.Handle(Event{Key: a, Kind: Press}, now)
		_, _ = kExp.Handle(Event{Key: a, Kind: Release}, now)
		now = now.Add(300 * time.Millisecond)
		_ = kExp.Tick(now)
		if kExp.taps[tapStageGlobal].node != nil {
			t.Fatal("expected expired replayed tap-dance step to reset tracker")
		}
		wantExp := []Event{
			{Key: x, Kind: Press},
			{Key: x, Kind: Release},
			{Key: y, Kind: Press},
			{Key: y, Kind: Release},
		}
		if !slices.Equal(outExp.events, wantExp) {
			t.Errorf("muted replay remaining<=0 events = %v, want %v", outExp.events, wantExp)
		}
	}

	// 3. Layer switch during layer tap-dance step 1 resets layerTap cleanly (including expired replay path).
	{
		var now time.Time
		cfgLayer := config.NewConfig("base", config.NewLayer(nil, nil, nil, nil, nil), map[string]config.Layer{
			"base": config.NewLayer(
				nil,
				nil,
				nil,
				config.Taps{
					config.NewTapBinding([]keys.Chord{keys.NewChord(x), keys.NewChord(a), keys.NewChord(d)}, config.NewKeyBinding(e), 300*time.Millisecond),
				},
				config.TapDances{
					config.NewTapDanceBinding(
						[]keys.Chord{keys.NewChord(a), keys.NewChord(a)},
						[]config.Binding{config.NewInlineActionBinding(config.NewLayerSwitchAction("nav")), config.NewKeyBinding(z)},
						100*time.Millisecond,
					),
				},
			),
			"nav": config.NewLayer(nil, nil, nil, nil, nil),
		})
		outLayer := &testOutput{}
		kLayer := NewSimulatedKeyboard(cfgLayer, outLayer)
		_, _ = kLayer.Handle(Event{Key: x, Kind: Press}, now)
		_, _ = kLayer.Handle(Event{Key: x, Kind: Release}, now)
		now = now.Add(50 * time.Millisecond)
		_, _ = kLayer.Handle(Event{Key: a, Kind: Press}, now)
		_, _ = kLayer.Handle(Event{Key: a, Kind: Release}, now)
		now = now.Add(300 * time.Millisecond)
		_ = kLayer.Tick(now) // Flushes x, replays muted a (expired) -> switches to nav (resets layerTap inside commitLayers!).
		if kLayer.activeLayerName() != "nav" || kLayer.taps[tapStageLayer].node != nil {
			t.Fatalf("layer=%q layerTap.node=%v, want nav and nil", kLayer.activeLayerName(), kLayer.taps[tapStageLayer].node)
		}
	}
}

func TestTapFlushLazySuppression(t *testing.T) {
	t.Parallel()

	a := keys.Key{ScanCode: keys.A}
	b := keys.Key{ScanCode: keys.B}
	c := keys.Key{ScanCode: keys.C}
	x := keys.Key{ScanCode: keys.X}
	y := keys.Key{ScanCode: keys.Y}
	z := keys.Key{ScanCode: keys.Z}
	shift := keys.Key{ScanCode: keys.LeftShift}

	cfg := config.NewConfig("base", config.NewLayer(
		nil,
		nil,
		nil,
		config.Taps{
			config.NewTapBinding([]keys.Chord{keys.NewChord(a, keys.ModShift), keys.NewChord(b)}, config.NewKeyBinding(z), 200*time.Millisecond),
		},
		nil,
	), map[string]config.Layer{
		"base": config.NewLayer(nil, nil, config.Remaps{
			keys.NewChord(a, keys.ModShift): config.NewInlineActionBinding(
				config.NewSendKeysAction(keys.NewChord(x, keys.ModShift), keys.NewChord(y)),
			),
		}, nil, nil),
	})
	out := new(testOutput)
	k := NewSimulatedKeyboard(cfg, out)
	var now time.Time
	_, _ = k.Handle(Event{Key: shift, Kind: Press}, now)
	_, _ = k.Handle(Event{Key: a, Kind: Press}, now)
	_, _ = k.Handle(Event{Key: a, Kind: Release}, now)
	_, _ = k.Handle(Event{Key: c, Kind: Press}, now)
	_, _ = k.Handle(Event{Key: c, Kind: Release}, now)
	_, _ = k.Handle(Event{Key: shift, Kind: Release}, now)
	want := []Event{
		{Key: x, Kind: Press},
		{Key: x, Kind: Release},
		{Key: shift, Kind: Release},
		{Key: y, Kind: Press},
		{Key: y, Kind: Release},
		{Key: shift, Kind: Press},
	}
	if !slices.Equal(out.events, want) {
		t.Errorf("synthetic lazy pendingSuppress = %v, want %v", out.events, want)
	}
}

func TestTapFlushPauseAndExitTransitions(t *testing.T) {
	t.Parallel()

	a := keys.Key{ScanCode: keys.A}
	b := keys.Key{ScanCode: keys.B}
	c := keys.Key{ScanCode: keys.C}
	d := keys.Key{ScanCode: keys.D}
	e := keys.Key{ScanCode: keys.E}
	z := keys.Key{ScanCode: keys.Z}

	for _, tc := range []struct {
		name   string
		action config.Action
		short  bool
		paused bool
		exited bool
	}{
		{name: "mismatch triggers pause", action: config.NewPauseAction(), paused: true},
		{name: "mismatch triggers exit", action: config.NewExitAction(), exited: true},
		{name: "short-circuit triggers pause", action: config.NewPauseAction(), short: true, paused: true},
		{name: "short-circuit triggers exit", action: config.NewExitAction(), short: true, exited: true},
	} {
		t.Run("global_"+tc.name, func(t *testing.T) {
			remaps := config.Remaps{}
			if tc.short {
				remaps[keys.NewChord(c)] = config.NewInlineActionBinding(tc.action)
				remaps[keys.NewChord(d)] = config.NewInlineActionBinding(config.NewSendKeysAction(keys.NewChord(z)))
			}
			cfg := config.NewConfig("", config.NewLayer(
				nil,
				nil,
				remaps,
				config.Taps{
					config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(b)}, config.NewInlineActionBinding(tc.action), 200*time.Millisecond),
					config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(b), keys.NewChord(c)}, config.NewKeyBinding(z), 200*time.Millisecond),
				},
				nil,
			), nil)
			k := NewSimulatedKeyboard(cfg, new(testOutput))
			_, _ = k.Handle(Event{Key: a, Kind: Press}, time.Time{})
			_, _ = k.Handle(Event{Key: a, Kind: Release}, time.Time{})
			_, _ = k.Handle(Event{Key: b, Kind: Press}, time.Time{})
			_, _ = k.Handle(Event{Key: b, Kind: Release}, time.Time{})
			trigger := e
			if tc.short {
				trigger = d
			}
			disp, err := k.Handle(Event{Key: trigger, Kind: Press}, time.Time{})
			if err != nil {
				t.Fatal(err)
			}
			if st := k.State(); st.Paused != tc.paused || st.Exited != tc.exited {
				t.Fatalf("state = %+v, want paused=%t exited=%t", st, tc.paused, tc.exited)
			}
			if tc.paused && !tc.short && disp != PassThrough {
				t.Fatalf("disp after pause = %t, want PassThrough", disp)
			}
			if tc.exited && disp != Consume {
				t.Fatalf("disp after exit = %t, want Consume", disp)
			}
		})
	}

	for _, tc := range []struct {
		name   string
		action config.Action
		paused bool
		exited bool
	}{
		{name: "layer mismatch triggers pause", action: config.NewPauseAction(), paused: true},
		{name: "layer mismatch triggers exit", action: config.NewExitAction(), exited: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := config.NewConfig("base", config.NewLayer(nil, nil, nil, nil, nil), map[string]config.Layer{
				"base": config.NewLayer(nil, nil, nil, config.Taps{
					config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(b)}, config.NewInlineActionBinding(tc.action), 200*time.Millisecond),
					config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(b), keys.NewChord(c)}, config.NewKeyBinding(z), 200*time.Millisecond),
				}, nil),
			})
			k := NewSimulatedKeyboard(cfg, new(testOutput))
			_, _ = k.Handle(Event{Key: a, Kind: Press}, time.Time{})
			_, _ = k.Handle(Event{Key: a, Kind: Release}, time.Time{})
			_, _ = k.Handle(Event{Key: b, Kind: Press}, time.Time{})
			_, _ = k.Handle(Event{Key: b, Kind: Release}, time.Time{})
			_, _ = k.Handle(Event{Key: d, Kind: Press}, time.Time{})
			if st := k.State(); st.Paused != tc.paused || st.Exited != tc.exited {
				t.Fatalf("state = %+v, want paused=%t exited=%t", st, tc.paused, tc.exited)
			}
		})
	}
}

func TestTapReplayLayerSwitchExitAndRefresh(t *testing.T) {
	t.Parallel()

	a := keys.Key{ScanCode: keys.A}
	b := keys.Key{ScanCode: keys.B}
	c := keys.Key{ScanCode: keys.C}
	d := keys.Key{ScanCode: keys.D}
	e := keys.Key{ScanCode: keys.E}
	x := keys.Key{ScanCode: keys.X}
	y := keys.Key{ScanCode: keys.Y}
	z := keys.Key{ScanCode: keys.Z}

	// feedTapStageReplay layer switch after replay match.
	cfg := config.NewConfig("base", config.NewLayer(
		nil,
		nil,
		nil,
		config.Taps{
			config.NewTapBinding([]keys.Chord{keys.NewChord(x), keys.NewChord(a)}, config.NewKeyBinding(z), 200*time.Millisecond),
		},
		nil,
	), map[string]config.Layer{
		"base": config.NewLayer(nil, nil, nil, config.Taps{
			config.NewTapBinding([]keys.Chord{keys.NewChord(c), keys.NewChord(x), keys.NewChord(d), keys.NewChord(e)}, config.NewKeyBinding(z), 200*time.Millisecond),
			config.NewTapBinding([]keys.Chord{keys.NewChord(x), keys.NewChord(d)}, config.NewInlineActionBinding(config.NewLayerSwitchAction("nav")), 200*time.Millisecond),
			config.NewTapBinding([]keys.Chord{keys.NewChord(x), keys.NewChord(d), keys.NewChord(e)}, config.NewKeyBinding(z), 200*time.Millisecond),
		}, nil),
		"nav": config.NewLayer(nil, nil, nil, nil, nil),
	})
	k := NewSimulatedKeyboard(cfg, new(testOutput))
	for _, key := range []keys.Key{c, x, d, y} {
		_, _ = k.Handle(Event{Key: key, Kind: Press}, time.Time{})
		_, _ = k.Handle(Event{Key: key, Kind: Release}, time.Time{})
	}
	if k.State().ActiveLayer != "nav" {
		t.Fatalf("ActiveLayer = %q, want nav", k.State().ActiveLayer)
	}

	// feedTapStageReplay hitting exit during recursive replay.
	cfgExitReplay := config.NewConfig("", config.NewLayer(nil, nil, nil, config.Taps{
		config.NewTapBinding([]keys.Chord{keys.NewChord(c), keys.NewChord(x), keys.NewChord(d), keys.NewChord(a), keys.NewChord(e)}, config.NewKeyBinding(z), 200*time.Millisecond),
		config.NewTapBinding([]keys.Chord{keys.NewChord(x), keys.NewChord(d)}, config.NewInlineActionBinding(config.NewExitAction()), 200*time.Millisecond),
		config.NewTapBinding([]keys.Chord{keys.NewChord(x), keys.NewChord(d), keys.NewChord(e)}, config.NewKeyBinding(z), 200*time.Millisecond),
	}, nil), nil)
	kExit := NewSimulatedKeyboard(cfgExitReplay, new(testOutput))
	for _, key := range []keys.Key{c, x, d, a, y} {
		_, _ = kExit.Handle(Event{Key: key, Kind: Press}, time.Time{})
		_, _ = kExit.Handle(Event{Key: key, Kind: Release}, time.Time{})
	}
	if !kExit.State().Exited {
		t.Fatal("expected Exited = true after replay exit")
	}

	// executeEntryPlan sees exiting() when global.taps action flushes layer.taps exit rule.
	cfgExitFlush := config.NewConfig("base", config.NewLayer(nil, nil, nil, config.Taps{
		config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(a)}, config.NewInlineActionBinding(config.NewSendKeysAction(keys.NewChord(z))), 200*time.Millisecond),
	}, nil), map[string]config.Layer{
		"base": config.NewLayer(nil, nil, nil, config.Taps{
			config.NewTapBinding([]keys.Chord{keys.NewChord(b), keys.NewChord(b)}, config.NewInlineActionBinding(config.NewExitAction()), 200*time.Millisecond),
			config.NewTapBinding([]keys.Chord{keys.NewChord(b), keys.NewChord(b), keys.NewChord(c)}, config.NewKeyBinding(z), 200*time.Millisecond),
		}, nil),
	})
	outExitFlush := new(testOutput)
	kExitFlush := NewSimulatedKeyboard(cfgExitFlush, outExitFlush)
	for _, key := range []keys.Key{b, b, a, a} {
		_, _ = kExitFlush.Handle(Event{Key: key, Kind: Press}, time.Time{})
		_, _ = kExitFlush.Handle(Event{Key: key, Kind: Release}, time.Time{})
	}
	if !kExitFlush.State().Exited || len(outExitFlush.events) != 0 {
		t.Fatalf("exited=%t events=%v, want true and empty", kExitFlush.State().Exited, outExitFlush.events)
	}

	// refreshLayerEntry when mode != tapFeedLive && entry.press == nil.
	cfgRefresh := config.NewConfig("base", config.NewLayer(nil, nil, nil, config.Taps{
		config.NewTapBinding([]keys.Chord{keys.NewChord(x), keys.NewChord(a)}, config.NewKeyBinding(z), 200*time.Millisecond),
	}, nil), map[string]config.Layer{
		"base": config.NewLayer(nil, nil, nil, config.Taps{
			config.NewTapBinding([]keys.Chord{keys.NewChord(c), keys.NewChord(d)}, config.NewKeyBinding(z), 200*time.Millisecond),
		}, nil),
	})
	kRef := NewSimulatedKeyboard(cfgRefresh, new(testOutput))
	_, _ = kRef.Handle(Event{Key: c, Kind: Press}, time.Time{})
	_, _ = kRef.Handle(Event{Key: c, Kind: Release}, time.Time{})
	_, _ = kRef.Handle(Event{Key: x, Kind: Press}, time.Time{})
	_, _ = kRef.Handle(Event{Key: x, Kind: Release}, time.Time{})
	_, _ = kRef.Handle(Event{Key: b, Kind: Press}, time.Time{})
	_, _ = kRef.Handle(Event{Key: b, Kind: Release}, time.Time{})
}
