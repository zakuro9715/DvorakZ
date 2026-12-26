package parser

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/config/diag"
	"github.com/zakuro9715/DvorakZ/keys"
)

func lookupEnvOption(vars map[string]string) Option {
	return WithLookupEnv(func(k string) (string, bool) {
		v, ok := vars[k]
		return v, ok
	})
}

// parseWithWarnings returns problems in other environments as an error.
func parseWithWarnings(data []byte, opts ...Option) (config.Config, error) {
	var warnings error
	cfg, err := Parse(data, append(opts, WithWarnings(func(found error) { warnings = found }))...)
	if err == nil {
		err = warnings
	}
	return cfg, err
}

func TestEnvEmptyConditionalLayer(t *testing.T) {
	t.Parallel()
	const src = `
["env:ON=1"."my.layer"]
[global."env:ON=1".remaps]
`
	cfg, err := parseWithWarnings([]byte(src), lookupEnvOption(map[string]string{"ON": "1"}))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	if _, exists := cfg.Layers["my.layer"]; !exists {
		t.Fatalf("expected my.layer in %#v", cfg.Layers)
	}
}

func TestEnvInactiveCrossBranchValidation(t *testing.T) {
	t.Parallel()
	const src = `
"include:env:OTHER=1" = "skip-suffix.toml"

default = "base"
"default:env:OTHER=1" = "missing_but_has_include"

[src]
def = "1 2"

[base]
def = "a b"
"def:env:OTHER=1" = "a b"
"def:shift:env:OTHER=1" = "c d"
"remaps:env:OTHER=1" = { a = "b" }
"taps:env:OTHER=1" = { "a b" = "c" }
"tap-dance:env:OTHER=1" = { d = ["b", "c"] }
"actions:env:OTHER=1" = { local_act = "@other_inactive_act", multi_act = ["@other_inactive_act", "10ms"] }

[base.actions]
"only_base_inactive:env:OTHER=1" = { send-keys = "x" }

[isolated.actions."only_isolated_inactive:env:OTHER=1"]
send-keys = "x"

[global.actions]
active_act = { send-keys = "x" }

[global.actions."act:env:OTHER=1"]
send-keys = "y"

["env:OTHER=1"]
include = "skip1.toml"
[base."env:OTHER=1"]
def = "a b"
"def:shift" = "c d"
remaps = { a = "b", m = ["@other_inactive_act", "10ms"] }
taps = { "a b" = "c" }
tap-dance = { d = ["b", "c"] }
actions = { local_act = "@active_act", multi_act = ["@active_act", "10ms"] }

["env:OTHER=1".src]
def = "1 2"

["env:OTHER=1".extra.actions]
extra_act = { send-keys = "z" }
other_inactive_act = "@extra_act"

["env:OTHER=1".extra]
remaps = { x = "@extra_act", y = ["@other_inactive_act", "10ms"] }
`
	var warnings error
	path := filepath.Join(t.TempDir(), "config.toml")
	if _, err := ParseFile(path, []byte(src), lookupEnvOption(nil), WithWarnings(func(found error) { warnings = found })); err != nil {
		t.Fatalf("ParseFile() error = %v", err)
	}
	if warnings != nil {
		t.Fatalf("unexpected warnings: %v", warnings)
	}
}

func TestEnvInactiveRootAndFieldErrors(t *testing.T) {
	t.Parallel()
	const src = `
["env:OTHER=1"]
bad_top = 1
default = "base"
"default:env:OTHER=1" = 123
["env:OTHER=1".extra]
"bad_extra_suffix:env:OTHER=1" = 1
bad_extra = true
[src]
def = "1 2"
"bad_src_suffix:env:OTHER=1" = 1
["env:OTHER=1".src]
bad_src = true
["env:OTHER=1".global]
"def:shift" = "a bad"
"def:ctrl-lctl" = "a b"
["env:OTHER=2".global]
taps = { "a b" = "c" }
tap-dance = { x = ["y", "z"] }
["env:OTHER=1".global.actions.a1]
send-keys = "badkey"
["env:OTHER=1".global.remaps]
a = "bad"
["env:OTHER=1".global.taps."a b"]
to = "bad"
["env:OTHER=1".global.tap-dance.a]
to = ["b", "bad"]
[global.tap-dance]
"z:env:OTHER=1" = ["b", "bad"]
[global.taps]
"q w:env:OTHER=1" = "bad"
["env:OTHER=1".global.unknown_sub]
foo = "bar"
["env:OTHER=1".extra.bad_deep]
k = "v"
[base]
"bad_layer_suffix:env:OTHER=1" = 1
"def:bad_shift_suffix:env:OTHER=1" = "a b"
"def:ctrl-lctl:env:OTHER=1" = "a b"
"bad_sub:env:OTHER=1" = { deep = { y = "v" } }
`
	_, err := parseWithWarnings([]byte(src), lookupEnvOption(nil))
	if err == nil {
		t.Fatal("expected validation errors")
	}
	text := diag.FormatError(err, false)
	for _, want := range []string{
		`unsupported [extra] field "bad_extra"`,
		`unsupported [extra] field "bad_extra_suffix"`,
		`unsupported [src] field "bad_src"`,
		`unsupported [src] field "bad_src_suffix"`,
		`duplicate modifier in shifting definition key "def:ctrl-lctl"`,
		`unsupported shifting definition key "def:bad_shift_suffix"`,
		`unsupported [global] field "unknown_sub"`,
		`unsupported [base] field "bad_layer_suffix"`,
		`unsupported [base] field "bad_sub"`,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in:\n%s", want, text)
		}
	}
}

func TestEnvOtherStatePartialTapDance(t *testing.T) {
	t.Parallel()
	const src = `
[global.tap-dance.a]
to = ["b", "c"]
"timeout:env:OTHER=1" = "bad"
"extra:env:OTHER=1" = "val"

[global.actions.a1]
send-keys = "x"
"send-keys:env:OTHER=1" = "bad"
`
	_, err := parseWithWarnings([]byte(src), lookupEnvOption(nil))
	if err == nil {
		t.Fatal("expected validation errors")
	}
	text := diag.FormatError(err, false)
	for _, want := range []string{
		`invalid tap-dance timeout duration "bad"`,
		`unsupported send-keys key "bad"`,
		`unsupported tap-dance option "extra"`,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in:\n%s", want, text)
		}
	}
}

func TestEnvScalarTableConflictsAndDepth3(t *testing.T) {
	t.Parallel()
	const src = `
[global]
"remaps:env:ON=1" = "not-a-table"
[global.remaps]
a = "b"

[base]
remaps = "bad-base"
["env:ON=1".base.remaps]
c = "d"

[other."env:ON=1"]
remaps = "bad-cond"
[other.remaps]
c = "d"

[global.actions.act]
"send-keys" = "a"
"send-keys:env:ON=1" = "c"
[global.actions.act."env:ON=1"."env:B=2"]
send-keys = "b"
[global.actions.act."env:OTHER=1"]
send-keys = "bad"
[global.actions.act."sub:env:ON=1"]
k = "v"
[global.actions.act."env:ON=1".deep]
k = "v"
[global.actions.act."sub:env:OTHER=1"]
k = "v"
[global.actions.act.dup]
k = "v"
`
	_, err := parseWithWarnings([]byte(src), lookupEnvOption(map[string]string{"ON": "1", "B": "2"}))
	if err == nil {
		t.Fatal("expected validation errors")
	}
	text := diag.FormatError(err, false)
	for _, want := range []string{
		`[global].remaps must be a TOML table`,
		`[other].remaps must be a TOML table`,
		`action "act" must contain exactly one action`,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in:\n%s", want, text)
		}
	}
}

func TestEnvUnmatchedNestedAndShadowedDepth3(t *testing.T) {
	t.Parallel()
	const src = `
["env:OTHER=1"]
"env:" = {}
"env:BAD" = "not-table"
"a:env:X=1" = 1
"a:env:Y=1" = 2
[remaps]
x = "y"
[remaps."env:X=1"]
z = "w"
[global.actions.a1]
"send-keys:env:ON=1" = "x"
"send-keys:env:ON=1:env:B=2" = "y"
"send-keys:env:OFF=1" = "z"
"env:" = "bad-syntax"
"env:BAD_NEST" = "not-table"
[global.actions.a1."env:OFF=1"]
send-keys = "w"
[global.actions.a2]
"send-keys:env:ON=1:env:B=2" = "x"
"send-keys:env:ON=1" = "y"
[global.remaps]
"m:env:ON=1:env:B=2" = "1"
"m:env:ON=1" = "2"
["env:OTHER=1".empty_explicit]
[base]
["env:OTHER=1".base."env:NEST=1"]
[global.actions."arr_act:env:OTHER=1"]
send-keys = ["a", "b"]
`
	_, err := parseWithWarnings([]byte(src), lookupEnvOption(map[string]string{"ON": "1", "B": "2"}))
	if err == nil {
		t.Fatal("expected validation errors")
	}
	text := diag.FormatError(err, false)
	if !strings.Contains(text, `invalid env condition in key "env:"`) || !strings.Contains(text, `env condition "env:BAD" must be a TOML table`) {
		t.Fatalf("unexpected diagnostics:\n%s", text)
	}
}

func TestEnvQuotedDotsAndHelperEdgeCases(t *testing.T) {
	t.Parallel()
	const src = `
default = "base"
[base]
["a\"b.c"."env:ON=1"]
remaps = { x = "y" }
["d\"e.f"."env:ON=1".remaps]
x = "y"

[global.remaps]
"p:env:ON=1" = "1"
"p:env:OTHER=1" = "2"
`
	cfg, err := parseWithWarnings([]byte(src), lookupEnvOption(map[string]string{"ON": "1"}))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	if _, ok := cfg.Layers[`a"b.c`]; !ok {
		t.Fatalf("expected layer a\"b.c, got %#v", cfg.Layers)
	}
	if _, ok := cfg.Layers[`d"e.f`]; !ok {
		t.Fatalf("expected layer d\"e.f, got %#v", cfg.Layers)
	}

	if hasRawPath(map[string]any{"g": "scalar"}, []string{"g", "remaps"}) {
		t.Fatal("expected hasRawPath through scalar to be false")
	}
	deleteRawPath(map[string]any{}, nil)
	deleteRawPath(map[string]any{"g": "scalar"}, []string{"g", "remaps"})
	if off := positionOffset(sourcePositions{}, "missing"); off != 0 {
		t.Fatalf("positionOffset(missing) = %d, want 0", off)
	}

	r := envResolver{positions: sourcePositions{}}
	if _, ok := r.findAncestorPos("leaf", 2); ok {
		t.Fatal("expected findAncestorPos to fail when no parent dot exists")
	}
}

func TestEnvArrayEdgeCases(t *testing.T) {
	t.Parallel()
	const validSrc = `
default = "base"

[src]
def = "1"

[global.actions]
g_act = { send-keys = "a" }

[base]
def = [[{ "send-keys:env:ON=1" = "a" }, "@g_act"]]

[base.actions]
b_act = [{ "send-keys" = "a", "send-keys:env:OTHER=1" = "b" }, "@g_act"]

["env:OTHER=1".global]
def = [[{ "send-keys:env:X=1" = "a" }]]
`
	if _, err := parseWithWarnings([]byte(validSrc), lookupEnvOption(map[string]string{"ON": "1"})); err != nil {
		t.Fatalf("Parse(validSrc) error = %v", err)
	}

	const errSrc = `
default = "base"
[base]
"bad_arr:env:OTHER=1" = [{ "k:env:OTHER=1" = "v" }]
"bad_field:env:OTHER=1" = [{ "k:env:OTHER=1" = "v" }]

[global.actions]
nested_sub = [{ "send-keys" = "a", "sub:env:OTHER=1" = { k = "v" } }]

["env:OTHER=1".global.actions]
dup_sub = [{ sub = {}, "sub:env:X=1" = { k = "v" }, "sub:env:Y=1" = { "env:Z=1" = { k = "w" } } }]
`
	_, err := parseWithWarnings([]byte(errSrc), lookupEnvOption(nil))
	if err == nil {
		t.Fatal("expected validation errors")
	}
	text := diag.FormatError(err, false)
	for _, want := range []string{
		`unsupported [base] field "bad_arr"`,
		`unsupported [base] field "bad_field"`,
		`action "nested_sub" must contain exactly one action`,
		`unsupported action in "dup_sub"`,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in:\n%s", want, text)
		}
	}
}

func TestEnvInactiveOverridePassthroughAndSameBranchErrors(t *testing.T) {
	t.Parallel()
	const cfgText = `
default = "base"

[global.actions]
act = "_"
"act:env:X=1" = "a"

[global.remaps]
"g:env:X=1" = ["@act", "_"]

[base.actions]
"combo:env:X=1" = ["@act", "_"]

[base.remaps]
"k:env:X=1" = ["@act", "_"]

["env:X=1".global.actions]
a = "@b"
b = "@a"
"a:env:X=1" = "c"
`
	if _, err := parseWithWarnings([]byte(cfgText), lookupEnvOption(map[string]string{"X": "1"})); err != nil {
		t.Fatalf("Parse(X=1) error = %v", err)
	}

	const sameBranchMultiPassthrough = `
default = "base"

[base]

["env:X=1".base.actions]
a = "_"
combo = ["@a", "_"]
`
	for _, vars := range []map[string]string{nil, {"X": "1"}} {
		_, err := parseWithWarnings([]byte(sameBranchMultiPassthrough), lookupEnvOption(vars))
		if err == nil || !strings.Contains(diag.FormatError(err, false), "multi-action can contain only one passthrough step") {
			t.Fatalf("Parse(%v) unexpected error: %v", vars, err)
		}
	}

	const literalInactiveMultiPassthrough = `
default = "base"

[base]

["env:X=1".base.actions]
dup = ["_", "_"]

["env:X=1".base.remaps]
k = ["@missing_inline", "10ms"]
`
	_, err := parseWithWarnings([]byte(literalInactiveMultiPassthrough), lookupEnvOption(nil))
	if err == nil {
		t.Fatal("expected errors for literal inactive multi passthrough and undefined inline ref")
	}
	text := diag.FormatError(err, false)
	for _, want := range []string{
		"multi-action can contain only one passthrough step",
		`undefined action "missing_inline"`,
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in:\n%s", want, text)
		}
	}
}

func TestEnvInactiveSelfReferenceOverrideErrors(t *testing.T) {
	t.Parallel()
	const cfgText = `
default = "base"

[base]

[global.actions]
act = "a"
"act:env:X=1" = "@act"
`
	for _, vars := range []map[string]string{nil, {"X": "1"}} {
		_, err := parseWithWarnings([]byte(cfgText), lookupEnvOption(vars))
		if err == nil {
			t.Fatalf("Parse(%v) expected circular action reference error", vars)
		}
		if !strings.Contains(diag.FormatError(err, false), `circular action reference "act"`) {
			t.Fatalf("Parse(%v) unexpected error: %s", vars, diag.FormatError(err, false))
		}
	}

	const inactiveBaseSelfRef = `
default = "base"

[base]

[global.actions]
act = "@act"
"act:env:X=1" = "a"
`
	_, err := parseWithWarnings([]byte(inactiveBaseSelfRef), lookupEnvOption(map[string]string{"X": "1"}))
	if err == nil {
		t.Fatal("Parse(X=1) expected circular action reference error")
	}
	if !strings.Contains(diag.FormatError(err, false), `circular action reference "act"`) {
		t.Fatalf("Parse(X=1) unexpected error: %s", diag.FormatError(err, false))
	}
}

func TestCollectSourcePositionsSyntaxError(t *testing.T) {
	t.Parallel()
	if _, _, err := collectSourcePositions([]byte("[broken"), &configSource{path: "broken.toml", data: []byte("[broken")}); err == nil {
		t.Fatal("collectSourcePositions() error = nil, want non-nil")
	}
}

func TestEnvNestedActionTableOverride(t *testing.T) {
	t.Parallel()
	const suffixCfg = `
[global.taps."a b"]
to = { keys = "c" }
"to:env:X=1" = { send-keys = "d" }
`
	const tableCfg = `
[global.taps."a b"]
to = { keys = "c" }
[global.taps."a b"."env:X=1"]
to = { send-keys = "d" }
`
	wantUnset := config.NewKeysAction(keys.NewChord(keys.Key{ScanCode: keys.C}))
	wantSet := config.NewSendKeysAction(keys.NewChord(keys.Key{ScanCode: keys.D}))
	for _, cfgText := range []string{suffixCfg, tableCfg} {
		cfg, err := parseWithWarnings([]byte(cfgText), lookupEnvOption(nil))
		if err != nil {
			t.Fatalf("Parse(unset) error = %v", err)
		}
		if len(cfg.Global.Taps) != 1 || !reflect.DeepEqual(cfg.Global.Taps[0].Target.Action, wantUnset) {
			t.Fatalf("unexpected taps for unset X: %#v", cfg.Global.Taps)
		}
		cfg, err = parseWithWarnings([]byte(cfgText), lookupEnvOption(map[string]string{"X": "1"}))
		if err != nil {
			t.Fatalf("Parse(X=1) error = %v", err)
		}
		if len(cfg.Global.Taps) != 1 || !reflect.DeepEqual(cfg.Global.Taps[0].Target.Action, wantSet) {
			t.Fatalf("unexpected taps for X=1: %#v", cfg.Global.Taps)
		}
	}

	const shadowedInvalid = `
[global.taps."a b"]
to = { keys = "bad" }
"to:env:X=1" = { send-keys = "d" }
`
	_, err := parseWithWarnings([]byte(shadowedInvalid), lookupEnvOption(map[string]string{"X": "1"}))
	if err == nil || !strings.Contains(diag.FormatError(err, false), `unsupported key "bad"`) {
		t.Fatalf("unexpected shadowed error: %v", err)
	}

	const activeArrayNestedMap = `
[global.actions]
bad = [{ sub = { k = "v" } }]
`
	_, err = parseWithWarnings([]byte(activeArrayNestedMap), lookupEnvOption(nil))
	if err == nil || !strings.Contains(diag.FormatError(err, false), `unsupported action in "bad"`) {
		t.Fatalf("unexpected array nested map error: %v", err)
	}

	const includeLayerInactiveArray = `
[include.actions]
a = [{ "send-keys" = "a", "send-keys:env:OTHER=1" = "badkey" }]
`
	_, err = parseWithWarnings([]byte(includeLayerInactiveArray), lookupEnvOption(nil))
	if err == nil || !strings.Contains(diag.FormatError(err, false), `unsupported send-keys key "badkey"`) {
		t.Fatalf("unexpected include layer inactive array error: %v", err)
	}
}

func TestEnvInactiveMutuallyExclusiveActionKinds(t *testing.T) {
	t.Parallel()
	const validCfg = `
["env:Y=1".global.actions.act]
"keys:env:X=1" = "a"
"send-keys:env:X!=1" = "b"

["env:Y=1".global.actions]
arr = [{ "keys:env:X=1" = "a", "send-keys:env:X!=1" = "b" }]

["env:Y=1".global.taps."a b"]
timeout = "500ms"
"to:env:X=1" = "c"
"to:env:X!=1" = "d"
`
	cfg, err := parseWithWarnings([]byte(validCfg), lookupEnvOption(nil))
	if err != nil {
		t.Fatalf("Parse(unset) error = %v", err)
	}
	if len(cfg.Global.Actions) != 0 || len(cfg.Global.Taps) != 0 {
		t.Fatalf("expected empty actions/taps for unset Y, got actions=%#v taps=%#v", cfg.Global.Actions, cfg.Global.Taps)
	}

	wantKeysA := config.NewKeysAction(keys.NewChord(keys.Key{ScanCode: keys.A}))
	wantSendB := config.NewSendKeysAction(keys.NewChord(keys.Key{ScanCode: keys.B}))
	wantTapC := config.NewChordBinding(keys.NewChord(keys.Key{ScanCode: keys.C}))
	wantTapD := config.NewChordBinding(keys.NewChord(keys.Key{ScanCode: keys.D}))
	wantTimeout := 500 * time.Millisecond

	cfg, err = parseWithWarnings([]byte(validCfg), lookupEnvOption(map[string]string{"Y": "1", "X": "1"}))
	if err != nil {
		t.Fatalf("Parse(Y=1,X=1) error = %v", err)
	}
	if !reflect.DeepEqual(cfg.Global.Actions["act"], wantKeysA) {
		t.Fatalf("act = %#v, want %#v", cfg.Global.Actions["act"], wantKeysA)
	}
	if wantArr := config.NewMultiAction(wantKeysA); !reflect.DeepEqual(cfg.Global.Actions["arr"], wantArr) {
		t.Fatalf("arr = %#v, want %#v", cfg.Global.Actions["arr"], wantArr)
	}
	if len(cfg.Global.Taps) != 1 || !reflect.DeepEqual(cfg.Global.Taps[0].Target, wantTapC) || cfg.Global.Taps[0].Timeout != wantTimeout {
		t.Fatalf("taps = %#v, want target %#v timeout %v", cfg.Global.Taps, wantTapC, wantTimeout)
	}

	cfg, err = parseWithWarnings([]byte(validCfg), lookupEnvOption(map[string]string{"Y": "1"}))
	if err != nil {
		t.Fatalf("Parse(Y=1) error = %v", err)
	}
	if !reflect.DeepEqual(cfg.Global.Actions["act"], wantSendB) {
		t.Fatalf("act = %#v, want %#v", cfg.Global.Actions["act"], wantSendB)
	}
	if wantArr := config.NewMultiAction(wantSendB); !reflect.DeepEqual(cfg.Global.Actions["arr"], wantArr) {
		t.Fatalf("arr = %#v, want %#v", cfg.Global.Actions["arr"], wantArr)
	}
	if len(cfg.Global.Taps) != 1 || !reflect.DeepEqual(cfg.Global.Taps[0].Target, wantTapD) || cfg.Global.Taps[0].Timeout != wantTimeout {
		t.Fatalf("taps = %#v, want target %#v timeout %v", cfg.Global.Taps, wantTapD, wantTimeout)
	}

	const unconditionalConflict = `
["env:Y=1".global.actions.act]
keys = "a"
send-keys = "b"
`
	_, err = parseWithWarnings([]byte(unconditionalConflict), lookupEnvOption(nil))
	if err == nil || !strings.Contains(diag.FormatError(err, false), "must contain exactly one action") {
		t.Fatalf("unexpected conflict error: %v", err)
	}

	const invalidConditionalKey = `
["env:Y=1".global.actions.act]
"keys:env:X=1" = "badkey"
"send-keys:env:X!=1" = "b"
`
	_, err = parseWithWarnings([]byte(invalidConditionalKey), lookupEnvOption(nil))
	if err == nil || !strings.Contains(diag.FormatError(err, false), `unsupported key "badkey"`) {
		t.Fatalf("unexpected invalid conditional error: %v", err)
	}
}

func TestEnvInactiveUniqueActionNoFalsePositives(t *testing.T) {
	t.Parallel()
	const cfgText = `
default = "base"

[global.actions]
g = "_"
ga = "y"
gb = "x"

[base.actions]
"g:env:X=1" = "a"
"combo:env:X=1" = ["@g", "_"]
"ga:env:X=1" = "@gb"
"gb:env:X=2" = "@ga"

[base.remaps]
"r:env:X=1" = ["@g", "_"]
`
	for _, vars := range []map[string]string{nil, {"X": "1"}, {"X": "2"}} {
		if _, err := parseWithWarnings([]byte(cfgText), lookupEnvOption(vars)); err != nil {
			t.Fatalf("Parse(%v) error = %v", vars, err)
		}
	}
}

func TestEnvInactiveConditionalActionFieldSymbol(t *testing.T) {
	t.Parallel()
	const cfgText = `
default = "base"
"default:env:X=1" = "extra"

[base]

[global.actions]
"act:env:X=1" = { "keys:env:X=1" = "a" }

[global.remaps]
"a:env:X=1" = "@act"

[base.actions]
"local_act:env:X=1" = { "keys:env:X=1" = "b" }

[base.remaps]
"b:env:X=1" = "@local_act"

[extra.actions]
"extra_act:env:X=1" = { "keys:env:X=1" = "c" }

[extra.remaps]
"c:env:X=1" = "@extra_act"
`
	if _, err := parseWithWarnings([]byte(cfgText), lookupEnvOption(nil)); err != nil {
		t.Fatalf("Parse(unset) error = %v", err)
	}
	cfg, err := parseWithWarnings([]byte(cfgText), lookupEnvOption(map[string]string{"X": "1"}))
	if err != nil {
		t.Fatalf("Parse(X=1) error = %v", err)
	}
	if cfg.DefaultLayer != "extra" {
		t.Fatalf("DefaultLayer = %q, want %q", cfg.DefaultLayer, "extra")
	}
	chordA := keys.NewChord(keys.Key{ScanCode: keys.A})
	chordB := keys.NewChord(keys.Key{ScanCode: keys.B})
	chordC := keys.NewChord(keys.Key{ScanCode: keys.C})
	wantA := config.NewKeysAction(chordA)
	wantB := config.NewKeysAction(chordB)
	wantC := config.NewKeysAction(chordC)
	if !reflect.DeepEqual(cfg.Global.Actions["act"], wantA) || len(cfg.Global.Remaps) != 1 || cfg.Global.Remaps[chordA].ActionName != "act" {
		t.Fatalf("unexpected global actions/remaps: %#v %#v", cfg.Global.Actions, cfg.Global.Remaps)
	}
	baseLayer := cfg.Layers["base"]
	if !reflect.DeepEqual(baseLayer.Actions["local_act"], wantB) || len(baseLayer.Remaps) != 1 || baseLayer.Remaps[chordB].ActionName != "local_act" {
		t.Fatalf("unexpected base actions/remaps: %#v %#v", baseLayer.Actions, baseLayer.Remaps)
	}
	extraLayer := cfg.Layers["extra"]
	if !reflect.DeepEqual(extraLayer.Actions["extra_act"], wantC) || len(extraLayer.Remaps) != 1 || extraLayer.Remaps[chordC].ActionName != "extra_act" {
		t.Fatalf("unexpected extra actions/remaps: %#v %#v", extraLayer.Actions, extraLayer.Remaps)
	}
}

func TestEnvInactiveTapRequiredTargetWithConditions(t *testing.T) {
	t.Parallel()
	const validNestedTap = `
["env:Y=1".global.taps."a b"]
timeout = "500ms"
["env:Y=1".global.taps."a b"."env:X=1"."env:Z=1"]
to = "c"
`
	if _, err := parseWithWarnings([]byte(validNestedTap), lookupEnvOption(nil)); err != nil {
		t.Fatalf("Parse(validNestedTap, unset) error = %v", err)
	}
	cfg, err := parseWithWarnings([]byte(validNestedTap), lookupEnvOption(map[string]string{"Y": "1", "X": "1", "Z": "1"}))
	if err != nil {
		t.Fatalf("Parse(validNestedTap, set) error = %v", err)
	}
	wantC := config.NewChordBinding(keys.NewChord(keys.Key{ScanCode: keys.C}))
	if len(cfg.Global.Taps) != 1 || !reflect.DeepEqual(cfg.Global.Taps[0].Target, wantC) {
		t.Fatalf("unexpected nested tap: %#v", cfg.Global.Taps)
	}

	const validCondTapDance = `
["env:Y=1".global.tap-dance.a]
timeout = "500ms"
"to:env:X=1" = ["b", "c"]
`
	if _, err := parseWithWarnings([]byte(validCondTapDance), lookupEnvOption(nil)); err != nil {
		t.Fatalf("Parse(validCondTapDance, unset) error = %v", err)
	}
	cfg, err = parseWithWarnings([]byte(validCondTapDance), lookupEnvOption(map[string]string{"Y": "1", "X": "1"}))
	if err != nil {
		t.Fatalf("Parse(validCondTapDance, set) error = %v", err)
	}
	if len(cfg.Global.TapDances) != 1 || len(cfg.Global.TapDances[0].Targets) != 2 {
		t.Fatalf("unexpected tap-dance: %#v", cfg.Global.TapDances)
	}

	const missingTo = `
["env:Y=1".global.taps."a b"]
timeout = "500ms"
["env:Y=1".global.tap-dance.a]
timeout = "500ms"
`
	if _, err := parseWithWarnings([]byte(missingTo), lookupEnvOption(nil)); err != nil {
		t.Fatalf("Parse(missingTo, unset) error = %v", err)
	}
	_, err = parseWithWarnings([]byte(missingTo), lookupEnvOption(map[string]string{"Y": "1"}))
	text := diag.FormatError(err, false)
	for _, want := range []string{`tap entry "a b" requires a "to" field`, `tap-dance entry "a" requires a "to" field`} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in:\n%s", want, text)
		}
	}
}

func TestEnvInactiveArrayActionSchemaPreserved(t *testing.T) {
	t.Parallel()
	const inactiveOuter = `
["env:Y=1".global.actions]
bad = [{ sub = { "keys:env:X=1" = "a" } }]
`
	const activeArrayInactiveWrapper = `
[global.actions]
bad = [{ "send-keys:env:Y!=1" = "a", "sub:env:Y=1" = { "keys:env:X=1" = "a" } }]
`
	for _, cfgText := range []string{inactiveOuter, activeArrayInactiveWrapper} {
		_, err := parseWithWarnings([]byte(cfgText), lookupEnvOption(nil))
		if err == nil || !strings.Contains(diag.FormatError(err, false), `unsupported action in "bad"`) {
			t.Fatalf("expected unsupported action error, got: %v", err)
		}
	}
}

func TestEnvInactiveAliasDependencyStability(t *testing.T) {
	t.Parallel()
	const validCfg = `
default = "base"

[global.actions]
g = "_"
"g:env:X=1" = "a"
alias = "@g"
chain = ["@alias", "b"]
"combo:env:X=1" = ["@alias", "_"]
"chain_combo:env:X=1" = ["@chain", "_"]

g2 = "_"
g3 = "x"

[global.remaps]
"k:env:X=1" = ["@alias", "_"]

[base.actions]
"g2:env:X=1" = "a"
base_alias = "@g2"
"base_combo:env:X=1" = ["@base_alias", "_"]

"g3:env:X!=1" = "_"
base_alias3 = "@g3"
"base_combo3:env:X=1" = ["@base_alias3", "_"]
`
	for _, vars := range []map[string]string{nil, {"X": "1"}} {
		if _, err := parseWithWarnings([]byte(validCfg), lookupEnvOption(vars)); err != nil {
			t.Fatalf("Parse(validCfg, %v) error = %v", vars, err)
		}
	}

	const invalidGlobalAlias = `
default = "base"

[global.actions]
pass = "_"
p_alias = "@pass"

[global.remaps]
"r:env:X=1" = ["@p_alias", "_"]

[base.actions]
local_alias = "@p_alias"
"dup:env:X=1" = ["@local_alias", "_"]
`
	for _, vars := range []map[string]string{nil, {"X": "1"}} {
		_, err := parseWithWarnings([]byte(invalidGlobalAlias), lookupEnvOption(vars))
		text := diag.FormatError(err, false)
		if strings.Count(text, "multi-action can contain only one passthrough step") != 2 {
			t.Fatalf("Parse(invalidGlobalAlias, %v) unexpected diagnostics:\n%s", vars, text)
		}
	}
}

func TestEnvTableBeatsLessSpecificScalar(t *testing.T) {
	t.Parallel()
	const src = `
["env:X=1".global.remaps]
a = "b"
[global]
remaps = 1
taps = 2
[global."env:X=1".taps]
"f g" = "h"
`
	cfg, err := Parse([]byte(src), lookupEnvOption(map[string]string{"X": "1"}))
	if err != nil {
		t.Fatalf("Parse(X=1) error = %v", err)
	}
	if len(cfg.Global.Remaps) != 1 || len(cfg.Global.Taps) != 1 {
		t.Fatalf("remaps = %#v, taps = %#v, want one of each", cfg.Global.Remaps, cfg.Global.Taps)
	}
}

func TestEnvTableCompetesByStrongestDefinition(t *testing.T) {
	t.Parallel()
	const scalar = "[\"env:X=1\".global]\nremaps = 1\n"
	for name, tt := range map[string]struct {
		src   string
		valid bool
	}{
		"nested headers":     {scalar + "[global.remaps.\"env:X=1\".\"env:Y=1\"]\na = 'b'\n", true},
		"suffixes":           {scalar + "[global.remaps]\n'a:env:X=1:env:Y=1' = 'b'\n", true},
		"table first":        {"[\"env:X=1\".global]\n'remaps:env:Y!=2' = 1\n[\"env:X!=2\".global.remaps]\n'a:env:X=1:env:Y=1' = 'b'\n", true},
		"fewer conditions":   {scalar + "[global.remaps]\na = 'b'\n", false},
		"unmatched override": {scalar + "[global.remaps]\n'a:env:X=1:env:Z=1' = 'b'\n", false},
		"unmatched body":     {scalar + "[global.remaps]\n'a:env:X=1:env:Y=1' = { 'keys:env:Z=1' = 'b' }\n", false},
		"unmatched header":   {scalar + "[global.remaps.\"env:X=1\".\"env:Y=1\".\"env:Z=1\"]\na = 'b'\n", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			cfg, err := Parse([]byte(tt.src), lookupEnvOption(map[string]string{"X": "1", "Y": "1"}))
			if !tt.valid {
				if err == nil || !strings.Contains(err.Error(), "[global].remaps must be a TOML table") {
					t.Fatalf("Parse() error = %v, want the scalar to win", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("Parse() error = %v", err)
			}
			if len(cfg.Global.Remaps) != 1 {
				t.Fatalf("remaps = %#v, want one", cfg.Global.Remaps)
			}
		})
	}
}

func TestEnvTableScalarConflictKeepsAllRemaps(t *testing.T) {
	t.Parallel()
	const source = `
["env:A=1".global.remaps]
a = "b"
["env:B=1:env:C=1".global]
remaps = 1
["env:D=1".global.remaps]
"c:env:E=1:env:F=1" = "d"
`
	lookup := lookupEnvOption(map[string]string{"A": "1", "B": "1", "C": "1", "D": "1", "E": "1", "F": "1"})
	for name, input := range map[string]string{
		"weak table first":   source,
		"strong table first": strings.NewReplacer("env:A=1", "env:D=1", "env:D=1", "env:A=1").Replace(source),
	} {
		t.Run(name, func(t *testing.T) {
			cfg, err := Parse([]byte(input), lookup)
			if err != nil {
				t.Fatalf("Parse() error = %v", err)
			}
			if len(cfg.Global.Remaps) != 2 {
				t.Fatalf("remaps = %#v, want both table entries", cfg.Global.Remaps)
			}
		})
	}
}

func TestFindAncestorPosSkipsQuotedDots(t *testing.T) {
	t.Parallel()
	want := sourcePosition{key: span{offset: 7}}
	r := envResolver{positions: sourcePositions{"global": want}}
	for path, levels := range map[string]int{
		`global."env:X=a.b"`:          1,
		`global."env:X=a\".b"`:        1,
		`global."env:X=a.b".remaps.k`: 3,
		`global.env:X=C:\.remaps`:     2,
	} {
		if got, ok := r.findAncestorPos(path, levels); !ok || got != want {
			t.Errorf("findAncestorPos(%s, %d) = %v, %v, want the position of global", path, levels, got, ok)
		}
	}
}

func TestEnvSyntaxErrorOfSharedIncludeIsReportedOnce(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	root := writeIncludeFixture(t, dir, "config.toml", "include = ['left.toml', 'right.toml']\n")
	writeIncludeFixture(t, dir, "left.toml", "include = 'shared.toml'\n")
	writeIncludeFixture(t, dir, "right.toml", "include = 'shared.toml'\n")
	writeIncludeFixture(t, dir, "shared.toml", "[global.remaps]\n'a:env:' = 'b'\n'c:env:' = 'd'\n")
	_, err := LoadFile(root, lookupEnvOption(nil))
	if issues := diag.Issues(err); len(issues) != 2 {
		t.Fatalf("issues = %v, want one per malformed key", issues)
	}
}

func TestEnvSourceWithUnmatchedDefinition(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct{ src, want string }{
		"empty source":     {"[src]\n[global.remaps]\na = 'b'\n", "[src].def is required"},
		"empty env source": {"[src.'env:X!=1']\n[global.remaps]\na = 'b'\n", "[src].def is required"},
		"needed by layer":  {"[src]\n'def:env:X=1' = '1'\n[base]\ndef = 'a'\n", "layer definition requires [src]"},
		"unsupported name": {"[src]\nfoo = 1\n'def:env:X=1' = '1'\n", "unsupported [src] field"},
	} {
		if _, err := Parse([]byte(tt.src), lookupEnvOption(nil)); err == nil || !strings.Contains(diag.FormatError(err, false), tt.want) {
			t.Errorf("%s: error = %v, want %q", name, err, tt.want)
		}
	}
}

func TestEnvSuffixIgnoresSpaceBeforeMarker(t *testing.T) {
	t.Parallel()
	const src = "[global.actions]\nact = 'a'\n'act :env:X=1' = 'b'\n"
	cfg, err := Parse([]byte(src), lookupEnvOption(map[string]string{"X": "1"}))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	want, err := Parse([]byte("[global.actions]\nact = 'b'\n"))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(cfg.Global.Actions, want.Global.Actions) {
		t.Fatalf("actions = %v, want %v", cfg.Global.Actions, want.Global.Actions)
	}
	if _, err := Parse([]byte("[global.actions]\n' :env:X=1' = 'b'\n")); err == nil || !strings.Contains(err.Error(), "missing key before") {
		t.Fatalf("Parse(blank key) error = %v, want a missing key", err)
	}
}

func TestEnvAliasOverrideWithBackslashValue(t *testing.T) {
	t.Parallel()
	const src = "[global.remaps]\nescape = 'a'\n[global.remaps.'env:DIR=C:\\']\nesc = 'b'\n"
	cfg, err := Parse([]byte(src), lookupEnvOption(map[string]string{"DIR": `C:\`}))
	if err != nil || len(cfg.Global.Remaps) != 1 {
		t.Fatalf("Parse() = %v, %v, want one remap", cfg.Global.Remaps, err)
	}
}

func TestEnvAliasDuplicates(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		src       string
		duplicate bool
	}{
		"same table":          {"['env:X=1'.global.remaps]\nesc = 'a'\nescape = 'b'\n", true},
		"same suffix":         {"[global.remaps]\n'esc:env:X=1' = 'a'\n'escape:env:X=1' = 'b'\n", true},
		"quoted path":         {"[global.remaps]\n'.:env:X=1' = 'a'\n'period:env:X=1' = 'b'\n", true},
		"different conds":     {"[global.remaps]\n'esc:env:X=1' = 'a'\n'escape:env:Y=1' = 'b'\n", false},
		"table and suffix":    {"['env:X=1'.global.remaps]\nesc = 'a'\n[global.remaps]\n'escape:env:X=1' = 'b'\n", false},
		"both overridden":     {"['env:X=1'.global.remaps]\nesc = 'a'\nescape = 'a'\n'esc:env:Y=1' = 'b'\n", false},
		"overridden by third": {"[global.remaps]\nesc = 'a'\nescape = 'a'\n'esc:env:X=1' = 'b'\n", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			cfg, err := Parse([]byte(tt.src), lookupEnvOption(map[string]string{"X": "1", "Y": "1"}))
			if tt.duplicate {
				if err == nil || !strings.Contains(err.Error(), "duplicate remap source key") {
					t.Fatalf("Parse() error = %v, want a duplicate key", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("Parse() error = %v", err)
			}
			b, _ := keys.LookupChord("b")
			for _, binding := range cfg.Global.Remaps {
				if binding.Destination != b {
					t.Errorf("destination = %v, want b", binding.Destination)
				}
			}
			if len(cfg.Global.Remaps) != 1 {
				t.Errorf("remaps = %v, want one", cfg.Global.Remaps)
			}
		})
	}
}

func TestEnvConditionalAppLayer(t *testing.T) {
	t.Parallel()
	const validSrc = `
default = "base"
"app:env:X=1" = [{ exe = "a.exe", layer = "extra" }]

[base]
[extra]
`
	cfg, err := parseWithWarnings([]byte(validSrc), lookupEnvOption(map[string]string{"X": "1"}))
	if err != nil {
		t.Fatalf("Parse(X=1) error = %v", err)
	}
	if len(cfg.Apps) != 1 || cfg.Apps[0].Layer != "extra" {
		t.Fatalf("Apps(X=1) = %+v, want single app with layer extra", cfg.Apps)
	}

	cfg, err = parseWithWarnings([]byte(validSrc), lookupEnvOption(nil))
	if err != nil {
		t.Fatalf("Parse(unset) error = %v", err)
	}
	if len(cfg.Apps) != 0 {
		t.Fatalf("Apps(unset) = %+v, want empty", cfg.Apps)
	}

	const invalidSrc = `
default = "base"
"app:env:X=1" = [{ exe = "a.exe", layer = "missing" }]

[base]
`
	if _, err := Parse([]byte(invalidSrc), lookupEnvOption(map[string]string{"X": "1"})); err == nil || !strings.Contains(err.Error(), `undefined layer "missing"`) {
		t.Fatalf("Parse(X=1, undefined) error = %v, want undefined layer", err)
	}
	var warnings error
	if _, err := Parse([]byte(invalidSrc), lookupEnvOption(nil), WithWarnings(func(found error) { warnings = found })); err != nil {
		t.Fatalf("Parse(unset, undefined) error = %v", err)
	}
	if warnings == nil || !strings.Contains(warnings.Error(), `undefined layer "missing"`) {
		t.Fatalf("warnings = %v, want undefined layer", warnings)
	}
}

func TestEnvConditionalAppDefaultRequired(t *testing.T) {
	t.Parallel()
	const validSrc = `
default = "base"
[base]

["env:X=1"]
app = [{ exe = "a.exe", layer = "base" }]

["env:X=1".base]
`
	if _, err := parseWithWarnings([]byte(validSrc), lookupEnvOption(map[string]string{"X": "1"})); err != nil {
		t.Fatalf("Parse(X=1) error = %v", err)
	}
	if _, err := parseWithWarnings([]byte(validSrc), lookupEnvOption(nil)); err != nil {
		t.Fatalf("Parse(unset) error = %v", err)
	}

	const missingDefaultSrc = `
app = [{ exe = "a.exe", layer = "base" }]
[base]
`
	if _, err := Parse([]byte(missingDefaultSrc)); err == nil || !strings.Contains(err.Error(), "default is required when app is defined") {
		t.Fatalf("Parse(missing default) error = %v, want default required", err)
	}
}
