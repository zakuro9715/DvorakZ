package keyboard

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/keys"
)

type tapTestOutput struct {
	events   []Event
	err      error
	failAt   int
	failures map[int]error
}

func (o *tapTestOutput) Send(ev Event) error {
	o.events = append(o.events, ev)
	if o.failures != nil {
		return o.failures[len(o.events)]
	}
	if o.failAt != 0 && len(o.events) == o.failAt {
		return o.err
	}
	if o.failAt == 0 {
		return o.err
	}
	return nil
}

type tapManualTimer struct {
	active bool
	fn     func()
}

func (t *tapManualTimer) Stop() bool {
	if !t.active {
		return false
	}
	t.active = false
	return true
}

type tapManualClock struct {
	now    time.Time
	timers []*tapManualTimer
}

func (c *tapManualClock) Now() time.Time {
	return c.now
}

//nolint:ireturn // Matches AfterFunc signature returning Timer interface.
func (c *tapManualClock) AfterFunc(_ time.Duration, f func()) Timer {
	timer := &tapManualTimer{active: true, fn: f}
	c.timers = append(c.timers, timer)
	return timer
}

func (c *tapManualClock) fireLatest() {
	for _, timer := range slices.Backward(c.timers) {
		if timer.active {
			timer.active = false
			timer.fn()
			return
		}
	}
}

func TestCompileTapsAndHelpers(t *testing.T) {
	t.Parallel()

	a := keys.Key{ScanCode: keys.A}
	b := keys.Key{ScanCode: keys.B}
	c := keys.Key{ScanCode: keys.C}

	if got := compileTaps(nil, nil); got != nil {
		t.Fatalf("compileTaps(nil, nil) = %#v, want nil", got)
	}
	if got := compileTaps(config.Taps{
		config.NewTapBinding([]keys.Chord{keys.NewChord(a)}, config.NewKeyBinding(b), true, 0),
		config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(keys.Key{})}, config.NewKeyBinding(b), true, 0),
	}, nil); got != nil {
		t.Fatalf("compileTaps(invalid) = %#v, want nil", got)
	}

	// Duplicate sequences overwrite, non-positive timeout defaults, edges sort by specificity.
	root := compileTaps(config.Taps{
		{Sequence: []keys.Chord{keys.NewChord(a), keys.NewChord(b)}, Target: config.NewKeyBinding(c), Mute: true, Timeout: 0},
		{Sequence: []keys.Chord{keys.NewChord(a), keys.NewChord(b)}, Target: config.NewKeyBinding(a), Mute: false, Timeout: 100 * time.Millisecond},
		config.NewTapBinding([]keys.Chord{keys.NewChord(a, keys.ModCtrl), keys.NewChord(b)}, config.NewKeyBinding(c), true, 150*time.Millisecond),
		config.NewTapBinding([]keys.Chord{keys.NewChord(a, keys.ModLeftCtrl), keys.NewChord(b)}, config.NewKeyBinding(c), true, 150*time.Millisecond),
		config.NewTapBinding([]keys.Chord{keys.NewChord(a, keys.ModLeftShift), keys.NewChord(b)}, config.NewKeyBinding(c), true, 150*time.Millisecond),
		config.NewTapBinding([]keys.Chord{keys.NewChord(a, keys.ModCtrl, keys.ModShift), keys.NewChord(b)}, config.NewKeyBinding(c), true, 150*time.Millisecond),
	}, nil)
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

	// modifierCovers covers all modifier families and rejects non-matching bits.
	if !modifierCovers(keys.ModLeftCtrl, keys.ModLeftCtrl) {
		t.Error("modifierCovers should match exact physical bit")
	}
	if !modifierCovers(keys.ModShift, keys.ModLeftShift) || !modifierCovers(keys.ModShift, keys.ModRightShift) {
		t.Error("modifierCovers should match Shift")
	}
	if !modifierCovers(keys.ModAlt, keys.ModLeftAlt) || !modifierCovers(keys.ModAlt, keys.ModRightAlt) {
		t.Error("modifierCovers should match Alt")
	}
	if !modifierCovers(keys.ModWin, keys.ModLeftWin) || !modifierCovers(keys.ModWin, keys.ModRightWin) {
		t.Error("modifierCovers should match Win")
	}
	if modifierCovers(keys.ModLeftCtrl, keys.ModLeftShift) {
		t.Error("modifierCovers should not match Ctrl with Shift")
	}
	if modifierCovers(keys.ModLeftCtrl, 0) {
		t.Error("modifierCovers should not match 0")
	}
	if isModifierForNextEdge(root, a, 0, 0) {
		t.Error("non-modifier key should return false in isModifierForNextEdge")
	}
	if isModifierForNextEdge(root, keys.Key{ScanCode: keys.LeftAlt}, 0, 0) {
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

	clock := &tapManualClock{}
	var asyncErrors []error
	cfg := config.NewConfig("", config.NewLayer(nil, nil, nil, config.Taps{
		config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(b), keys.NewChord(c)}, config.NewKeyBinding(x), true, 200*time.Millisecond),
		config.NewTapBinding([]keys.Chord{keys.NewChord(b), keys.NewChord(d)}, config.NewKeyBinding(y), true, 200*time.Millisecond),
		config.NewTapBinding([]keys.Chord{keys.NewChord(c), keys.NewChord(z)}, config.NewKeyBinding(z), false, 150*time.Millisecond),
		config.NewTapBinding([]keys.Chord{keys.NewChord(d), keys.NewChord(a, keys.ModShift)}, config.NewKeyBinding(x), true, 200*time.Millisecond),
		config.NewTapBinding([]keys.Chord{keys.NewChord(shift), keys.NewChord(shift)}, config.NewKeyBinding(x), true, 200*time.Millisecond),
	}, nil), nil)

	out := &tapTestOutput{}
	k := NewSimulatedKeyboard(
		cfg,
		out,
		WithNowFunc(nil),
		WithNowFunc(clock.Now),
		WithAfterFunc(clock.AfterFunc),
		WithErrorHandler(func(err error) { asyncErrors = append(asyncErrors, err) }),
	)

	// 1. Shift press passes through transparently while waiting for S-a edge (within 50ms), and shift self-tap matches direct child.
	if _, err := k.Handle(Event{Key: d, Kind: Press}); err != nil {
		t.Fatal(err)
	}
	if _, err := k.Handle(Event{Key: d, Kind: Release}); err != nil {
		t.Fatal(err)
	}
	clock.now = clock.now.Add(50 * time.Millisecond)
	if _, err := k.Handle(Event{Key: shift, Kind: Press}); err != nil {
		t.Fatal(err)
	}
	if _, err := k.Handle(Event{Key: shift, Kind: Release}); err != nil {
		t.Fatal(err)
	}
	clock.now = clock.now.Add(200 * time.Millisecond)
	clock.fireLatest() // Should flush d -> release, without shift error.
	if len(asyncErrors) != 0 {
		t.Fatalf("unexpected asyncErrors: %v", asyncErrors)
	}
	// Direct child modifier tap: "shift shift" -> x (exercises isModifierForNextEdge direct match).
	if _, err := k.Handle(Event{Key: shift, Kind: Press}); err != nil {
		t.Fatal(err)
	}
	if _, err := k.Handle(Event{Key: shift, Kind: Release}); err != nil {
		t.Fatal(err)
	}
	if _, err := k.Handle(Event{Key: shift, Kind: Press}); err != nil {
		t.Fatal(err)
	}
	if _, err := k.Handle(Event{Key: shift, Kind: Release}); err != nil {
		t.Fatal(err)
	}

	// 2. Chained timeout: a at t=0, b at t=100ms, fire timer at t=250ms -> a flushes, b still has 50ms remaining!
	clock.now = time.Time{}
	out.events = nil
	for _, ev := range []Event{{Key: a, Kind: Press}, {Key: a, Kind: Release}} {
		if _, err := k.Handle(ev); err != nil {
			t.Fatal(err)
		}
	}
	clock.now = clock.now.Add(100 * time.Millisecond)
	for _, ev := range []Event{{Key: b, Kind: Press}, {Key: b, Kind: Release}} {
		if _, err := k.Handle(ev); err != nil {
			t.Fatal(err)
		}
	}
	clock.now = clock.now.Add(150 * time.Millisecond) // t = 250ms
	clock.fireLatest()                                // Flushes a, replays b (remaining 50ms -> schedules timer).
	if want := []Event{{Key: a, Kind: Press}, {Key: a, Kind: Release}}; !slices.Equal(out.events, want) {
		t.Fatalf("after 1st timeout events = %v, want %v", out.events, want)
	}
	clock.now = clock.now.Add(60 * time.Millisecond) // t = 310ms
	clock.fireLatest()                               // Flushes b.
	if want := []Event{{Key: a, Kind: Press}, {Key: a, Kind: Release}, {Key: b, Kind: Press}, {Key: b, Kind: Release}}; !slices.Equal(out.events, want) {
		t.Fatalf("after 2nd timeout events = %v, want %v", out.events, want)
	}

	// 3. Stale timer after ReplaceConfig while key held in globalTap.
	if _, err := k.Handle(Event{Key: a, Kind: Press}); err != nil {
		t.Fatal(err)
	}
	staleTimer := clock.timers[len(clock.timers)-1]
	k.ReplaceConfig(cfg) // Cancels tracker and marks held key released.
	staleTimer.fn()      // Stale callback must be ignored safely.
	if disp, err := k.Handle(Event{Key: a, Kind: Release}); disp != Consume || err != nil {
		t.Fatalf("release after ReplaceConfig = (%t, %v), want (Consume, nil)", disp, err)
	}
}

func TestTapTrackerCancelUnmuted(t *testing.T) {
	t.Parallel()

	a := keys.Key{ScanCode: keys.A}
	b := keys.Key{ScanCode: keys.B}
	c := keys.Key{ScanCode: keys.C}
	z := keys.Key{ScanCode: keys.Z}
	clock := &tapManualClock{}
	cfg := config.NewConfig("", config.NewLayer(nil, nil, nil, config.Taps{
		config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(b)}, config.NewKeyBinding(c), true, 200*time.Millisecond),
		config.NewTapBinding([]keys.Chord{keys.NewChord(c), keys.NewChord(z)}, config.NewKeyBinding(z), false, 150*time.Millisecond),
	}, nil), nil)
	k := NewSimulatedKeyboard(cfg, new(tapTestOutput), WithNowFunc(clock.Now), WithAfterFunc(clock.AfterFunc))

	// cancelUnmutedTapTrackers does NOT cancel a mixed muted+unmuted tracker when another key repeats.
	// Hold z first, start "a" (muted), repeat z -> "a" must stay buffered.
	if _, err := k.Handle(Event{Key: z, Kind: Press}); err != nil {
		t.Fatal(err)
	}
	if _, err := k.Handle(Event{Key: a, Kind: Press}); err != nil {
		t.Fatal(err)
	}
	if _, err := k.Handle(Event{Key: a, Kind: Release}); err != nil {
		t.Fatal(err)
	}
	if _, err := k.Handle(Event{Key: z, Kind: Press}); err != nil {
		t.Fatal(err)
	}
	if k.globalTap.node == nil {
		t.Fatal("muted tap tracker should not be canceled by repeating another key")
	}
	if _, err := k.Handle(Event{Key: z, Kind: Release}); err != nil {
		t.Fatal(err)
	}
	if err := k.Reset(); err != nil {
		t.Fatal(err)
	}

	// 5. cancelUnmutedTapTrackers DOES cancel when all entries are unmuted and another held key repeats.
	if _, err := k.Handle(Event{Key: z, Kind: Press}); err != nil {
		t.Fatal(err)
	}
	if _, err := k.Handle(Event{Key: c, Kind: Press}); err != nil {
		t.Fatal(err)
	}
	if _, err := k.Handle(Event{Key: c, Kind: Release}); err != nil {
		t.Fatal(err)
	}
	if k.globalTap.node == nil {
		t.Fatal("expected unmuted c tracker to be active")
	}
	if _, err := k.Handle(Event{Key: z, Kind: Press}); err != nil {
		t.Fatal(err)
	}
	if k.globalTap.node != nil {
		t.Fatal("expected unmuted tracker to be canceled by repeating another key")
	}
	if _, err := k.Handle(Event{Key: z, Kind: Release}); err != nil {
		t.Fatal(err)
	}
}

func TestTapReplayAndUnmutedBranches(t *testing.T) {
	t.Parallel()

	a := keys.Key{ScanCode: keys.A}
	b := keys.Key{ScanCode: keys.B}
	c := keys.Key{ScanCode: keys.C}
	d := keys.Key{ScanCode: keys.D}
	x := keys.Key{ScanCode: keys.X}
	y := keys.Key{ScanCode: keys.Y}
	z := keys.Key{ScanCode: keys.Z}

	// Replay chain: "a b d" + "b b c" + "b d" (unmuted) -> input a, b, c (with 10ms gaps), then force flush.
	clock := &tapManualClock{}
	cfg := config.NewConfig("", config.NewLayer(nil, nil, nil, config.Taps{
		config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(b), keys.NewChord(d)}, config.NewKeyBinding(x), true, 100*time.Millisecond),
		config.NewTapBinding([]keys.Chord{keys.NewChord(b), keys.NewChord(b), keys.NewChord(c)}, config.NewKeyBinding(y), true, 100*time.Millisecond),
		config.NewTapBinding([]keys.Chord{keys.NewChord(b), keys.NewChord(d)}, config.NewKeyBinding(x), false, 100*time.Millisecond),
		config.NewTapBinding([]keys.Chord{keys.NewChord(c), keys.NewChord(d)}, config.NewKeyBinding(y), false, 100*time.Millisecond),
	}, nil), nil)
	out := &tapTestOutput{}
	k := NewSimulatedKeyboard(cfg, out, WithNowFunc(clock.Now), WithAfterFunc(clock.AfterFunc))

	// Sequence: a(0ms) -> b(10ms) -> b(20ms) -> a(30ms) triggers chained replay mismatches.
	for _, item := range []struct {
		key keys.Key
		dt  time.Duration
	}{
		{a, 0},
		{b, 10 * time.Millisecond},
		{b, 10 * time.Millisecond},
		{a, 10 * time.Millisecond},
	} {
		clock.now = clock.now.Add(item.dt)
		if _, err := k.Handle(Event{Key: item.key, Kind: Press}); err != nil {
			t.Fatal(err)
		}
		if _, err := k.Handle(Event{Key: item.key, Kind: Release}); err != nil {
			t.Fatal(err)
		}
	}
	// Advance past 100ms before triggering flush via short-circuit or timeout.
	clock.now = clock.now.Add(200 * time.Millisecond)
	clock.fireLatest()

	// Test replay of unmuted entry with forceAll when remaining <= 0 and when remaining > 0.
	out.events = nil
	clock.now = time.Time{}
	// "a b d" (muted) + "b" unmuted ("b d" unmuted) -> feed a, b, then c? Wait: a (t=0), b (t=50ms), wait to t=120ms, flushTrackerCompletely:
	for _, ev := range []Event{{Key: a, Kind: Press}, {Key: a, Kind: Release}} {
		if _, err := k.Handle(ev); err != nil {
			t.Fatal(err)
		}
	}
	clock.now = clock.now.Add(50 * time.Millisecond)
	for _, ev := range []Event{{Key: b, Kind: Press}, {Key: b, Kind: Release}} {
		if _, err := k.Handle(ev); err != nil {
			t.Fatal(err)
		}
	}
	clock.now = clock.now.Add(120 * time.Millisecond) // b is 120ms old > 100ms timeout!
	if err := k.flushAllTapTrackers(); err != nil {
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

	// Test forceAll with non-expired unmuted tail ("b d" unmuted): c (t=0, unmuted? no, "c d" unmuted), feed a (muted), c (unmuted) at t=50ms, then forceAll at t=60ms.
	out.events = nil
	clock.now = time.Time{}
	for _, ev := range []Event{{Key: a, Kind: Press}, {Key: a, Kind: Release}} {
		if _, err := k.Handle(ev); err != nil {
			t.Fatal(err)
		}
	}
	clock.now = clock.now.Add(10 * time.Millisecond)
	for _, ev := range []Event{{Key: c, Kind: Press}, {Key: c, Kind: Release}} {
		if _, err := k.Handle(ev); err != nil {
			t.Fatal(err)
		}
	}
	// Mismatch on "a" -> steps a, replays c (muted=true, becomes unmuted for "c d"!), then forceAll flushes c!
	if err := k.flushAllTapTrackers(); err != nil {
		t.Fatal(err)
	}

	// Test unmuted match commit ("c d") and mixed mute commit ("b d" unmuted? "b" was muted then "d" is unmuted),
	// plus replay chain error, matchTapChild skipping expired edge, and exiting stale callback.
	clock.now = time.Time{}
	out.events = nil
	for _, ev := range []Event{
		{Key: c, Kind: Press},
		{Key: c, Kind: Release},
		{Key: d, Kind: Press},
		{Key: d, Kind: Release},
	} {
		if _, err := k.Handle(ev); err != nil {
			t.Fatal(err)
		}
	}
	// Mixed mute: a(muted) -> b(muted) -> d(unmuted).
	testTapMixedMuteAndSkipExpiredEdge(t, clock, a, b, c, d, x, y, z)
}

func testTapMixedMuteAndSkipExpiredEdge(t *testing.T, clock *tapManualClock, a, b, c, d, x, y, z keys.Key) {
	t.Helper()
	cfgMixed := config.NewConfig("", config.NewLayer(nil, nil, nil, config.Taps{
		config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(b), keys.NewChord(c)}, config.NewKeyBinding(x), true, 200*time.Millisecond),
		config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(b)}, config.NewKeyBinding(y), false, 200*time.Millisecond),
		config.NewTapBinding([]keys.Chord{keys.NewChord(b), keys.NewChord(d)}, config.NewKeyBinding(z), true, 200*time.Millisecond),
		// Edge with shorter timeout alongside longer-timeout sibling on same key ("a b C-a" 50ms vs "a b a" 200ms), plus "a b C-x" so ctrl passes through.
		config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(b), keys.NewChord(a, keys.ModLeftCtrl)}, config.NewKeyBinding(x), true, 50*time.Millisecond),
		config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(b), keys.NewChord(x, keys.ModLeftCtrl)}, config.NewKeyBinding(x), true, 200*time.Millisecond),
		config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(b), keys.NewChord(a)}, config.NewKeyBinding(y), true, 200*time.Millisecond),
	}, nil), nil)
	outMix := &tapTestOutput{}
	kMix := NewSimulatedKeyboard(cfgMixed, outMix, WithNowFunc(clock.Now), WithAfterFunc(clock.AfterFunc))
	clock.now = time.Time{}
	for _, ev := range []Event{{Key: a, Kind: Press}, {Key: a, Kind: Release}} {
		_, _ = kMix.Handle(ev)
	}
	clock.now = clock.now.Add(50 * time.Millisecond)
	for _, ev := range []Event{{Key: b, Kind: Press}, {Key: b, Kind: Release}} {
		_, _ = kMix.Handle(ev)
	}
	clock.now = clock.now.Add(250 * time.Millisecond) // Timeout: "a b" fires with mute=false -> flushes muted 'a', then outputs 'y'!
	clock.fireLatest()
	if wantMix := []Event{{Key: a, Kind: Press}, {Key: a, Kind: Release}, {Key: y, Kind: Press}, {Key: y, Kind: Release}}; !slices.Equal(outMix.events, wantMix) {
		t.Errorf("mixed mute commit events = %v, want %v", outMix.events, wantMix)
	}

	// Skip expired edge in matchTapChild: a (t=0) -> b (t=100ms, maxGap=100ms) -> C-a edge (50ms) is skipped via continue!
	clock.now = time.Time{}
	ctrl := keys.Key{ScanCode: keys.LeftCtrl}
	_, _ = kMix.Handle(Event{Key: a, Kind: Press})
	_, _ = kMix.Handle(Event{Key: a, Kind: Release})
	clock.now = clock.now.Add(100 * time.Millisecond)
	_, _ = kMix.Handle(Event{Key: b, Kind: Press})
	_, _ = kMix.Handle(Event{Key: b, Kind: Release})
	clock.now = clock.now.Add(10 * time.Millisecond)
	_, _ = kMix.Handle(Event{Key: ctrl, Kind: Press})
	_, _ = kMix.Handle(Event{Key: a, Kind: Press})
	_, _ = kMix.Handle(Event{Key: a, Kind: Release})
	_, _ = kMix.Handle(Event{Key: ctrl, Kind: Release})
	_ = kMix.flushAllTapTrackers()

	// Test replay chain mismatch error propagation (`feedTapStageReplay` error during stepResolveTapTracker + remaining tail).
	cfgChain := config.NewConfig("", config.NewLayer(nil, nil, nil, config.Taps{
		config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(b), keys.NewChord(c), keys.NewChord(d)}, config.NewKeyBinding(x), true, 200*time.Millisecond),
		config.NewTapBinding([]keys.Chord{keys.NewChord(b), keys.NewChord(d)}, config.NewKeyBinding(y), true, 200*time.Millisecond),
	}, nil), nil)
	outChainErr := &tapTestOutput{failAt: 3, err: errors.New("chain fail")}
	kChainErr := NewSimulatedKeyboard(cfgChain, outChainErr, WithNowFunc(clock.Now), WithAfterFunc(clock.AfterFunc))
	clock.now = time.Time{}
	_, _ = kChainErr.Handle(Event{Key: a, Kind: Press})
	_, _ = kChainErr.Handle(Event{Key: a, Kind: Release})
	_, _ = kChainErr.Handle(Event{Key: b, Kind: Press})
	_, _ = kChainErr.Handle(Event{Key: b, Kind: Release})
	_, _ = kChainErr.Handle(Event{Key: c, Kind: Press})
	_, _ = kChainErr.Handle(Event{Key: c, Kind: Release})
	// Interrupt with e: flushes a (1,2), replays b (matches "b d"), replays c (mismatches inside feedTapStageReplay -> flushes b press=3 fails AND calls feedTapStageReplay(c)!).
	e := keys.Key{ScanCode: keys.E}
	if _, err := kChainErr.Handle(Event{Key: e, Kind: Press}); err == nil {
		t.Fatal("expected error during chained replay mismatch")
	}
}

func TestTapUnmutedReplayBranches(t *testing.T) {
	t.Parallel()

	a := keys.Key{ScanCode: keys.A}
	b := keys.Key{ScanCode: keys.B}
	c := keys.Key{ScanCode: keys.C}
	d := keys.Key{ScanCode: keys.D}
	e := keys.Key{ScanCode: keys.E}
	x := keys.Key{ScanCode: keys.X}
	y := keys.Key{ScanCode: keys.Y}
	z := keys.Key{ScanCode: keys.Z}
	clock := &tapManualClock{}
	cfgChain := config.NewConfig("", config.NewLayer(nil, nil, nil, config.Taps{
		config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(b), keys.NewChord(c), keys.NewChord(d)}, config.NewKeyBinding(x), true, 200*time.Millisecond),
		config.NewTapBinding([]keys.Chord{keys.NewChord(b), keys.NewChord(d)}, config.NewKeyBinding(y), true, 200*time.Millisecond),
	}, nil), nil)

	// Success path for chained replay mismatch, forceAll expired/active tail replay, and unmuted replay paths.
	kChainOK := NewSimulatedKeyboard(cfgChain, new(tapTestOutput), WithNowFunc(clock.Now), WithAfterFunc(clock.AfterFunc))
	clock.now = time.Time{}
	_, _ = kChainOK.Handle(Event{Key: a, Kind: Press})
	_, _ = kChainOK.Handle(Event{Key: a, Kind: Release})
	_, _ = kChainOK.Handle(Event{Key: b, Kind: Press})
	_, _ = kChainOK.Handle(Event{Key: b, Kind: Release})
	_, _ = kChainOK.Handle(Event{Key: c, Kind: Press})
	_, _ = kChainOK.Handle(Event{Key: c, Kind: Release})
	if _, err := kChainOK.Handle(Event{Key: e, Kind: Press}); err != nil {
		t.Fatal(err)
	}
	_, _ = kChainOK.Handle(Event{Key: e, Kind: Release})

	// A forced flush resolves the replayed tail even before its deadline.
	cfgTail := config.NewConfig("", config.NewLayer(nil, nil, nil, config.Taps{
		config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(b), keys.NewChord(c)}, config.NewKeyBinding(x), true, 200*time.Millisecond),
		config.NewTapBinding([]keys.Chord{keys.NewChord(b), keys.NewChord(d)}, config.NewKeyBinding(y), true, 100*time.Millisecond),
		config.NewTapBinding([]keys.Chord{keys.NewChord(b), keys.NewChord(e)}, config.NewKeyBinding(z), false, 100*time.Millisecond),
	}, nil), nil)
	kTail := NewSimulatedKeyboard(cfgTail, new(tapTestOutput), WithNowFunc(clock.Now), WithAfterFunc(clock.AfterFunc))
	clock.now = time.Time{}
	_, _ = kTail.Handle(Event{Key: a, Kind: Press})
	_, _ = kTail.Handle(Event{Key: a, Kind: Release})
	clock.now = clock.now.Add(10 * time.Millisecond)
	_, _ = kTail.Handle(Event{Key: b, Kind: Press})
	_, _ = kTail.Handle(Event{Key: b, Kind: Release})
	if err := kTail.flushAllTapTrackers(); err != nil {
		t.Fatal(err)
	}
	// A forced flush also resolves a tail whose deadline has passed.
	clock.now = time.Time{}
	_, _ = kTail.Handle(Event{Key: a, Kind: Press})
	_, _ = kTail.Handle(Event{Key: a, Kind: Release})
	clock.now = clock.now.Add(10 * time.Millisecond)
	_, _ = kTail.Handle(Event{Key: b, Kind: Press})
	_, _ = kTail.Handle(Event{Key: b, Kind: Release})
	clock.now = clock.now.Add(250 * time.Millisecond)
	if err := kTail.flushAllTapTrackers(); err != nil {
		t.Fatal(err)
	}

	// Unmuted replay branches:
	// (a) muted "a b c" + unmuted "b d": feed a(0), b(50ms), wait 150ms, interrupt -> b (wasMuted) becomes unmuted with remaining<=0!
	cfgUnmutedReplay := config.NewConfig("", config.NewLayer(nil, nil, nil, config.Taps{
		config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(b), keys.NewChord(c)}, config.NewKeyBinding(x), true, 300*time.Millisecond),
		config.NewTapBinding([]keys.Chord{keys.NewChord(b), keys.NewChord(d)}, config.NewKeyBinding(y), false, 100*time.Millisecond),
	}, nil), nil)
	outUR := &tapTestOutput{}
	kUR := NewSimulatedKeyboard(cfgUnmutedReplay, outUR, WithNowFunc(clock.Now), WithAfterFunc(clock.AfterFunc))
	clock.now = time.Time{}
	_, _ = kUR.Handle(Event{Key: a, Kind: Press})
	_, _ = kUR.Handle(Event{Key: a, Kind: Release})
	clock.now = clock.now.Add(50 * time.Millisecond)
	_, _ = kUR.Handle(Event{Key: b, Kind: Press})
	_, _ = kUR.Handle(Event{Key: b, Kind: Release})
	clock.now = clock.now.Add(150 * time.Millisecond)
	_, _ = kUR.Handle(Event{Key: e, Kind: Press})
	_, _ = kUR.Handle(Event{Key: e, Kind: Release})
	// Also test error when forwarding wasMuted inside remaining<=0 replay.
	outURErr := &tapTestOutput{failAt: 3, err: errors.New("replay unmuted fail")}
	kURErr := NewSimulatedKeyboard(cfgUnmutedReplay, outURErr, WithNowFunc(clock.Now), WithAfterFunc(clock.AfterFunc))
	clock.now = time.Time{}
	_, _ = kURErr.Handle(Event{Key: a, Kind: Press})
	_, _ = kURErr.Handle(Event{Key: a, Kind: Release})
	clock.now = clock.now.Add(50 * time.Millisecond)
	_, _ = kURErr.Handle(Event{Key: b, Kind: Press})
	_, _ = kURErr.Handle(Event{Key: b, Kind: Release})
	clock.now = clock.now.Add(150 * time.Millisecond)
	if _, err := kURErr.Handle(Event{Key: e, Kind: Press}); err == nil {
		t.Fatal("expected error forwarding expired unmuted replay entry")
	}

	// (b) !wasMuted replay with remaining>0, plus !entry.muted tail in feedTapStageReplay, plus replay tryAdvanceTapTracker error.
	cfgUnmuted2 := config.NewConfig("", config.NewLayer(nil, nil, nil, config.Taps{
		config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(b), keys.NewChord(c)}, config.NewKeyBinding(x), false, 200*time.Millisecond),
		config.NewTapBinding([]keys.Chord{keys.NewChord(b), keys.NewChord(d)}, config.NewKeyBinding(y), false, 200*time.Millisecond),
		config.NewTapBinding([]keys.Chord{keys.NewChord(c), keys.NewChord(d)}, config.NewKeyBinding(z), false, 200*time.Millisecond),
	}, nil), nil)
	kU2 := NewSimulatedKeyboard(cfgUnmuted2, new(tapTestOutput), WithNowFunc(clock.Now), WithAfterFunc(clock.AfterFunc))
	clock.now = time.Time{}
	_, _ = kU2.Handle(Event{Key: a, Kind: Press})
	_, _ = kU2.Handle(Event{Key: a, Kind: Release})
	_, _ = kU2.Handle(Event{Key: b, Kind: Press})
	_, _ = kU2.Handle(Event{Key: b, Kind: Release})
	_, _ = kU2.Handle(Event{Key: e, Kind: Press})
	_, _ = kU2.Handle(Event{Key: e, Kind: Release})

	cfgU3 := config.NewConfig("", config.NewLayer(nil, nil, nil, config.Taps{
		config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(b), keys.NewChord(c), keys.NewChord(d)}, config.NewKeyBinding(x), false, 200*time.Millisecond),
		config.NewTapBinding([]keys.Chord{keys.NewChord(b), keys.NewChord(d)}, config.NewKeyBinding(y), false, 200*time.Millisecond),
	}, nil), nil)
	kU3 := NewSimulatedKeyboard(cfgU3, new(tapTestOutput), WithNowFunc(clock.Now), WithAfterFunc(clock.AfterFunc))
	_, _ = kU3.Handle(Event{Key: a, Kind: Press})
	_, _ = kU3.Handle(Event{Key: a, Kind: Release})
	_, _ = kU3.Handle(Event{Key: b, Kind: Press})
	_, _ = kU3.Handle(Event{Key: b, Kind: Release})
	_, _ = kU3.Handle(Event{Key: c, Kind: Press})
	_, _ = kU3.Handle(Event{Key: c, Kind: Release})
	_, _ = kU3.Handle(Event{Key: e, Kind: Press})
	_, _ = kU3.Handle(Event{Key: e, Kind: Release})

	// tryAdvanceTapTracker error inside feedTapStageReplay (terminal match on replay fails Send).
	cfgReplayTermErr2 := config.NewConfig("", config.NewLayer(nil, nil, nil, config.Taps{
		config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(b), keys.NewChord(c), keys.NewChord(d)}, config.NewKeyBinding(x), true, 200*time.Millisecond),
		config.NewTapBinding([]keys.Chord{keys.NewChord(b), keys.NewChord(c)}, config.NewKeyBinding(y), true, 200*time.Millisecond),
	}, nil), nil)
	outRTE2 := &tapTestOutput{failAt: 3, err: errors.New("replay terminal fail")}
	kRTE2 := NewSimulatedKeyboard(cfgReplayTermErr2, outRTE2, WithNowFunc(clock.Now), WithAfterFunc(clock.AfterFunc))
	_, _ = kRTE2.Handle(Event{Key: a, Kind: Press})
	_, _ = kRTE2.Handle(Event{Key: a, Kind: Release})
	_, _ = kRTE2.Handle(Event{Key: b, Kind: Press})
	_, _ = kRTE2.Handle(Event{Key: b, Kind: Release})
	_, _ = kRTE2.Handle(Event{Key: c, Kind: Press})
	_, _ = kRTE2.Handle(Event{Key: c, Kind: Release})
	if _, err := kRTE2.Handle(Event{Key: e, Kind: Press}); err == nil {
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
				config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(a)}, config.NewInlineActionBinding(config.NewKeysAction(keys.NewChord(ctrl))), true, 200*time.Millisecond),
			},
			nil,
		), nil)

		// Flush error during live global short-circuit.
		outErr := &tapTestOutput{failAt: 1, err: sendErr}
		kErr := NewSimulatedKeyboard(cfg, outErr)
		_, _ = kErr.Handle(Event{Key: a, Kind: Press})
		_, _ = kErr.Handle(Event{Key: a, Kind: Release})
		if disp, err := kErr.Handle(Event{Key: b, Kind: Press}); disp != PassThrough || !errors.Is(err, sendErr) {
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
				config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(a)}, config.NewInlineActionBinding(config.NewKeysAction(keys.NewChord(ctrl))), true, 200*time.Millisecond),
				config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(a), keys.NewChord(a)}, config.NewKeyBinding(e), true, 200*time.Millisecond),
			},
			nil,
		), nil)
		out2 := &tapTestOutput{}
		k2 := NewSimulatedKeyboard(cfgOverlap, out2)
		for _, ev := range []Event{
			{Key: a, Kind: Press},
			{Key: a, Kind: Release},
			{Key: a, Kind: Press}, // buffered as lastMatchLen=2
			{Key: c, Kind: Press}, // short-circuit in global? No, C-c wasn't matched initially because ctrl wasn't held yet; if c itself is short-circuit or not:
		} {
			if _, err := k2.Handle(ev); err != nil {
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
				config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(a)}, config.NewInlineActionBinding(config.NewKeysAction(keys.NewChord(ctrl))), true, 200*time.Millisecond),
				config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(a), keys.NewChord(a)}, config.NewKeyBinding(f), true, 200*time.Millisecond),
			},
			nil,
		), nil)
		out3 := &tapTestOutput{}
		k3 := NewSimulatedKeyboard(cfgShort, out3)
		for _, ev := range []Event{
			{Key: a, Kind: Press},
			{Key: a, Kind: Release},
			{Key: a, Kind: Press},
			{Key: c, Kind: Press},
		} {
			if _, err := k3.Handle(ev); err != nil {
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
				config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(a)}, config.NewInlineActionBinding(config.NewKeysAction(keys.NewChord(ctrl))), true, 200*time.Millisecond),
				config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(a), keys.NewChord(a)}, config.NewKeyBinding(f), true, 200*time.Millisecond),
			},
			nil,
		), nil)
		out := &tapTestOutput{}
		k := NewSimulatedKeyboard(cfg, out)
		for _, ev := range []Event{
			{Key: a, Kind: Press},
			{Key: a, Kind: Release},
			{Key: a, Kind: Press},
			{Key: c, Kind: Press},
			{Key: c, Kind: Release},
			{Key: a, Kind: Release},
		} {
			if _, err := k.Handle(ev); err != nil {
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
				config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(a)}, target, true, 100*time.Millisecond),
				config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(a), keys.NewChord(a)}, config.NewKeyBinding(c), true, 100*time.Millisecond),
			})
			base := config.NewLayer(nil, nil, config.Remaps{keys.NewChord(c): action}, config.Taps{
				config.NewTapBinding([]keys.Chord{keys.NewChord(b), keys.NewChord(b)}, config.NewKeyBinding(c), true, time.Second),
			})
			cfg := config.NewConfig("base", global, map[string]config.Layer{"base": base})
			clock := new(tapManualClock)
			out := &tapTestOutput{failAt: 1, err: sendErr}
			var asyncErr error
			k := NewSimulatedKeyboard(cfg, out,
				WithNowFunc(clock.Now), WithAfterFunc(clock.AfterFunc),
				WithErrorHandler(func(err error) { asyncErr = err }),
			)
			for _, ev := range []Event{
				{Key: b, Kind: Press},
				{Key: b, Kind: Release},
				{Key: a, Kind: Press},
				{Key: a, Kind: Release},
				{Key: a, Kind: Press},
			} {
				if _, err := k.Handle(ev); err != nil {
					t.Fatal(err)
				}
			}
			clock.now = clock.now.Add(100 * time.Millisecond)
			clock.fireLatest()
			if !errors.Is(asyncErr, sendErr) {
				t.Fatalf("timeout error = %v, want %v", asyncErr, sendErr)
			}
			if p := k.pressed[a]; p == nil || p.tapEntry != nil || !p.released {
				t.Fatalf("failed tap retained a buffered press: %+v", p)
			}
			for _, kind := range []EventKind{Press, Release} {
				if disp, err := k.Handle(Event{Key: a, Kind: kind}); disp != Consume || err != nil {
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

	k := NewSimulatedKeyboard(config.Config{}, new(tapTestOutput))
	a := keys.Key{ScanCode: keys.A}
	p := &keyPress{tapStage: tapStageGlobal}
	p.tapEntry = &bufferedTap{trigger: a, press: p, muted: true}
	k.pressed[a] = p

	if disp, err := k.Handle(Event{Key: a, Kind: Press}); disp != Consume || err != nil {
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
					config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(a)}, config.NewInlineActionBinding(config.NewLayerSwitchAction("base")), true, 200*time.Millisecond),
					config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(a), keys.NewChord(a)}, config.NewKeyBinding(e), true, 200*time.Millisecond),
					config.NewTapBinding([]keys.Chord{keys.NewChord(c), keys.NewChord(c)}, config.NewKeyBinding(e), true, 200*time.Millisecond),
				},
				nil,
			),
		})

		// Layer switch inside layerTap flush changes resolvedLayerName during handleLayerShortCircuit.
		out := &tapTestOutput{}
		k := NewSimulatedKeyboard(cfg, out)
		for _, ev := range []Event{
			{Key: f, Kind: Press},
			{Key: f, Kind: Release}, // Switch base -> nav (no toggle held).
			{Key: a, Kind: Press},
			{Key: a, Kind: Release},
			{Key: a, Kind: Press},
			{Key: a, Kind: Release},
		} {
			if _, err := k.Handle(ev); err != nil {
				t.Fatal(err)
			}
		}
		// b is @act on nav, but flushing "a a" switches to base where b is PassThrough.
		if disp, err := k.Handle(Event{Key: b, Kind: Press}); disp != PassThrough || err != nil {
			t.Fatalf("b after layer switch = (%t, %v), want (PassThrough, nil)", disp, err)
		}
		if _, err := k.Handle(Event{Key: b, Kind: Release}); err != nil {
			t.Fatal(err)
		}
		if len(out.events) != 0 {
			t.Errorf("events = %v, want none", out.events)
		}

		// Flush error on toggle release and on handleLayerShortCircuit.
		outFail := &tapTestOutput{failAt: 1, err: sendErr}
		kFail := NewSimulatedKeyboard(cfg, outFail)
		_, _ = kFail.Handle(Event{Key: g, Kind: Press})
		_, _ = kFail.Handle(Event{Key: c, Kind: Press})
		_, _ = kFail.Handle(Event{Key: c, Kind: Release})
		if _, err := kFail.Handle(Event{Key: b, Kind: Press}); !errors.Is(err, sendErr) {
			t.Fatalf("handleLayerShortCircuit flush err = %v, want sendErr", err)
		}

		outFailRel := &tapTestOutput{failAt: 1, err: sendErr}
		kFailRel := NewSimulatedKeyboard(cfg, outFailRel)
		_, _ = kFailRel.Handle(Event{Key: g, Kind: Press})
		_, _ = kFailRel.Handle(Event{Key: c, Kind: Press})
		_, _ = kFailRel.Handle(Event{Key: c, Kind: Release})
		if _, err := kFailRel.Handle(Event{Key: g, Kind: Release}); !errors.Is(err, sendErr) {
			t.Fatalf("toggle release flush err = %v, want sendErr", err)
		}

		// commitLayers error on executeLivePlan (switch to nav fails or switch back when layerTap active).
		outFailCommit := &tapTestOutput{failAt: 1, err: sendErr}
		kFailCommit := NewSimulatedKeyboard(cfg, outFailCommit)
		_, _ = kFailCommit.Handle(Event{Key: g, Kind: Press})
		_, _ = kFailCommit.Handle(Event{Key: c, Kind: Press})
		_, _ = kFailCommit.Handle(Event{Key: c, Kind: Release})
		if _, err := kFailCommit.Handle(Event{Key: f, Kind: Press}); !errors.Is(err, sendErr) {
			t.Fatalf("commitLayers flush err = %v, want sendErr", err)
		}
		// Now layerTap wasn't cleared if flush failed? Actually resetTapTracker ran before flush error, so check continueToLayerStage layer mismatch path separately if needed.
	}

	// 4. executeSyntheticPlan errors, onTapTimeout async error, repeat flush error, global->layer flush error, PauseAction error.
	{
		ctrl := keys.Key{ScanCode: keys.LeftCtrl}
		clock := &tapManualClock{}
		var asyncErr error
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
				config.NewTapBinding([]keys.Chord{keys.NewChord(c, keys.ModLeftCtrl), keys.NewChord(c)}, config.NewKeyBinding(d), true, 100*time.Millisecond),
				config.NewTapBinding([]keys.Chord{keys.NewChord(d), keys.NewChord(d)}, config.NewActionBinding("delayed"), true, 100*time.Millisecond),
				config.NewTapBinding([]keys.Chord{keys.NewChord(e), keys.NewChord(e)}, config.NewActionBinding("switch"), true, 100*time.Millisecond),
			},
			nil,
		), map[string]config.Layer{
			"other": config.NewLayer(nil, nil, nil, config.Taps{
				config.NewTapBinding([]keys.Chord{keys.NewChord(f), keys.NewChord(f)}, config.NewKeyBinding(g), true, 100*time.Millisecond),
			}, nil),
		})

		// Async timeout Send error triggers onError outside k.mu.
		outTimeoutErr := &tapTestOutput{err: sendErr}
		kTimeout := NewSimulatedKeyboard(cfg, outTimeoutErr,
			WithNowFunc(clock.Now),
			WithAfterFunc(clock.AfterFunc),
			WithErrorHandler(func(err error) { asyncErr = err }),
		)
		_, _ = kTimeout.Handle(Event{Key: ctrl, Kind: Press})
		_, _ = kTimeout.Handle(Event{Key: c, Kind: Press})
		_, _ = kTimeout.Handle(Event{Key: c, Kind: Release})
		_, _ = kTimeout.Handle(Event{Key: ctrl, Kind: Release})
		clock.now = clock.now.Add(150 * time.Millisecond)
		clock.fireLatest()
		if !errors.Is(asyncErr, sendErr) {
			t.Fatalf("async timeout err = %v, want sendErr", asyncErr)
		}

		// Repeat flush error when key held in tapTracker.
		outRepErr := &tapTestOutput{err: sendErr}
		kRep := NewSimulatedKeyboard(cfg, outRepErr, WithNowFunc(clock.Now), WithAfterFunc(clock.AfterFunc))
		_, _ = kRep.Handle(Event{Key: d, Kind: Press})
		if _, err := kRep.Handle(Event{Key: d, Kind: Press}); !errors.Is(err, sendErr) {
			t.Fatalf("repeat flush err = %v, want sendErr", err)
		}

		// ReleaseAll during pending tap and PauseAction flush error.
		cfgPause := config.NewConfig("", config.NewLayer(
			config.Actions{"pause-after": config.NewMultiAction(config.NewDelayAction(10*time.Millisecond), config.NewPauseAction())},
			nil,
			config.Remaps{keys.NewChord(b): config.NewActionBinding("pause-after")},
			config.Taps{
				config.NewTapBinding([]keys.Chord{keys.NewChord(d), keys.NewChord(d)}, config.NewKeyBinding(e), true, 100*time.Millisecond),
			},
			nil,
		), nil)
		outPauseErr := &tapTestOutput{err: sendErr}
		var pauseAsyncErr error
		kPause := NewSimulatedKeyboard(cfgPause, outPauseErr,
			WithNowFunc(clock.Now),
			WithAfterFunc(clock.AfterFunc),
			WithErrorHandler(func(err error) { pauseAsyncErr = err }),
		)
		_, _ = kPause.Handle(Event{Key: b, Kind: Press})
		bTimer := clock.timers[len(clock.timers)-1]
		_, _ = kPause.Handle(Event{Key: d, Kind: Press})
		_, _ = kPause.Handle(Event{Key: d, Kind: Release})
		bTimer.fn()
		if !errors.Is(pauseAsyncErr, sendErr) {
			t.Fatalf("PauseAction flush err = %v, want sendErr", pauseAsyncErr)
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
		clock := &tapManualClock{}
		// Trigger synthetic C-c timeout with ctrl released while C-c maps to "e" in global.remaps?
		// Wait: if "c c" is in global.taps and "C-c = e" in layer.remaps, then flushing "c" (with remainingMod=ModLeftCtrl) runs layer.remaps C-c = e (suppressMods=ModLeftCtrl)!
		cfg := config.NewConfig("base", config.NewLayer(
			config.Actions{
				"delayed": config.NewMultiAction(config.NewDelayAction(10*time.Millisecond), config.NewSendKeysAction(keys.NewChord(g))),
			},
			nil,
			nil,
			config.Taps{
				config.NewTapBinding([]keys.Chord{keys.NewChord(c, keys.ModLeftCtrl), keys.NewChord(c)}, config.NewKeyBinding(d), true, 100*time.Millisecond),
				config.NewTapBinding([]keys.Chord{keys.NewChord(e), keys.NewChord(e)}, config.NewActionBinding("delayed"), true, 100*time.Millisecond),
				config.NewTapBinding([]keys.Chord{keys.NewChord(e), keys.NewChord(e), keys.NewChord(e)}, config.NewKeyBinding(f), true, 100*time.Millisecond),
				config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(a)}, config.NewKeyBinding(f), true, 100*time.Millisecond),
			},
			nil,
		), map[string]config.Layer{
			"base": config.NewLayer(nil, nil, config.Remaps{
				keys.NewChord(c, keys.ModLeftCtrl): config.NewKeyBinding(e),
			}, nil, nil),
		})

		// suppressModifiers error in executeSyntheticPlan when ctrl is held and C-c flushes (1: ctrl:up inside suppressModifiers).
		outSup := &tapTestOutput{failAt: 1, err: sendErr}
		kSup := NewSimulatedKeyboard(cfg, outSup, WithNowFunc(clock.Now), WithAfterFunc(clock.AfterFunc))
		_, _ = kSup.Handle(Event{Key: ctrl, Kind: Press})
		_, _ = kSup.Handle(Event{Key: c, Kind: Press})
		if _, err := kSup.Handle(Event{Key: a, Kind: Press}); !errors.Is(err, sendErr) {
			t.Fatalf("suppressModifiers err = %v, want sendErr", err)
		}

		// runStepsFrom error in executeSyntheticPlan (fail on step key press).
		outStep := &tapTestOutput{failAt: 1, err: sendErr}
		kStep := NewSimulatedKeyboard(cfg, outStep, WithNowFunc(clock.Now), WithAfterFunc(clock.AfterFunc))
		_, _ = kStep.Handle(Event{Key: a, Kind: Press})
		if _, err := kStep.Handle(Event{Key: b, Kind: Press}); !errors.Is(err, sendErr) {
			t.Fatalf("runStepsFrom synthetic err = %v, want sendErr", err)
		}

		// acquireKeys(extraModKeys) error when flushing released C-c with unknown/unmapped C-c.
		cfgModErr := config.NewConfig("", config.NewLayer(nil, nil, nil, config.Taps{
			config.NewTapBinding([]keys.Chord{keys.NewChord(c, keys.ModLeftCtrl), keys.NewChord(c)}, config.NewKeyBinding(d), true, 100*time.Millisecond),
		}, nil), nil)
		outModErr := &tapTestOutput{failAt: 3, err: sendErr} // 1: ctrl down (passthrough), 2: ctrl up (passthrough), 3: ctrl down (extraModKeys)
		kModErr := NewSimulatedKeyboard(cfgModErr, outModErr, WithNowFunc(clock.Now), WithAfterFunc(clock.AfterFunc))
		_, _ = kModErr.Handle(Event{Key: ctrl, Kind: Press})
		_, _ = kModErr.Handle(Event{Key: c, Kind: Press})
		_, _ = kModErr.Handle(Event{Key: c, Kind: Release})
		_, _ = kModErr.Handle(Event{Key: ctrl, Kind: Release})
		if _, err := kModErr.Handle(Event{Key: b, Kind: Press}); !errors.Is(err, sendErr) {
			t.Fatalf("acquireKeys(extraModKeys) err = %v, want sendErr", err)
		}

		// releaseSuppressedPresses error in executeSyntheticPlan: hold C-c (suppresses ctrl via layer.remaps C-c=e? Wait: C-a isn't suppressing; put C-b=d in base.remaps).
		cfgRoll := config.NewConfig("base", config.NewLayer(nil, nil, nil, config.Taps{
			config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(a)}, config.NewKeyBinding(f), true, 100*time.Millisecond),
		}, nil), map[string]config.Layer{
			"base": config.NewLayer(nil, nil, config.Remaps{
				keys.NewChord(b, keys.ModLeftCtrl): config.NewKeyBinding(d),
			}, nil, nil),
		})
		outRoll := &tapTestOutput{failAt: 3, err: sendErr} // 1: ctrl:up, 2: d:down, 3: d:up (releaseSuppressedPresses on flush of a)
		kRoll := NewSimulatedKeyboard(cfgRoll, outRoll, WithNowFunc(clock.Now), WithAfterFunc(clock.AfterFunc))
		_, _ = kRoll.Handle(Event{Key: ctrl, Kind: Press})
		_, _ = kRoll.Handle(Event{Key: b, Kind: Press})
		_, _ = kRoll.Handle(Event{Key: ctrl, Kind: Release})
		_, _ = kRoll.Handle(Event{Key: a, Kind: Press})
		if _, err := kRoll.Handle(Event{Key: c, Kind: Press}); !errors.Is(err, sendErr) {
			t.Fatalf("releaseSuppressedPresses synthetic err = %v, want sendErr", err)
		}

		// Delayed action fired while 2nd tap already released (`!stillHeld && waiting`).
		outDelayRel := &tapTestOutput{}
		kDelayRel := NewSimulatedKeyboard(cfg, outDelayRel, WithNowFunc(clock.Now), WithAfterFunc(clock.AfterFunc))
		_, _ = kDelayRel.Handle(Event{Key: e, Kind: Press})
		_, _ = kDelayRel.Handle(Event{Key: e, Kind: Release})
		_, _ = kDelayRel.Handle(Event{Key: e, Kind: Press})
		_, _ = kDelayRel.Handle(Event{Key: e, Kind: Release})
		clock.now = clock.now.Add(150 * time.Millisecond)
		clock.fireLatest() // Fires "e e" -> delayed while already released (`releasePending = true`)!
		clock.now = clock.now.Add(20 * time.Millisecond)
		clock.fireLatest() // Delay finishes and releases cleanly.
		if want := []Event{{Key: g, Kind: Press}, {Key: g, Kind: Release}}; !slices.Equal(outDelayRel.events, want) {
			t.Errorf("released delayed events = %v, want %v", outDelayRel.events, want)
		}

		// Delayed action fired while 2nd tap still held (`stillHeld && waiting`).
		outDelay := &tapTestOutput{}
		kDelay := NewSimulatedKeyboard(cfg, outDelay, WithNowFunc(clock.Now), WithAfterFunc(clock.AfterFunc))
		_, _ = kDelay.Handle(Event{Key: e, Kind: Press})
		_, _ = kDelay.Handle(Event{Key: e, Kind: Release})
		_, _ = kDelay.Handle(Event{Key: e, Kind: Press})
		clock.now = clock.now.Add(150 * time.Millisecond)
		clock.fireLatest() // Fires "e e" -> delayed while e is still held!
		clock.now = clock.now.Add(20 * time.Millisecond)
		clock.fireLatest() // Delay finishes while e held.
		if _, err := kDelay.Handle(Event{Key: e, Kind: Release}); err != nil {
			t.Fatal(err)
		}
		if want := []Event{{Key: g, Kind: Press}, {Key: g, Kind: Release}}; !slices.Equal(outDelay.events, want) {
			t.Errorf("stillHeld delayed events = %v, want %v", outDelay.events, want)
		}

		// Global.taps -> global.taps RemapKey target fired via timeout (isLive=false, !shortCircuit).
		cfgRemapTap := config.NewConfig("", config.NewLayer(nil, nil, nil, config.Taps{
			config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(a)}, config.NewKeyBinding(f), true, 100*time.Millisecond),
			config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(a), keys.NewChord(a)}, config.NewKeyBinding(g), true, 100*time.Millisecond),
		}, nil), nil)
		outRemap := &tapTestOutput{}
		kRemap := NewSimulatedKeyboard(cfgRemapTap, outRemap, WithNowFunc(clock.Now), WithAfterFunc(clock.AfterFunc))
		for _, ev := range []Event{
			{Key: a, Kind: Press},
			{Key: a, Kind: Release},
			{Key: a, Kind: Press},
			{Key: a, Kind: Release},
		} {
			if _, err := kRemap.Handle(ev); err != nil {
				t.Fatal(err)
			}
		}
		clock.now = clock.now.Add(150 * time.Millisecond)
		clock.fireLatest()
		if want := []Event{{Key: f, Kind: Press}, {Key: f, Kind: Release}}; !slices.Equal(outRemap.events, want) {
			t.Errorf("timeout RemapKey target events = %v, want %v", outRemap.events, want)
		}

		// Global.taps short-circuit flushing layerTap with error.
		cfgGlobalOverLayer := config.NewConfig("base", config.NewLayer(
			config.Actions{"act": config.NewSendKeysAction(keys.NewChord(g))},
			nil,
			nil,
			config.Taps{
				config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(a)}, config.NewActionBinding("act"), true, 100*time.Millisecond),
			},
			nil,
		), map[string]config.Layer{
			"base": config.NewLayer(nil, nil, nil, config.Taps{
				config.NewTapBinding([]keys.Chord{keys.NewChord(b), keys.NewChord(b)}, config.NewKeyBinding(f), true, 100*time.Millisecond),
			}, nil),
		})
		outGL := &tapTestOutput{failAt: 1, err: sendErr}
		kGL := NewSimulatedKeyboard(cfgGlobalOverLayer, outGL)
		_, _ = kGL.Handle(Event{Key: b, Kind: Press})
		_, _ = kGL.Handle(Event{Key: b, Kind: Release})
		_, _ = kGL.Handle(Event{Key: a, Kind: Press})
		_, _ = kGL.Handle(Event{Key: a, Kind: Release})
		if _, err := kGL.Handle(Event{Key: a, Kind: Press}); !errors.Is(err, sendErr) {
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
		clock := &tapManualClock{}
		// global.taps "a b", layer.taps "a c" -> holding a, tapping x flushes a (stillHeld!) into layer.taps "a c" (`entry.press != nil` in attachBufferedPress).
		cfgCross := config.NewConfig("base", config.NewLayer(
			config.Actions{
				"delayed-switch": config.NewMultiAction(config.NewDelayAction(10*time.Millisecond), config.NewLayerSwitchAction("nav")),
			},
			nil,
			config.Remaps{keys.NewChord(f): config.NewActionBinding("delayed-switch")},
			config.Taps{
				config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(b)}, config.NewKeyBinding(g), true, 200*time.Millisecond),
				config.NewTapBinding([]keys.Chord{keys.NewChord(d), keys.NewChord(d)}, config.NewKeyBinding(e), true, 200*time.Millisecond),
				config.NewTapBinding([]keys.Chord{keys.NewChord(d), keys.NewChord(d), keys.NewChord(d)}, config.NewKeyBinding(g), true, 200*time.Millisecond),
			},
			nil,
		), map[string]config.Layer{
			"base": config.NewLayer(nil, nil, nil, config.Taps{
				config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(c)}, config.NewKeyBinding(e), true, 200*time.Millisecond),
				config.NewTapBinding([]keys.Chord{keys.NewChord(d), keys.NewChord(d)}, config.NewKeyBinding(e), true, 200*time.Millisecond),
			}, nil),
			"nav": config.NewLayer(nil, nil, nil, nil, nil),
		})
		outCross := &tapTestOutput{}
		kCross := NewSimulatedKeyboard(cfgCross, outCross, WithNowFunc(clock.Now), WithAfterFunc(clock.AfterFunc))
		_, _ = kCross.Handle(Event{Key: a, Kind: Press})
		_, _ = kCross.Handle(Event{Key: c, Kind: Press}) // Mismatch in globalTap -> flushes a (still held!) -> enters layerTap "a c" -> matches c -> outputs e!
		_, _ = kCross.Handle(Event{Key: c, Kind: Release})
		_, _ = kCross.Handle(Event{Key: a, Kind: Release})
		if want := []Event{{Key: e, Kind: Press}, {Key: e, Kind: Release}}; !slices.Equal(outCross.events, want) {
			t.Errorf("cross-stage held press events = %v, want %v", outCross.events, want)
		}

		// Repeat on 1st held tap when 2nd tap is ALSO held as part of overlapping prefix ("d d" + "d d d"):
		// Wait: "d" 1st press cannot stay in k.pressed with same key if 2nd "d" is pressed without releasing 1st "d" (different physical key needed: e.g. "a b" + "a b c"!).
		cfgTwoKeys := config.NewConfig("", config.NewLayer(nil, nil, nil, config.Taps{
			config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(b)}, config.NewKeyBinding(e), true, 200*time.Millisecond),
			config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(b), keys.NewChord(c)}, config.NewKeyBinding(f), true, 200*time.Millisecond),
		}, nil), nil)
		kTwo := NewSimulatedKeyboard(cfgTwoKeys, new(tapTestOutput), WithNowFunc(clock.Now), WithAfterFunc(clock.AfterFunc))
		_, _ = kTwo.Handle(Event{Key: a, Kind: Press})
		_, _ = kTwo.Handle(Event{Key: b, Kind: Press})
		// Repeat a while both a and b are buffered (lastMatchLen=2 -> "a b" commits and marks 'a' released!).
		if disp, err := kTwo.Handle(Event{Key: a, Kind: Press}); disp != Consume || err != nil {
			t.Fatalf("repeat a after rollover match = (%t, %v)", disp, err)
		}
		_, _ = kTwo.Handle(Event{Key: a, Kind: Release})
		_, _ = kTwo.Handle(Event{Key: b, Kind: Release})

		// Repeat on 1st held tap in layer.taps (exercises trackerFor(tapStageLayer) and normal repeat continuation after flush).
		cfgLayerRep := config.NewConfig("base", config.NewLayer(nil, nil, nil, nil, nil), map[string]config.Layer{
			"base": config.NewLayer(nil, nil, nil, config.Taps{
				config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(a)}, config.NewKeyBinding(e), true, 200*time.Millisecond),
			}, nil),
		})
		outLR2 := &tapTestOutput{}
		kLR2 := NewSimulatedKeyboard(cfgLayerRep, outLR2, WithNowFunc(clock.Now), WithAfterFunc(clock.AfterFunc))
		_, _ = kLR2.Handle(Event{Key: a, Kind: Press})
		if _, err := kLR2.Handle(Event{Key: a, Kind: Press}); err != nil {
			t.Fatal(err)
		}
		_, _ = kLR2.Handle(Event{Key: a, Kind: Release})
		if want := []Event{{Key: a, Kind: Press}, {Key: a, Kind: Press}, {Key: a, Kind: Release}}; !slices.Equal(outLR2.events, want) {
			t.Errorf("layer tap repeat flush events = %v, want %v", outLR2.events, want)
		}

		// Global.taps (mute=true) held key repeats -> flushes globalTap into layerTap ("a c") -> nextP.tapEntry != nil -> flushes layerTap too!
		cfgGlobalToLayerRepeat := config.NewConfig("base", config.NewLayer(nil, nil, nil, config.Taps{
			config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(b)}, config.NewKeyBinding(e), true, 200*time.Millisecond),
		}, nil), map[string]config.Layer{
			"base": config.NewLayer(nil, nil, nil, config.Taps{
				config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(c)}, config.NewKeyBinding(f), true, 200*time.Millisecond),
			}, nil),
		})
		outGTLR := &tapTestOutput{}
		kGTLR := NewSimulatedKeyboard(cfgGlobalToLayerRepeat, outGTLR, WithNowFunc(clock.Now), WithAfterFunc(clock.AfterFunc))
		_, _ = kGTLR.Handle(Event{Key: a, Kind: Press})
		if _, err := kGTLR.Handle(Event{Key: a, Kind: Press}); err != nil {
			t.Fatal(err)
		}
		_, _ = kGTLR.Handle(Event{Key: a, Kind: Release})
		if want := []Event{{Key: a, Kind: Press}, {Key: a, Kind: Press}, {Key: a, Kind: Release}}; !slices.Equal(outGTLR.events, want) {
			t.Errorf("global->layer tap repeat flush events = %v, want %v", outGTLR.events, want)
		}

		// resumePress commitLayers flush of layerTap (error).
		var delayErr error
		cfgLayerResume := config.NewConfig("base", config.NewLayer(
			config.Actions{"delayed-switch": config.NewMultiAction(config.NewDelayAction(10*time.Millisecond), config.NewLayerSwitchAction("nav"))},
			nil,
			config.Remaps{keys.NewChord(f): config.NewActionBinding("delayed-switch")},
			nil,
			nil,
		), map[string]config.Layer{
			"base": config.NewLayer(nil, nil, nil, config.Taps{
				config.NewTapBinding([]keys.Chord{keys.NewChord(c), keys.NewChord(c)}, config.NewKeyBinding(e), true, 200*time.Millisecond),
			}, nil),
			"nav": config.NewLayer(nil, nil, nil, nil, nil),
		})
		outLR := &tapTestOutput{failAt: 1, err: sendErr}
		kLR := NewSimulatedKeyboard(cfgLayerResume, outLR,
			WithNowFunc(clock.Now),
			WithAfterFunc(clock.AfterFunc),
			WithErrorHandler(func(err error) { delayErr = err }),
		)
		_, _ = kLR.Handle(Event{Key: f, Kind: Press})
		fTimer := clock.timers[len(clock.timers)-1]
		_, _ = kLR.Handle(Event{Key: c, Kind: Press})
		_, _ = kLR.Handle(Event{Key: c, Kind: Release})
		fTimer.fn()
		if !errors.Is(delayErr, sendErr) {
			t.Fatalf("resumePress commitLayers flush err = %v, want sendErr", delayErr)
		}

		// stillHeld && !waiting with layer-switch inside executeSyntheticPlan, and fallbackOrConsume(isLive=false).
		cfgStillSwitch := config.NewConfig("base", config.NewLayer(nil, nil, nil, config.Taps{
			config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(a)}, config.NewInlineActionBinding(config.NewLayerSwitchAction("nav")), true, 200*time.Millisecond),
			config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(a), keys.NewChord(a)}, config.NewKeyBinding(e), true, 200*time.Millisecond),
		}, nil), map[string]config.Layer{
			"base": config.NewLayer(nil, nil, config.Remaps{keys.NewChord(b): config.NewActionBinding("missing")}, nil, nil),
			"nav":  config.NewLayer(nil, nil, nil, nil, nil),
		})
		kSS := NewSimulatedKeyboard(cfgStillSwitch, new(tapTestOutput), WithNowFunc(clock.Now), WithAfterFunc(clock.AfterFunc))
		_, _ = kSS.Handle(Event{Key: a, Kind: Press})
		_, _ = kSS.Handle(Event{Key: a, Kind: Release})
		_, _ = kSS.Handle(Event{Key: a, Kind: Press})
		clock.now = clock.now.Add(250 * time.Millisecond)
		clock.fireLatest() // Executes stillHeld && !waiting layer-switch!
		if kSS.resolvedLayerName() != "nav" {
			t.Errorf("resolvedLayerName = %q, want nav", kSS.resolvedLayerName())
		}
		_, _ = kSS.Handle(Event{Key: a, Kind: Release})

		// fallbackOrConsume(isLive=false): layerTap flush error when globalTap flushes an entry into handleLayerShortCircuit.
		cfgSynFallback := config.NewConfig("base", config.NewLayer(nil, nil, nil, config.Taps{
			config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(c)}, config.NewKeyBinding(e), true, 200*time.Millisecond),
		}, nil), map[string]config.Layer{
			"base": config.NewLayer(
				config.Actions{"act": config.NewSendKeysAction(keys.NewChord(g))},
				nil,
				config.Remaps{keys.NewChord(a): config.NewActionBinding("act")},
				config.Taps{
					config.NewTapBinding([]keys.Chord{keys.NewChord(b), keys.NewChord(b)}, config.NewKeyBinding(e), true, 200*time.Millisecond),
				},
				nil,
			),
		})
		outSF := &tapTestOutput{failAt: 1, err: sendErr}
		kSF := NewSimulatedKeyboard(cfgSynFallback, outSF, WithNowFunc(clock.Now), WithAfterFunc(clock.AfterFunc))
		_, _ = kSF.Handle(Event{Key: b, Kind: Press})
		_, _ = kSF.Handle(Event{Key: b, Kind: Release}) // buffered in layerTap
		_, _ = kSF.Handle(Event{Key: a, Kind: Press})
		_, _ = kSF.Handle(Event{Key: a, Kind: Release}) // buffered in globalTap
		// Flush globalTap ('a') -> forwards 'a' (isLive=false!) into base.remaps short-circuit -> handleLayerShortCircuit fails flushing 'b'!
		if _, err := kSF.Handle(Event{Key: d, Kind: Press}); !errors.Is(err, sendErr) {
			t.Fatalf("synthetic fallback err = %v, want sendErr", err)
		}

		// handleLayerShortCircuit when layerTap flush succeeds WITHOUT changing layer.
		outLayerOK := &tapTestOutput{}
		kLayerOK := NewSimulatedKeyboard(cfgSynFallback, outLayerOK, WithNowFunc(clock.Now), WithAfterFunc(clock.AfterFunc))
		_, _ = kLayerOK.Handle(Event{Key: b, Kind: Press})
		_, _ = kLayerOK.Handle(Event{Key: b, Kind: Release})
		_, _ = kLayerOK.Handle(Event{Key: a, Kind: Press})
		_, _ = kLayerOK.Handle(Event{Key: a, Kind: Release})
		if _, err := kLayerOK.Handle(Event{Key: d, Kind: Press}); err != nil {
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
	}); got != nil {
		t.Fatalf("compileTaps(invalid tapDances) = %#v, want nil", got)
	}

	// Duplicate/conflicting root edges are skipped; distinct modifiers on same key are allowed; non-positive timeout defaults.
	root := compileTaps(
		config.Taps{
			config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(b)}, config.NewKeyBinding(c), true, 150*time.Millisecond),
		},
		config.TapDances{
			// Conflicts with tap rule starting with plain 'a' -> skipped.
			{Sequence: []keys.Chord{keys.NewChord(a), keys.NewChord(c)}, Targets: []config.Binding{config.NewKeyBinding(b), config.NewKeyBinding(c)}, Timeout: 100 * time.Millisecond},
			// Valid tap-dance starting with C-a; non-positive timeout falls back to DefaultTapTimeout.
			{Sequence: []keys.Chord{keys.NewChord(a, keys.ModCtrl), keys.NewChord(a, keys.ModCtrl)}, Targets: []config.Binding{config.NewKeyBinding(b), config.NewKeyBinding(c)}, Timeout: 0},
			// Conflicts with previous tap-dance starting with C-a -> skipped.
			{Sequence: []keys.Chord{keys.NewChord(a, keys.ModCtrl), keys.NewChord(d)}, Targets: []config.Binding{config.NewKeyBinding(c), config.NewKeyBinding(d)}, Timeout: 100 * time.Millisecond},
		},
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
		clock := &tapManualClock{}
		cfg := config.NewConfig("", config.NewLayer(nil, nil, nil, nil, config.TapDances{
			config.NewTapDanceBinding(
				[]keys.Chord{keys.NewChord(a), keys.NewChord(a), keys.NewChord(a)},
				[]config.Binding{config.NewKeyBinding(x), config.NewKeyBinding(y), config.NewKeyBinding(z)},
				150*time.Millisecond,
			),
		}), nil)
		out := &tapTestOutput{}
		k := NewSimulatedKeyboard(cfg, out, WithNowFunc(clock.Now), WithAfterFunc(clock.AfterFunc))

		// Tap 1 -> x immediately; tap 2 within 100ms -> y immediately; timeout -> resets.
		_, _ = k.Handle(Event{Key: a, Kind: Press})
		_, _ = k.Handle(Event{Key: a, Kind: Release})
		clock.now = clock.now.Add(100 * time.Millisecond)
		_, _ = k.Handle(Event{Key: a, Kind: Press})
		_, _ = k.Handle(Event{Key: a, Kind: Release})
		if want := []Event{{Key: x, Kind: Press}, {Key: x, Kind: Release}, {Key: y, Kind: Press}, {Key: y, Kind: Release}}; !slices.Equal(out.events, want) {
			t.Fatalf("after 2 taps events = %v, want %v", out.events, want)
		}
		clock.now = clock.now.Add(200 * time.Millisecond)
		clock.fireLatest() // Resolves empty entries cleanly; next tap starts from x again.
		_, _ = k.Handle(Event{Key: a, Kind: Press})
		_, _ = k.Handle(Event{Key: a, Kind: Release})
		clock.now = clock.now.Add(50 * time.Millisecond)
		_, _ = k.Handle(Event{Key: a, Kind: Press})
		_, _ = k.Handle(Event{Key: a, Kind: Release})
		clock.now = clock.now.Add(50 * time.Millisecond)
		_, _ = k.Handle(Event{Key: a, Kind: Press})
		_, _ = k.Handle(Event{Key: a, Kind: Release})
		if k.globalTap.node != nil {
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
		outErr := &tapTestOutput{failAt: 1, err: sendErr}
		kErr := NewSimulatedKeyboard(cfg, outErr, WithNowFunc(clock.Now), WithAfterFunc(clock.AfterFunc))
		if _, err := kErr.Handle(Event{Key: a, Kind: Press}); !errors.Is(err, sendErr) {
			t.Fatalf("advanceImmediateTapStep err = %v, want sendErr", err)
		}
	}

	// 2. Replay from muted `taps` into `tap-dance` (remaining > 0 and remaining <= 0) and from unmuted `taps` (non-terminal and terminal).
	{
		clock := &tapManualClock{}
		// Muted "x a d" (timeout 300ms) + tap-dance "a b c" = [y, z, d] (timeout 100ms).
		cfgMuted := config.NewConfig("", config.NewLayer(
			nil,
			nil,
			nil,
			config.Taps{
				config.NewTapBinding([]keys.Chord{keys.NewChord(x), keys.NewChord(a), keys.NewChord(d)}, config.NewKeyBinding(e), true, 300*time.Millisecond),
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
		outPos := &tapTestOutput{}
		kPos := NewSimulatedKeyboard(cfgMuted, outPos, WithNowFunc(clock.Now), WithAfterFunc(clock.AfterFunc))
		_, _ = kPos.Handle(Event{Key: x, Kind: Press})
		_, _ = kPos.Handle(Event{Key: x, Kind: Release})
		clock.now = clock.now.Add(20 * time.Millisecond)
		_, _ = kPos.Handle(Event{Key: a, Kind: Press})
		_, _ = kPos.Handle(Event{Key: a, Kind: Release})
		clock.now = clock.now.Add(20 * time.Millisecond)
		if disp, err := kPos.Handle(Event{Key: e, Kind: Press}); disp != PassThrough || err != nil {
			t.Fatalf("interrupting e press = (%t, %v), want (PassThrough, nil)", disp, err)
		}
		if disp, err := kPos.Handle(Event{Key: e, Kind: Release}); disp != PassThrough || err != nil {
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

		// (b) remaining <= 0: x(0), a(50ms), wait 150ms -> fire timeout -> flushes x, replays muted a (now-at=150ms >= 100ms) -> executes y AND resets tracker!
		outExp := &tapTestOutput{}
		kExp := NewSimulatedKeyboard(cfgMuted, outExp, WithNowFunc(clock.Now), WithAfterFunc(clock.AfterFunc))
		clock.now = time.Time{}
		_, _ = kExp.Handle(Event{Key: x, Kind: Press})
		_, _ = kExp.Handle(Event{Key: x, Kind: Release})
		clock.now = clock.now.Add(50 * time.Millisecond)
		_, _ = kExp.Handle(Event{Key: a, Kind: Press})
		_, _ = kExp.Handle(Event{Key: a, Kind: Release})
		clock.now = clock.now.Add(150 * time.Millisecond)
		clock.fireLatest()
		if kExp.globalTap.node != nil {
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

		// (c) Unmuted `taps` replay into non-terminal AND terminal `tap-dance` nodes (must not double-emit!).
		cfgUnmuted := config.NewConfig("", config.NewLayer(
			nil,
			nil,
			nil,
			config.Taps{
				config.NewTapBinding([]keys.Chord{keys.NewChord(x), keys.NewChord(a), keys.NewChord(b), keys.NewChord(d)}, config.NewKeyBinding(e), false, 200*time.Millisecond),
			},
			config.TapDances{
				config.NewTapDanceBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(b)}, []config.Binding{config.NewKeyBinding(y), config.NewKeyBinding(z)}, 200*time.Millisecond),
			},
		), nil)
		outUnm := &tapTestOutput{}
		kUnm := NewSimulatedKeyboard(cfgUnmuted, outUnm, WithNowFunc(clock.Now), WithAfterFunc(clock.AfterFunc))
		clock.now = time.Time{}
		for _, key := range []keys.Key{x, a, b, e} {
			if disp, err := kUnm.Handle(Event{Key: key, Kind: Press}); disp != PassThrough || err != nil {
				t.Fatalf("unmuted key %v press = (%t, %v), want (PassThrough, nil)", key, disp, err)
			}
			if disp, err := kUnm.Handle(Event{Key: key, Kind: Release}); disp != PassThrough || err != nil {
				t.Fatalf("unmuted key %v release = (%t, %v), want (PassThrough, nil)", key, disp, err)
			}
		}
		// Since "x a b d" has mute=false, x, a, b passed through immediately; replaying a (non-terminal) and b (terminal) into tap-dance "a b" must NOT emit y or z.
		if len(outUnm.events) != 0 {
			t.Errorf("unmuted replay events = %v, want none", outUnm.events)
		}
	}

	// 3. Layer switch during layer tap-dance step 1 resets layerTap cleanly (including expired replay path).
	{
		clock := &tapManualClock{}
		cfgLayer := config.NewConfig("base", config.NewLayer(nil, nil, nil, nil, nil), map[string]config.Layer{
			"base": config.NewLayer(
				nil,
				nil,
				nil,
				config.Taps{
					config.NewTapBinding([]keys.Chord{keys.NewChord(x), keys.NewChord(a), keys.NewChord(d)}, config.NewKeyBinding(e), true, 300*time.Millisecond),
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
		outLayer := &tapTestOutput{}
		kLayer := NewSimulatedKeyboard(cfgLayer, outLayer, WithNowFunc(clock.Now), WithAfterFunc(clock.AfterFunc))
		_, _ = kLayer.Handle(Event{Key: x, Kind: Press})
		_, _ = kLayer.Handle(Event{Key: x, Kind: Release})
		clock.now = clock.now.Add(50 * time.Millisecond)
		_, _ = kLayer.Handle(Event{Key: a, Kind: Press})
		_, _ = kLayer.Handle(Event{Key: a, Kind: Release})
		clock.now = clock.now.Add(150 * time.Millisecond)
		clock.fireLatest() // Flushes x, replays muted a (expired) -> switches to nav (resets layerTap inside commitLayers!).
		if kLayer.resolvedLayerName() != "nav" || kLayer.layerTap.node != nil {
			t.Fatalf("layer=%q layerTap.node=%v, want nav and nil", kLayer.resolvedLayerName(), kLayer.layerTap.node)
		}
	}
}
