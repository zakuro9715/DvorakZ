package diag_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/config/diag"
	"github.com/zakuro9715/DvorakZ/keys"
)

func TestFormatConfigEmpty(t *testing.T) {
	t.Parallel()
	if got := diag.FormatConfig(config.Config{}); got != "(empty)" {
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
					config.NewWheelAction(keys.Key{Wheel: keys.WheelUp}, 60),
					config.NewDelayAction(25*time.Millisecond),
					config.NewPassthroughAction(),
					config.NewLayerSwitchAction("base"),
					config.NewLayerToggleAction("nav"),
					config.NewExitAction(),
					config.NewPauseAction(),
					config.NewResumeAction(),
					config.NewClipboardAction("hello\nworld"),
					config.NewClipboardClearAction(),
					config.NewClipboardSaveAction(),
					config.NewClipboardSaveAction("slot1"),
					config.NewClipboardRestoreAction(),
					config.NewClipboardRestoreAction("slot1"),
					config.NewClipboardSwapAction(),
					config.NewClipboardSwapAction("a"),
					config.NewClipboardSwapAction("a", "b"),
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
    C-S-a -> inline(multi(keys(c), wheel(wheelup, 60), delay(25ms), passthrough, layer-switch(base), layer-toggle(nav), exit, pause, resume, clipboard("hello\nworld"), clipboard-clear, clipboard-save, clipboard-save("slot1"), clipboard-restore, clipboard-restore("slot1"), clipboard-swap, clipboard-swap("a"), clipboard-swap("a", "b")))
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

	if got := diag.FormatConfig(cfg); got != want {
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

	if got := diag.FormatConfig(cfg); got != want {
		t.Errorf("FormatConfig() = %q, want %q", got, want)
	}
}

func TestSyntaxError(t *testing.T) {
	at := diag.Location{Path: "config.toml", Line: 2, Column: 4, Length: 1, Text: "a ="}
	cause := errors.New("decoder failure")
	err := diag.NewSyntaxError(at, cause, "missing value")

	if got := err.Error(); got != "missing value" {
		t.Errorf("Error() = %q, want missing value", got)
	}
	if got := err.Location(); got != at {
		t.Errorf("Location() = %#v, want %#v", got, at)
	}
	if !errors.Is(err, cause) {
		t.Errorf("errors.Is(%v, %v) = false", err, cause)
	}
}

func TestFieldError(t *testing.T) {
	at := diag.Location{Path: "config.toml", Line: 3, Column: 1, Length: 7, Text: "unknown = true"}
	err := diag.NewFieldError(at, "global.unknown", "unsupported field")

	if got := err.Error(); got != "unsupported field" {
		t.Errorf("Error() = %q, want unsupported field", got)
	}
	if got := err.Field(); got != "global.unknown" {
		t.Errorf("Field() = %q, want global.unknown", got)
	}
	if got := err.Location(); got != at {
		t.Errorf("Location() = %#v, want %#v", got, at)
	}
}

func TestValidationError(t *testing.T) {
	first := errors.New("invalid setting")
	second := errors.New("another invalid setting")
	issues := []error{first, second}
	validation := diag.NewValidationError(issues)
	issues[0] = nil

	children := validation.Unwrap()
	if len(children) != 2 || !errors.Is(children[0], first) || !errors.Is(children[1], second) {
		t.Fatalf("Unwrap() = %v, want [%v %v]", children, first, second)
	}
	children[1] = nil
	if !errors.Is(validation, second) {
		t.Error("modifying Unwrap() changed the validation error")
	}
	if got := validation.Error(); got != "invalid configuration (2 issues): invalid setting" {
		t.Errorf("Error() = %q, want summary with count and first issue", got)
	}
}

func TestEmptyValidationError(t *testing.T) {
	validation := diag.NewValidationError(nil)
	if got := validation.Error(); got != "invalid configuration" {
		t.Errorf("Error() = %q, want invalid configuration", got)
	}
	if got := validation.Unwrap(); len(got) != 0 {
		t.Errorf("Unwrap() = %v, want no issues", got)
	}
}

func TestFormatError(t *testing.T) {
	t.Parallel()

	t.Run("plain error", func(t *testing.T) {
		t.Parallel()
		err := errors.New("read failed")
		if got := diag.FormatError(err, false); got != "read failed" {
			t.Errorf("FormatError() = %q, want %q", got, "read failed")
		}
	})

	t.Run("validation with unlocated and located issues", func(t *testing.T) {
		t.Parallel()
		issue := diag.NewFieldError(diag.Location{
			Path: "config.toml", Line: 1, Column: 2, Length: 1, Text: "\tx = true",
		}, "x", "unsupported field")
		err := diag.NewValidationError([]error{errors.New("unlocated issue"), issue})
		want := "[config.toml:1, 2]: unsupported field\n   1 | \tx = true\n     | \t^"
		if got := diag.FormatError(err, false); got != want {
			t.Errorf("FormatError() = %q, want %q", got, want)
		}
	})

	t.Run("validation with only unlocated issues falls back to Error", func(t *testing.T) {
		t.Parallel()
		err := diag.NewValidationError([]error{errors.New("unlocated issue")})
		if got := diag.FormatError(err, false); got != err.Error() {
			t.Errorf("FormatError() = %q, want %q", got, err.Error())
		}
	})

	t.Run("syntax error", func(t *testing.T) {
		t.Parallel()
		err := diag.NewSyntaxError(diag.Location{
			Path: "config.toml", Line: 2, Column: 4, Length: 1, Text: "a =",
		}, errors.New("decoder"), "missing value")
		want := "[config.toml:2, 4]: missing value\n   2 | a =\n     |    ^"
		if got := diag.FormatError(err, false); got != want {
			t.Errorf("FormatError() = %q, want %q", got, want)
		}
	})

	t.Run("colored definition markers", func(t *testing.T) {
		t.Parallel()
		at := diag.Location{Path: "config.toml", Line: 1, Column: 1, Length: 1, Text: "def"}
		message := "length mismatch\n  src: a <extra>\n  def: <missing> b"
		want := "\x1b[31m[config.toml:1, 1]: length mismatch\x1b[0m\n   1 | def\n     | \x1b[31m^\x1b[0m" +
			"\n\x1b[36m  src: a \x1b[33m<extra>\x1b[36m\x1b[0m\n\x1b[35m  def: \x1b[31m<missing>\x1b[35m b\x1b[0m"
		if got := diag.FormatLocation(at, message, true); got != want {
			t.Errorf("FormatLocation() = %q, want %q", got, want)
		}
	})

	t.Run("standalone field error", func(t *testing.T) {
		t.Parallel()
		err := diag.NewFieldError(diag.Location{
			Path: "config.toml", Line: 3, Column: 1, Length: 7, Text: "unknown = true",
		}, "unknown", "unsupported field")
		want := "[config.toml:3, 1]: unsupported field\n   3 | unknown = true\n     | ^^^^^^^"
		if got := diag.FormatError(err, false); got != want {
			t.Errorf("FormatError() = %q, want %q", got, want)
		}
	})
}

func TestFormatLocatedMultipleAndDisplayPath(t *testing.T) {
	t.Parallel()

	first := diag.NewFieldError(diag.Location{
		Path: "/abs/config.toml", Line: 1, Column: 1, Length: 1, Text: "a = 1",
	}, "a", "bad a")
	second := diag.NewFieldError(diag.Location{
		Path: "/abs/other.toml", Line: 2, Column: 1, Length: 1, Text: "b = 2",
	}, "b", "bad b")
	wrapped := diag.WithDisplayPath(diag.NewValidationError([]error{first, second}), "/abs/config.toml", "config.toml")

	got, ok := diag.FormatLocated(wrapped, false)
	if !ok {
		t.Fatal("FormatLocated() = false, want true")
	}
	want := "[config.toml:1, 1]: bad a\n   1 | a = 1\n     | ^\n[/abs/other.toml:2, 1]: bad b\n   2 | b = 2\n     | ^"
	if got != want {
		t.Errorf("FormatLocated() mismatch\n--- want ---\n%s\n--- got ---\n%s", want, got)
	}

	if diag.WithDisplayPath(nil, "/abs/config.toml", "config.toml") != nil {
		t.Error("WithDisplayPath(nil, ...) != nil")
	}
	plain := errors.New("plain")
	if gotErr := diag.WithDisplayPath(plain, "/abs/config.toml", ""); !errors.Is(gotErr, plain) || errors.Unwrap(gotErr) != nil {
		t.Errorf("WithDisplayPath(..., empty) = %v, want original error", gotErr)
	}
}

func TestFormatLocationColor(t *testing.T) {
	t.Parallel()

	at := diag.Location{Path: "config.toml", Line: 1, Column: 1, Length: 3, Text: "abc = 1"}
	plain := diag.FormatLocation(at, "bad key", false)
	want := "[config.toml:1, 1]: bad key\n   1 | abc = 1\n     | ^^^"
	if plain != want {
		t.Errorf("FormatLocation(color=false) = %q, want %q", plain, want)
	}

	colored := diag.FormatLocation(at, "bad key", true)
	const red, reset = "\x1b[31m", "\x1b[0m"
	if strings.Count(colored, red) != 2 || strings.Count(colored, reset) != 2 {
		t.Errorf("FormatLocation(color=true) = %q, want red heading and caret", colored)
	}
	if stripped := strings.NewReplacer(red, "", reset, "").Replace(colored); stripped != want {
		t.Errorf("stripped colored output = %q, want %q", stripped, want)
	}
}

func TestIssuesPreservesValidationOrder(t *testing.T) {
	first := diag.NewFieldError(diag.Location{}, "first", "invalid first field")
	second := diag.NewFieldError(diag.Location{}, "second", "invalid second field")
	got := diag.Issues(diag.NewValidationError([]error{first, second}))
	if len(got) != 2 || !errors.Is(got[0], first) || !errors.Is(got[1], second) {
		t.Fatalf("Issues() = %v, want [%v %v]", got, first, second)
	}
}
