package diag

import (
	"testing"
	"time"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/keys"
)

func TestFormatConfigEmpty(t *testing.T) {
	t.Parallel()
	if got := FormatConfig(config.Config{}); got != "(empty)" {
		t.Errorf("FormatConfig(empty) = %q, want %q", got, "(empty)")
	}
}

func TestFormatConfigFull(t *testing.T) {
	t.Parallel()
	keyA := keys.Key{ScanCode: keys.A}
	keyB := keys.Key{ScanCode: keys.B}
	keyC := keys.Key{ScanCode: keys.C}

	global := config.NewLayer(
		config.Actions{
			"z-act": config.NewNoopAction(),
			"a-act": config.NewSendKeysAction(keys.NewChord(keyA, keys.ModCtrl), keys.NewChord(keyB)),
		},
		config.Bindings{
			keyB: config.NewKeyBinding(keyA),
			keyA: config.NewActionBinding("a-act"),
		},
		config.Remaps{
			keys.NewChord(keyA, keys.ModCtrl|keys.ModShift): config.NewInlineActionBinding(
				config.NewMultiAction(
					config.NewKeysAction(keys.NewChord(keyC)),
					config.NewDelayAction(25*time.Millisecond),
					config.NewPassthroughAction(),
					config.NewLayerSwitchAction("base"),
					config.NewLayerToggleAction("nav"),
					config.NewExitAction(),
					config.NewPauseAction(),
					config.NewResumeAction(),
				),
			),
		},
		config.Taps{
			config.NewTapBinding(
				[]keys.Chord{keys.NewChord(keyA), keys.NewChord(keyB)},
				config.NewKeyBinding(keyC),
				150*time.Millisecond,
			),
		},
		config.TapDances{
			config.NewTapDanceBinding(
				[]keys.Chord{keys.NewChord(keyC), keys.NewChord(keyC)},
				[]config.Binding{config.NewKeyBinding(keyA), config.NewActionBinding("z-act")},
				0,
			),
		},
	)
	global.ShiftedDefinitions = config.ShiftedDefinitions{
		{Modifiers: keys.ModCtrl}: {},
		keys.NewChord(keyA, keys.ModLeftCtrl|keys.ModRightCtrl|keys.ModLeftShift|keys.ModRightShift|keys.ModAlt|keys.ModLeftAlt|keys.ModRightAlt|keys.ModWin|keys.ModLeftWin|keys.ModRightWin): {
			keyA: config.NewKeyBinding(keyB),
		},
	}

	cfg := config.NewConfig("base", global, map[string]config.Layer{
		"empty": {},
		"base": config.NewLayer(
			nil,
			config.Bindings{keyA: config.NewKeyBinding(keyB)},
			nil,
			nil,
		),
		"remaps-only": config.NewLayer(
			nil,
			nil,
			config.Remaps{keys.NewChord(keyA): config.NewKeyBinding(keyC)},
			nil,
		),
	})

	const want = `default: base
global:
  actions:
    a-act: send-keys(C-a, b)
    z-act: noop
  def:
    a -> @a-act
    b -> a
  shifted-def:
    C: {}
    LC-RC-LS-RS-M-LM-RM-W-LW-RW-a:
      a -> b
  remaps:
    C-S-a -> inline(multi(keys(c), delay(25ms), passthrough, layer-switch(base), layer-toggle(nav), exit, pause, resume))
  taps:
    [a, b] (150ms) -> c
  tap-dance:
    [c, c] (200ms) -> [a, @z-act]
layers:
  base:
    def:
      a -> b
  empty: {}
  remaps-only:
    remaps:
      a -> c`

	if got := FormatConfig(cfg); got != want {
		t.Errorf("FormatConfig() mismatch\n--- want ---\n%s\n--- got ---\n%s", want, got)
	}
}

func TestFormatConfigUnknownKinds(t *testing.T) {
	t.Parallel()
	keyA := keys.Key{ScanCode: keys.A}
	cfg := config.NewConfig("", config.NewLayer(
		config.Actions{"bad": {}},
		config.Bindings{keyA: {}},
		nil,
		nil,
	), nil)

	const want = `global:
  actions:
    bad: unknown-action(0)
  def:
    a -> unknown-binding(0)`

	if got := FormatConfig(cfg); got != want {
		t.Errorf("FormatConfig() = %q, want %q", got, want)
	}
}
