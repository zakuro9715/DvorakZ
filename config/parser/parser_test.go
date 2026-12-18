package parser

import (
	"errors"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/keys"
)

func TestParseResolvesConfigurationStructure(t *testing.T) {
	loaded, err := Parse([]byte(`
[global]
remaps = { caps = "ctrl" }

[src]
def = ["a", "b"]

[base]

[base.remaps]
x = "z"

[base.actions]
disable = { noop = [] }
`))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	if loaded.DefaultLayer != "base" || len(loaded.Layers) != 1 {
		t.Fatalf("unexpected layer selection: %#v", loaded)
	}
	assertRemapDestination(t, loaded.Global.Remaps, "caps", "ctrl")
	assertDestination(t, loaded.Layers["base"].Definition, "a", "a")
	assertDestination(t, loaded.Layers["base"].Definition, "b", "b")
	assertRemapDestination(t, loaded.Layers["base"].Remaps, "x", "z")
}

func TestParseRemapsTable(t *testing.T) {
	loaded, err := Parse([]byte(`
[global.remaps]
caps = "ctrl"
a = "b"
`))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	assertRemapDestination(t, loaded.Global.Remaps, "a", "b")
	assertRemapDestination(t, loaded.Global.Remaps, "caps", "ctrl")
}

func TestParseRemapsTableSupportsNoopAction(t *testing.T) {
	loaded, err := Parse([]byte(`
[global.remaps]
x = "@disable"

[global.actions]
disable = { noop = [] }
`))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	assertNoopReference(t, loaded.Global.Remaps[chord("x")], loaded.Global.Actions)
}

func TestParseKeepsBindingStagesSeparate(t *testing.T) {
	loaded, err := Parse([]byte(`
[global.remaps]
a = "d"

[src]
def = ["a", "b", "c"]

[base]
def = ["b", "c", "a"]
remaps = { a = "c", x = "z", z = "x" }
`))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	assertDestination(t, loaded.Layers["base"].Definition, "a", "b")
	assertRemapDestination(t, loaded.Layers["base"].Remaps, "a", "c")
	assertRemapDestination(t, loaded.Global.Remaps, "a", "d")
}

func TestParseLayerRemapsUseLayerActions(t *testing.T) {
	loaded, err := Parse([]byte(`
[src]
def = ["a"]

[base]
def = ["a"]

[base.remaps]
z = "@disable"

[base.actions]
disable = { noop = [] }
`))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	assertNoopReference(t, loaded.Layers["base"].Remaps[chord("z")], loaded.Layers["base"].Actions)
}

func TestParseGlobalNoopActionReference(t *testing.T) {
	loaded, err := Parse([]byte(`
[global]
remaps = { caps = "@disable" }

[global.actions]
disable = { noop = [] }
`))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	assertNoopReference(t, loaded.Global.Remaps[chord("caps")], loaded.Global.Actions)
}

func TestParseSendKeysActionReferencesSupportStringAndArray(t *testing.T) {
	loaded, err := Parse([]byte(`
[global]
remaps = { x = "@copy", y = "@paste" }

[global.actions]
copy = { send-keys = ["ctrl", "c"] }
paste = { send-keys = "ctrl v" }
`))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	assertSequence(t, loaded.Global.Actions[loaded.Global.Remaps[chord("x")].ActionName], "ctrl", "c")
	assertSequence(t, loaded.Global.Actions[loaded.Global.Remaps[chord("y")].ActionName], "ctrl", "v")
}

func TestParseLayerNoopActionReference(t *testing.T) {
	loaded, err := Parse([]byte(`
[src]
def = ["a"]

[base]
def = ["@disable"]

[base.actions]
disable = { noop = [] }
`))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	assertNoopReference(t, loaded.Layers["base"].Definition[key("a")], loaded.Layers["base"].Actions)
}

func TestParseLayerSendKeysActionReference(t *testing.T) {
	loaded, err := Parse([]byte(`
[src]
def = ["a"]

[base]
def = ["@copy"]

[base.actions]
copy = { send-keys = "ctrl c" }
`))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	assertSequence(t, loaded.Layers["base"].Actions[loaded.Layers["base"].Definition[key("a")].ActionName], "ctrl", "c")
}

func TestParseReportsTomlSyntaxErrorPosition(t *testing.T) {
	_, err := Parse([]byte("[global]\nremaps = { caps = \"ctrl\"\n"))
	syntax, ok := errors.AsType[*SyntaxError](err)
	if !ok || errors.Unwrap(syntax) == nil {
		t.Fatalf("Parse() = %v, want syntax error with decoder cause", err)
	}
	if at := syntax.Location(); at.Line != 2 || at.Column < 1 || syntax.Error() == "" {
		t.Errorf("syntax error at %#v = %q, want line 2 and a message", at, syntax.Error())
	}
}

func TestParseStaticDefaultLayer(t *testing.T) {
	loaded, err := Parse([]byte(`
[global]
remaps = { a = "c" }

[src]
def = ["a", "b", "c"]

[swap]
def = """
# The separators below are all accepted.
b | _ , a
"""
`))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	definition := loaded.Layers["swap"].Definition
	assertDestination(t, definition, "a", "b")
	if len(definition) != 2 {
		t.Fatalf("definition = %#v, want two bindings", definition)
	}
}

func TestParseStaticDefaultLayerCanReuseSource(t *testing.T) {
	loaded, err := Parse([]byte(`
[src]
def = ["a", "b"]

[qwerty]
`))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	assertDestination(t, loaded.Layers["qwerty"].Definition, "a", "a")
}

func TestParseBraceEscapedKeyDefinitions(t *testing.T) {
	loaded, err := Parse([]byte(`
[global]
remaps = { "{,}" = "{.}" }

[src]
def = ["a", "b"]

[symbols]
def = "{,}|{'}"
`))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	assertDestination(t, loaded.Layers["symbols"].Definition, "a", ",")
	assertDestination(t, loaded.Layers["symbols"].Definition, "b", "'")
	assertRemapDestination(t, loaded.Global.Remaps, ",", ".")
}

func hasErrorMessage(err error, want string) bool {
	issues, ok := validationIssues(err)
	if !ok {
		return false
	}
	for _, diagnostic := range issues {
		if strings.Contains(diagnostic.Error(), want) {
			return true
		}
	}
	return false
}

func key(name string) keys.Key {
	resolved, _ := keys.Lookup(name)
	return resolved
}

func chord(name string) keys.Chord {
	resolved, _ := keys.ParseChord(name)
	return resolved
}

func assertDestination(t *testing.T, bindings config.Bindings, from, to string) {
	t.Helper()
	if got := bindings[key(from)]; got.Kind != config.RemapKey || got.Destination != chord(to) {
		t.Errorf("binding for %q = %#v, want key %q", from, got, to)
	}
}

func assertRemapDestination(t *testing.T, remaps config.Remaps, from, to string) {
	t.Helper()
	if got := remaps[chord(from)]; got.Kind != config.RemapKey || got.Destination != chord(to) {
		t.Errorf("remap for %q = %#v, want chord %q", from, got, to)
	}
}

func assertNoopReference(t *testing.T, binding config.Binding, actions config.Actions) {
	t.Helper()
	if binding.Kind != config.ActionReference || binding.ActionName != "disable" {
		t.Fatalf("binding = %#v, want @disable", binding)
	}
	if got := actions[binding.ActionName]; got.Kind != config.NoopAction {
		t.Fatalf("action = %#v, want noop", got)
	}
}

func assertSequence(t *testing.T, binding config.Action, names ...string) {
	t.Helper()
	want := make([]keys.Chord, len(names))
	for i, name := range names {
		want[i] = chord(name)
	}
	if binding.Kind != config.SendKeysAction || !slices.Equal(binding.Keys, want) {
		t.Errorf("binding = %#v, want send-keys %v", binding, names)
	}
}

func TestValidationErrorUnwrapReturnsIndependentCopy(t *testing.T) {
	_, err := Parse([]byte("[global]\nunknown = true\n"))
	validation, ok := errors.AsType[*ValidationError](err)
	if !ok {
		t.Fatalf("Parse() = %v, want validation error", err)
	}
	children := validation.Unwrap()
	children[0] = nil
	child, ok := errors.AsType[*FieldError](err)
	if !ok || child.Field() != "global.unknown" || child.Location().Text != "unknown = true" {
		t.Fatalf("field error = %#v, want global.unknown and its source line", child)
	}
}

func validationIssues(err error) ([]*FieldError, bool) {
	validation, ok := errors.AsType[*ValidationError](err)
	if !ok {
		return nil, false
	}
	issues := make([]*FieldError, 0)
	for _, child := range validation.Unwrap() {
		field, ok := errors.AsType[*FieldError](child)
		if !ok {
			return nil, false
		}
		issues = append(issues, field)
	}
	return issues, true
}

func TestParseRetainsActionScopes(t *testing.T) {
	cfg, err := Parse([]byte(`[global.actions]
emit = { send-keys = "a" }
shared = { noop = [] }
[src]
def = "x y"
[base]
def = "@emit @shared"
[base.actions]
emit = { send-keys = "b" }
`))
	if err != nil {
		t.Fatal(err)
	}
	layer := cfg.Layers["base"]
	assertSequence(t, cfg.Global.Actions["emit"], "a")
	assertSequence(t, layer.Actions["emit"], "b")
	if _, ok := layer.Actions["shared"]; ok {
		t.Fatal("global action copied into layer")
	}
	for source, name := range map[string]string{"x": "emit", "y": "shared"} {
		if got := layer.Definition[key(source)]; !reflect.DeepEqual(got, config.NewActionBinding(name)) {
			t.Errorf("binding for %s = %#v, want @%s", source, got, name)
		}
	}
}

func TestLoadFileReadsAndParsesConfiguration(t *testing.T) {
	path := t.TempDir() + "/config.toml"
	data := []byte("[global.remaps]\na = 'b'\n")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}

	loaded, err := LoadFile(path)
	if err != nil {
		t.Fatalf("LoadFile() error = %v", err)
	}
	assertRemapDestination(t, loaded.Global.Remaps, "a", "b")
}

func TestParseResolvesEscapedDefinitionKey(t *testing.T) {
	loaded, err := Parse([]byte(`[src]
def = ["a"]
[base]
def = "\u0061"
`))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	assertDestination(t, loaded.Layers["base"].Definition, "a", "a")
}

func TestValidationErrorWithoutIssuesHasDefaultSummary(t *testing.T) {
	if got := (&ValidationError{}).Error(); got != "invalid configuration" {
		t.Errorf("Error() = %q, want default summary", got)
	}
}

func TestParseLayerSwitchAction(t *testing.T) {
	loaded, err := Parse([]byte(`
[meta]
default = "&alt"

[global.actions]
to-base = { layer-switch = "base" }
to-ampersand-layer = { layer-switch = "&alt" }
to-quoted-arr = { layer-switch = ["my.layer"] }
to-alt-arr = { layer-switch = ["alt"] }

[global.remaps]
1 = "@to-base"
2 = "@to-ampersand-layer"
3 = "@to-quoted-arr"
4 = "@to-alt-arr"

[src]
def = ["a"]

[base]

[base.actions]
self-switch = { layer-switch = "base" }
to-alt = { layer-switch = "alt" }

[base.remaps]
5 = "@self-switch"
6 = "@to-alt"

[alt]
def = ["b"]

[alt.actions]
to-base = { layer-switch = ["base"] }

[alt.remaps]
1 = "@to-base"

["my.layer"]
def = ["c"]

["&alt"]
def = ["d"]
`))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	if loaded.DefaultLayer != "&alt" {
		t.Errorf("default layer = %q, want %q", loaded.DefaultLayer, "&alt")
	}
	assertLayerSwitch := func(actions config.Actions, name, wantLayer string) {
		t.Helper()
		action, ok := actions[name]
		if !ok || action.Kind != config.LayerSwitchAction || action.Layer != wantLayer {
			t.Errorf("action %q = %#v, want layer-switch %q", name, action, wantLayer)
		}
	}
	assertLayerSwitch(loaded.Global.Actions, "to-base", "base")
	assertLayerSwitch(loaded.Global.Actions, "to-ampersand-layer", "&alt")
	assertLayerSwitch(loaded.Global.Actions, "to-quoted-arr", "my.layer")
	assertLayerSwitch(loaded.Global.Actions, "to-alt-arr", "alt")
	assertLayerSwitch(loaded.Layers["base"].Actions, "self-switch", "base")
	assertLayerSwitch(loaded.Layers["base"].Actions, "to-alt", "alt")
	assertLayerSwitch(loaded.Layers["alt"].Actions, "to-base", "base")
}

func TestParseLayerOmitsDefinitionWithSource(t *testing.T) {
	t.Run("default layer inherits source without remaps", func(t *testing.T) {
		loaded, err := Parse([]byte(`
[src]
def = ["a", "b"]

[qwerty]
`))
		if err != nil {
			t.Fatalf("Parse() error = %v", err)
		}
		assertDestination(t, loaded.Layers["qwerty"].Definition, "a", "a")
		assertDestination(t, loaded.Layers["qwerty"].Definition, "b", "b")
	})

	t.Run("layer inherits source alongside remaps", func(t *testing.T) {
		loaded, err := Parse([]byte(`
[src]
def = ["a", "b"]

[qwerty.remaps]
b = "x"
`))
		if err != nil {
			t.Fatalf("Parse() error = %v", err)
		}
		assertDestination(t, loaded.Layers["qwerty"].Definition, "a", "a")
		assertDestination(t, loaded.Layers["qwerty"].Definition, "b", "b")
		assertRemapDestination(t, loaded.Layers["qwerty"].Remaps, "b", "x")
	})
}

func TestParseLayersOmitDefinitionAndSource(t *testing.T) {
	loaded, err := Parse([]byte(`
[meta]
default = "qwerty"

[global.actions]
to-nav = { layer-switch = "nav" }

[global.remaps]
1 = "@to-nav"

[qwerty]

[nav.remaps]
h = "left"
`))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	if len(loaded.Layers["qwerty"].Definition) != 0 {
		t.Errorf("qwerty.Definition = %#v, want empty", loaded.Layers["qwerty"].Definition)
	}
	if len(loaded.Layers["nav"].Definition) != 0 {
		t.Errorf("nav.Definition = %#v, want empty", loaded.Layers["nav"].Definition)
	}
	assertRemapDestination(t, loaded.Layers["nav"].Remaps, "h", "left")
}

func TestParseAllowsConfigWithoutMappings(t *testing.T) {
	tests := []struct {
		name         string
		data         string
		defaultLayer string
	}{
		{name: "empty config"},
		{name: "source only", data: "[src]\ndef = ['a']\n"},
		{name: "empty layer", data: "[base]\n", defaultLayer: "base"},
		{name: "placeholder definition", data: "[src]\ndef = 'a'\n[base]\ndef = '_'\n", defaultLayer: "base"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			loaded, err := Parse([]byte(test.data))
			if err != nil {
				t.Fatalf("Parse() error = %v", err)
			}
			if loaded.DefaultLayer != test.defaultLayer {
				t.Errorf("default layer = %q, want %q", loaded.DefaultLayer, test.defaultLayer)
			}
			layer, exists := loaded.Layers[test.defaultLayer]
			if test.defaultLayer != "" && !exists {
				t.Fatalf("missing layer %q", test.defaultLayer)
			}
			if len(layer.Definition) != 0 || len(layer.Remaps) != 0 {
				t.Errorf("layer = %#v, want no mappings", layer)
			}
		})
	}
}

func TestParseMultiAction(t *testing.T) {
	loaded, err := Parse([]byte(`
[meta]
default = "base"

[global.actions]
forward-ref = ["@first", "@second"]
first = { send-keys = "a" }
second = [ { send-keys = "b" }, { noop = [] } ]
diamond = ["@branch-a", "@branch-b"]
branch-a = ["@leaf"]
branch-b = ["@leaf"]
leaf = { send-keys = "c" }
shared = { send-keys = "x" }

[[global.actions.array-multi]]
send-keys = "ctrl c"

[[global.actions.array-multi]]
layer-switch = "alt"

[global.remaps]
1 = "@forward-ref"
2 = "@diamond"
3 = "@array-multi"

[src]
def = ["a"]

[base]

[base.actions]
shared = { send-keys = "y" }
local-combo = ["@first", "@shared", "@second", { layer-switch = "alt" }]

[base.remaps]
4 = "@local-combo"

[alt]
def = ["z"]
`))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}

	assertMulti := func(actions config.Actions, name string, want []config.Action) {
		t.Helper()
		got, ok := actions[name]
		if !ok || got.Kind != config.MultiAction || len(got.Actions) != len(want) {
			t.Fatalf("action %q = %#v, want MultiAction with %d steps", name, got, len(want))
		}
		for i := range want {
			if got.Actions[i].Kind != want[i].Kind ||
				got.Actions[i].Layer != want[i].Layer ||
				!slices.Equal(got.Actions[i].Keys, want[i].Keys) {
				t.Errorf("action %q step %d = %#v, want %#v", name, i, got.Actions[i], want[i])
			}
		}
	}

	sendA := config.NewSendKeysAction(chord("a"))
	sendB := config.NewSendKeysAction(chord("b"))
	sendC := config.NewSendKeysAction(chord("c"))
	sendY := config.NewSendKeysAction(chord("y"))
	sendCtrlC := config.NewSendKeysAction(chord("ctrl"), chord("c"))
	noop := config.NewNoopAction()
	toAlt := config.NewLayerSwitchAction("alt")

	assertMulti(loaded.Global.Actions, "forward-ref", []config.Action{sendA, sendB, noop})
	assertMulti(loaded.Global.Actions, "diamond", []config.Action{sendC, sendC})
	assertMulti(loaded.Global.Actions, "array-multi", []config.Action{sendCtrlC, toAlt})
	assertMulti(loaded.Layers["base"].Actions, "local-combo", []config.Action{sendA, sendY, sendB, noop, toAlt})
}

func TestParseMultiActionReferenceBudget(t *testing.T) {
	data := `
[meta]
default = "base"

[global.actions]
leaf = { send-keys = "a" }
full = [
` + strings.Repeat(`"@leaf",`, maxReferencedActionSteps) + `
]

[global.remaps]
x = "@full"

[base]
`
	loaded, err := Parse([]byte(data))
	if err != nil {
		t.Fatalf("Parse() at the reference limit: %v", err)
	}
	if got := len(loaded.Global.Actions["full"].Actions); got != maxReferencedActionSteps {
		t.Errorf("expanded steps = %d, want %d", got, maxReferencedActionSteps)
	}

	_, err = Parse([]byte(data + `
[base.actions]
overflow = ["@full", "@leaf"]
`))
	issues, ok := validationIssues(err)
	if !ok || len(issues) != 1 {
		t.Fatalf("Parse() error = %v, want one reference limit error", err)
	}
	if got := issues[0]; got.Field() != "base.actions.overflow[1]" || !strings.Contains(got.Error(), "referenced steps") {
		t.Errorf("validation error = %q at %q, want reference limit error at the second reference", got.Error(), got.Field())
	}
}

func TestParseSingleArgumentShorthandEquivalence(t *testing.T) {
	loaded, err := Parse([]byte(`
[meta]
default = "base"

[src]
def = ["a"]

[base]

[alt]
def = ["b"]

[global.actions]
send-single-short = { send-keys = "a" }
send-single-arr = { send-keys = ["a"] }
send-seq-short = { send-keys = "ctrl c" }
send-seq-arr = { send-keys = ["ctrl c"] }
switch-short = { layer-switch = "base" }
switch-arr = { layer-switch = ["base"] }
`))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	pairs := [][2]string{
		{"send-single-short", "send-single-arr"},
		{"send-seq-short", "send-seq-arr"},
		{"switch-short", "switch-arr"},
	}
	for _, pair := range pairs {
		shortAction := loaded.Global.Actions[pair[0]]
		arrAction := loaded.Global.Actions[pair[1]]
		if shortAction.Kind != arrAction.Kind || shortAction.Layer != arrAction.Layer || !slices.Equal(shortAction.Keys, arrAction.Keys) {
			t.Errorf("%s (%#v) != %s (%#v)", pair[0], shortAction, pair[1], arrAction)
		}
	}
}

func TestParseNoArgumentShorthand(t *testing.T) {
	loaded, err := Parse([]byte(`
[src]
def = ["a"]

[base]

[global.actions]
explicit = { noop = [] }
shorthand = "noop"
combo = ["noop", { send-keys = "a" }]
`))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	for _, name := range []string{"explicit", "shorthand"} {
		if got := loaded.Global.Actions[name]; got.Kind != config.NoopAction {
			t.Errorf("action %q = %#v, want noop", name, got)
		}
	}
	combo := loaded.Global.Actions["combo"]
	if combo.Kind != config.MultiAction || len(combo.Actions) != 2 {
		t.Fatalf("combo = %#v, want two-step multi-action", combo)
	}
	if combo.Actions[0].Kind != config.NoopAction || combo.Actions[1].Kind != config.SendKeysAction {
		t.Errorf("combo actions = %#v, want noop followed by send-keys", combo.Actions)
	}
}

func TestParseKeysAction(t *testing.T) {
	loaded, err := Parse([]byte(`
[src]
def = ["a"]

[base]

[global.actions]
single-str = "b"
single-table = { keys = "b" }
single-arr = { keys = ["b"] }
multi-str = "ctrl c"
multi-table-str = { keys = "ctrl c" }
multi-table-arr-str = { keys = ["ctrl c"] }
multi-table-arr = { keys = ["ctrl", "c"] }
combo = ["ctrl", "@multi-str", { keys = ["a", "b"] }, "noop", { layer-switch = "base" }]

[global.remaps]
1 = "@single-str"
2 = "@multi-str"
3 = "@combo"
`))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}

	assertKeysAction := func(name string, want ...string) {
		t.Helper()
		got, ok := loaded.Global.Actions[name]
		if !ok || got.Kind != config.KeysAction {
			t.Fatalf("action %q = %#v, want KeysAction", name, got)
		}
		wantKeys := make([]keys.Chord, len(want))
		for i, keyName := range want {
			wantKeys[i] = chord(keyName)
		}
		if !slices.Equal(got.Keys, wantKeys) {
			t.Errorf("action %q keys = %#v, want %v", name, got.Keys, want)
		}
	}

	assertKeysAction("single-str", "b")
	assertKeysAction("single-table", "b")
	assertKeysAction("single-arr", "b")
	assertKeysAction("multi-str", "ctrl", "c")
	assertKeysAction("multi-table-str", "ctrl", "c")
	assertKeysAction("multi-table-arr-str", "ctrl", "c")
	assertKeysAction("multi-table-arr", "ctrl", "c")

	combo := loaded.Global.Actions["combo"]
	if combo.Kind != config.MultiAction || len(combo.Actions) != 5 {
		t.Fatalf("combo = %#v, want 5-step MultiAction", combo)
	}
	wantSteps := []config.Action{
		config.NewKeysAction(chord("ctrl")),
		config.NewKeysAction(chord("ctrl"), chord("c")),
		config.NewKeysAction(chord("a"), chord("b")),
		config.NewNoopAction(),
		config.NewLayerSwitchAction("base"),
	}
	for i, want := range wantSteps {
		got := combo.Actions[i]
		if got.Kind != want.Kind || got.Layer != want.Layer || !slices.Equal(got.Keys, want.Keys) {
			t.Errorf("combo step %d = %#v, want %#v", i, got, want)
		}
	}
}

func TestParseShorthandDiagnosticLocations(t *testing.T) {
	tests := []struct {
		name   string
		data   string
		line   int
		column int
		length int
	}{
		{
			name:   "send-keys shorthand unknown key highlights argument content",
			data:   "[global.actions]\ncopy = { send-keys = 'unknown' }\n",
			line:   2,
			column: 23,
			length: 7,
		},
		{
			name:   "layer-switch shorthand inline table highlights table value",
			data:   "[src]\ndef = ['a']\n[base]\n[global.actions]\nsw = { layer-switch = {} }\n",
			line:   5,
			column: 23,
			length: 2,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := Parse([]byte(test.data))
			issues, ok := validationIssues(err)
			if !ok || len(issues) != 1 {
				t.Fatalf("Parse() error = %v, want one validation issue", err)
			}
			got := issues[0].Location()
			if got.Line != test.line || got.Column != test.column || got.Length != test.length {
				t.Errorf("Location() = %d:%d (len %d), want %d:%d (len %d)", got.Line, got.Column, got.Length, test.line, test.column, test.length)
			}
		})
	}
}

func TestParseMultiActionConfigBudgetCountsKeysAcrossScopes(t *testing.T) {
	data := `
[meta]
default = "base"

[global.actions]
long = { send-keys = "` + strings.Repeat("a ", 4095) + `" }
unused = [` + strings.Repeat(`"@long",`, 8) + `]

[global.remaps]
x = "@long"

[base.actions]
unused = [` + strings.Repeat(`"@long",`, 9) + `]
`
	_, err := Parse([]byte(data))
	issues, ok := validationIssues(err)
	if !ok || len(issues) != 1 {
		t.Fatalf("Parse() error = %v, want one configuration expansion error", err)
	}
	if got := issues[0]; got.Field() != "base.actions.unused[8]" || !strings.Contains(got.Error(), "configuration limit") {
		t.Errorf("validation error = %q at %q, want configuration limit error at the ninth local reference", got.Error(), got.Field())
	}
}

func TestParsePassthroughAction(t *testing.T) {
	loaded, err := Parse([]byte(`
[global.actions]
table-pass = { passthrough = [] }
table-alias = { _ = [] }
quoted-alias = { "_" = [] }
short-pass = "passthrough"
short-alias = "_"
combo = [{ noop = [] }, "@table-pass"]
inline-combo = [{ _ = [] }]
short-combo = ["passthrough"]

[global.remaps]
1 = "@table-pass"
2 = "@table-alias"
3 = "@quoted-alias"
4 = "@short-pass"
5 = "@short-alias"

[src]
def = ["a", "b"]

[base]
def = ["@layer-pass", "@layer-alias"]

[base.actions]
layer-pass = { passthrough = [] }
layer-alias = "_"
layer-short = "passthrough"
layer-table-alias = { _ = [] }

[base.remaps]
c = "@layer-short"
d = "@layer-table-alias"
`))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	for name, index := range map[string]int{"combo": 1, "inline-combo": 0, "short-combo": 0} {
		got := loaded.Global.Actions[name]
		if got.Kind != config.MultiAction || len(got.Actions) != index+1 || got.Actions[index].Kind != config.PassthroughAction {
			t.Errorf("action %q = %#v, want passthrough at step %d", name, got, index)
		}
	}
	assertPassthrough := func(actions config.Actions, name string) {
		t.Helper()
		action, ok := actions[name]
		if !ok || action.Kind != config.PassthroughAction {
			t.Errorf("action %q = %#v, want passthrough", name, action)
		}
	}
	for _, name := range []string{"table-pass", "table-alias", "quoted-alias", "short-pass", "short-alias"} {
		assertPassthrough(loaded.Global.Actions, name)
	}
	for _, name := range []string{"layer-pass", "layer-alias", "layer-short", "layer-table-alias"} {
		assertPassthrough(loaded.Layers["base"].Actions, name)
	}
	if got := loaded.Layers["base"].Definition[key("a")]; !reflect.DeepEqual(got, config.NewActionBinding("layer-pass")) {
		t.Errorf("base.def[a] = %#v, want @layer-pass", got)
	}
	if got := loaded.Layers["base"].Remaps[chord("c")]; !reflect.DeepEqual(got, config.NewActionBinding("layer-short")) {
		t.Errorf("base.remaps[c] = %#v, want @layer-short", got)
	}
}

func TestParseLayerToggleAction(t *testing.T) {
	loaded, err := Parse([]byte(`
[meta]
default = "base"

[global.actions]
hold-base = { layer-toggle = "base" }
hold-alt-arr = { layer-toggle = ["alt"] }
hold-quoted = { layer-toggle = ["my.layer"] }
hold-and-pass = [{ layer-toggle = "alt" }, "_"]

[global.remaps]
1 = "@hold-base"
2 = "@hold-alt-arr"
3 = "@hold-quoted"
4 = "@hold-and-pass"

[src]
def = ["a"]

[base]

[base.actions]
self-toggle = { layer-toggle = "base" }
hold-alt = { layer-toggle = "alt" }

[base.remaps]
5 = "@self-toggle"
6 = "@hold-alt"

[alt]
def = ["b"]

[alt.actions]
hold-base = { layer-toggle = ["base"] }

[alt.remaps]
1 = "@hold-base"

["my.layer"]
def = ["c"]
`))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	assertLayerToggle := func(actions config.Actions, name, wantLayer string) {
		t.Helper()
		action, ok := actions[name]
		if !ok || action.Kind != config.LayerToggleAction || action.Layer != wantLayer {
			t.Errorf("action %q = %#v, want layer-toggle %q", name, action, wantLayer)
		}
	}
	assertLayerToggle(loaded.Global.Actions, "hold-base", "base")
	assertLayerToggle(loaded.Global.Actions, "hold-alt-arr", "alt")
	assertLayerToggle(loaded.Global.Actions, "hold-quoted", "my.layer")
	assertLayerToggle(loaded.Layers["base"].Actions, "self-toggle", "base")
	assertLayerToggle(loaded.Layers["base"].Actions, "hold-alt", "alt")
	assertLayerToggle(loaded.Layers["alt"].Actions, "hold-base", "base")

	combo := loaded.Global.Actions["hold-and-pass"]
	wantCombo := []config.Action{
		config.NewLayerToggleAction("alt"),
		config.NewPassthroughAction(),
	}
	if combo.Kind != config.MultiAction || !slices.EqualFunc(combo.Actions, wantCombo, func(a, b config.Action) bool {
		return a.Kind == b.Kind && a.Layer == b.Layer
	}) {
		t.Errorf("hold-and-pass = %#v, want %#v", combo, wantCombo)
	}
}

func TestParseInfersDefaultLayer(t *testing.T) {
	loaded, err := Parse([]byte("[meta]\n[base.remaps]\na = 'b'\n"))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	if loaded.DefaultLayer != "base" {
		t.Errorf("default layer = %q, want base", loaded.DefaultLayer)
	}
	assertRemapDestination(t, loaded.Layers["base"].Remaps, "a", "b")
}

func TestParseRemapsWithModifierChords(t *testing.T) {
	loaded, err := Parse([]byte(`
[global.actions]
act = { noop = [] }

[global.remaps]
C-1 = "@act"
"ctrl+2" = "home"
c-s-a = "end"
"rctrl+kp+" = "b"
C-a = "up"
RC-a = "down"
`))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	if got := loaded.Global.Remaps[chord("C-1")]; !reflect.DeepEqual(got, config.NewActionBinding("act")) {
		t.Errorf("C-1 binding = %#v, want @act", got)
	}
	assertRemapDestination(t, loaded.Global.Remaps, "ctrl+2", "home")
	assertRemapDestination(t, loaded.Global.Remaps, "C-S-a", "end")
	assertRemapDestination(t, loaded.Global.Remaps, "rctrl+kp+", "b")
	assertRemapDestination(t, loaded.Global.Remaps, "C-a", "up")
	assertRemapDestination(t, loaded.Global.Remaps, "RC-a", "down")
}

func TestParseRemapDestinationModifierChords(t *testing.T) {
	loaded, err := Parse([]byte(`
[global.remaps]
M-a = "C-a"
a = "C-S-z"
1 = "rctrl+kp+"
2 = "{-}"
`))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	assertRemapDestination(t, loaded.Global.Remaps, "M-a", "C-a")
	assertRemapDestination(t, loaded.Global.Remaps, "a", "C-S-z")
	assertRemapDestination(t, loaded.Global.Remaps, "1", "rctrl+kp+")
	assertRemapDestination(t, loaded.Global.Remaps, "2", "-")
}

func TestParseDelayActions(t *testing.T) {
	loaded, err := Parse([]byte(`
[global.actions]
explicit = { delay = ["100ms"] }
single = { delay = "250ms" }
shorthand = "15ms"
seconds = "1.5s"
leading-dot = ".5s"
signed-dot = "+.25s"
zero-key = "0"
dot-key = "."
combo = [{ send-keys = "a" }, "10ms", "@shorthand", { send-keys = "b" }]
`))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	wantDelay := func(name string, d time.Duration) {
		t.Helper()
		got, ok := loaded.Global.Actions[name]
		if !ok || !reflect.DeepEqual(got, config.NewDelayAction(d)) {
			t.Errorf("action %q = %#v (ok=%t), want %#v", name, got, ok, config.NewDelayAction(d))
		}
	}
	wantDelay("explicit", 100*time.Millisecond)
	wantDelay("single", 250*time.Millisecond)
	wantDelay("shorthand", 15*time.Millisecond)
	wantDelay("seconds", 1500*time.Millisecond)
	wantDelay("leading-dot", 500*time.Millisecond)
	wantDelay("signed-dot", 250*time.Millisecond)

	zeroKey := keys.NewChord(keys.Key{ScanCode: keys.Digit0})
	if got := loaded.Global.Actions["zero-key"]; !reflect.DeepEqual(got, config.NewKeysAction(zeroKey)) {
		t.Errorf("action %q = %#v, want KeysAction(0)", "zero-key", got)
	}
	dotKey := keys.NewChord(keys.Key{ScanCode: keys.Period})
	if got := loaded.Global.Actions["dot-key"]; !reflect.DeepEqual(got, config.NewKeysAction(dotKey)) {
		t.Errorf("action %q = %#v, want KeysAction(.)", "dot-key", got)
	}

	a := keys.NewChord(keys.Key{ScanCode: keys.A})
	b := keys.NewChord(keys.Key{ScanCode: keys.B})
	wantCombo := config.NewMultiAction(
		config.NewSendKeysAction(a),
		config.NewDelayAction(10*time.Millisecond),
		config.NewDelayAction(15*time.Millisecond),
		config.NewSendKeysAction(b),
	)
	if got := loaded.Global.Actions["combo"]; !reflect.DeepEqual(got, wantCombo) {
		t.Errorf("action %q = %#v, want %#v", "combo", got, wantCombo)
	}
}

func TestParseInlineActionsInRemaps(t *testing.T) {
	loaded, err := Parse([]byte(`
[meta]
default = "base"

[global.actions]
shared = { send-keys = "g" }

[global.remaps]
a = { send-keys = "a b" }
b = { keys = ["ctrl", "c"] }
c = "noop"
d = "passthrough"
e = "_"
f = "100ms"
g = "ctrl c"
h = ["ctrl c", "25ms", "@shared", { layer-switch = "nav" }]
"ctrl+1" = { layer-toggle = "nav" }
"{,}" = { noop = [] }
i = "{,}"
j = "C-c"
k = "x"

[base.actions]
shared = { send-keys = "l" }

[base.remaps]
x = { passthrough = [] }
y = ["@shared", { delay = "10ms" }, "_"]

[nav]
`))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}

	assertInline := func(remaps config.Remaps, src string, want config.Action) {
		t.Helper()
		got, ok := remaps[chord(src)]
		if !ok {
			t.Fatalf("missing remap %q", src)
		}
		if !reflect.DeepEqual(got, config.NewInlineActionBinding(want)) {
			t.Fatalf("remaps[%q] = %#v, want %#v", src, got, config.NewInlineActionBinding(want))
		}
	}

	assertInline(loaded.Global.Remaps, "a", config.NewSendKeysAction(chord("a"), chord("b")))
	assertInline(loaded.Global.Remaps, "b", config.NewKeysAction(chord("ctrl"), chord("c")))
	assertInline(loaded.Global.Remaps, "c", config.NewNoopAction())
	assertInline(loaded.Global.Remaps, "d", config.NewPassthroughAction())
	assertInline(loaded.Global.Remaps, "e", config.NewPassthroughAction())
	assertInline(loaded.Global.Remaps, "f", config.NewDelayAction(100*time.Millisecond))
	assertInline(loaded.Global.Remaps, "g", config.NewKeysAction(chord("ctrl"), chord("c")))
	assertInline(loaded.Global.Remaps, "h", config.NewMultiAction(
		config.NewKeysAction(chord("ctrl"), chord("c")),
		config.NewDelayAction(25*time.Millisecond),
		config.NewSendKeysAction(chord("g")),
		config.NewLayerSwitchAction("nav"),
	))
	assertInline(loaded.Global.Remaps, "ctrl+1", config.NewLayerToggleAction("nav"))
	assertInline(loaded.Global.Remaps, ",", config.NewNoopAction())
	assertRemapDestination(t, loaded.Global.Remaps, "i", ",")
	assertRemapDestination(t, loaded.Global.Remaps, "j", "C-c")
	assertRemapDestination(t, loaded.Global.Remaps, "k", "x")

	assertInline(loaded.Layers["base"].Remaps, "x", config.NewPassthroughAction())
	assertInline(loaded.Layers["base"].Remaps, "y", config.NewMultiAction(
		config.NewSendKeysAction(chord("l")),
		config.NewDelayAction(10*time.Millisecond),
		config.NewPassthroughAction(),
	))
}

func TestParseInlineRemapActionReferenceBudget(t *testing.T) {
	repeatedSteps := strings.Repeat(`"@s", `, 2050)
	overCostBody := "[global.actions]\ns = { keys = \"" + strings.Repeat("a ", 64) + "\" }\n[global.remaps]\na = [" + repeatedSteps[:len(repeatedSteps)-2] + "]\n"

	tests := []struct {
		name string
		data string
		want string
	}{
		{
			name: "inline multi exceeds reference step limit",
			data: "[global.actions]\ns = [{ send-keys = \"a\" }, { send-keys = \"b\" }]\n[global.remaps]\na = [" + repeatedSteps[:len(repeatedSteps)-2] + "]\n",
			want: `action "a" exceeds the limit of 4096 referenced steps`,
		},
		{
			name: "inline multi exceeds config reference cost",
			data: overCostBody,
			want: "action references exceed the configuration limit of 65536 expanded steps and keys",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := Parse([]byte(test.data))
			if err == nil || !hasErrorMessage(err, test.want) {
				t.Fatalf("Parse() error = %v, want %q", err, test.want)
			}
		})
	}
}

func TestParseInlineActionsInDef(t *testing.T) {
	loaded, err := Parse([]byte(`
[meta]
default = "arr"

[src]
def = ['1', '2', '3', '4', '5', '6', '7', '8', '9', '0', 'a', 'b', 'c', 'd']

[global.actions]
shared = { send-keys = "g" }

[global]
def = [
	{ send-keys = "z" },
	"_",
	"_",
	"_",
	"_",
	"_",
	"_",
	"_",
	"_",
	"_",
	"_",
	"_",
	"_",
	"_",
]

[arr]
def = [
	{ send-keys = "a b" },
	{ keys = ["ctrl", "c"] },
	{ _ = [] },
	"noop",
	"passthrough",
	"100ms",
	"ctrl c",
	["ctrl c", "25ms", "@shared", { layer-switch = "nav" }],
	{ layer-toggle = "nav" },
	"_",
	"{,}",
	"x",
	"@shared",
	{ delay = "10ms" },
]

[arr.actions]
shared = { send-keys = "l" }

[str]
def = "_ noop passthrough 50ms _ _ _ _ _ _ {,} x @shared _"

[nav]
`))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}

	assertDefInline := func(defs config.Bindings, src string, want config.Action) {
		t.Helper()
		got, ok := defs[key(src)]
		if !ok {
			t.Fatalf("missing def binding for %q", src)
		}
		if !reflect.DeepEqual(got, config.NewInlineActionBinding(want)) {
			t.Fatalf("def[%q] = %#v, want %#v", src, got, config.NewInlineActionBinding(want))
		}
	}

	assertDefInline(loaded.Global.Definition, "1", config.NewSendKeysAction(chord("z")))
	if _, ok := loaded.Global.Definition[key("2")]; ok {
		t.Fatalf("global placeholder '_' should not add binding")
	}

	arrDef := loaded.Layers["arr"].Definition
	assertDefInline(arrDef, "1", config.NewSendKeysAction(chord("a"), chord("b")))
	assertDefInline(arrDef, "2", config.NewKeysAction(chord("ctrl"), chord("c")))
	assertDefInline(arrDef, "3", config.NewPassthroughAction())
	assertDefInline(arrDef, "4", config.NewNoopAction())
	assertDefInline(arrDef, "5", config.NewPassthroughAction())
	assertDefInline(arrDef, "6", config.NewDelayAction(100*time.Millisecond))
	assertDefInline(arrDef, "7", config.NewKeysAction(chord("ctrl"), chord("c")))
	assertDefInline(arrDef, "8", config.NewMultiAction(
		config.NewKeysAction(chord("ctrl"), chord("c")),
		config.NewDelayAction(25*time.Millisecond),
		config.NewSendKeysAction(chord("l")),
		config.NewLayerSwitchAction("nav"),
	))
	assertDefInline(arrDef, "9", config.NewLayerToggleAction("nav"))
	if _, ok := arrDef[key("0")]; ok {
		t.Fatalf("array placeholder '_' should not add binding")
	}
	if got := arrDef[key("a")]; !reflect.DeepEqual(got, config.NewKeyBinding(key(","))) {
		t.Fatalf("arr.def[a] = %#v, want ','", got)
	}
	if got := arrDef[key("b")]; !reflect.DeepEqual(got, config.NewKeyBinding(key("x"))) {
		t.Fatalf("arr.def[b] = %#v, want 'x'", got)
	}
	if got := arrDef[key("c")]; !reflect.DeepEqual(got, config.NewActionBinding("shared")) {
		t.Fatalf("arr.def[c] = %#v, want @shared", got)
	}
	assertDefInline(arrDef, "d", config.NewDelayAction(10*time.Millisecond))

	strDef := loaded.Layers["str"].Definition
	if _, ok := strDef[key("1")]; ok {
		t.Fatalf("string placeholder '_' should not add binding")
	}
	assertDefInline(strDef, "2", config.NewNoopAction())
	assertDefInline(strDef, "3", config.NewPassthroughAction())
	assertDefInline(strDef, "4", config.NewDelayAction(50*time.Millisecond))
	if got := strDef[key("a")]; !reflect.DeepEqual(got, config.NewKeyBinding(key(","))) {
		t.Fatalf("str.def[a] = %#v, want ','", got)
	}
	if got := strDef[key("b")]; !reflect.DeepEqual(got, config.NewKeyBinding(key("x"))) {
		t.Fatalf("str.def[b] = %#v, want 'x'", got)
	}
	if got := strDef[key("c")]; !reflect.DeepEqual(got, config.NewActionBinding("shared")) {
		t.Fatalf("str.def[c] = %#v, want @shared", got)
	}
}

func TestParseInlineDefinitionActionReferenceBudget(t *testing.T) {
	steps := strings.Repeat(`"@s", `, 2049) + `"@s"`
	data := "[src]\ndef = '1'\n[global.actions]\ns = [{ send-keys = 'a' }, { send-keys = 'b' }]\n[base]\ndef = [[" + steps + "]]\n"
	_, err := Parse([]byte(data))
	const want = "exceeds the limit of 4096 referenced steps"
	if !hasErrorMessage(err, want) {
		t.Fatalf("Parse() error = %v, want %q", err, want)
	}
}

func TestParseActionAliasReference(t *testing.T) {
	loaded, err := Parse([]byte(`
[meta]
default = "base"

[global.actions]
send = { send-keys = "a" }
alias = "@send"
alias2 = "@alias"
ab = [{ send-keys = "a" }, { send-keys = "b" }]
multi-alias = "@ab"
shared = { send-keys = "g" }

[base.actions]
shared = { send-keys = "l" }
from-global = "@send"
from-local = "@shared"
`))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}

	wantSend := config.NewSendKeysAction(chord("a"))
	for _, name := range []string{"alias", "alias2"} {
		if got := loaded.Global.Actions[name]; !reflect.DeepEqual(got, wantSend) {
			t.Errorf("global.actions[%q] = %#v, want %#v", name, got, wantSend)
		}
	}
	wantMulti := config.NewMultiAction(config.NewSendKeysAction(chord("a")), config.NewSendKeysAction(chord("b")))
	if got := loaded.Global.Actions["multi-alias"]; !reflect.DeepEqual(got, wantMulti) {
		t.Errorf("global.actions[multi-alias] = %#v, want %#v", got, wantMulti)
	}
	if got := loaded.Layers["base"].Actions["from-global"]; !reflect.DeepEqual(got, wantSend) {
		t.Errorf("base.actions[from-global] = %#v, want %#v", got, wantSend)
	}
	wantLocal := config.NewSendKeysAction(chord("l"))
	if got := loaded.Layers["base"].Actions["from-local"]; !reflect.DeepEqual(got, wantLocal) {
		t.Errorf("base.actions[from-local] = %#v, want %#v", got, wantLocal)
	}
}

func TestStringDefinitionTokensFallbackWithoutBracePosition(t *testing.T) {
	p := validator{rootSource: &configSource{path: "config.toml", lines: []string{`def = "{unclosed"`}}}
	if tokens := p.stringDefinitionTokens("{unclosed", "base.def"); tokens != nil {
		t.Fatalf("stringDefinitionTokens() = %#v, want nil", tokens)
	}
	if len(p.issues) != 1 || !strings.Contains(p.issues[0].Error(), "unclosed {") {
		t.Fatalf("issues = %#v, want single unclosed { error", p.issues)
	}
}

func TestParseExitAction(t *testing.T) {
	t.Parallel()

	cfg, err := Parse([]byte(`
[src]
def = "1 2"

[global]
def = ["exit", { exit = [] }]

[global.actions]
quit = "exit"
explicit = { exit = [] }
macro = ["10ms", "@quit"]

[global.remaps]
a = "exit"
b = { exit = [] }
c = "@quit"

[nav]
def = "exit @explicit"
`))
	if err != nil {
		t.Fatal(err)
	}
	exit := config.NewExitAction()
	for _, name := range []string{"quit", "explicit"} {
		if got := cfg.Global.Actions[name]; !reflect.DeepEqual(got, exit) {
			t.Errorf("action %q = %#v, want exit", name, got)
		}
	}
	wantMacro := config.NewMultiAction(config.NewDelayAction(10*time.Millisecond), exit)
	if got := cfg.Global.Actions["macro"]; !reflect.DeepEqual(got, wantMacro) {
		t.Errorf("macro = %#v, want %#v", got, wantMacro)
	}
	for _, name := range []string{"a", "b"} {
		if got := cfg.Global.Remaps[keys.NewChord(key(name))]; !reflect.DeepEqual(got, config.NewInlineActionBinding(exit)) {
			t.Errorf("remap %q = %#v, want inline exit", name, got)
		}
	}
	if got := cfg.Global.Remaps[keys.NewChord(key("c"))]; !reflect.DeepEqual(got, config.NewActionBinding("quit")) {
		t.Errorf("remap c = %#v, want @quit", got)
	}
	for _, name := range []string{"1", "2"} {
		if got := cfg.Global.Definition[key(name)]; !reflect.DeepEqual(got, config.NewInlineActionBinding(exit)) {
			t.Errorf("global def %q = %#v, want inline exit", name, got)
		}
	}
	if got := cfg.Layers["nav"].Definition[key("1")]; !reflect.DeepEqual(got, config.NewInlineActionBinding(exit)) {
		t.Errorf("nav def 1 = %#v, want inline exit", got)
	}
}

func TestParseExitRejectsArguments(t *testing.T) {
	t.Parallel()

	_, err := Parse([]byte("[global.remaps]\na = { exit = ['unexpected'] }\n"))
	if err == nil || !strings.Contains(err.Error(), "exit action does not accept arguments") {
		t.Fatalf("Parse() error = %v, want exit argument error", err)
	}
}

func TestParsePauseAndResumeActions(t *testing.T) {
	t.Parallel()

	cfg, err := Parse([]byte(`
[src]
def = "1 2"

[global]
def = "pause resume"

[global.actions]
stop = { pause = [] }
start = "resume"
alias = "@start"
macro = ["10ms", "resume", "@stop"]

[global.remaps]
a = "pause"
b = { resume = [] }
c = "@alias"
`))
	if err != nil {
		t.Fatal(err)
	}

	pause := config.NewPauseAction()
	resume := config.NewResumeAction()
	for name, want := range map[string]config.Action{
		"stop": pause, "start": resume, "alias": resume,
		"macro": config.NewMultiAction(config.NewDelayAction(10*time.Millisecond), resume, pause),
	} {
		if got := cfg.Global.Actions[name]; !reflect.DeepEqual(got, want) {
			t.Errorf("action %q = %#v, want %#v", name, got, want)
		}
	}
	for name, want := range map[string]config.Binding{
		"a": config.NewInlineActionBinding(pause),
		"b": config.NewInlineActionBinding(resume),
		"c": config.NewActionBinding("alias"),
	} {
		if got := cfg.Global.Remaps[keys.NewChord(key(name))]; !reflect.DeepEqual(got, want) {
			t.Errorf("remap %q = %#v, want %#v", name, got, want)
		}
	}
	for name, want := range map[string]config.Action{"1": pause, "2": resume} {
		if got := cfg.Global.Definition[key(name)]; !reflect.DeepEqual(got, config.NewInlineActionBinding(want)) {
			t.Errorf("def %q = %#v, want inline %#v", name, got, want)
		}
	}
}

func TestParsePauseAndResumeRejectArguments(t *testing.T) {
	for _, name := range []string{"pause", "resume"} {
		t.Run(name, func(t *testing.T) {
			_, err := Parse([]byte("[global.remaps]\na = { " + name + " = ['unexpected'] }\n"))
			if err == nil || !strings.Contains(err.Error(), name+" action does not accept arguments") {
				t.Fatalf("Parse() error = %v, want %s argument error", err, name)
			}
		})
	}
}

func TestParseUppercaseLetters(t *testing.T) {
	loaded, err := Parse([]byte(`
[src]
def = "a b c"

[global.actions]
hold = { keys = "ctrl A" }
tap = { send-keys = ["A", "b", "C"] }
tap-string = "A B"

[caps]
def = "A {B} c"

[caps.remaps]
a = "A"
A = "a"
x = "X"
C-A = "Y"
LS-A = "1"
RS-A = "2"
S-B = "@hold"
`))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	layer := loaded.Layers["caps"]
	assertDestination(t, layer.Definition, "a", "A")
	assertDestination(t, layer.Definition, "b", "B")
	assertDestination(t, layer.Definition, "c", "c")
	for from, to := range map[string]string{
		"a": "A", "A": "a", "x": "X", "C-A": "Y", "LS-A": "1", "RS-A": "2",
	} {
		assertRemapDestination(t, layer.Remaps, from, to)
	}
	if got := layer.Remaps[chord("S-B")]; got.Kind != config.ActionReference || got.ActionName != "hold" {
		t.Errorf("remap S-B = %#v, want @hold", got)
	}
	actions := loaded.Global.Actions
	if got, want := actions["hold"], config.NewKeysAction(chord("ctrl"), chord("A")); !reflect.DeepEqual(got, want) {
		t.Errorf("hold = %#v, want %#v", got, want)
	}
	if got, want := actions["tap"], config.NewSendKeysAction(chord("A"), chord("b"), chord("C")); !reflect.DeepEqual(got, want) {
		t.Errorf("tap = %#v, want %#v", got, want)
	}
	if got, want := actions["tap-string"], config.NewKeysAction(chord("A"), chord("B")); !reflect.DeepEqual(got, want) {
		t.Errorf("tap-string = %#v, want %#v", got, want)
	}
}

func TestParseUppercaseLetterErrors(t *testing.T) {
	tests := []struct {
		name string
		data string
		want string
	}{
		{"source", "[src]\ndef = \"A\"", `unsupported source layer key "A"`},
		{"definition modifier", "[src]\ndef = \"a\"\n[l]\ndef = \"S-a\"", `unsupported layer key "S-a"`},
		{"keys modifier", "[global.actions]\nbad = { keys = \"C-A\" }", `unsupported key "C-A"`},
		{"uppercase and shift", "[global.remaps]\nA = \"b\"\nS-a = \"c\"", "duplicate remap source key"},
		{"shift prefix", "[global.remaps]\nS-A = \"b\"\nS-a = \"c\"", "duplicate remap source key"},
		{"ctrl shift", "[global.remaps]\nC-A = \"b\"\nC-S-a = \"c\"", "duplicate remap source key"},
		{"duplicate shift", "[global.remaps]\nS-S-A = \"b\"", "duplicate modifier"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := Parse([]byte(test.data))
			if !hasErrorMessage(err, test.want) {
				t.Errorf("Parse() error = %v, want message containing %q", err, test.want)
			}
		})
	}
}

func TestParseTapDance(t *testing.T) {
	t.Parallel()

	cfg, err := Parse([]byte(`
[meta]
default = "base"

[global.actions]
act = { send-keys = "g" }

[global.taps]
"t t" = "1"

[global.tap-dance]
a = ["x", "y", "z"]
"1 2" = { to = ["@act", [{ send-keys = "h" }, "10ms"]], timeout = "350ms" }

[base.actions]
local-act = { layer-switch = "base" }

[base.tap-dance]
"C-a" = ["_", "C-b", { send-keys = "c d" }]
`))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}

	wantGlobal := config.TapDances{
		config.NewTapDanceBinding(
			[]keys.Chord{keys.NewChord(key("1")), keys.NewChord(key("2"))},
			[]config.Binding{
				config.NewActionBinding("act"),
				config.NewInlineActionBinding(config.NewMultiAction(
					config.NewSendKeysAction(chord("h")),
					config.NewDelayAction(10*time.Millisecond),
				)),
			},
			350*time.Millisecond,
		),
		config.NewTapDanceBinding(
			[]keys.Chord{keys.NewChord(key("a")), keys.NewChord(key("a")), keys.NewChord(key("a"))},
			[]config.Binding{config.NewKeyBinding(key("x")), config.NewKeyBinding(key("y")), config.NewKeyBinding(key("z"))},
			config.DefaultTapTimeout,
		),
	}
	if !reflect.DeepEqual(cfg.Global.TapDances, wantGlobal) {
		t.Errorf("Global.TapDances = %#v, want %#v", cfg.Global.TapDances, wantGlobal)
	}

	wantBase := config.TapDances{
		config.NewTapDanceBinding(
			[]keys.Chord{
				keys.NewChord(key("a"), keys.ModCtrl),
				keys.NewChord(key("a"), keys.ModCtrl),
				keys.NewChord(key("a"), keys.ModCtrl),
			},
			[]config.Binding{
				config.NewInlineActionBinding(config.NewPassthroughAction()),
				config.NewChordBinding(keys.NewChord(key("b"), keys.ModCtrl)),
				config.NewInlineActionBinding(config.NewSendKeysAction(chord("c"), chord("d"))),
			},
			config.DefaultTapTimeout,
		),
	}
	if !reflect.DeepEqual(cfg.Layers["base"].TapDances, wantBase) {
		t.Errorf("Layers[base].TapDances = %#v, want %#v", cfg.Layers["base"].TapDances, wantBase)
	}
}

func TestParseTaps(t *testing.T) {
	cfg, err := Parse([]byte(`
[global.taps]
"a b" = { to = "c", mute = false, timeout = "250ms" }
"c d" = { send-keys = "e" }
"e f" = ["g", "h"]
"g h" = "i"
`))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}

	want := config.Taps{
		config.NewTapBinding(
			[]keys.Chord{chord("a"), chord("b")},
			config.NewKeyBinding(key("c")),
			false,
			250*time.Millisecond,
		),
		config.NewTapBinding(
			[]keys.Chord{chord("c"), chord("d")},
			config.NewInlineActionBinding(config.NewSendKeysAction(chord("e"))),
			true,
			config.DefaultTapTimeout,
		),
		config.NewTapBinding(
			[]keys.Chord{chord("e"), chord("f")},
			config.NewInlineActionBinding(config.NewMultiAction(
				config.NewKeysAction(chord("g")),
				config.NewKeysAction(chord("h")),
			)),
			true,
			config.DefaultTapTimeout,
		),
		config.NewTapBinding(
			[]keys.Chord{chord("g"), chord("h")},
			config.NewKeyBinding(key("i")),
			true,
			config.DefaultTapTimeout,
		),
	}
	if !reflect.DeepEqual(cfg.Global.Taps, want) {
		t.Errorf("Global.Taps = %#v, want %#v", cfg.Global.Taps, want)
	}
}

func TestParseTapValidationErrors(t *testing.T) {
	tests := []struct {
		name string
		data string
		want string
	}{
		{
			name: "taps is not a table",
			data: `[global]
taps = []`,
			want: "[global].taps must be a TOML table",
		},
		{
			name: "sequence is too short",
			data: `[global.taps]
a = "b"`,
			want: "must contain at least 2 keys",
		},
		{
			name: "invalid sequence key",
			data: `[global.taps]
"a b" = "c"
"not-a-key d" = "e"`,
			want: `unsupported tap sequence key "not-a-key"`,
		},
		{
			name: "invalid entry type",
			data: `[global.taps]
"a b" = 1`,
			want: "invalid tap entry",
		},
		{
			name: "missing to option",
			data: `[global.taps]
"a b" = { mute = false }`,
			want: `requires a "to" field`,
		},
		{
			name: "unsupported option",
			data: `[global.taps]
"a b" = { to = "c", extra = true }`,
			want: "unsupported tap option",
		},
		{
			name: "invalid mute option",
			data: `[global.taps]
"a b" = { to = "c", mute = "false" }`,
			want: "tap mute must be a boolean",
		},
		{
			name: "invalid timeout type",
			data: `[global.taps]
"a b" = { to = "c", timeout = 100 }`,
			want: "tap timeout must be a string",
		},
		{
			name: "invalid timeout value",
			data: `[global.taps]
"a b" = { to = "c", timeout = "0ms" }`,
			want: "tap timeout must be greater than 0",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := Parse([]byte(test.data))
			if !hasErrorMessage(err, test.want) {
				t.Errorf("Parse() error = %v, want message containing %q", err, test.want)
			}
		})
	}
}

func TestParseShiftedDefinitions(t *testing.T) {
	t.Parallel()

	loaded, err := Parse([]byte(`
[meta]
default = "base"

[src]
def = "1 2 3"

[global]
def-ctrl = "x y z"

[base]
def = "a b c"
"def:ctrl" = "_ p q"
def-0 = ["{'}", "noop", { send-keys = "z" }]
def-ctrl-shift = "m n o"
def-ctrl-0 = "r _ t"

[onlyshifted]
def-shift = "d e f"
`))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}

	ctrlCond := keys.Chord{Modifiers: keys.ModCtrl}
	zeroCond := keys.NewChord(key("0"))
	ctrlShiftCond := keys.Chord{Modifiers: keys.ModCtrl | keys.ModShift}
	ctrlZeroCond := keys.NewChord(key("0"), keys.ModCtrl)
	shiftCond := keys.Chord{Modifiers: keys.ModShift}

	globalCtrl := loaded.Global.ShiftedDefinitions[ctrlCond]
	assertDestination(t, globalCtrl, "1", "x")
	assertDestination(t, globalCtrl, "2", "y")
	assertDestination(t, globalCtrl, "3", "z")

	baseCtrl := loaded.Layers["base"].ShiftedDefinitions[ctrlCond]
	if _, ok := baseCtrl[key("1")]; ok {
		t.Errorf("base.def:ctrl[1] unexpectedly present for '_' placeholder: %#v", baseCtrl[key("1")])
	}
	assertDestination(t, baseCtrl, "2", "p")
	assertDestination(t, baseCtrl, "3", "q")

	baseZero := loaded.Layers["base"].ShiftedDefinitions[zeroCond]
	assertDestination(t, baseZero, "1", "'")
	if got := baseZero[key("2")]; !reflect.DeepEqual(got, config.NewInlineActionBinding(config.NewNoopAction())) {
		t.Errorf("base.def-0[2] = %#v, want noop", got)
	}
	if got := baseZero[key("3")]; !reflect.DeepEqual(got, config.NewInlineActionBinding(config.NewSendKeysAction(chord("z")))) {
		t.Errorf("base.def-0[3] = %#v, want send-keys z", got)
	}

	baseCtrlShift := loaded.Layers["base"].ShiftedDefinitions[ctrlShiftCond]
	assertDestination(t, baseCtrlShift, "1", "m")
	assertDestination(t, baseCtrlShift, "2", "n")
	assertDestination(t, baseCtrlShift, "3", "o")

	baseCtrlZero := loaded.Layers["base"].ShiftedDefinitions[ctrlZeroCond]
	assertDestination(t, baseCtrlZero, "1", "r")
	if _, ok := baseCtrlZero[key("2")]; ok {
		t.Errorf("base.def-ctrl-0[2] unexpectedly present for '_' placeholder")
	}
	assertDestination(t, baseCtrlZero, "3", "t")

	onlyShift := loaded.Layers["onlyshifted"].ShiftedDefinitions[shiftCond]
	assertDestination(t, onlyShift, "1", "d")
	assertDestination(t, onlyShift, "2", "e")
	assertDestination(t, onlyShift, "3", "f")
}

func TestParseShiftedDefinitionsWriteResolvedFile(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	basePath := dir + "/base.toml"
	mainPath := dir + "/main.toml"
	if err := os.WriteFile(basePath, []byte("[src]\ndef = '1 2'\n[base]\ndef-ctrl = 'a b'\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mainPath, []byte("include = 'base.toml'\n[base]\n\"def:0\" = 'c d'\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	var out strings.Builder
	if err := WriteResolvedFile(&out, mainPath); err != nil {
		t.Fatalf("WriteResolvedFile() error = %v", err)
	}
	resolved := out.String()
	if !strings.Contains(resolved, "def-ctrl") || !strings.Contains(resolved, "def:0") {
		t.Fatalf("WriteResolvedFile() output missing shifting defs:\n%s", resolved)
	}
	loaded, err := Parse([]byte(resolved))
	if err != nil {
		t.Fatalf("Parse(resolved) error = %v", err)
	}
	assertDestination(t, loaded.Layers["base"].ShiftedDefinitions[keys.Chord{Modifiers: keys.ModCtrl}], "1", "a")
	assertDestination(t, loaded.Layers["base"].ShiftedDefinitions[keys.NewChord(key("0"))], "2", "d")
}
