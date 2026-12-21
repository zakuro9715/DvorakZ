package keyboard

import (
	"slices"
	"testing"
	"time"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/keys"
)

func TestResolvePlanShiftedDefinitions(t *testing.T) {
	t.Parallel()

	one := keys.Key{ScanCode: keys.Digit1}
	two := keys.Key{ScanCode: keys.Digit2}
	zero := keys.Key{ScanCode: keys.Digit0}
	a := keys.Key{ScanCode: keys.A}
	b := keys.Key{ScanCode: keys.B}
	x := keys.Key{ScanCode: keys.X}
	y := keys.Key{ScanCode: keys.Y}
	z := keys.Key{ScanCode: keys.Z}

	global := config.NewLayer(nil, nil, nil, nil)
	global.ShiftedDefinitions = config.ShiftedDefinitions{
		{Key: zero}: {one: config.NewKeyBinding(two)},
	}
	base := config.NewLayer(nil, config.Bindings{
		one: config.NewKeyBinding(a),
		two: config.NewKeyBinding(b),
	}, config.Remaps{
		keys.NewChord(one, keys.ModLeftCtrl): config.NewKeyBinding(x),
	}, nil)
	base.ShiftedDefinitions = config.ShiftedDefinitions{
		{Modifiers: keys.ModCtrl}:            {two: config.NewKeyBinding(x)},
		{Modifiers: keys.ModLeftCtrl}:        {two: config.NewKeyBinding(y)},
		{Modifiers: keys.ModCtrl, Key: zero}: {two: config.NewKeyBinding(z)},
	}
	cfg := compileConfig(config.NewConfig("base", global, map[string]config.Layer{"base": base}))

	if plan := resolvePlan(cfg, "", one, 0, map[keys.Key]bool{zero: true}); plan.passthrough || !slices.Equal(plan.steps[0].keys, []keys.Key{b}) {
		t.Errorf("shifted global definition = %#v, want [b]", plan)
	}
	if plan := resolvePlan(cfg, "", two, keys.ModLeftCtrl, nil); plan.passthrough || !slices.Equal(plan.steps[0].keys, []keys.Key{y}) {
		t.Errorf("specific shifted definition = %#v, want [y]", plan)
	}
	if plan := resolvePlan(cfg, "", two, keys.ModLeftCtrl, map[keys.Key]bool{zero: true}); plan.passthrough || !slices.Equal(plan.steps[0].keys, []keys.Key{z}) {
		t.Errorf("more specific shifted definition = %#v, want [z]", plan)
	}

	// Deterministic tie-breaking across shifted keys differing only by Extended flag.
	kpEnter := keys.Key{ScanCode: keys.Enter, Extended: true}
	enter := keys.Key{ScanCode: keys.Enter}
	extCfg := compileConfig(config.NewConfig("", config.Layer{
		ShiftedDefinitions: config.ShiftedDefinitions{
			{Key: kpEnter}: {a: config.NewKeyBinding(x)},
			{Key: enter}:   {a: config.NewKeyBinding(y)},
		},
	}, nil))
	if plan := resolvePlan(extCfg, "", a, 0, map[keys.Key]bool{enter: true, kpEnter: true}); plan.passthrough || !slices.Equal(plan.steps[0].keys, []keys.Key{y}) {
		t.Errorf("extended key tie-break = %#v, want [y]", plan)
	}
	if compareKey(enter, kpEnter) >= 0 || compareKey(kpEnter, enter) <= 0 {
		t.Errorf("compareKey(enter, kpEnter) = %d, reverse = %d; want < 0 and > 0", compareKey(enter, kpEnter), compareKey(kpEnter, enter))
	}

	// Synthetically held non-modifier shift key activates shifted definitions via isLogicallyActive.
	synShiftCfg := config.NewConfig("base", config.NewLayer(
		nil,
		nil,
		config.Remaps{keys.NewChord(b): config.NewKeyBinding(zero)},
		nil,
		nil,
	), map[string]config.Layer{
		"base": {
			Definition: config.Bindings{a: config.NewKeyBinding(x)},
			ShiftedDefinitions: config.ShiftedDefinitions{
				{Key: zero}: {a: config.NewKeyBinding(y)},
			},
		},
	})
	synOut := new(testOutput)
	kSyn := NewSimulatedKeyboard(synShiftCfg, synOut)
	_, _ = kSyn.Handle(Event{Key: b, Kind: Press}, time.Time{})
	_, _ = kSyn.Handle(Event{Key: a, Kind: Press}, time.Time{})
	_, _ = kSyn.Handle(Event{Key: a, Kind: Release}, time.Time{})
	_, _ = kSyn.Handle(Event{Key: b, Kind: Release}, time.Time{})
	wantSyn := []Event{
		{Key: zero, Kind: Press},
		{Key: y, Kind: Press},
		{Key: y, Kind: Release},
		{Key: zero, Kind: Release},
	}
	if !slices.Equal(synOut.events, wantSyn) {
		t.Errorf("synthetic shift key events = %v, want %v", synOut.events, wantSyn)
	}
}
