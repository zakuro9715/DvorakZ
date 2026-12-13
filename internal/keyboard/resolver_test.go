package keyboard

import (
	"slices"
	"testing"

	"github.com/zakuro9715/DvorakZ/internal/config"
	"github.com/zakuro9715/DvorakZ/internal/keys"
)

func TestResolvePlanFourStagesAndConsumedModifiers(t *testing.T) {
	t.Parallel()

	a := keys.Key{ScanCode: keys.A}
	b := keys.Key{ScanCode: keys.B}
	x := keys.Key{ScanCode: keys.X}
	y := keys.Key{ScanCode: keys.Y}
	z := keys.Key{ScanCode: keys.Z}
	home := keys.Key{ScanCode: keys.Home, Extended: true}

	cfg := compileConfig(config.Config{
		DefaultLayer: "base",
		Global: config.Layer{
			Remaps: config.Remaps{
				{Modifiers: keys.ModLeftCtrl, Key: a}: {Kind: config.RemapKey, Destination: x},
				{Key: b}:                              {Kind: config.RemapKey, Destination: y},
			},
		},
		Layers: map[string]config.Layer{
			"base": {
				Remaps: config.Remaps{
					// Should NOT match after global.remaps consumed ModLeftCtrl.
					{Modifiers: keys.ModLeftCtrl, Key: x}: {Kind: config.RemapKey, Destination: y},
					// Plain x matches after ModLeftCtrl is consumed.
					{Key: x}: {Kind: config.RemapKey, Destination: z},
					// Should match because global.remaps y did not consume ModLeftCtrl.
					{Modifiers: keys.ModLeftCtrl, Key: y}: {Kind: config.RemapKey, Destination: home},
				},
			},
		},
	})

	planA := resolvePlan(cfg, "", a, keys.ModLeftCtrl)
	if planA.passthrough || planA.suppressMods != keys.ModLeftCtrl || !slices.Equal(planA.steps[0].keys, []keys.Key{z}) {
		t.Fatalf("resolvePlan(C-a) = %#v, want steps=[z] suppressMods=ModLeftCtrl", planA)
	}

	planB := resolvePlan(cfg, "", b, keys.ModLeftCtrl)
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

	cfg := compileConfig(config.Config{
		Global: config.Layer{
			Remaps: config.Remaps{
				{Key: a}:                                                  {Kind: config.RemapKey, Destination: b},
				{Modifiers: keys.ModLeftCtrl, Key: a}:                     {Kind: config.RemapKey, Destination: c},
				{Modifiers: keys.ModLeftShift, Key: a}:                    {Kind: config.RemapKey, Destination: d},
				{Modifiers: keys.ModLeftCtrl | keys.ModLeftShift, Key: a}: {Kind: config.RemapKey, Destination: homeKey()},
			},
		},
	})

	plan2 := resolvePlan(cfg, "", a, keys.ModLeftCtrl|keys.ModLeftShift|keys.ModLeftAlt)
	if !slices.Equal(plan2.steps[0].keys, []keys.Key{homeKey()}) || plan2.suppressMods != (keys.ModLeftCtrl|keys.ModLeftShift) {
		t.Fatalf("resolvePlan(C-S-M-a) = %#v", plan2)
	}

	// Same count tie-break: ModLeftCtrl (0x01) < ModLeftShift (0x04), so ModLeftCtrl wins deterministically.
	cfgTie := compileConfig(config.Config{
		Global: config.Layer{
			Remaps: config.Remaps{
				{Modifiers: keys.ModLeftShift, Key: a}: {Kind: config.RemapKey, Destination: d},
				{Modifiers: keys.ModLeftCtrl, Key: a}:  {Kind: config.RemapKey, Destination: c},
			},
		},
	})
	planTie := resolvePlan(cfgTie, "", a, keys.ModLeftCtrl|keys.ModLeftShift)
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

	cfg := compileConfig(config.Config{
		DefaultLayer: "base",
		Layers:       map[string]config.Layer{"base": {}},
		Global: config.Layer{
			Actions: config.Actions{
				"hold-copy": {Kind: config.KeysAction, Keys: []keys.Key{ctrl, c}},
				"tap-copy":  {Kind: config.SendKeysAction, Keys: []keys.Key{ctrl, c}},
				"nop":       {Kind: config.NoopAction},
				"switch":    {Kind: config.LayerSwitchAction, Layer: "base"},
				"pass":      {Kind: config.PassthroughAction},
			},
			Remaps: config.Remaps{
				{Modifiers: keys.ModLeftCtrl, Key: a}:    {Kind: config.RemapKey, Destination: a},
				{Modifiers: keys.ModLeftCtrl, Key: c}:    {Kind: config.ActionReference, ActionName: "hold-copy"},
				{Modifiers: keys.ModLeftCtrl, Key: one}:  {Kind: config.ActionReference, ActionName: "tap-copy"},
				{Modifiers: keys.ModLeftAlt, Key: one}:   {Kind: config.ActionReference, ActionName: "switch"},
				{Modifiers: keys.ModLeftAlt, Key: a}:     {Kind: config.ActionReference, ActionName: "pass"},
				{Modifiers: keys.ModLeftShift, Key: one}: {Kind: config.ActionReference, ActionName: "nop"},
				// Self-modifier cannot match its own bit, so holding ctrl cannot match C-ctrl.
				{Modifiers: keys.ModLeftCtrl, Key: ctrl}: {Kind: config.RemapKey, Destination: a},
			},
		},
	})

	// C-a = "a" must NOT collapse to passthrough; it must suppress ModLeftCtrl.
	if plan := resolvePlan(cfg, "", a, keys.ModLeftCtrl); plan.passthrough || plan.suppressMods != keys.ModLeftCtrl {
		t.Errorf("C-a = a plan = %#v, want passthrough=false suppressMods=ModLeftCtrl", plan)
	}
	// M-a = "@pass" must NOT collapse to passthrough; it must suppress ModLeftAlt.
	if plan := resolvePlan(cfg, "", a, keys.ModLeftAlt); plan.passthrough || plan.suppressMods != keys.ModLeftAlt {
		t.Errorf("M-a = @pass plan = %#v, want passthrough=false suppressMods=ModLeftAlt", plan)
	}
	// C-c = { keys = "ctrl c" } keeps ctrl held -> suppressMods == 0.
	if plan := resolvePlan(cfg, "", c, keys.ModLeftCtrl); plan.passthrough || plan.suppressMods != 0 {
		t.Errorf("C-c = @hold-copy plan = %#v, want suppressMods=0", plan)
	}
	// C-1 = { send-keys = "ctrl c" } is a tap sequence -> suppresses physical ctrl before sequence.
	if plan := resolvePlan(cfg, "", one, keys.ModLeftCtrl); plan.passthrough || plan.suppressMods != keys.ModLeftCtrl {
		t.Errorf("C-1 = @tap-copy plan = %#v, want suppressMods=ModLeftCtrl", plan)
	}
	// M-1 = layer-switch and S-1 = noop emit no keys -> suppressMods == 0.
	if plan := resolvePlan(cfg, "", one, keys.ModLeftAlt); plan.passthrough || plan.suppressMods != 0 || plan.switchLayer != "base" {
		t.Errorf("M-1 = @switch plan = %#v", plan)
	}
	if plan := resolvePlan(cfg, "", one, keys.ModLeftShift); plan.passthrough || plan.suppressMods != 0 {
		t.Errorf("S-1 = @nop plan = %#v", plan)
	}
	// Trigger's own modifier bit is stripped.
	if plan := resolvePlan(cfg, "", ctrl, keys.ModLeftCtrl); !plan.passthrough {
		t.Errorf("ctrl with ModLeftCtrl = %#v, want passthrough", plan)
	}
}

func homeKey() keys.Key {
	return keys.Key{ScanCode: keys.Home, Extended: true}
}
