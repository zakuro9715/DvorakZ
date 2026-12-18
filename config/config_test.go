package config

import (
	"reflect"
	"testing"
	"time"

	"github.com/zakuro9715/DvorakZ/keys"
)

func TestNewConfig(t *testing.T) {
	global := NewLayer(Actions{"nop": NewNoopAction()}, nil, nil, nil, nil)

	nilLayers := NewConfig("", global, nil)
	if nilLayers.Layers == nil || len(nilLayers.Layers) != 0 {
		t.Errorf("NewConfig(..., nil) Layers = %#v, want non-nil empty map", nilLayers.Layers)
	}

	layers := map[string]Layer{"base": NewLayer(nil, nil, nil, nil, nil)}
	got := NewConfig("base", global, layers)
	want := Config{DefaultLayer: "base", Global: global, Layers: layers}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("NewConfig() = %#v, want %#v", got, want)
	}
}

func TestNewLayer(t *testing.T) {
	a := keys.Key{ScanCode: keys.A}
	b := keys.Key{ScanCode: keys.B}
	actions := Actions{"nop": NewNoopAction()}
	def := Bindings{a: NewKeyBinding(b)}
	remaps := Remaps{keys.NewChord(a): NewKeyBinding(b)}
	taps := Taps{NewTapBinding([]keys.Chord{keys.NewChord(a), keys.NewChord(a)}, NewKeyBinding(b), true, 150*time.Millisecond)}
	tapDances := TapDances{NewTapDanceBinding([]keys.Chord{keys.NewChord(b), keys.NewChord(b)}, []Binding{NewKeyBinding(a), NewKeyBinding(b)}, 250*time.Millisecond)}

	got := NewLayer(actions, def, remaps, taps, tapDances)
	want := Layer{Actions: actions, Definition: def, Remaps: remaps, Taps: taps, TapDances: tapDances}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("NewLayer() = %#v, want %#v", got, want)
	}

	shifted := ShiftedDefinitions{
		{Modifiers: keys.ModCtrl}: {a: NewKeyBinding(b)},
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
	target := NewKeyBinding(b)

	explicit := NewTapBinding(seq, target, false, 300*time.Millisecond)
	if explicit.Timeout != 300*time.Millisecond || explicit.Mute {
		t.Errorf("explicit NewTapBinding() = %#v", explicit)
	}

	defaulted := NewTapBinding(seq, target, true, 0)
	if defaulted.Timeout != DefaultTapTimeout || !defaulted.Mute {
		t.Errorf("defaulted NewTapBinding() = %#v, want timeout=%v", defaulted, DefaultTapTimeout)
	}
}

func TestNewTapDanceBinding(t *testing.T) {
	a := keys.Key{ScanCode: keys.A}
	b := keys.Key{ScanCode: keys.B}
	seq := []keys.Chord{keys.NewChord(a), keys.NewChord(a)}
	targets := []Binding{NewKeyBinding(a), NewKeyBinding(b)}

	explicit := NewTapDanceBinding(seq, targets, 300*time.Millisecond)
	if explicit.Timeout != 300*time.Millisecond || !reflect.DeepEqual(explicit.Targets, targets) {
		t.Errorf("explicit NewTapDanceBinding() = %#v", explicit)
	}

	defaulted := NewTapDanceBinding(seq, targets, 0)
	if defaulted.Timeout != DefaultTapTimeout {
		t.Errorf("defaulted NewTapDanceBinding() = %#v, want timeout=%v", defaulted, DefaultTapTimeout)
	}
}

func TestNewKeyBinding(t *testing.T) {
	a := keys.Key{ScanCode: keys.A}
	want := Binding{Kind: RemapKey, Destination: keys.NewChord(a)}
	if got := NewKeyBinding(a); !reflect.DeepEqual(got, want) {
		t.Errorf("NewKeyBinding(a) = %#v, want %#v", got, want)
	}
}

func TestNewChordBinding(t *testing.T) {
	ch := keys.NewChord(keys.Key{ScanCode: keys.A}, keys.ModLeftCtrl)
	want := Binding{Kind: RemapKey, Destination: ch}
	if got := NewChordBinding(ch); !reflect.DeepEqual(got, want) {
		t.Errorf("NewChordBinding(ch) = %#v, want %#v", got, want)
	}
}

func TestNewActionBinding(t *testing.T) {
	want := Binding{Kind: ActionReference, ActionName: "act"}
	if got := NewActionBinding("act"); !reflect.DeepEqual(got, want) {
		t.Errorf("NewActionBinding(act) = %#v, want %#v", got, want)
	}
}

func TestNewInlineActionBinding(t *testing.T) {
	act := NewSendKeysAction(keys.NewChord(keys.Key{ScanCode: keys.A}))
	want := Binding{Kind: InlineAction, Action: act}
	if got := NewInlineActionBinding(act); !reflect.DeepEqual(got, want) {
		t.Errorf("NewInlineActionBinding() = %#v, want %#v", got, want)
	}
}

func TestNewNoopAction(t *testing.T) {
	if got := NewNoopAction(); !reflect.DeepEqual(got, Action{Kind: NoopAction}) {
		t.Errorf("NewNoopAction() = %#v", got)
	}
}

func TestNewExitAction(t *testing.T) {
	if got := NewExitAction(); !reflect.DeepEqual(got, Action{Kind: ExitAction}) {
		t.Errorf("NewExitAction() = %#v", got)
	}
}

func TestNewPassthroughAction(t *testing.T) {
	if got := NewPassthroughAction(); !reflect.DeepEqual(got, Action{Kind: PassthroughAction}) {
		t.Errorf("NewPassthroughAction() = %#v", got)
	}
}

func TestNewDelayAction(t *testing.T) {
	delay := 100 * time.Millisecond
	if got := NewDelayAction(delay); !reflect.DeepEqual(got, Action{Kind: DelayAction, Delay: delay}) {
		t.Errorf("NewDelayAction() = %#v", got)
	}
}

func TestNewKeysAction(t *testing.T) {
	a := keys.NewChord(keys.Key{ScanCode: keys.A})
	b := keys.NewChord(keys.Key{ScanCode: keys.B}, keys.ModShift)
	if got := NewKeysAction(a, b); !reflect.DeepEqual(got, Action{Kind: KeysAction, Keys: []keys.Chord{a, b}}) {
		t.Errorf("NewKeysAction() = %#v", got)
	}
}

func TestNewSendKeysAction(t *testing.T) {
	a := keys.NewChord(keys.Key{ScanCode: keys.A})
	b := keys.NewChord(keys.Key{ScanCode: keys.B}, keys.ModShift)
	if got := NewSendKeysAction(a, b); !reflect.DeepEqual(got, Action{Kind: SendKeysAction, Keys: []keys.Chord{a, b}}) {
		t.Errorf("NewSendKeysAction() = %#v", got)
	}
}

func TestNewLayerSwitchAction(t *testing.T) {
	if got := NewLayerSwitchAction("base"); !reflect.DeepEqual(got, Action{Kind: LayerSwitchAction, Layer: "base"}) {
		t.Errorf("NewLayerSwitchAction() = %#v", got)
	}
}

func TestNewLayerToggleAction(t *testing.T) {
	if got := NewLayerToggleAction("nav"); !reflect.DeepEqual(got, Action{Kind: LayerToggleAction, Layer: "nav"}) {
		t.Errorf("NewLayerToggleAction() = %#v", got)
	}
}

func TestNewMultiAction(t *testing.T) {
	nop := NewNoopAction()
	pass := NewPassthroughAction()
	want := Action{Kind: MultiAction, Actions: []Action{nop, pass}}
	if got := NewMultiAction(nop, pass); !reflect.DeepEqual(got, want) {
		t.Errorf("NewMultiAction() = %#v, want %#v", got, want)
	}
}

func TestNewActionScope(t *testing.T) {
	local := Actions{"a": NewNoopAction()}
	global := Actions{"b": NewPassthroughAction()}
	want := ActionScope{Local: local, Global: global}
	if got := NewActionScope(local, global); !reflect.DeepEqual(got, want) {
		t.Errorf("NewActionScope() = %#v, want %#v", got, want)
	}
}

func TestActionScopeLookup(t *testing.T) {
	local := NewSendKeysAction(keys.NewChord(keys.Key{ScanCode: 1}))
	global := NewNoopAction()
	multi := NewMultiAction(
		local,
		NewLayerSwitchAction("base"),
		NewLayerToggleAction("alt"),
	)
	scope := NewActionScope(
		Actions{"local": local, "shared": local, "multi": multi},
		Actions{"global": global, "shared": global},
	)

	tests := []struct {
		name   string
		lookup string
		want   Action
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
	if got := NewPauseAction(); got.Kind != PauseAction {
		t.Errorf("NewPauseAction() = %#v", got)
	}
	if got := NewResumeAction(); got.Kind != ResumeAction {
		t.Errorf("NewResumeAction() = %#v", got)
	}
}
