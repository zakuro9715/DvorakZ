package config_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/keys"
)

func TestNewConfig(t *testing.T) {
	global := config.NewLayer(config.Actions{"nop": config.NewNoopAction()}, nil, nil, nil, nil)

	nilLayers := config.NewConfig("", global, nil)
	if nilLayers.Layers == nil || len(nilLayers.Layers) != 0 {
		t.Errorf("NewConfig(..., nil) Layers = %#v, want non-nil empty map", nilLayers.Layers)
	}

	layers := map[string]config.Layer{"base": config.NewLayer(nil, nil, nil, nil, nil)}
	got := config.NewConfig("base", global, layers)
	want := config.Config{DefaultLayer: "base", Global: global, Layers: layers}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("NewConfig() = %#v, want %#v", got, want)
	}
}

func TestNewLayer(t *testing.T) {
	a := keys.Key{ScanCode: keys.A}
	b := keys.Key{ScanCode: keys.B}
	actions := config.Actions{"nop": config.NewNoopAction()}
	def := config.Bindings{a: config.NewKeyBinding(b)}
	remaps := config.Remaps{keys.NewChord(a): config.NewKeyBinding(b)}
	taps := config.Taps{config.NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(a)}, config.NewKeyBinding(b), 150*time.Millisecond)}
	tapDances := config.TapDances{config.NewTapDanceBinding([]keys.Chord{keys.NewChord(b), keys.NewChord(b)}, []config.Binding{config.NewKeyBinding(a), config.NewKeyBinding(b)}, 250*time.Millisecond)}

	got := config.NewLayer(actions, def, remaps, taps, tapDances)
	want := config.Layer{Actions: actions, Definition: def, Remaps: remaps, Taps: taps, TapDances: tapDances}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("NewLayer() = %#v, want %#v", got, want)
	}

	shifted := config.ShiftedDefinitions{
		{Modifiers: keys.ModCtrl}: {a: config.NewKeyBinding(b)},
	}
	got.ShiftedDefinitions = shifted
	want.ShiftedDefinitions = shifted
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Layer with ShiftedDefinitions = %#v, want %#v", got, want)
	}
}

func TestNewTapBinding(t *testing.T) {
	a := keys.Key{ScanCode: keys.A}
	b := keys.Key{ScanCode: keys.B}
	seq := []keys.Chord{keys.NewChord(a), keys.NewChord(a)}
	target := config.NewKeyBinding(b)

	explicit := config.NewTapBinding(seq, target, 300*time.Millisecond)
	if explicit.Timeout != 300*time.Millisecond {
		t.Errorf("explicit NewTapBinding() = %#v", explicit)
	}

	defaulted := config.NewTapBinding(seq, target, 0)
	if defaulted.Timeout != config.DefaultTapTimeout {
		t.Errorf("defaulted NewTapBinding() = %#v, want timeout=%v", defaulted, config.DefaultTapTimeout)
	}
}

func TestNewTapDanceBinding(t *testing.T) {
	a := keys.Key{ScanCode: keys.A}
	b := keys.Key{ScanCode: keys.B}
	seq := []keys.Chord{keys.NewChord(a), keys.NewChord(a)}
	targets := []config.Binding{config.NewKeyBinding(a), config.NewKeyBinding(b)}

	explicit := config.NewTapDanceBinding(seq, targets, 300*time.Millisecond)
	if explicit.Timeout != 300*time.Millisecond || !reflect.DeepEqual(explicit.Targets, targets) {
		t.Errorf("explicit NewTapDanceBinding() = %#v", explicit)
	}

	defaulted := config.NewTapDanceBinding(seq, targets, 0)
	if defaulted.Timeout != config.DefaultTapTimeout {
		t.Errorf("defaulted NewTapDanceBinding() = %#v, want timeout=%v", defaulted, config.DefaultTapTimeout)
	}
}

func TestNewKeyBinding(t *testing.T) {
	a := keys.Key{ScanCode: keys.A}
	want := config.Binding{Kind: config.RemapKey, Destination: keys.NewChord(a)}
	if got := config.NewKeyBinding(a); !reflect.DeepEqual(got, want) {
		t.Errorf("NewKeyBinding(a) = %#v, want %#v", got, want)
	}
}

func TestNewChordBinding(t *testing.T) {
	ch := keys.NewChord(keys.Key{ScanCode: keys.A}, keys.ModLeftCtrl)
	want := config.Binding{Kind: config.RemapKey, Destination: ch}
	if got := config.NewChordBinding(ch); !reflect.DeepEqual(got, want) {
		t.Errorf("NewChordBinding(ch) = %#v, want %#v", got, want)
	}
}

func TestNewActionBinding(t *testing.T) {
	want := config.Binding{Kind: config.ActionReference, ActionName: "act"}
	if got := config.NewActionBinding("act"); !reflect.DeepEqual(got, want) {
		t.Errorf("NewActionBinding(act) = %#v, want %#v", got, want)
	}
}

func TestNewInlineActionBinding(t *testing.T) {
	act := config.NewSendKeysAction(keys.NewChord(keys.Key{ScanCode: keys.A}))
	want := config.Binding{Kind: config.InlineAction, Action: act}
	if got := config.NewInlineActionBinding(act); !reflect.DeepEqual(got, want) {
		t.Errorf("NewInlineActionBinding() = %#v, want %#v", got, want)
	}
}

func TestNewNoopAction(t *testing.T) {
	if got := config.NewNoopAction(); !reflect.DeepEqual(got, config.Action{Kind: config.NoopAction}) {
		t.Errorf("NewNoopAction() = %#v", got)
	}
}

func TestNewExitAction(t *testing.T) {
	if got := config.NewExitAction(); !reflect.DeepEqual(got, config.Action{Kind: config.ExitAction}) {
		t.Errorf("NewExitAction() = %#v", got)
	}
}

func TestNewPassthroughAction(t *testing.T) {
	if got := config.NewPassthroughAction(); !reflect.DeepEqual(got, config.Action{Kind: config.PassthroughAction}) {
		t.Errorf("NewPassthroughAction() = %#v", got)
	}
}

func TestNewDelayAction(t *testing.T) {
	delay := 100 * time.Millisecond
	if got := config.NewDelayAction(delay); !reflect.DeepEqual(got, config.Action{Kind: config.DelayAction, Delay: delay}) {
		t.Errorf("NewDelayAction() = %#v", got)
	}
}

func TestNewKeysAction(t *testing.T) {
	a := keys.NewChord(keys.Key{ScanCode: keys.A})
	b := keys.NewChord(keys.Key{ScanCode: keys.B}, keys.ModShift)
	if got := config.NewKeysAction(a, b); !reflect.DeepEqual(got, config.Action{Kind: config.KeysAction, Keys: []keys.Chord{a, b}}) {
		t.Errorf("NewKeysAction() = %#v", got)
	}
}

func TestNewSendKeysAction(t *testing.T) {
	a := keys.NewChord(keys.Key{ScanCode: keys.A})
	b := keys.NewChord(keys.Key{ScanCode: keys.B}, keys.ModShift)
	if got := config.NewSendKeysAction(a, b); !reflect.DeepEqual(got, config.Action{Kind: config.SendKeysAction, Keys: []keys.Chord{a, b}}) {
		t.Errorf("NewSendKeysAction() = %#v", got)
	}
}

func TestNewWheelAction(t *testing.T) {
	up := keys.Key{Wheel: keys.WheelUp}
	if got := config.NewWheelAction(up, 60); !reflect.DeepEqual(got, config.Action{Kind: config.WheelAction, Wheel: up, WheelDelta: 60}) {
		t.Errorf("NewWheelAction(up, 60) = %#v", got)
	}
	if got := config.NewWheelAction(up, 0); !reflect.DeepEqual(got, config.Action{Kind: config.WheelAction, Wheel: up, WheelDelta: config.DefaultWheelDelta}) {
		t.Errorf("NewWheelAction(up, 0) = %#v", got)
	}
}

func TestNewLayerSwitchAction(t *testing.T) {
	if got := config.NewLayerSwitchAction("base"); !reflect.DeepEqual(got, config.Action{Kind: config.LayerSwitchAction, Layer: "base"}) {
		t.Errorf("NewLayerSwitchAction() = %#v", got)
	}
}

func TestNewLayerToggleAction(t *testing.T) {
	if got := config.NewLayerToggleAction("nav"); !reflect.DeepEqual(got, config.Action{Kind: config.LayerToggleAction, Layer: "nav"}) {
		t.Errorf("NewLayerToggleAction() = %#v", got)
	}
}

func TestNewMultiAction(t *testing.T) {
	nop := config.NewNoopAction()
	pass := config.NewPassthroughAction()
	want := config.Action{Kind: config.MultiAction, Actions: []config.Action{nop, pass}}
	if got := config.NewMultiAction(nop, pass); !reflect.DeepEqual(got, want) {
		t.Errorf("NewMultiAction() = %#v, want %#v", got, want)
	}
}

func TestNewActionScope(t *testing.T) {
	local := config.Actions{"a": config.NewNoopAction()}
	global := config.Actions{"b": config.NewPassthroughAction()}
	want := config.ActionScope{Local: local, Global: global}
	if got := config.NewActionScope(local, global); !reflect.DeepEqual(got, want) {
		t.Errorf("NewActionScope() = %#v, want %#v", got, want)
	}
}

func TestActionScopeLookup(t *testing.T) {
	local := config.NewSendKeysAction(keys.NewChord(keys.Key{ScanCode: 1}))
	global := config.NewNoopAction()
	multi := config.NewMultiAction(
		local,
		config.NewLayerSwitchAction("base"),
		config.NewLayerToggleAction("alt"),
	)
	scope := config.NewActionScope(
		config.Actions{"local": local, "shared": local, "multi": multi},
		config.Actions{"global": global, "shared": global},
	)

	tests := []struct {
		name   string
		lookup string
		want   config.Action
		ok     bool
	}{
		{name: "local", lookup: "local", want: local, ok: true},
		{name: "global", lookup: "global", want: global, ok: true},
		{name: "local shadows global", lookup: "shared", want: local, ok: true},
		{name: "multi", lookup: "multi", want: multi, ok: true},
		{name: "missing", lookup: "missing", ok: false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, ok := scope.Lookup(test.lookup)
			if !reflect.DeepEqual(got, test.want) || ok != test.ok {
				t.Fatalf("Lookup(%q) = (%#v, %t), want (%#v, %t)", test.lookup, got, ok, test.want, test.ok)
			}
		})
	}
}

func TestNewPauseAndResumeActions(t *testing.T) {
	if got := config.NewPauseAction(); got.Kind != config.PauseAction {
		t.Errorf("NewPauseAction() = %#v", got)
	}
	if got := config.NewResumeAction(); got.Kind != config.ResumeAction {
		t.Errorf("NewResumeAction() = %#v", got)
	}
}

func TestNewClipboardActions(t *testing.T) {
	if got := config.NewClipboardAction("hello"); !reflect.DeepEqual(got, config.Action{Kind: config.ClipboardAction, Text: "hello"}) {
		t.Errorf("NewClipboardAction() = %#v", got)
	}
	if got := config.NewClipboardClearAction(); !reflect.DeepEqual(got, config.Action{Kind: config.ClipboardClearAction}) {
		t.Errorf("NewClipboardClearAction() = %#v", got)
	}
	if got := config.NewClipboardSaveAction(); !reflect.DeepEqual(got, config.Action{Kind: config.ClipboardSaveAction}) {
		t.Errorf("NewClipboardSaveAction() = %#v", got)
	}
	if got := config.NewClipboardSaveAction("slot1"); !reflect.DeepEqual(got, config.Action{Kind: config.ClipboardSaveAction, ClipboardIDs: []string{"slot1"}}) {
		t.Errorf("NewClipboardSaveAction(slot1) = %#v", got)
	}
	if got := config.NewClipboardRestoreAction("slot1"); !reflect.DeepEqual(got, config.Action{Kind: config.ClipboardRestoreAction, ClipboardIDs: []string{"slot1"}}) {
		t.Errorf("NewClipboardRestoreAction(slot1) = %#v", got)
	}
	if got := config.NewClipboardSwapAction("a", "b"); !reflect.DeepEqual(got, config.Action{Kind: config.ClipboardSwapAction, ClipboardIDs: []string{"a", "b"}}) {
		t.Errorf("NewClipboardSwapAction(a, b) = %#v", got)
	}
}

func TestNewUnicodeAction(t *testing.T) {
	action := config.NewUnicodeAction("é")
	if action.Kind != config.UnicodeAction || action.Text != "é" {
		t.Errorf("NewUnicodeAction() = %#v", action)
	}
}
