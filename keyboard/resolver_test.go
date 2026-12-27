package keyboard

import (
	"slices"
	"testing"
	"time"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/keys"
)

func TestResolvePlanFourStagesAndConsumedModifiers(t *testing.T) {
	t.Parallel()

	a := keys.Key{ScanCode: keys.A}
	b := keys.Key{ScanCode: keys.B}
	x := keys.Key{ScanCode: keys.X}
	y := keys.Key{ScanCode: keys.Y}
	z := keys.Key{ScanCode: keys.Z}
	home := keys.Key{ScanCode: keys.Home, Extended: true}

	cfg := compileConfig(config.NewConfig(
		"base",
		config.NewLayer(nil, nil, config.Remaps{
			keys.NewChord(a, keys.ModLeftCtrl): config.NewKeyBinding(x),
			keys.NewChord(b):                   config.NewKeyBinding(y),
		}, nil, nil),
		map[string]config.Layer{
			"base": config.NewLayer(nil, nil, config.Remaps{
				// Should NOT match after global.remaps consumed ModLeftCtrl.
				keys.NewChord(x, keys.ModLeftCtrl): config.NewKeyBinding(y),
				// Plain x matches after ModLeftCtrl is consumed.
				keys.NewChord(x): config.NewKeyBinding(z),
				// Should match because global.remaps y did not consume ModLeftCtrl.
				keys.NewChord(y, keys.ModLeftCtrl): config.NewKeyBinding(home),
			}, nil, nil),
		},
	))

	planA := resolvePlan(cfg, "", a, keys.ModLeftCtrl, nil)
	if planA.passthrough || planA.suppressMods != keys.ModLeftCtrl || !slices.Equal(planA.steps[0].keys, []keys.Key{z}) {
		t.Fatalf("resolvePlan(C-a) = %#v, want steps=[z] suppressMods=ModLeftCtrl", planA)
	}

	planB := resolvePlan(cfg, "", b, keys.ModLeftCtrl, nil)
	if planB.passthrough || planB.suppressMods != keys.ModLeftCtrl || !slices.Equal(planB.steps[0].keys, []keys.Key{home}) {
		t.Fatalf("resolvePlan(C-b) = %#v, want steps=[home] suppressMods=ModLeftCtrl", planB)
	}
}

func TestResolvePlanSpecificityAndTieBreak(t *testing.T) {
	t.Parallel()

	a := keys.Key{ScanCode: keys.A}
	b := keys.Key{ScanCode: keys.B}
	c := keys.Key{ScanCode: keys.C}
	d := keys.Key{ScanCode: keys.D}

	cfg := compileConfig(config.NewConfig(
		"",
		config.NewLayer(nil, nil, config.Remaps{
			keys.NewChord(a):                                      config.NewKeyBinding(b),
			keys.NewChord(a, keys.ModLeftCtrl):                    config.NewKeyBinding(c),
			keys.NewChord(a, keys.ModLeftShift):                   config.NewKeyBinding(d),
			keys.NewChord(a, keys.ModLeftCtrl, keys.ModLeftShift): config.NewKeyBinding(homeKey()),
		}, nil, nil),
		nil,
	))

	plan2 := resolvePlan(cfg, "", a, keys.ModLeftCtrl|keys.ModLeftShift|keys.ModLeftAlt, nil)
	if !slices.Equal(plan2.steps[0].keys, []keys.Key{homeKey()}) || plan2.suppressMods != (keys.ModLeftCtrl|keys.ModLeftShift) {
		t.Fatalf("resolvePlan(C-S-M-a) = %#v", plan2)
	}

	// Same count tie-break: ModLeftCtrl (0x01) < ModLeftShift (0x04), so ModLeftCtrl wins deterministically.
	cfgTie := compileConfig(config.NewConfig(
		"",
		config.NewLayer(nil, nil, config.Remaps{
			keys.NewChord(a, keys.ModLeftShift): config.NewKeyBinding(d),
			keys.NewChord(a, keys.ModLeftCtrl):  config.NewKeyBinding(c),
		}, nil, nil),
		nil,
	))
	planTie := resolvePlan(cfgTie, "", a, keys.ModLeftCtrl|keys.ModLeftShift, nil)
	if !slices.Equal(planTie.steps[0].keys, []keys.Key{c}) || planTie.suppressMods != keys.ModLeftCtrl {
		t.Fatalf("resolvePlan tie = %#v, want destination c and suppress ModLeftCtrl", planTie)
	}
}

func TestResolvePlanSuppressModsAndIdentityRules(t *testing.T) {
	t.Parallel()

	a := keys.Key{ScanCode: keys.A}
	c := keys.Key{ScanCode: keys.C}
	ctrl := keys.Key{ScanCode: keys.LeftCtrl}
	one := keys.Key{ScanCode: keys.Digit1}

	cfg := compileConfig(config.NewConfig(
		"base",
		config.NewLayer(
			config.Actions{
				"hold-copy": config.NewKeysAction(keys.NewChord(ctrl), keys.NewChord(c)),
				"tap-copy":  config.NewSendKeysAction(keys.NewChord(ctrl), keys.NewChord(c)),
				"nop":       config.NewNoopAction(),
				"switch":    config.NewLayerSwitchAction("base"),
				"pass":      config.NewPassthroughAction(),
			},
			nil,
			config.Remaps{
				keys.NewChord(a, keys.ModLeftCtrl):    config.NewKeyBinding(a),
				keys.NewChord(c, keys.ModLeftCtrl):    config.NewActionBinding("hold-copy"),
				keys.NewChord(one, keys.ModLeftCtrl):  config.NewActionBinding("tap-copy"),
				keys.NewChord(one, keys.ModLeftAlt):   config.NewActionBinding("switch"),
				keys.NewChord(a, keys.ModLeftAlt):     config.NewActionBinding("pass"),
				keys.NewChord(one, keys.ModLeftShift): config.NewActionBinding("nop"),
				// Self-modifier cannot match its own bit, so holding ctrl cannot match C-ctrl.
				keys.NewChord(ctrl, keys.ModLeftCtrl): config.NewKeyBinding(a),
			},
			nil,
			nil,
		),
		map[string]config.Layer{"base": config.NewLayer(nil, nil, nil, nil, nil)},
	))

	// C-a = "a" must NOT collapse to passthrough; it must suppress ModLeftCtrl.
	if plan := resolvePlan(cfg, "", a, keys.ModLeftCtrl, nil); plan.passthrough || plan.suppressMods != keys.ModLeftCtrl {
		t.Errorf("C-a = a plan = %#v, want passthrough=false suppressMods=ModLeftCtrl", plan)
	}
	// M-a = "@pass" must NOT collapse to passthrough; it must suppress ModLeftAlt.
	if plan := resolvePlan(cfg, "", a, keys.ModLeftAlt, nil); plan.passthrough || plan.suppressMods != keys.ModLeftAlt {
		t.Errorf("M-a = @pass plan = %#v, want passthrough=false suppressMods=ModLeftAlt", plan)
	}
	// C-c = { keys = "ctrl c" } keeps ctrl held -> suppressMods == 0.
	if plan := resolvePlan(cfg, "", c, keys.ModLeftCtrl, nil); plan.passthrough || plan.suppressMods != 0 {
		t.Errorf("C-c = @hold-copy plan = %#v, want suppressMods=0", plan)
	}
	// C-1 = { send-keys = "ctrl c" } is a tap sequence -> suppresses physical ctrl before sequence.
	if plan := resolvePlan(cfg, "", one, keys.ModLeftCtrl, nil); plan.passthrough || plan.suppressMods != keys.ModLeftCtrl {
		t.Errorf("C-1 = @tap-copy plan = %#v, want suppressMods=ModLeftCtrl", plan)
	}
	// M-1 = layer-switch and S-1 = noop emit no keys -> suppressMods == 0.
	if plan := resolvePlan(cfg, "", one, keys.ModLeftAlt, nil); plan.passthrough || plan.suppressMods != 0 || plan.switchLayer != "base" {
		t.Errorf("M-1 = @switch plan = %#v", plan)
	}
	if plan := resolvePlan(cfg, "", one, keys.ModLeftShift, nil); plan.passthrough || plan.suppressMods != 0 {
		t.Errorf("S-1 = @nop plan = %#v", plan)
	}
	// Trigger's own modifier bit is stripped.
	if plan := resolvePlan(cfg, "", ctrl, keys.ModLeftCtrl, nil); !plan.passthrough {
		t.Errorf("ctrl with ModLeftCtrl = %#v, want passthrough", plan)
	}
	// Zero key resolves to passthrough.
	if plan := resolvePlan(cfg, "", keys.Key{}, 0, nil); !plan.passthrough {
		t.Errorf("zero key = %#v, want passthrough", plan)
	}
}

func TestResolvePlanChordDestination(t *testing.T) {
	t.Parallel()

	a := keys.Key{ScanCode: keys.A}
	b := keys.Key{ScanCode: keys.B}
	c := keys.Key{ScanCode: keys.C}
	d := keys.Key{ScanCode: keys.D}
	e := keys.Key{ScanCode: keys.E}
	f := keys.Key{ScanCode: keys.F}
	x := keys.Key{ScanCode: keys.X}
	ctrl := keys.Key{ScanCode: keys.LeftCtrl}

	cfg := compileConfig(config.NewConfig(
		"base",
		config.NewLayer(nil, nil, config.Remaps{
			keys.NewChord(a, keys.ModLeftAlt):                     config.NewChordBinding(keys.NewChord(a, keys.ModLeftCtrl)),
			keys.NewChord(a, keys.ModLeftCtrl):                    config.NewChordBinding(keys.NewChord(b, keys.ModLeftCtrl)),
			keys.NewChord(a, keys.ModLeftCtrl, keys.ModLeftShift): config.NewChordBinding(keys.NewChord(b, keys.ModLeftCtrl)),
			keys.NewChord(c):                   config.NewChordBinding(keys.NewChord(c, keys.ModLeftCtrl)),
			keys.NewChord(d):                   config.NewChordBinding(keys.NewChord(keys.Key{}, keys.ModLeftCtrl)),
			keys.NewChord(e, keys.ModLeftCtrl): config.NewKeyBinding(keys.Key{}),
			keys.NewChord(f):                   config.NewKeyBinding(keys.Key{}),
		}, nil, nil),
		map[string]config.Layer{
			"base": config.NewLayer(
				nil,
				config.Bindings{
					a: config.NewKeyBinding(x),
					c: config.NewKeyBinding(x),
				},
				config.Remaps{
					keys.NewChord(x): config.NewKeyBinding(b),
				},
				nil,
				nil,
			),
		},
	))

	// M-a = "C-a" short-circuits before layer.def/layer.remaps and suppresses ModLeftAlt.
	planMA := resolvePlan(cfg, "", a, keys.ModLeftAlt, nil)
	if planMA.passthrough || planMA.suppressMods != keys.ModLeftAlt || len(planMA.steps) != 1 || len(planMA.steps[0].taps) != 0 || !slices.Equal(planMA.steps[0].keys, []keys.Key{ctrl, a}) {
		t.Fatalf("resolvePlan(M-a) = %#v", planMA)
	}

	// C-a = "C-b" keeps ModLeftCtrl held without suppression.
	planCA := resolvePlan(cfg, "", a, keys.ModLeftCtrl, nil)
	if planCA.passthrough || planCA.suppressMods != 0 || !slices.Equal(planCA.steps[0].keys, []keys.Key{ctrl, b}) {
		t.Fatalf("resolvePlan(C-a) = %#v", planCA)
	}

	// C-S-a = "C-b" suppresses only ModLeftShift while keeping ModLeftCtrl.
	planCSA := resolvePlan(cfg, "", a, keys.ModLeftCtrl|keys.ModLeftShift, nil)
	if planCSA.passthrough || planCSA.suppressMods != keys.ModLeftShift || !slices.Equal(planCSA.steps[0].keys, []keys.Key{ctrl, b}) {
		t.Fatalf("resolvePlan(C-S-a) = %#v", planCSA)
	}

	// c = "C-c" short-circuits before layer.def and suppresses nothing.
	planC := resolvePlan(cfg, "", c, 0, nil)
	if planC.passthrough || planC.suppressMods != 0 || !slices.Equal(planC.steps[0].keys, []keys.Key{ctrl, c}) {
		t.Fatalf("resolvePlan(c) = %#v", planC)
	}

	// Invalid destinations with zero main key fall back to passthrough without suppressing modifiers.
	if planD := resolvePlan(cfg, "", d, 0, nil); !planD.passthrough {
		t.Fatalf("resolvePlan(d) = %#v, want passthrough", planD)
	}
	if planE := resolvePlan(cfg, "", e, keys.ModLeftCtrl, nil); !planE.passthrough || planE.suppressMods != 0 {
		t.Fatalf("resolvePlan(C-e) = %#v, want passthrough without suppressMods", planE)
	}
	if planF := resolvePlan(cfg, "", f, 0, nil); !planF.passthrough {
		t.Fatalf("resolvePlan(f) = %#v, want passthrough", planF)
	}
}

func TestResolvePlanMultiActionSuppression(t *testing.T) {
	t.Parallel()

	a := keys.Key{ScanCode: keys.A}
	b := keys.Key{ScanCode: keys.B}
	c := keys.Key{ScanCode: keys.C}
	x := keys.Key{ScanCode: keys.X}
	ctrl := keys.Key{ScanCode: keys.LeftCtrl}

	cfg := compileConfig(config.NewConfig(
		"",
		config.NewLayer(
			config.Actions{
				"tap-then-hold": config.NewMultiAction(
					config.NewSendKeysAction(keys.NewChord(x)),
					config.NewKeysAction(keys.NewChord(ctrl), keys.NewChord(c)),
				),
				"hold-then-tap": config.NewMultiAction(
					config.NewKeysAction(keys.NewChord(ctrl), keys.NewChord(c)),
					config.NewSendKeysAction(keys.NewChord(x)),
				),
			},
			nil,
			config.Remaps{
				keys.NewChord(a, keys.ModLeftCtrl): config.NewActionBinding("tap-then-hold"),
				keys.NewChord(b, keys.ModLeftCtrl): config.NewActionBinding("hold-then-tap"),
			},
			nil,
			nil,
		),
		nil,
	))

	if plan := resolvePlan(cfg, "", a, keys.ModLeftCtrl, nil); plan.passthrough || plan.suppressMods != keys.ModLeftCtrl {
		t.Errorf("C-a plan = %#v, want suppressMods=ModLeftCtrl before leading tap", plan)
	}
	if plan := resolvePlan(cfg, "", b, keys.ModLeftCtrl, nil); plan.passthrough || plan.suppressMods != 0 {
		t.Errorf("C-b plan = %#v, want suppressMods=0 when hold starts first", plan)
	}
}

func TestResolvePlanSideAgnosticModifiers(t *testing.T) {
	t.Parallel()

	a := keys.Key{ScanCode: keys.A}
	b := keys.Key{ScanCode: keys.B}
	ctrl := keys.Key{ScanCode: keys.LeftCtrl}
	home := homeKey()
	end := keys.Key{ScanCode: keys.End, Extended: true}

	cfg := compileConfig(config.NewConfig(
		"",
		config.NewLayer(nil, nil, config.Remaps{
			keys.NewChord(a, keys.ModCtrl):                    config.NewKeyBinding(home),
			keys.NewChord(a, keys.ModRightCtrl):               config.NewKeyBinding(end),
			keys.NewChord(a, keys.ModCtrl, keys.ModShift):     config.NewKeyBinding(b),
			keys.NewChord(a, keys.ModLeftCtrl, keys.ModShift): config.NewKeyBinding(home),
			keys.NewChord(b, keys.ModCtrl):                    config.NewChordBinding(keys.NewChord(a, keys.ModCtrl)),
		}, nil, nil),
		nil,
	))

	// Left Ctrl matches C-a (RC-a does not match).
	if plan := resolvePlan(cfg, "", a, keys.ModLeftCtrl, nil); plan.passthrough || plan.suppressMods != keys.ModLeftCtrl || !slices.Equal(plan.steps[0].keys, []keys.Key{home}) {
		t.Errorf("resolvePlan(a, ModLeftCtrl) = %#v, want home suppressing ModLeftCtrl", plan)
	}
	// Right Ctrl prefers side-specific RC-a over C-a.
	if plan := resolvePlan(cfg, "", a, keys.ModRightCtrl, nil); plan.passthrough || plan.suppressMods != keys.ModRightCtrl || !slices.Equal(plan.steps[0].keys, []keys.Key{end}) {
		t.Errorf("resolvePlan(a, ModRightCtrl) = %#v, want end suppressing ModRightCtrl", plan)
	}
	// Higher count C-S-a beats RC-a when both RightCtrl and RightShift are held.
	if plan := resolvePlan(cfg, "", a, keys.ModRightCtrl|keys.ModRightShift, nil); plan.passthrough || plan.suppressMods != (keys.ModRightCtrl|keys.ModRightShift) || !slices.Equal(plan.steps[0].keys, []keys.Key{b}) {
		t.Errorf("resolvePlan(a, RightCtrl+RightShift) = %#v, want b suppressing both right mods", plan)
	}
	// More side-specific LC-S-a beats C-S-a when LeftCtrl and LeftShift are held.
	if plan := resolvePlan(cfg, "", a, keys.ModLeftCtrl|keys.ModLeftShift, nil); plan.passthrough || plan.suppressMods != (keys.ModLeftCtrl|keys.ModLeftShift) || !slices.Equal(plan.steps[0].keys, []keys.Key{home}) {
		t.Errorf("resolvePlan(a, LeftCtrl+LeftShift) = %#v, want LC-S-a home", plan)
	}

	// Destination Plan A: C-b -> C-a emits LeftCtrl+a; with ModLeftCtrl held no suppression, with ModRightCtrl held ModRightCtrl is suppressed.
	if plan := resolvePlan(cfg, "", b, keys.ModLeftCtrl, nil); plan.suppressMods != 0 || !slices.Equal(plan.steps[0].keys, []keys.Key{ctrl, a}) {
		t.Errorf("resolvePlan(b, ModLeftCtrl) = %#v, want [ctrl a] suppress=0", plan)
	}
	if plan := resolvePlan(cfg, "", b, keys.ModRightCtrl, nil); plan.suppressMods != keys.ModRightCtrl || !slices.Equal(plan.steps[0].keys, []keys.Key{ctrl, a}) {
		t.Errorf("resolvePlan(b, ModRightCtrl) = %#v, want [ctrl a] suppress=ModRightCtrl", plan)
	}

	// Holding both physical Ctrl keys against C-a consumes and suppresses both.
	bothCfg := compileConfig(config.NewConfig("", config.NewLayer(nil, nil, config.Remaps{
		keys.NewChord(a, keys.ModCtrl): config.NewKeyBinding(home),
	}, nil, nil), nil))
	if plan := resolvePlan(bothCfg, "", a, keys.ModLeftCtrl|keys.ModRightCtrl, nil); plan.suppressMods != (keys.ModLeftCtrl | keys.ModRightCtrl) {
		t.Errorf("resolvePlan(a, both Ctrls) suppressMods = %#x, want both", plan.suppressMods)
	}
}

func homeKey() keys.Key {
	return keys.Key{ScanCode: keys.Home, Extended: true}
}

func TestResolvePlanDelayActions(t *testing.T) {
	t.Parallel()

	a := keys.Key{ScanCode: keys.A}
	b := keys.Key{ScanCode: keys.B}
	c := keys.Key{ScanCode: keys.C}
	d := keys.Key{ScanCode: keys.D}
	x := keys.Key{ScanCode: keys.X}
	ctrl := keys.Key{ScanCode: keys.LeftCtrl}

	cfg := compileConfig(config.NewConfig(
		"base",
		config.NewLayer(
			config.Actions{
				"invalid-zero":   config.NewDelayAction(0),
				"delay-hold":     config.NewMultiAction(config.NewDelayAction(50*time.Millisecond), config.NewKeysAction(keys.NewChord(ctrl), keys.NewChord(c))),
				"tap-delay-hold": config.NewMultiAction(config.NewSendKeysAction(keys.NewChord(x)), config.NewDelayAction(50*time.Millisecond), config.NewKeysAction(keys.NewChord(ctrl), keys.NewChord(c))),
				"delay-switch":   config.NewMultiAction(config.NewDelayAction(50*time.Millisecond), config.NewLayerSwitchAction("nav")),
			},
			nil,
			config.Remaps{
				keys.NewChord(a):                   config.NewActionBinding("invalid-zero"),
				keys.NewChord(b, keys.ModLeftCtrl): config.NewActionBinding("delay-hold"),
				keys.NewChord(c, keys.ModLeftCtrl): config.NewActionBinding("tap-delay-hold"),
				keys.NewChord(d, keys.ModLeftCtrl): config.NewActionBinding("delay-switch"),
			},
			nil,
			nil,
		),
		map[string]config.Layer{
			"base": {},
			"nav":  {},
		},
	))

	if plan := resolvePlan(cfg, "", a, 0, nil); !plan.passthrough {
		t.Errorf("zero delay plan = %#v, want passthrough", plan)
	}
	if plan := resolvePlan(cfg, "", b, keys.ModLeftCtrl, nil); plan.passthrough || plan.suppressMods != 0 || len(plan.steps) != 2 || plan.steps[0].delay != 50*time.Millisecond {
		t.Errorf("C-b delay-hold plan = %#v, want suppressMods=0", plan)
	}
	if plan := resolvePlan(cfg, "", c, keys.ModLeftCtrl, nil); plan.passthrough || plan.suppressMods != keys.ModLeftCtrl {
		t.Errorf("C-c tap-delay-hold plan = %#v, want suppressMods=ModLeftCtrl", plan)
	}
	if plan := resolvePlan(cfg, "", d, keys.ModLeftCtrl, nil); plan.passthrough || plan.suppressMods != 0 || plan.switchLayer != "nav" {
		t.Errorf("C-d delay-switch plan = %#v, want suppressMods=0 and switchLayer=nav", plan)
	}
}

func TestResolveInlineActions(t *testing.T) {
	t.Parallel()

	a := keys.Key{ScanCode: keys.A}
	b := keys.Key{ScanCode: keys.B}
	c := keys.Key{ScanCode: keys.C}
	d := keys.Key{ScanCode: keys.D}
	x := keys.Key{ScanCode: keys.X}
	cfg := compileConfig(config.NewConfig(
		"base",
		config.NewLayer(
			nil,
			nil,
			config.Remaps{
				keys.NewChord(a):                   config.NewInlineActionBinding(config.NewKeysAction(keys.NewChord(a))),
				keys.NewChord(b, keys.ModLeftCtrl): config.NewInlineActionBinding(config.NewSendKeysAction(keys.NewChord(x))),
				keys.NewChord(c): config.NewInlineActionBinding(config.NewMultiAction(
					config.NewPassthroughAction(),
					config.NewLayerSwitchAction("nav"),
				)),
				keys.NewChord(d): config.NewInlineActionBinding(config.NewKeysAction()),
			},
			nil,
			nil,
		),
		map[string]config.Layer{
			"base": {},
			"nav":  {},
		},
	))

	if plan := resolvePlan(cfg, "", a, 0, nil); !plan.passthrough {
		t.Errorf("identity inline keys plan = %#v, want passthrough", plan)
	}
	if plan := resolvePlan(cfg, "", b, keys.ModLeftCtrl, nil); plan.passthrough || plan.suppressMods != keys.ModLeftCtrl || len(plan.steps) != 1 || len(plan.steps[0].taps) == 0 {
		t.Errorf("C-b inline send-keys plan = %#v, want suppressMods=ModLeftCtrl and tap", plan)
	}
	if plan := resolvePlan(cfg, "", c, 0, nil); plan.passthrough || plan.switchLayer != "nav" || len(plan.steps) != 1 || !slices.Equal(plan.steps[0].keys, []keys.Key{c}) {
		t.Errorf("c inline multi plan = %#v, want switchLayer=nav and passthrough step", plan)
	}
	if plan := resolvePlan(cfg, "", d, 0, nil); !plan.passthrough {
		t.Errorf("invalid inline keys plan = %#v, want passthrough", plan)
	}

	defCfg := compileConfig(config.NewConfig(
		"base",
		config.NewLayer(nil, config.Bindings{
			a: config.NewInlineActionBinding(config.NewSendKeysAction(keys.NewChord(x))),
		}, config.Remaps{
			keys.NewChord(a): config.NewKeyBinding(b),
		}, nil, nil),
		map[string]config.Layer{
			"base": config.NewLayer(nil, config.Bindings{
				a: config.NewKeyBinding(c),
			}, nil, nil, nil),
		},
	))
	if plan := resolvePlan(defCfg, "", a, 0, nil); plan.passthrough || len(plan.steps) != 1 || !slices.Equal(plan.steps[0].taps, []keys.Chord{keys.NewChord(x)}) {
		t.Errorf("global.def inline action plan = %#v, want tap x short-circuiting remaps", plan)
	}
}

func TestResolvePlanTapSuppressionCommonMods(t *testing.T) {
	t.Parallel()

	a := keys.Key{ScanCode: keys.A}
	b := keys.Key{ScanCode: keys.B}
	c := keys.Key{ScanCode: keys.C}
	d := keys.Key{ScanCode: keys.D}
	e := keys.Key{ScanCode: keys.E}
	x := keys.Key{ScanCode: keys.X}
	y := keys.Key{ScanCode: keys.Y}
	z := keys.Key{ScanCode: keys.Z}
	shiftX := keys.NewChord(x, keys.ModShift)
	shiftY := keys.NewChord(y, keys.ModShift)
	shiftZ := keys.NewChord(z, keys.ModShift)

	cfg := compileConfig(config.NewConfig(
		"",
		config.NewLayer(
			config.Actions{
				"single-upper": config.NewSendKeysAction(shiftX),
				"all-upper":    config.NewSendKeysAction(shiftX, shiftZ),
				"mixed-upper":  config.NewSendKeysAction(shiftX, keys.NewChord(z)),
				"tap-delay-hold-upper": config.NewMultiAction(
					config.NewSendKeysAction(shiftX),
					config.NewDelayAction(10*time.Millisecond),
					config.NewKeysAction(shiftY),
				),
				"tap-hold-lower": config.NewMultiAction(
					config.NewSendKeysAction(shiftX),
					config.NewKeysAction(keys.NewChord(z)),
				),
			},
			nil,
			config.Remaps{
				keys.NewChord(a, keys.ModLeftShift): config.NewActionBinding("single-upper"),
				keys.NewChord(b, keys.ModLeftShift): config.NewActionBinding("all-upper"),
				keys.NewChord(c, keys.ModLeftShift): config.NewActionBinding("mixed-upper"),
				keys.NewChord(d, keys.ModLeftShift): config.NewActionBinding("tap-delay-hold-upper"),
				keys.NewChord(e, keys.ModLeftShift): config.NewActionBinding("tap-hold-lower"),
			},
			nil,
		),
		nil,
	))

	if plan := resolvePlan(cfg, "", a, keys.ModLeftShift, nil); plan.suppressMods != 0 {
		t.Errorf("single-upper suppressMods = %#x, want 0", plan.suppressMods)
	}
	if plan := resolvePlan(cfg, "", b, keys.ModLeftShift, nil); plan.suppressMods != 0 {
		t.Errorf("all-upper suppressMods = %#x, want 0", plan.suppressMods)
	}
	if plan := resolvePlan(cfg, "", c, keys.ModLeftShift, nil); plan.suppressMods != keys.ModLeftShift {
		t.Errorf("mixed-upper suppressMods = %#x, want ModLeftShift", plan.suppressMods)
	}
	if plan := resolvePlan(cfg, "", d, keys.ModLeftShift, nil); plan.suppressMods != 0 {
		t.Errorf("tap-delay-hold-upper suppressMods = %#x, want 0", plan.suppressMods)
	}
	if plan := resolvePlan(cfg, "", e, keys.ModLeftShift, nil); plan.suppressMods != keys.ModLeftShift {
		t.Errorf("tap-hold-lower suppressMods = %#x, want ModLeftShift", plan.suppressMods)
	}

	layerSC := compileConfig(config.NewConfig(
		"base",
		config.NewLayer(nil, nil, nil, nil),
		map[string]config.Layer{
			"base": config.NewLayer(
				config.Actions{"jump": config.NewLayerSwitchAction("nav")},
				nil,
				config.Remaps{keys.NewChord(a): config.NewActionBinding("jump")},
				nil,
			),
			"nav": config.NewLayer(nil, nil, nil, nil),
		},
	))
	if plan := resolvePlan(layerSC, "", a, 0, nil); plan.passthrough || plan.switchLayer != "nav" {
		t.Errorf("layer short-circuit = %#v, want switchLayer=nav", plan)
	}

	// Invalid WheelAction falls back to passthrough; distinct Wheel directions sort deterministically.
	invalidWheelCfg := compileConfig(config.NewConfig("", config.Layer{
		ShiftedDefinitions: config.ShiftedDefinitions{
			keys.NewChord(keys.Key{Wheel: keys.WheelDown}): {a: config.NewKeyBinding(b)},
			keys.NewChord(keys.Key{Wheel: keys.WheelUp}):   {a: config.NewKeyBinding(c)},
		},
		Remaps: config.Remaps{
			keys.NewChord(a): config.NewInlineActionBinding(config.Action{Kind: config.WheelAction, Wheel: b, WheelDelta: 120}),
			keys.NewChord(b): config.NewInlineActionBinding(config.Action{Kind: config.WheelAction, Wheel: keys.Key{Wheel: keys.WheelUp}, WheelDelta: 0}),
		},
	}, nil))
	if plan := resolvePlan(invalidWheelCfg, "", a, 0, nil); !plan.passthrough {
		t.Errorf("invalid wheel key plan = %#v, want passthrough", plan)
	}
	if plan := resolvePlan(invalidWheelCfg, "", b, 0, nil); !plan.passthrough {
		t.Errorf("zero wheel delta plan = %#v, want passthrough", plan)
	}
}
