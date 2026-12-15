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

func TestParseRemapsArrayMergesEntries(t *testing.T) {
	loaded, err := Parse([]byte(`
[global]
remaps = [
  { caps = "ctrl", a = "b" },
  { a = "c", b = "d" },
]
`))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	assertRemapDestination(t, loaded.Global.Remaps, "a", "c")
	assertRemapDestination(t, loaded.Global.Remaps, "b", "d")
	assertRemapDestination(t, loaded.Global.Remaps, "caps", "ctrl")
}

func TestParseResolvesConfigurationStructure(t *testing.T) {
	loaded, err := Parse([]byte(`
[global]
remaps = [{ caps = "ctrl" }]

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
remaps = [
  { a = "c" },
	{ x = "z" },
  { z = "x" },
]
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

func TestParseNonDefaultLayerRemapsAreValidated(t *testing.T) {
	_, err := Parse([]byte(`
[meta]
default = "base"

[src]
def = ["a"]

[base]
def = ["a"]

[other]
def = ["a"]

[other.remaps]
invalid = "ctrl"
`))
	if err == nil || !hasErrorMessage(err, `unsupported remap source key "invalid"`) {
		t.Fatalf("Parse() error = %v, want unsupported layer remap key error", err)
	}
}

func TestParseRejectsScalarRemaps(t *testing.T) {
	_, err := Parse([]byte(`
[global]
remaps = "invalid"
`))
	if err == nil || !hasErrorMessage(err, "[global].remaps must be a TOML table or table array") {
		t.Fatalf("Parse() error = %v, want invalid remaps type error", err)
	}
}

func TestParseGlobalNoopActionReference(t *testing.T) {
	loaded, err := Parse([]byte(`
[global]
remaps = [{ caps = "@disable" }]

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
remaps = [{ x = "@copy", y = "@paste" }]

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

func TestParseRejectsInvalidSendKeysAction(t *testing.T) {
	tests := []struct {
		name string
		data string
		want string
	}{
		{
			name: "invalid argument type",
			data: "[global.actions]\ncopy = { send-keys = 1 }\n[global.remaps]\nx = '@copy'\n",
			want: "send-keys argument at position 0 must be a string",
		},
		{
			name: "empty argument",
			data: "[global.actions]\ncopy = { send-keys = '' }\n[global.remaps]\nx = '@copy'\n",
			want: "send-keys must contain at least one key",
		},
		{
			name: "unknown key",
			data: "[global.actions]\ncopy = { send-keys = ['unknown'] }\n[global.remaps]\nx = '@copy'\n",
			want: `unsupported send-keys key "unknown"`,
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

func TestParseRejectsUnknownAction(t *testing.T) {
	_, err := Parse([]byte(`
[global]
remaps = [{ caps = "@missing" }]
`))
	if err == nil || !hasErrorMessage(err, `undefined action "missing"`) {
		t.Fatalf("Parse() error = %v, want undefined action error", err)
	}
}

func TestParseFormatsDiagnosticWithSourceLine(t *testing.T) {
	_, err := Parse([]byte("[global]\nhotkey = 'abc'\n"))
	issues, ok := validationIssues(err)
	if !ok || len(issues) != 1 {
		t.Fatalf("Parse() error = %v, want one structured error", err)
	}
	if got := issues[0]; got.Location().Text != "hotkey = 'abc'" || got.Location().Line != 2 || got.Location().Column != 1 {
		t.Fatalf("error = %#v, want source and position", got)
	}
}

func TestParseCollectsUnsupportedGlobalFields(t *testing.T) {
	_, err := Parse([]byte("[global]\nhotkeys = []\naliases = []\n"))
	if err == nil {
		t.Fatal("Parse() error = nil, want unsupported field errors")
	}
	for _, want := range []string{
		`unsupported [global] field "hotkeys"`,
		`unsupported [global] field "aliases"`,
	} {
		if !hasErrorMessage(err, want) {
			t.Errorf("Parse() error = %v, want %q", err, want)
		}
	}
}

func TestParseReportsTomlSyntaxErrorPosition(t *testing.T) {
	_, err := Parse([]byte("[global]\nremaps = [{ caps = \"ctrl\" }\n"))
	syntax, ok := errors.AsType[*SyntaxError](err)
	if !ok || errors.Unwrap(syntax) == nil {
		t.Fatalf("Parse() = %v, want syntax error with decoder cause", err)
	}
	if at := syntax.Location(); at.Line != 2 || at.Column < 1 || syntax.Error() == "" {
		t.Errorf("syntax error at %#v = %q, want line 2 and a message", at, syntax.Error())
	}
}

func TestParseRejectsUnknownKey(t *testing.T) {
	_, err := Parse([]byte("[global]\nremaps = [{ not-a-key = 'ctrl' }]\n"))
	if err == nil || !hasErrorMessage(err, `unsupported remap source key "not-a-key"`) {
		t.Fatalf("Parse() error = %v, want unsupported key error", err)
	}
}

func TestParseRejectsInvalidRemapValue(t *testing.T) {
	_, err := Parse([]byte("[global]\nremaps = [{ caps = 1 }]\n"))
	if err == nil || !hasErrorMessage(err, "invalid remap destination") {
		t.Fatalf("Parse() error = %v, want remap destination error", err)
	}
}

func TestParseCollectsAllRemapErrorsWithPositions(t *testing.T) {
	_, err := Parse([]byte("[global]\nremaps = [{ caps = 1, bad = 'invalid' }, { nope = 'ctrl' }]\n"))
	issues, ok := validationIssues(err)
	if !ok {
		t.Fatalf("Parse() error type = %T, want *DiagnosticReport", err)
	}
	if len(issues) != 3 {
		t.Fatalf("field error count = %d, want 3: %v", len(issues), issues)
	}
	for index, want := range []struct {
		column int
		text   string
	}{
		{column: 20, text: "invalid remap destination"},
		{column: 23, text: `unsupported remap source key "bad"`},
		{column: 44, text: `unsupported remap source key "nope"`},
	} {
		got := issues[index]
		if got.Location().Line != 2 || got.Location().Column != want.column {
			t.Errorf("diagnostic[%d] position = %d:%d, want 2:%d", index, got.Location().Line, got.Location().Column, want.column)
		}
		if !strings.Contains(got.Error(), want.text) {
			t.Errorf("diagnostic[%d] message = %q, want %q", index, got.Error(), want.text)
		}
	}
	if issues[0].Location().Column != 20 || issues[2].Location().Column != 44 {
		t.Errorf("errors = %#v, want all positions", issues)
	}
}

func TestParseCollectsIndependentLayerErrors(t *testing.T) {
	_, err := Parse([]byte(`
[meta]
default = "default"

[src]
def = ["invalid"]

[default]
def = ["also-invalid"]

[other]
extra = true
`))
	issues, ok := validationIssues(err)
	if !ok {
		t.Fatalf("Parse() error type = %T, want *DiagnosticReport", err)
	}
	if len(issues) != 3 {
		t.Fatalf("field error count = %d, want 3: %v", len(issues), issues)
	}
	for _, want := range []string{
		`unsupported source layer key "invalid"`,
		`unsupported layer key "also-invalid"`,
		`unsupported [other] field "extra"`,
	} {
		found := false
		for _, diagnostic := range issues {
			if strings.Contains(diagnostic.Error(), want) {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("errors = %#v, want %q", issues, want)
		}
	}
}

func TestParseStaticDefaultLayer(t *testing.T) {
	loaded, err := Parse([]byte(`
[global]
remaps = [{ a = "c" }]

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

func TestParseStaticDefaultLayerReportsInvalidSourceOnce(t *testing.T) {
	_, err := Parse([]byte(`
[src]
def = ["invalid"]

[qwerty]
`))
	issues, ok := validationIssues(err)
	if !ok {
		t.Fatalf("Parse() error type = %T, want *DiagnosticReport", err)
	}
	if len(issues) != 1 {
		t.Fatalf("len(errors) = %d, want 1: %#v", len(issues), issues)
	}
	got := issues[0]
	if got.Error() != `unsupported source layer key "invalid"` {
		t.Errorf("error message = %q, want source-layer error", got.Error())
	}
	if got.Location().Line != 3 || got.Location().Column != 8 {
		t.Errorf("error position = %d:%d, want 3:8", got.Location().Line, got.Location().Column)
	}
}

func TestParseBraceEscapedKeyDefinitions(t *testing.T) {
	loaded, err := Parse([]byte(`
[global]
remaps = [{ "{,}" = "{.}" }]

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

func TestParseRejectsMalformedBraceEscapes(t *testing.T) {
	for _, definition := range []string{"{,", "}", "{}", "{a{}}"} {
		t.Run(definition, func(t *testing.T) {
			_, err := Parse([]byte("[src]\ndef = ['a']\n[layer]\ndef = '" + definition + "'\n"))
			if err == nil {
				t.Fatalf("Parse() error = %v, want brace error", err)
			}
		})
	}
}

func TestParseRejectsInvalidStaticLayer(t *testing.T) {
	tests := []struct {
		name string
		data string
		want string
	}{
		{
			name: "multiple layers without meta",
			data: "[base]\n[other]\n",
			want: "[meta].default is required when multiple layers are defined",
		},
		{
			name: "multiple layers without default",
			data: "[meta]\n[base]\n[other]\n",
			want: "[meta].default is required when multiple layers are defined",
		},
		{
			name: "undefined default layer",
			data: "[meta]\ndefault = 'missing'\n[src]\ndef = ['a']\n",
			want: `undefined layer "missing"`,
		},
		{
			name: "ampersand does not select a different default layer",
			data: "[meta]\ndefault = '&base'\n[src]\ndef = ['a']\n[base]\n",
			want: `undefined layer "&base"`,
		},
		{
			name: "non-string default layer name",
			data: "[meta]\ndefault = 1\n[base]\n",
			want: "[meta].default must be a non-empty string layer name",
		},
		{
			name: "empty default layer name",
			data: "[meta]\ndefault = ''\n[src]\ndef = ['a']\n[base]\n",
			want: "[meta].default must be a non-empty string layer name",
		},
		{
			name: "mismatched definitions",
			data: "[src]\ndef = ['a']\n[layer]\ndef = ['a', 'b']\n",
			want: "different lengths",
		},
		{
			name: "invalid destination key",
			data: "[src]\ndef = ['a']\n[layer]\ndef = ['invalid']\n",
			want: `unsupported layer key "invalid"`,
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
	if got := bindings[key(from)]; got.Kind != config.RemapKey || got.Destination != keys.NewChord(key(to)) {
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
	want := make([]keys.Key, len(names))
	for i, name := range names {
		want[i] = key(name)
	}
	if binding.Kind != config.SendKeysAction || !slices.Equal(binding.Keys, want) {
		t.Errorf("binding = %#v, want send-keys %v", binding, names)
	}
}

func TestParseValidatesNonDefaultDefinitions(t *testing.T) {
	_, err := Parse([]byte(`
[meta]
default = "base"
[src]
def = ["a", "b"]
[base]
[other]
def = ["invalid"]
`))
	for _, want := range []string{"different lengths", "unsupported layer key"} {
		if !hasErrorMessage(err, want) {
			t.Errorf("Parse() = %v, want %q", err, want)
		}
	}
}

func TestParseRejectsReservedDefaultAndDuplicateKeys(t *testing.T) {
	_, err := Parse([]byte(`
[meta]
default = "global"
[src]
def = ["a", "A"]
[global.remaps]
a = "b"
A = "c"
`))
	for _, want := range []string{"undefined layer", "duplicate source layer key", "duplicate remap source key"} {
		if !hasErrorMessage(err, want) {
			t.Errorf("Parse() = %v, want %q", err, want)
		}
	}
}

func TestParseDiagnosticPathsDistinguishQuotedKeys(t *testing.T) {
	_, err := Parse([]byte(`
[global.actions]
"a.b" = { noop = [1] }
a.b = { noop = [] }
`))
	issues, ok := validationIssues(err)
	if !ok {
		t.Fatalf("Parse() = %v, want diagnostics", err)
	}
	for _, item := range issues {
		if strings.Contains(item.Error(), "does not accept arguments") {
			if item.Location().Line != 3 {
				t.Fatalf("diagnostic = %#v, want line 3", item)
			}
			return
		}
	}
	t.Fatal("missing diagnostic for quoted action name")
}

func TestParseRemapArrayTableOverwritesActions(t *testing.T) {
	loaded, err := Parse([]byte(`
[global.actions]
stop = { noop = [] }
[[global.remaps]]
a = "@stop"
[[global.remaps]]
A = "c"
`))
	if err != nil {
		t.Fatal(err)
	}
	assertRemapDestination(t, loaded.Global.Remaps, "a", "c")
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

func TestParseRejectsInvalidActionDefinitions(t *testing.T) {
	tests := []struct {
		name string
		body string
		want string
	}{
		{
			name: "action is not a table, array, or string",
			body: `bad = 1`,
			want: `action "bad" must be a TOML table, array, or string`,
		},
		{
			name: "unsupported key string",
			body: `bad = "invalid"`,
			want: `unsupported key "invalid"`,
		},
		{
			name: "signed single-char key string not treated as delay",
			body: `bad = "-s"`,
			want: `unsupported key "-s"`,
		},
		{
			name: "empty string action",
			body: `bad = ""`,
			want: `keys must contain at least one key`,
		},
		{
			name: "multiple actions",
			body: `bad = { noop = [], send-keys = "a" }`,
			want: `action "bad" must contain exactly one action`,
		},
		{
			name: "noop arguments",
			body: `bad = { noop = [1] }`,
			want: "noop action does not accept arguments",
		},
		{
			name: "passthrough arguments",
			body: `bad = { passthrough = [1] }`,
			want: "passthrough action does not accept arguments",
		},
		{
			name: "passthrough alias arguments",
			body: `bad = { _ = [1] }`,
			want: "passthrough action does not accept arguments",
		},
		{
			name: "unsupported action",
			body: `bad = { unsupported = [] }`,
			want: `unsupported action in "bad"`,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := Parse([]byte("[global.actions]\n" + test.body + "\n[global.remaps]\nx = '@bad'\n"))
			if err == nil || !hasErrorMessage(err, test.want) {
				t.Fatalf("Parse() error = %v, want %q", err, test.want)
			}
		})
	}
}

func TestParseRejectsNonStringSendKeysArgument(t *testing.T) {
	_, err := Parse([]byte(`[global.actions]
	copy = { send-keys = ["ctrl", 1] }
	[global.remaps]
	x = "@copy"
	`))
	if err == nil || !hasErrorMessage(err, "send-keys argument at position 1 must be a string") {
		t.Fatalf("Parse() error = %v, want non-string send-keys argument error", err)
	}
}

func TestParseRejectsInvalidDefinitionValues(t *testing.T) {
	tests := []struct {
		name string
		data string
		want string
	}{
		{
			name: "empty source definition",
			data: "[src]\ndef = []\n[base]\ndef = ['a']\n",
			want: "src.def must contain at least one key",
		},
		{
			name: "non-string source definition",
			data: "[src]\ndef = 1\n[base]\ndef = ['a']\n",
			want: "src.def must be a string or string array",
		},
		{
			name: "non-string array item",
			data: "[src]\ndef = ['a', 1]\n[base]\ndef = ['a', 'b']\n",
			want: "src.def[1] must be a string",
		},
		{
			name: "missing source definition",
			data: "[src]\n[base]\n",
			want: "[src].def is required",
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

func TestParseRejectsInvalidTablesAndRemapEntries(t *testing.T) {
	tests := []struct {
		name string
		data string
		want string
	}{
		{
			name: "global is not a table",
			data: "global = []\n",
			want: "[global] must be a TOML table",
		},
		{
			name: "meta is not a table",
			data: "meta = []\n[src]\ndef = ['a']\n",
			want: "[meta] must be a TOML table",
		},
		{
			name: "invalid remap entry",
			data: "[global]\nremaps = [1]\n",
			want: "global.remaps[0] must be a TOML table",
		},
		{
			name: "boolean destination",
			data: "[global.remaps]\na = true\n",
			want: "invalid remap destination: expected string, table, or array, got boolean",
		},
		{
			name: "array destination",
			data: "[global.remaps]\na = []\n",
			want: `action "a" must contain at least one action`,
		},
		{
			name: "table destination",
			data: "[global.remaps]\na = {}\n",
			want: `action "a" must contain exactly one action`,
		},
		{
			name: "source is not a table",
			data: "src = []\n",
			want: "[src] must be a TOML table",
		},
		{
			name: "malformed remap source",
			data: "[global.remaps]\n\"{a\" = 'b'\n",
			want: "must be enclosed by one pair of braces",
		},
		{
			name: "malformed remap destination",
			data: "[global.remaps]\na = '{b'\n",
			want: "must be enclosed by one pair of braces",
		},
		{
			name: "date-time destination",
			data: "[global.remaps]\na = 2026-01-02T03:04:05Z\n",
			want: "invalid remap destination: expected string, table, or array, got date-time",
		},
		{
			name: "date destination",
			data: "[global.remaps]\na = 2026-01-02\n",
			want: "invalid remap destination: expected string, table, or array, got date",
		},
		{
			name: "time destination",
			data: "[global.remaps]\na = 03:04:05\n",
			want: "invalid remap destination: expected string, table, or array, got time",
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

func TestParseRejectsInvalidLayerSwitchAction(t *testing.T) {
	base := "[src]\ndef = ['a']\n[base]\n"
	tests := []struct {
		name string
		data string
		want string
	}{
		{
			name: "non-string non-array boolean",
			data: base + "[global.actions]\nsw = { layer-switch = true }\n",
			want: "layer-switch argument must be a string",
		},
		{
			name: "non-string non-array number",
			data: base + "[global.actions]\nsw = { layer-switch = 1 }\n",
			want: "layer-switch argument must be a string",
		},
		{
			name: "non-string non-array table",
			data: base + "[global.actions]\nsw = { layer-switch = {} }\n",
			want: "layer-switch argument must be a string",
		},
		{
			name: "empty array",
			data: base + "[global.actions]\nsw = { layer-switch = [] }\n",
			want: "layer-switch must contain exactly one layer",
		},
		{
			name: "multiple layers in array",
			data: base + "[global.actions]\nsw = { layer-switch = ['base', 'alt'] }\n",
			want: "layer-switch must contain exactly one layer",
		},
		{
			name: "non-string array element",
			data: base + "[global.actions]\nsw = { layer-switch = [1] }\n",
			want: "layer-switch argument must be a string",
		},
		{
			name: "empty string",
			data: base + "[global.actions]\nsw = { layer-switch = '' }\n",
			want: "layer-switch must specify a layer name",
		},
		{
			name: "ampersand only string",
			data: base + "[global.actions]\nsw = { layer-switch = '&' }\n",
			want: `layer-switch references undefined layer "&"`,
		},
		{
			name: "empty string in array",
			data: base + "[global.actions]\nsw = { layer-switch = [''] }\n",
			want: "layer-switch must specify a layer name",
		},
		{
			name: "ampersand does not select a different layer",
			data: base + "[global.actions]\nsw = { layer-switch = ['&base'] }\n",
			want: `layer-switch references undefined layer "&base"`,
		},
		{
			name: "undefined layer",
			data: base + "[global.actions]\nsw = { layer-switch = 'missing' }\n",
			want: `layer-switch references undefined layer "missing"`,
		},
		{
			name: "at-sign prefix is rejected as undefined",
			data: base + "[global.actions]\nsw = { layer-switch = '@base' }\n",
			want: `layer-switch references undefined layer "@base"`,
		},
		{
			name: "reserved src",
			data: base + "[global.actions]\nsw = { layer-switch = 'src' }\n",
			want: `layer-switch references undefined layer "src"`,
		},
		{
			name: "reserved global",
			data: base + "[global.actions]\nsw = { layer-switch = 'global' }\n",
			want: `layer-switch references undefined layer "global"`,
		},
		{
			name: "reserved meta",
			data: base + "[global.actions]\nsw = { layer-switch = 'meta' }\n",
			want: `layer-switch references undefined layer "meta"`,
		},
		{
			name: "non-table top-level section",
			data: base + "notlayer = 123\n[global.actions]\nsw = { layer-switch = 'notlayer' }\n",
			want: `layer-switch references undefined layer "notlayer"`,
		},
		{
			name: "global-only config",
			data: "[global.actions]\nsw = { layer-switch = 'base' }\n[global.remaps]\na = '@sw'\n",
			want: `layer-switch references undefined layer "base"`,
		},
		{
			name: "layer action referencing undefined layer",
			data: base + "[base.actions]\nsw = { layer-switch = ['missing'] }\n",
			want: `layer-switch references undefined layer "missing"`,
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

func TestParseRejectsDefinitionWithoutSource(t *testing.T) {
	tests := []struct {
		name string
		data string
	}{
		{
			name: "explicit definition",
			data: "[base]\ndef = ['a']\n",
		},
		{
			name: "global definition",
			data: "[global]\ndef = ['a']\n",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := Parse([]byte(test.data))
			if err == nil || !hasErrorMessage(err, "layer definition requires [src]") {
				t.Fatalf("Parse() error = %v, want missing [src] error", err)
			}
		})
	}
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

	sendA := config.NewSendKeysAction(key("a"))
	sendB := config.NewSendKeysAction(key("b"))
	sendC := config.NewSendKeysAction(key("c"))
	sendY := config.NewSendKeysAction(key("y"))
	sendCtrlC := config.NewSendKeysAction(key("ctrl"), key("c"))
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

func TestParseRejectsInvalidMultiAction(t *testing.T) {
	base := "[src]\ndef = ['a']\n[base]\n"
	tests := []struct {
		name   string
		data   string
		want   []string
		forbid []string
	}{
		{
			name: "empty array",
			data: "[global.actions]\ncombo = []\n",
			want: []string{`action "combo" must contain at least one action`},
		},
		{
			name: "invalid element types",
			data: "[global.actions]\ncombo = [1, true, []]\n",
			want: []string{
				`action "combo" element at position 0 must be a TOML table or string`,
				`action "combo" element at position 1 must be a TOML table or string`,
				`action "combo" element at position 2 must be a TOML table or string`,
			},
		},
		{
			name: "invalid key string and empty ref",
			data: "[global.actions]\ncombo = ['copy', '@']\n",
			want: []string{
				`unsupported key "copy"`,
				`undefined action ""`,
			},
		},
		{
			name: "undefined reference and sibling error both reported",
			data: "[global.actions]\ncombo = [{ send-keys = [] }, '@missing']\n",
			want: []string{
				"send-keys must contain at least one key",
				`undefined action "missing"`,
			},
		},
		{
			name: "duplicate passthrough after expansion",
			data: "[global.actions]\npass = ['_']\ncombo = ['@pass', { passthrough = [] }]\n",
			want: []string{"multi-action can contain only one passthrough step"},
		},
		{
			name: "self cycle",
			data: "[global.actions]\na = ['@a']\n",
			want: []string{`circular action reference "a"`},
		},
		{
			name: "indirect cycle into mutual cycle",
			data: "[global.actions]\na = ['@b']\nb = ['@c']\nc = ['@b']\n",
			want: []string{`circular action reference "b"`},
		},
		{
			name: "layer local self cycle shadows global",
			data: base + "[global.actions]\nemit = { send-keys = 'a' }\n[base.actions]\nemit = ['@emit']\n",
			want: []string{`circular action reference "emit"`},
		},
		{
			name:   "invalid local action referenced by another local action does not fall back to global or report undefined",
			data:   base + "[global.actions]\nshared = { send-keys = 'a' }\n[base.actions]\nshared = { send-keys = [] }\ncombo = ['@shared']\n",
			want:   []string{"send-keys must contain at least one key"},
			forbid: []string{`undefined action "shared"`},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := Parse([]byte(test.data))
			if err == nil {
				t.Fatalf("Parse() error = nil, want %v", test.want)
			}
			for _, want := range test.want {
				if !hasErrorMessage(err, want) {
					t.Errorf("Parse() error = %v, want %q", err, want)
				}
			}
			for _, forbid := range test.forbid {
				if hasErrorMessage(err, forbid) {
					t.Errorf("Parse() error = %v, must not contain %q", err, forbid)
				}
			}
		})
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

func TestParseRejectsUnsupportedStringAction(t *testing.T) {
	_, err := Parse([]byte(`
[global.actions]
unknown = "not-an-action"
`))
	if err == nil || !hasErrorMessage(err, `unsupported key "not-an-action"`) {
		t.Fatalf("Parse() error = %v, want unsupported key error", err)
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
		wantKeys := make([]keys.Key, len(want))
		for i, keyName := range want {
			wantKeys[i] = key(keyName)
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
		config.NewKeysAction(key("ctrl")),
		config.NewKeysAction(key("ctrl"), key("c")),
		config.NewKeysAction(key("a"), key("b")),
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

func TestParseRejectsInvalidKeysAction(t *testing.T) {
	tests := []struct {
		name string
		data string
		want string
	}{
		{
			name: "empty shorthand string",
			data: "[global.actions]\nabc = ''\n",
			want: "keys must contain at least one key",
		},
		{
			name: "whitespace shorthand string",
			data: "[global.actions]\nabc = '   '\n",
			want: "keys must contain at least one key",
		},
		{
			name: "empty table array",
			data: "[global.actions]\nabc = { keys = [] }\n",
			want: "keys must contain at least one key",
		},
		{
			name: "non-string table argument",
			data: "[global.actions]\nabc = { keys = 1 }\n",
			want: "keys argument at position 0 must be a string",
		},
		{
			name: "non-string array element",
			data: "[global.actions]\nabc = { keys = ['a', 1] }\n",
			want: "keys argument at position 1 must be a string",
		},
		{
			name: "unknown key in table",
			data: "[global.actions]\nabc = { keys = ['a', 'unknown'] }\n",
			want: `unsupported key "unknown"`,
		},
		{
			name: "unknown key in multi inline string",
			data: "[global.actions]\ncombo = ['a unknown']\n",
			want: `unsupported key "unknown"`,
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

func TestParseRejectsSourceReference(t *testing.T) {
	for _, definition := range []string{"#src", " #src "} {
		t.Run(definition, func(t *testing.T) {
			data := "[src]\ndef = ['a']\n[base]\ndef = '" + definition + "'\n"
			_, err := Parse([]byte(data))
			if err == nil || !hasErrorMessage(err, "base.def must contain at least one key") {
				t.Fatalf("Parse() error = %v, want empty definition error", err)
			}
		})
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

func TestParseRejectsInvalidLayerToggleAction(t *testing.T) {
	base := "[meta]\ndefault = 'base'\n[src]\ndef = ['a']\n[base]\n"
	tests := []struct {
		name string
		data string
		want string
	}{
		{
			name: "non-string non-array boolean",
			data: base + "[global.actions]\ntg = { layer-toggle = true }\n",
			want: "layer-toggle argument must be a string",
		},
		{
			name: "non-string non-array number",
			data: base + "[global.actions]\ntg = { layer-toggle = 1 }\n",
			want: "layer-toggle argument must be a string",
		},
		{
			name: "non-string non-array table",
			data: base + "[global.actions]\ntg = { layer-toggle = {} }\n",
			want: "layer-toggle argument must be a string",
		},
		{
			name: "empty array",
			data: base + "[global.actions]\ntg = { layer-toggle = [] }\n",
			want: "layer-toggle must contain exactly one layer",
		},
		{
			name: "multiple layers in array",
			data: base + "[global.actions]\ntg = { layer-toggle = ['base', 'alt'] }\n",
			want: "layer-toggle must contain exactly one layer",
		},
		{
			name: "non-string array element",
			data: base + "[global.actions]\ntg = { layer-toggle = [1] }\n",
			want: "layer-toggle argument must be a string",
		},
		{
			name: "empty string",
			data: base + "[global.actions]\ntg = { layer-toggle = '' }\n",
			want: "layer-toggle must specify a layer name",
		},
		{
			name: "empty string in array",
			data: base + "[global.actions]\ntg = { layer-toggle = [''] }\n",
			want: "layer-toggle must specify a layer name",
		},
		{
			name: "ampersand only string",
			data: base + "[global.actions]\ntg = { layer-toggle = '&' }\n",
			want: `layer-toggle references undefined layer "&"`,
		},
		{
			name: "ampersand prefix is rejected as undefined",
			data: base + "[global.actions]\ntg = { layer-toggle = '&base' }\n",
			want: `layer-toggle references undefined layer "&base"`,
		},
		{
			name: "undefined layer",
			data: base + "[global.actions]\ntg = { layer-toggle = 'missing' }\n",
			want: `layer-toggle references undefined layer "missing"`,
		},
		{
			name: "at-sign prefix is rejected as undefined",
			data: base + "[global.actions]\ntg = { layer-toggle = '@base' }\n",
			want: `layer-toggle references undefined layer "@base"`,
		},
		{
			name: "reserved src",
			data: base + "[global.actions]\ntg = { layer-toggle = 'src' }\n",
			want: `layer-toggle references undefined layer "src"`,
		},
		{
			name: "reserved global",
			data: base + "[global.actions]\ntg = { layer-toggle = 'global' }\n",
			want: `layer-toggle references undefined layer "global"`,
		},
		{
			name: "reserved meta",
			data: base + "[global.actions]\ntg = { layer-toggle = 'meta' }\n",
			want: `layer-toggle references undefined layer "meta"`,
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

	overridden, err := Parse([]byte(`
[[global.remaps]]
C-a = "b"
[[global.remaps]]
"ctrl+a" = "c"
`))
	if err != nil {
		t.Fatalf("Parse() array override error = %v", err)
	}
	assertRemapDestination(t, overridden.Global.Remaps, "C-a", "c")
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

	_, err = Parse([]byte(`
[src]
def = ["a"]
[base]
def = ["C-a"]
`))
	if err == nil || !hasErrorMessage(err, `unsupported layer key "C-a"`) {
		t.Fatalf("Parse() error = %v, want unsupported layer key error", err)
	}
}

func TestParseRejectsInvalidRemapModifierChords(t *testing.T) {
	_, err := Parse([]byte(`
[global.remaps]
C-ctrl-a = "b"
C-LC-a = "b"
C-ctrl = "b"
C-rctl = "b"
1 = "C-ctrl-b"
2 = "C-ctrl"
`))
	if err == nil {
		t.Fatal("Parse() error = nil, want modifier chord validation errors")
	}
	for _, want := range []string{
		`duplicate modifier in remap source key "C-ctrl-a"`,
		`duplicate modifier in remap source key "C-LC-a"`,
		`remap source key "C-ctrl" cannot modify itself`,
		`remap source key "C-rctl" cannot modify itself`,
		`duplicate modifier in remap destination key "C-ctrl-b"`,
		`remap destination key "C-ctrl" cannot modify itself`,
	} {
		if !hasErrorMessage(err, want) {
			t.Errorf("Parse() error = %v, want %q", err, want)
		}
	}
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

	zeroKey := keys.Key{ScanCode: keys.Digit0}
	if got := loaded.Global.Actions["zero-key"]; !reflect.DeepEqual(got, config.NewKeysAction(zeroKey)) {
		t.Errorf("action %q = %#v, want KeysAction(0)", "zero-key", got)
	}
	dotKey := keys.Key{ScanCode: keys.Period}
	if got := loaded.Global.Actions["dot-key"]; !reflect.DeepEqual(got, config.NewKeysAction(dotKey)) {
		t.Errorf("action %q = %#v, want KeysAction(.)", "dot-key", got)
	}

	a := keys.Key{ScanCode: keys.A}
	b := keys.Key{ScanCode: keys.B}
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

func TestParseRejectsInvalidDelayActions(t *testing.T) {
	tests := []struct {
		name string
		body string
		want string
	}{
		{
			name: "empty array",
			body: `bad = { delay = [] }`,
			want: "delay must contain exactly one duration",
		},
		{
			name: "multiple durations",
			body: `bad = { delay = ["10ms", "20ms"] }`,
			want: "delay must contain exactly one duration",
		},
		{
			name: "numeric argument",
			body: `bad = { delay = 100 }`,
			want: "delay argument must be a string",
		},
		{
			name: "numeric element argument",
			body: `bad = { delay = [100] }`,
			want: "delay argument must be a string",
		},
		{
			name: "missing unit",
			body: `bad = { delay = "100" }`,
			want: `invalid delay duration "100"`,
		},
		{
			name: "invalid unit",
			body: `bad = { delay = ["10msx"] }`,
			want: `invalid delay duration "10msx"`,
		},
		{
			name: "zero delay",
			body: `bad = { delay = "0ms" }`,
			want: "delay must be greater than 0",
		},
		{
			name: "negative delay",
			body: `bad = { delay = ["-10ms"] }`,
			want: "delay must be greater than 0",
		},
		{
			name: "shorthand zero",
			body: `bad = "0ms"`,
			want: "delay must be greater than 0",
		},
		{
			name: "shorthand negative leading-dot",
			body: `bad = "-.5s"`,
			want: "delay must be greater than 0",
		},
		{
			name: "multi shorthand negative",
			body: `bad = [{ send-keys = "a" }, "-5ms"]`,
			want: "delay must be greater than 0",
		},
		{
			name: "overflow duration",
			body: `bad = "99999999999999h"`,
			want: `invalid delay duration "99999999999999h"`,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := Parse([]byte("[global.actions]\n" + test.body + "\n"))
			if err == nil || !hasErrorMessage(err, test.want) {
				t.Fatalf("Parse() error = %v, want %q", err, test.want)
			}
		})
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

[[base.remaps]]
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

	assertInline(loaded.Global.Remaps, "a", config.NewSendKeysAction(key("a"), key("b")))
	assertInline(loaded.Global.Remaps, "b", config.NewKeysAction(key("ctrl"), key("c")))
	assertInline(loaded.Global.Remaps, "c", config.NewNoopAction())
	assertInline(loaded.Global.Remaps, "d", config.NewPassthroughAction())
	assertInline(loaded.Global.Remaps, "e", config.NewPassthroughAction())
	assertInline(loaded.Global.Remaps, "f", config.NewDelayAction(100*time.Millisecond))
	assertInline(loaded.Global.Remaps, "g", config.NewKeysAction(key("ctrl"), key("c")))
	assertInline(loaded.Global.Remaps, "h", config.NewMultiAction(
		config.NewKeysAction(key("ctrl"), key("c")),
		config.NewDelayAction(25*time.Millisecond),
		config.NewSendKeysAction(key("g")),
		config.NewLayerSwitchAction("nav"),
	))
	assertInline(loaded.Global.Remaps, "ctrl+1", config.NewLayerToggleAction("nav"))
	assertInline(loaded.Global.Remaps, ",", config.NewNoopAction())
	assertRemapDestination(t, loaded.Global.Remaps, "i", ",")
	assertRemapDestination(t, loaded.Global.Remaps, "j", "C-c")
	assertRemapDestination(t, loaded.Global.Remaps, "k", "x")

	assertInline(loaded.Layers["base"].Remaps, "x", config.NewPassthroughAction())
	assertInline(loaded.Layers["base"].Remaps, "y", config.NewMultiAction(
		config.NewSendKeysAction(key("l")),
		config.NewDelayAction(10*time.Millisecond),
		config.NewPassthroughAction(),
	))
}

func TestParseInlineActionsRejectsInvalidConfigs(t *testing.T) {
	repeatedSteps := strings.Repeat(`"@s", `, 2050)
	overCostBody := "[global.actions]\ns = { keys = \"" + strings.Repeat("a ", 64) + "\" }\n[global.remaps]\na = [" + repeatedSteps[:len(repeatedSteps)-2] + "]\n"

	tests := []struct {
		name string
		data string
		want string
	}{
		{
			name: "inline table error",
			data: "[global.remaps]\na = { unknown = [] }\n",
			want: `unsupported action in "a"`,
		},
		{
			name: "invalid delay shorthand",
			data: "[global.remaps]\na = \"0ms\"\n",
			want: "delay must be greater than 0",
		},
		{
			name: "invalid multi-key shorthand",
			data: "[global.remaps]\na = \"ctrl unknown\"\n",
			want: `unsupported key "unknown"`,
		},
		{
			name: "whitespace only destination",
			data: "[global.remaps]\na = \"   \"\n",
			want: `unsupported remap destination key "   "`,
		},
		{
			name: "global inline multi cannot reference layer action",
			data: "[meta]\ndefault = \"base\"\n[base.actions]\nlocal = \"noop\"\n[global.remaps]\na = [\"@local\"]\n",
			want: `undefined action "local"`,
		},
		{
			name: "inline multi duplicate passthrough",
			data: "[global.remaps]\na = [\"_\", { passthrough = [] }]\n",
			want: "multi-action can contain only one passthrough step",
		},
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

	assertDefInline(loaded.Global.Definition, "1", config.NewSendKeysAction(key("z")))
	if _, ok := loaded.Global.Definition[key("2")]; ok {
		t.Fatalf("global placeholder '_' should not add binding")
	}

	arrDef := loaded.Layers["arr"].Definition
	assertDefInline(arrDef, "1", config.NewSendKeysAction(key("a"), key("b")))
	assertDefInline(arrDef, "2", config.NewKeysAction(key("ctrl"), key("c")))
	assertDefInline(arrDef, "3", config.NewPassthroughAction())
	assertDefInline(arrDef, "4", config.NewNoopAction())
	assertDefInline(arrDef, "5", config.NewPassthroughAction())
	assertDefInline(arrDef, "6", config.NewDelayAction(100*time.Millisecond))
	assertDefInline(arrDef, "7", config.NewKeysAction(key("ctrl"), key("c")))
	assertDefInline(arrDef, "8", config.NewMultiAction(
		config.NewKeysAction(key("ctrl"), key("c")),
		config.NewDelayAction(25*time.Millisecond),
		config.NewSendKeysAction(key("l")),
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

func TestParseInlineActionsInDefRejectsInvalidConfigs(t *testing.T) {
	repeatedSteps := strings.Repeat(`"@s", `, 2050)
	tests := []struct {
		name string
		data string
		want []string
	}{
		{
			name: "inline table error",
			data: "[src]\ndef = '1'\n[base]\ndef = [{ unknown = [] }]\n",
			want: []string{`unsupported action in "base.def[0]"`},
		},
		{
			name: "array invalid delay shorthand",
			data: "[src]\ndef = '1'\n[base]\ndef = ['0ms']\n",
			want: []string{"delay must be greater than 0"},
		},
		{
			name: "string invalid delay shorthand",
			data: "[src]\ndef = '1'\n[base]\ndef = '0ms'\n",
			want: []string{"delay must be greater than 0"},
		},
		{
			name: "array invalid multi-key shorthand",
			data: "[src]\ndef = '1'\n[base]\ndef = ['ctrl unknown']\n",
			want: []string{`unsupported key "unknown"`},
		},
		{
			name: "array invalid brace escape",
			data: "[src]\ndef = '1'\n[base]\ndef = ['{bad']\n",
			want: []string{"must be enclosed by one pair of braces"},
		},
		{
			name: "chord remains rejected in def",
			data: "[src]\ndef = '1'\n[base]\ndef = ['C-a']\n",
			want: []string{`unsupported layer key "C-a"`},
		},
		{
			name: "global def multi cannot reference layer action",
			data: "[src]\ndef = '1'\n[base]\ndef = ['_']\n[base.actions]\nlocal = 'noop'\n[global]\ndef = [['@local']]\n",
			want: []string{`undefined action "local"`},
		},
		{
			name: "multi duplicate passthrough",
			data: "[src]\ndef = '1'\n[base]\ndef = [['_', 'passthrough']]\n",
			want: []string{"multi-action can contain only one passthrough step"},
		},
		{
			name: "multi exceeds reference step limit",
			data: "[src]\ndef = '1'\n[global.actions]\ns = [{ send-keys = 'a' }, { send-keys = 'b' }]\n[base]\ndef = [[" + repeatedSteps[:len(repeatedSteps)-2] + "]]\n",
			want: []string{`exceeds the limit of 4096 referenced steps`},
		},
		{
			name: "length mismatch also validates array elements",
			data: "[src]\ndef = '1 2'\n[base]\ndef = [{ unknown = [] }]\n",
			want: []string{"different lengths", `unsupported action in "base.def[0]"`},
		},
		{
			name: "empty array def",
			data: "[src]\ndef = '1'\n[base]\ndef = []\n",
			want: []string{"base.def must contain at least one key"},
		},
		{
			name: "invalid element type",
			data: "[src]\ndef = '1'\n[base]\ndef = [123]\n",
			want: []string{"base.def[0] must be a string, table, or array"},
		},
		{
			name: "invalid scalar def",
			data: "[src]\ndef = '1'\n[base]\ndef = 123\n",
			want: []string{"base.def must be a string or array"},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := Parse([]byte(test.data))
			for _, want := range test.want {
				if err == nil || !hasErrorMessage(err, want) {
					t.Fatalf("Parse() error = %v, want %q", err, want)
				}
			}
		})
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

	wantSend := config.NewSendKeysAction(key("a"))
	for _, name := range []string{"alias", "alias2"} {
		if got := loaded.Global.Actions[name]; !reflect.DeepEqual(got, wantSend) {
			t.Errorf("global.actions[%q] = %#v, want %#v", name, got, wantSend)
		}
	}
	wantMulti := config.NewMultiAction(config.NewSendKeysAction(key("a")), config.NewSendKeysAction(key("b")))
	if got := loaded.Global.Actions["multi-alias"]; !reflect.DeepEqual(got, wantMulti) {
		t.Errorf("global.actions[multi-alias] = %#v, want %#v", got, wantMulti)
	}
	if got := loaded.Layers["base"].Actions["from-global"]; !reflect.DeepEqual(got, wantSend) {
		t.Errorf("base.actions[from-global] = %#v, want %#v", got, wantSend)
	}
	wantLocal := config.NewSendKeysAction(key("l"))
	if got := loaded.Layers["base"].Actions["from-local"]; !reflect.DeepEqual(got, wantLocal) {
		t.Errorf("base.actions[from-local] = %#v, want %#v", got, wantLocal)
	}
}

func TestParseActionAliasRejectsInvalidReferences(t *testing.T) {
	tests := []struct {
		name string
		data string
		want string
	}{
		{
			name: "empty reference",
			data: "[global.actions]\nbad = \"@\"\n",
			want: `undefined action ""`,
		},
		{
			name: "missing reference",
			data: "[global.actions]\nbad = \"@missing\"\n",
			want: `undefined action "missing"`,
		},
		{
			name: "global cannot alias layer action",
			data: "[meta]\ndefault = \"base\"\n[base.actions]\nlocal = \"noop\"\n[global.actions]\nbad = \"@local\"\n",
			want: `undefined action "local"`,
		},
		{
			name: "self cycle",
			data: "[global.actions]\na = \"@a\"\n",
			want: `circular action reference "a"`,
		},
		{
			name: "mutual cycle",
			data: "[global.actions]\na = \"@b\"\nb = \"@a\"\n",
			want: `circular action reference "a"`,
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

func TestStringDefinitionTokensFallbackWithoutBracePosition(t *testing.T) {
	p := validator{rootSource: &configSource{path: "config.toml", lines: []string{`def = "{unclosed"`}}}
	if tokens := p.stringDefinitionTokens("{unclosed", "base.def"); tokens != nil {
		t.Fatalf("stringDefinitionTokens() = %#v, want nil", tokens)
	}
	if len(p.issues) != 1 || !strings.Contains(p.issues[0].Error(), "unclosed {") {
		t.Fatalf("issues = %#v, want single unclosed { error", p.issues)
	}
}
