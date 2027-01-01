package parser_test

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/config/diag"
	"github.com/zakuro9715/DvorakZ/config/formats"
	"github.com/zakuro9715/DvorakZ/config/parser"
	"github.com/zakuro9715/DvorakZ/keys"
)

func TestParseWarnsWhenConditionalIncludeHasNoPath(t *testing.T) {
	t.Parallel()
	const source = "'include:env:X=1' = 'child.toml'\n"
	var warnings error
	_, err := parser.Parse([]byte(source), formats.TOML,
		parser.WithLookupEnv(func(string) (string, bool) { return "", false }),
		parser.WithWarnings(func(found error) { warnings = found }),
	)
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	issues := diag.Issues(warnings)
	const want = "include requires a configuration file path (when X=1)"
	if len(issues) != 1 || issues[0].Error() != want {
		t.Fatalf("warnings = %v, want %q", issues, want)
	}
}

func TestLoadFileAndParseFileResolveRelativeIncludes(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	writeIncludeFixture(t, dir, "base.toml", "[global.remaps]\na = 'b'\n")
	const source = "include = 'base.toml'\n"
	path := writeIncludeFixture(t, dir, "config.toml", source)
	for _, tc := range []struct {
		name string
		load func() (config.Config, error)
	}{
		{name: "LoadFile", load: func() (config.Config, error) { return parser.LoadFile(path) }},
		{name: "ParseFile", load: func() (config.Config, error) { return parser.ParseFile(path, []byte(source)) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := tc.load()
			if err != nil {
				t.Fatal(err)
			}
			from := keys.Chord{Key: keys.Key{ScanCode: keys.A}}
			to := keys.Chord{Key: keys.Key{ScanCode: keys.B}}
			if got := cfg.Global.Remaps[from]; got.Kind != config.RemapKey || got.Destination != to {
				t.Errorf("remap for a = %+v, want a key binding to b", got)
			}
		})
	}
}

func TestIncludeErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		root  string
		child string
		want  string
		path  string
		line  int
	}{
		{"resolve error", `include = "bad\u0000.toml"`, "", "resolve include", "config.toml", 1},
		{"cycle", `include = "child.toml"`, `include = "./config.toml"`, "cycle", "child.toml", 1},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			root := writeIncludeFixture(t, dir, "config.toml", test.root)
			if test.child != "" {
				writeIncludeFixture(t, dir, "child.toml", test.child)
			}
			_, err := parser.LoadFile(root)
			var located interface {
				error
				Location() diag.Location
			}
			if !errors.As(err, &located) || !strings.Contains(located.Error(), test.want) {
				t.Fatalf("LoadFile() error = %v, want a location and %q", err, test.want)
			}
			if at := located.Location(); at.Path != filepath.Join(dir, test.path) || at.Line != test.line || at.Column < 1 {
				t.Fatalf("unexpected location: %+v", at)
			}
		})
	}
}

func TestWindowsIncludeRejectsNamespacePaths(t *testing.T) {
	t.Parallel()
	if runtime.GOOS != "windows" {
		t.Skip("Windows include path policy")
	}
	root := filepath.Join(t.TempDir(), "config.toml")
	for _, path := range []string{`\\server\share\child.toml`, `//server/share/child.toml`, `\\?\UNC\server\share\child.toml`, `\\.\C:\child.toml`} {
		t.Run(path, func(t *testing.T) {
			_, err := parser.ParseFile(root, []byte("include = '"+path+"'"))
			if err == nil || !strings.Contains(err.Error(), "without a Windows namespace prefix") {
				t.Fatalf("ParseFile() error = %v", err)
			}
		})
	}
}

func TestIncludeWithoutSourcePath(t *testing.T) {
	t.Parallel()
	if _, err := parser.Parse([]byte(`include = "base.toml"`), formats.TOML); err == nil || !strings.Contains(err.Error(), "requires a configuration file path") {
		t.Fatalf("Parse() error = %v", err)
	}
}

func TestParseTOMLSyntaxErrorIncludesLocationAndCause(t *testing.T) {
	_, err := parser.Parse([]byte("[global]\nremaps = { caps = \"ctrl\"\n"), formats.TOML)
	syntax, ok := errors.AsType[*diag.SyntaxError](err)
	if !ok || errors.Unwrap(syntax) == nil {
		t.Fatalf("Parse() = %v, want syntax error with decoder cause", err)
	}
	if at := syntax.Location(); at.Line != 2 || at.Column < 1 || syntax.Error() == "" {
		t.Errorf("syntax error at %#v = %q, want line 2 and a message", at, syntax.Error())
	}
}

func TestParseReportsInvalidKeyLocationInCRLFDefinition(t *testing.T) {
	input := "default = 'base'\r\n[src]\r\ndef = 'a b'\r\n[base]\r\ndef = \"\"\"\r\n a\r\n invalid-key\r\n\"\"\"\r\n"
	_, err := parser.Parse([]byte(input), formats.TOML)
	field, ok := errors.AsType[*diag.FieldError](err)
	if !ok {
		t.Fatalf("Parse() = %v, want field error", err)
	}
	want := diag.Location{Line: 7, Column: 2, Length: 11, Text: " invalid-key"}
	if got := field.Location(); got != want {
		t.Errorf("Location() = %#v, want %#v", got, want)
	}
}

func TestLoadFileMissingPathReturnsErrNotExist(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing.toml")
	if _, err := parser.LoadFile(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("LoadFile() = %v, want missing file error", err)
	}
}

func TestParseUsesOSLookupEnvByDefault(t *testing.T) {
	t.Setenv("DVORAKZ_ENV_TEST", "active")

	const tomlText = `
[global.remaps]
a = "b"
[global.remaps."env:DVORAKZ_ENV_TEST=active"]
a = "c"
`
	keyA, _ := keys.Lookup("a")
	keyC, _ := keys.Lookup("c")
	cfg, err := parser.Parse([]byte(tomlText), formats.TOML)
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	got := cfg.Global.Remaps[keys.NewChord(keyA)]
	if got.Destination != keys.NewChord(keyC) {
		t.Fatalf("remap for a = %#v, want c", got)
	}

	cfgNilOpt, err := parser.Parse([]byte(tomlText), formats.TOML, nil, parser.WithLookupEnv(nil))
	if err != nil {
		t.Fatalf("Parse(WithLookupEnv(nil)) error = %v", err)
	}
	gotNil := cfgNilOpt.Global.Remaps[keys.NewChord(keyA)]
	if gotNil.Destination != keys.NewChord(keyC) {
		t.Fatalf("remap with nil option = %#v, want c", gotNil)
	}
}

func TestWriteResolvedFileWithEnv(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := writeIncludeFixture(t, dir, "config.toml", `
default = "base"
"default:env:MODE=alt" = "alt"

[src]
def = "1 2"

[base]
def = "a b"

[alt]
def = "c d"

[global.remaps]
x = "y"
[global.remaps."env:MODE=alt"]
x = "z"
`)

	var outDefault strings.Builder
	if err := parser.WriteResolvedFile(&outDefault, path, parser.WithLookupEnv(func(string) (string, bool) { return "", false })); err != nil {
		t.Fatalf("WriteResolvedFile(default) error = %v", err)
	}
	if strings.Contains(outDefault.String(), "env:") {
		t.Fatalf("resolved output contains env: key:\n%s", outDefault.String())
	}
	if !strings.Contains(outDefault.String(), "default = 'base'") || !strings.Contains(outDefault.String(), "x = 'y'") {
		t.Fatalf("unexpected default resolved output:\n%s", outDefault.String())
	}

	var outAlt strings.Builder
	if err := parser.WriteResolvedFile(&outAlt, path, parser.WithLookupEnv(func(k string) (string, bool) {
		if k == "MODE" {
			return "alt", true
		}
		return "", false
	})); err != nil {
		t.Fatalf("WriteResolvedFile(alt) error = %v", err)
	}
	if strings.Contains(outAlt.String(), "env:") {
		t.Fatalf("resolved output contains env: key:\n%s", outAlt.String())
	}
	if !strings.Contains(outAlt.String(), "default = 'alt'") || !strings.Contains(outAlt.String(), "x = 'z'") {
		t.Fatalf("unexpected alt resolved output:\n%s", outAlt.String())
	}

	warningPath := writeIncludeFixture(t, dir, "warning.toml", `
[global.remaps]
a = "b"
["env:OTHER=1".global.remaps]
a = "badkey"
`)
	var output strings.Builder
	var warnings error
	unset := parser.WithLookupEnv(func(string) (string, bool) { return "", false })
	if err := parser.WriteResolvedFile(&output, warningPath, unset, parser.WithWarnings(func(found error) { warnings = found })); err != nil {
		t.Fatalf("WriteResolvedFile(warning) error = %v", err)
	}
	if !strings.Contains(output.String(), "a = 'b'") {
		t.Fatalf("unexpected resolved output:\n%s", output.String())
	}
	if text := diag.FormatError(warnings, false); !strings.Contains(text, `unsupported remap destination key "badkey" (when OTHER=1)`) {
		t.Fatalf("unexpected warnings:\n%s", text)
	}
}

func TestWriteResolvedFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeIncludeFixture(t, dir, "base.toml", "[base.remaps]\na = 'b'\nz = 'x'\n")
	path := writeIncludeFixture(t, dir, "config.toml", "include = 'base.toml'\n[base.remaps]\na = 'c'\n")

	var output strings.Builder
	if err := parser.WriteResolvedFile(&output, path); err != nil {
		t.Fatal(err)
	}
	const want = `default = 'base'

[base]
[base.remaps]
a = 'c'
z = 'x'
`
	if got := output.String(); got != want {
		t.Fatalf("output = %q, want %q", got, want)
	}
}

func TestWriteResolvedFileDropsUnmatchedApps(t *testing.T) {
	t.Parallel()
	path := writeIncludeFixture(t, t.TempDir(), "config.toml", `
default = "base"
[base]
[[app]]
"env:WORK=1" = { exe = "a.exe", layer = "base" }
[[app]]
class = "Frame"
not = [{ "exe:env:WORK=1" = "b.exe" }, { exe = "c.exe" }]
layer = "base"
[[app]]
title = "Mail"
not = { exe = "d.exe" }
layer = "base"
`)
	unset := parser.WithLookupEnv(func(string) (string, bool) { return "", false })
	loaded, err := parser.LoadFile(path, unset)
	if err != nil {
		t.Fatal(err)
	}
	var output strings.Builder
	if err := parser.WriteResolvedFile(&output, path, unset); err != nil {
		t.Fatal(err)
	}
	parsed, err := parser.Parse([]byte(output.String()), formats.TOML)
	if err != nil {
		t.Fatalf("resolved output is invalid: %v\n%s", err, output.String())
	}
	if got, want := diag.FormatConfig(parsed), diag.FormatConfig(loaded); got != want {
		t.Errorf("resolved config = %s\nwant %s", got, want)
	}
}

func TestWriteResolvedFileApps(t *testing.T) {
	t.Parallel()
	unset := parser.WithLookupEnv(func(string) (string, bool) { return "", false })
	dir := t.TempDir()
	path := writeIncludeFixture(t, dir, "config.dvk", `
default: app
layer app {}
app { exe { a.exe, "C:\\my app\\b.exe" }, regex: false, ignore-case: true, layer: app }
app { title: ^(a|b) c$, not { exe: c.exe }, not { class: D, title: "x{2}" }, env A { not { exe: e.exe } }, layer: app }
env A { app { exe: f.exe, layer: app } }
`)
	var output strings.Builder
	require.NoError(t, parser.WriteResolvedFile(&output, path, unset))
	assert.Equal(t, `default: "app"

"app" {
}

app {
  exe { a.exe, "C:\\my app\\b.exe" }
  ignore-case: true
  layer: app
  regex: false
}

app {
  layer: app
  title: "^(a|b) c$"
  not { exe: c.exe }
  not { class: D, title: "x{2}" }
}
`, output.String())
	err := parser.WriteResolvedFileAs(&output, path, formats.Auto, formats.TOML, unset)
	require.ErrorContains(t, err, `layer name "app" is reserved in TOML`)

	path = writeIncludeFixture(t, dir, "config.dvk", "default: main\nmain {}\napp { exe: a.exe, not { title: x }, regex: true, layer: main }\n")
	loaded, err := parser.LoadFile(path)
	require.NoError(t, err)
	output.Reset()
	require.NoError(t, parser.WriteResolvedFileAs(&output, path, formats.Auto, formats.TOML))
	parsed, err := parser.Parse([]byte(output.String()), formats.TOML)
	require.NoError(t, err, output.String())
	assert.Equal(t, loaded, parsed)
}

func TestWriteResolvedFileBraceReferences(t *testing.T) {
	t.Parallel()
	const actions = `src { a b }
global { actions { "{x}": a, y: b, named: "@{x}", steps: ("@{x}", @y) } }
`
	dir := t.TempDir()
	path := writeIncludeFixture(t, dir, "config.dvk", actions+`base {
  def { "@{x}" @y }
  remaps { a: "@{x}", b: ("@{x}") }
  taps { a b { to: "@{x}" } }
  tap-dance { c: "@{x}" @y }
}
`)
	var output strings.Builder
	err := parser.WriteResolvedFileAs(&output, path, formats.Auto, formats.TOML)
	assert.Empty(t, output.String())
	formatted := strings.ReplaceAll(diag.FormatError(err, false), path, "config.dvk")
	for _, position := range []string{"4, 9", "5, 15", "5, 26", "6, 20", "7, 18"} {
		assert.Contains(t, formatted, "[config.dvk:"+position+`]: cannot write as TOML: action reference "@{x}" contains braces`)
	}
	assert.Equal(t, 5, strings.Count(formatted, "cannot write as TOML"), formatted)

	path = writeIncludeFixture(t, dir, "named.dvk", actions+"base { remaps { a: @named, b: (\"@{x}\", 10ms) } }\n")
	loaded, err := parser.LoadFile(path)
	require.NoError(t, err)
	require.NoError(t, parser.WriteResolvedFileAs(&output, path, formats.Auto, formats.TOML))
	parsed, err := parser.Parse([]byte(output.String()), formats.TOML)
	require.NoError(t, err, output.String())
	assert.Equal(t, loaded, parsed)
}

func TestWriteResolvedFileEnvLikeNames(t *testing.T) {
	t.Parallel()
	path := writeIncludeFixture(t, t.TempDir(), "config.dvk", `
"x:env:Y" { actions { "env:A": noop } }
env {}
default: env
global { actions { "a:env:B=1": noop
  "a:env": noop } }
`)
	var output strings.Builder
	require.NoError(t, parser.WriteResolvedFile(&output, path))
	output.Reset()
	err := parser.WriteResolvedFileAs(&output, path, formats.Auto, formats.TOML)
	assert.Empty(t, output.String())
	formatted := strings.ReplaceAll(diag.FormatError(err, false), path, "config.dvk")
	const suffix = " is read as an environment condition in TOML"
	for _, want := range []string{
		`[config.dvk:2, 1]: cannot write as TOML: layer name "x:env:Y"` + suffix,
		`[config.dvk:2, 23]: cannot write as TOML: action name "env:A"` + suffix,
		`[config.dvk:5, 20]: cannot write as TOML: action name "a:env:B=1"` + suffix,
	} {
		assert.Contains(t, formatted, want)
	}
	assert.NotContains(t, formatted, `"a:env"`)
}

func TestWriteResolvedFileDefaultLayer(t *testing.T) {
	t.Parallel()
	type fixture struct{ defaultLayer, moreDefault, namedLayer string }
	fixtures := map[string]fixture{
		"toml": {"[default.remaps]\na = 'b'\n", "[default.remaps]\nb = 'c'\n", "default = 'base'\n[base.remaps]\na = 'c'\n"},
		"dvk":  {"default { remaps { a: b } }\n", "default { remaps { b: c } }\n", "default: base\nbase { remaps { a: c } }\n"},
	}
	for includedExt, included := range fixtures {
		for rootExt, root := range fixtures {
			for _, test := range []struct {
				name           string
				included, root string
				wantLayer      string
				wantRemaps     int
			}{
				{"merge layers", included.defaultLayer, root.moreDefault, "default", 2},
				{"layer overrides name", included.namedLayer, root.defaultLayer, "default", 1},
				{"name overrides layer", included.defaultLayer, root.namedLayer, "base", 1},
			} {
				t.Run(includedExt+" in "+rootExt+"/"+test.name, func(t *testing.T) {
					t.Parallel()
					dir := t.TempDir()
					writeIncludeFixture(t, dir, "included."+includedExt, test.included)
					include := "include = 'included." + includedExt + "'\n"
					if rootExt == "dvk" {
						include = "include { included." + includedExt + " }\n"
					}
					path := writeIncludeFixture(t, dir, "config."+rootExt, include+test.root)

					for _, format := range []formats.Format{formats.TOML, formats.DVK} {
						var output strings.Builder
						require.NoError(t, parser.WriteResolvedFileAs(&output, path, formats.Auto, format))
						parsed, err := parser.Parse([]byte(output.String()), format)
						require.NoError(t, err, output.String())
						assert.Equal(t, test.wantLayer, parsed.DefaultLayer)
						assert.Len(t, parsed.Layers[test.wantLayer].Remaps, test.wantRemaps)
						_, hasDefault := parsed.Layers["default"]
						assert.Equal(t, test.wantLayer == "default", hasDefault, output.String())
					}
				})
			}
		}
	}
}

func TestWriteResolvedFileInlineActions(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := writeIncludeFixture(t, dir, "config.toml", "[global.remaps]\na = 'noop'\nb = ['10ms', '_']\n\n[global.remaps.c]\nsend-keys = 'x'\n")

	var output strings.Builder
	if err := parser.WriteResolvedFile(&output, path); err != nil {
		t.Fatal(err)
	}
	parsed, err := parser.Parse([]byte(output.String()), formats.TOML)
	if err != nil {
		t.Fatalf("re-parse resolved output error = %v\n%s", err, output.String())
	}
	if len(parsed.Global.Remaps) != 3 {
		t.Fatalf("len(Global.Remaps) = %d, want 3", len(parsed.Global.Remaps))
	}
}

func TestWriteResolvedFileInlineActionsInDef(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := writeIncludeFixture(t, dir, "config.toml", "[src]\ndef = '1 2 3'\n[base]\ndef = ['noop', { send-keys = 'x' }, ['10ms', '_']]\n")

	var output strings.Builder
	if err := parser.WriteResolvedFile(&output, path); err != nil {
		t.Fatal(err)
	}
	parsed, err := parser.Parse([]byte(output.String()), formats.TOML)
	if err != nil {
		t.Fatalf("re-parse resolved output error = %v\n%s", err, output.String())
	}
	if len(parsed.Layers["base"].Definition) != 3 {
		t.Fatalf("len(base.Definition) = %d, want 3", len(parsed.Layers["base"].Definition))
	}
}

func TestWriteResolvedFilePreservesShiftedDefinitionsAcrossIncludes(t *testing.T) {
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
	if err := parser.WriteResolvedFile(&out, mainPath); err != nil {
		t.Fatalf("WriteResolvedFile() error = %v", err)
	}
	resolved := out.String()
	if !strings.Contains(resolved, "def-ctrl") || !strings.Contains(resolved, "def:0") {
		t.Fatalf("WriteResolvedFile() output missing shifting defs:\n%s", resolved)
	}
	loaded, err := parser.Parse([]byte(resolved), formats.TOML)
	if err != nil {
		t.Fatalf("Parse(resolved) error = %v", err)
	}
	formatted := diag.FormatConfig(loaded)
	assert.Contains(t, formatted, "C:\n        1 -> a")
	assert.Contains(t, formatted, "2 -> d")
}

func TestWriteResolvedTOMLRejectsUnsupportedSettings(t *testing.T) {
	t.Parallel()
	path := writeIncludeFixture(t, t.TempDir(), "config.dvk", `src { a b }
base {
  def { C-x (S-x) }
  actions { a: C-b }
  remaps { a: C-c, b: send-keys C-d }
}
layer global {}
default: base
`)
	var output strings.Builder
	err := parser.WriteResolvedFileAs(&output, path, formats.Auto, formats.TOML)
	assert.Empty(t, output.String())
	formatted := strings.ReplaceAll(diag.FormatError(err, false), path, "config.dvk")
	assert.Contains(t, formatted, `[config.dvk:7, 7]: cannot write as TOML: layer name "global" is reserved in TOML`)
	assert.NotContains(t, formatted, `"C-`)

	require.ErrorContains(t, parser.WriteResolvedFileAs(&output, path, formats.Auto, "yaml"), `unsupported config format "yaml"`)
}

func TestWriteResolvedFileInvalidConfig(t *testing.T) {
	t.Parallel()
	path := writeIncludeFixture(t, t.TempDir(), "config.toml", "[global]\nunknown = true\n")

	var output strings.Builder
	err := parser.WriteResolvedFile(&output, path)
	if _, ok := errors.AsType[*diag.ValidationError](err); !ok {
		t.Fatalf("error = %v, want validation error", err)
	}
	if output.Len() != 0 {
		t.Fatalf("output = %q, want empty output", output.String())
	}
}

func TestWriteResolvedFileWriteError(t *testing.T) {
	t.Parallel()
	path := writeIncludeFixture(t, t.TempDir(), "config.toml", "[base]\n")
	if err := parser.WriteResolvedFile(closedWriter{}, path); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("error = %v, want %v", err, io.ErrClosedPipe)
	}
}

func TestWithData(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing.toml")
	data := parser.WithData([]byte("[global.remaps]\na = 'b'\n"))
	cfg, err := parser.LoadFile(path, data)
	require.NoError(t, err)
	assert.Len(t, cfg.Global.Remaps, 1)
	var output strings.Builder
	require.NoError(t, parser.WriteResolvedFile(&output, path, data))
	assert.Contains(t, output.String(), "a = 'b'")
}

func TestWriteResolvedFileMissing(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "missing.toml")
	var output strings.Builder
	if err := parser.WriteResolvedFile(&output, path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("error = %v, want %v", err, os.ErrNotExist)
	}
	if output.Len() != 0 {
		t.Fatalf("output = %q, want empty output", output.String())
	}
}

type closedWriter struct{}

func (closedWriter) Write([]byte) (int, error) {
	return 0, io.ErrClosedPipe
}

func TestParseFileReportsSourcePath(t *testing.T) {
	const path = "bindings.toml"
	_, err := parser.ParseFile(path, []byte("[global\n"))
	var syntax *diag.SyntaxError
	if !errors.As(err, &syntax) {
		t.Fatalf("ParseFile() error = %v, want a syntax error", err)
	}
	if got := syntax.Location().Path; got != path {
		t.Errorf("syntax error path = %q, want %q", got, path)
	}
}

func writeIncludeFixture(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestParse(t *testing.T) {
	t.Parallel()

	for _, format := range []formats.Format{formats.DVK, formats.DvorakZ} {
		cfg, err := parser.Parse([]byte("global { remaps { a: b } }\n"), format)
		require.NoError(t, err)
		assertDestination(t, cfg, "a", "b")
	}

	cfg, err := parser.Parse([]byte("[global.remaps]\nx = 'y'\n"), formats.TOML)
	require.NoError(t, err)
	assertDestination(t, cfg, "x", "y")

	_, err = parser.Parse([]byte("global { remaps { a: b } }\n"), formats.Format("yaml"))
	require.ErrorContains(t, err, "unsupported config format")
}

func TestParseFile(t *testing.T) {
	t.Parallel()

	t.Run("non-toml extensions parse as dvk", func(t *testing.T) {
		t.Parallel()

		for _, path := range []string{"config.dvk", "CONFIG.DVK", "config.dvorakz", "CONFIG.DVORAKZ", "<input>", "config", "config.txt"} {
			cfg, err := parser.ParseFile(path, []byte("global { remaps { a: b } }\n"))
			require.NoError(t, err, path)
			assertDestination(t, cfg, "a", "b")
		}
	})

	t.Run("toml extension", func(t *testing.T) {
		t.Parallel()

		for _, path := range []string{"config.toml", "CONFIG.TOML"} {
			cfg, err := parser.ParseFile(path, []byte("[global.remaps]\nx = 'y'\n"))
			require.NoError(t, err, path)
			assertDestination(t, cfg, "x", "y")
		}
	})
}

func TestLoadFile(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	files := []struct {
		name    string
		content string
		from    string
		to      string
	}{
		{"config.dvk", "global { remaps { a: b } }\n", "a", "b"},
		{"upper.DVK", "global { remaps { a: b } }\n", "a", "b"},
		{"config", "global { remaps { a: b } }\n", "a", "b"},
		{"config.txt", "global { remaps { a: b } }\n", "a", "b"},
		{"config.toml", "[global.remaps]\nx = 'y'\n", "x", "y"},
		{"upper.TOML", "[global.remaps]\nx = 'y'\n", "x", "y"},
		{"config.kbd", "global { remaps { x: y } }\n", "x", "y"},
		{"config.keymap", "global { remaps { x: y } }\n", "x", "y"},
	}

	for _, tc := range files {
		path := filepath.Join(dir, tc.name)
		require.NoError(t, os.WriteFile(path, []byte(tc.content), 0o600))

		cfg, err := parser.LoadFile(path)
		require.NoError(t, err, tc.name)
		assertDestination(t, cfg, tc.from, tc.to)
	}
}

func TestUnsupportedFormats(t *testing.T) {
	t.Parallel()

	for _, ext := range []string{".yaml", ".ahk", ".YAML"} {
		path := "config" + ext
		want := fmt.Sprintf("load config %q: unsupported config format %q; use .dvk or .toml", path, strings.ToLower(ext))
		_, err := parser.LoadFile(path)
		require.EqualError(t, err, want)
		_, err = parser.ParseFile(path, nil)
		require.EqualError(t, err, want)
	}
}

func TestLoadFileAs(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	for format, source := range map[formats.Format]string{
		formats.DVK:  "include { child.toml }\n",
		formats.TOML: "include = 'child.toml'\n",
	} {
		writeIncludeFixture(t, dir, "child.toml", "[global.remaps]\na = 'b'\n")
		path := writeIncludeFixture(t, dir, "config.json", source)
		cfg, err := parser.LoadFileAs(path, format)
		require.NoError(t, err)
		assertDestination(t, cfg, "a", "b")
	}

	path := writeIncludeFixture(t, dir, "config.json", "include { child.yaml }\n")
	_, err := parser.LoadFileAs(path, formats.DVK)
	require.ErrorContains(t, err, `unsupported config format ".yaml"`)
	_, err = parser.LoadFileAs(path, "json")
	require.ErrorContains(t, err, `unsupported config format "json"`)
}

func TestWriteResolvedFileFormat(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	tomlPath := filepath.Join(dir, "config.toml")
	require.NoError(t, os.WriteFile(tomlPath, []byte("[global.remaps]\na = 'b'\n"), 0o600))

	var out strings.Builder
	require.NoError(t, parser.WriteResolvedFile(&out, tomlPath))
	assert.Equal(t, "[global]\n[global.remaps]\na = 'b'\n", out.String())

	out.Reset()
	require.NoError(t, parser.WriteResolvedFileAs(&out, tomlPath, formats.Auto, formats.DvorakZ))
	assert.Equal(t, "global {\n  remaps {\n    a: b\n  }\n}\n", out.String())

	for _, name := range []string{"config.dvk", "config", "config.txt"} {
		out.Reset()
		path := filepath.Join(dir, name)
		require.NoError(t, os.WriteFile(path, []byte("global { remaps { a: b } }\n"), 0o600))
		require.NoError(t, parser.WriteResolvedFile(&out, path))
		assert.Equal(t, "global {\n  remaps {\n    a: b\n  }\n}\n", out.String())
	}
}

// Every valid fixture must resolve to DVK and TOML, unless unsupported, that parses back to the same configuration.
func TestWriteResolvedRoundTrip(t *testing.T) {
	t.Parallel()

	for _, root := range []string{"../tests/valid", "../../tests", "../../examples"} {
		require.NoError(t, filepath.WalkDir(root, func(path string, _ os.DirEntry, err error) error {
			extension := filepath.Ext(path)
			if err != nil || (extension != ".dvk" && extension != ".dvorakz" && extension != ".toml") {
				return err
			}
			t.Run(filepath.ToSlash(path), func(t *testing.T) {
				t.Parallel()
				absolute, err := filepath.Abs(path)
				require.NoError(t, err)
				main := filepath.Join(t.TempDir(), "main.dvk")
				require.NoError(t, os.WriteFile(main, fmt.Appendf(nil, "include { %q }\n", filepath.ToSlash(absolute)), 0o600))
				want, err := parser.LoadFile(main)
				if err != nil {
					t.Skip("not a standalone configuration")
				}

				var out strings.Builder
				require.NoError(t, parser.WriteResolvedFile(&out, main))
				got, err := parser.Parse([]byte(out.String()), formats.DVK)
				require.NoError(t, err, out.String())
				assert.Equal(t, want, got, out.String())

				out.Reset()
				err = parser.WriteResolvedFileAs(&out, main, formats.Auto, formats.TOML)
				if err != nil {
					require.ErrorContains(t, err, "cannot write as TOML")
					return
				}
				got, err = parser.Parse([]byte(out.String()), formats.TOML)
				require.NoError(t, err, out.String())
				assert.Equal(t, want, got, out.String())
			})
			return nil
		}))
	}
}

func assertDestination(t *testing.T, cfg config.Config, from, to string) {
	t.Helper()
	fromKey, _ := keys.Lookup(from)
	toKey, _ := keys.Lookup(to)
	binding := cfg.Global.Remaps[keys.NewChord(fromKey)]
	assert.Equal(t, toKey, binding.Destination.Key)
}

func TestWriteResolvedDVK(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeIncludeFixture(t, dir, "base.toml", `
default = 'base'
[src]
def = """
a b
, d
"""
[base]
def = ['noop', '{pause}', { send-keys = ['a', '{'] }, ['10ms', '_']]
'def:ctrl' = 'x | _ {x} ('
[base.actions]
"a b" = 'pause a'
only = ['x']
hop = { layer-switch = 'x:y' }
stop = { exit = [] }
[base.remaps]
'{' = '@a b'
'C-,' = '{,}'
a = { keys = 'ctrl c' }
[base.tap-dance]
'{,} b' = ['x', 'ctrl c']
["x:y"]
`)
	path := writeIncludeFixture(t, dir, "config.dvk", `include { base.toml }
// comment
base {
  taps {
    a ",": send-keys ( "{"
    b C-| { to { send-keys a b, x }, timeout: 1s }
  }
  tap-dance { d { to { send-keys a b, | } } }
}
layer global {}
`)
	var out strings.Builder
	require.NoError(t, parser.WriteResolvedFile(&out, path))
	assert.Equal(t, `default: base

src {
  a b
  "," d
}

base {
  def {
    noop {pause} (send-keys a "{") (10ms, _)
  }
  def-ctrl {
    x _ {x} "("
  }
  actions {
    "a b": (keys pause a)
    hop: (layer-switch "x:y")
    only: (x,)
    stop: (exit)
  }
  remaps {
    "C-,": {,}
    a: (keys ctrl c)
    "{": "@a b"
  }
  taps {
    a ",": send-keys "(" "{"
    b "C-|" { to: (send-keys a b, x), timeout: 1s }
  }
  tap-dance {
    d { to: (send-keys a b) "|" }
    {,} b: x (keys ctrl c)
  }
}

"global" {
}

"x:y" {
}
`, out.String())

	want, err := parser.LoadFile(path)
	require.NoError(t, err)
	got, err := parser.Parse([]byte(out.String()), formats.DVK)
	require.NoError(t, err)
	assert.Equal(t, want, got)

	require.ErrorIs(t, parser.WriteResolvedFile(closedWriter{}, path), io.ErrClosedPipe)
}

func TestParseTruncatedDVK(t *testing.T) {
	t.Parallel()

	var paths []string
	for _, extension := range []string{".dvk", ".dvorakz"} {
		matches, err := filepath.Glob("../tests/valid/*/*" + extension)
		require.NoError(t, err)
		paths = append(paths, matches...)
	}
	require.NotEmpty(t, paths)
	for _, path := range paths {
		data, err := os.ReadFile(path)
		require.NoError(t, err)
		data, _, _ = bytes.Cut(data, []byte("// Expected:"))
		for end := range data {
			assert.NotPanics(t, func() { _, _ = parser.Parse(data[:end], formats.DVK) }, "%s: %q", path, data[:end])
		}
	}

	_, err := parser.Parse([]byte(`main { remaps { a: ("x"`), formats.DVK)
	require.ErrorContains(t, err, `unclosed "("`)
}

func TestParseIgnoresByteOrderMark(t *testing.T) {
	t.Parallel()

	for format, source := range map[formats.Format]string{
		formats.DVK:  "global { remaps { a: esc } }",
		formats.TOML: "global.remaps.a = 'esc'",
	} {
		cfg, err := parser.Parse([]byte("\uFEFF"+source), format)
		require.NoError(t, err)
		assertDestination(t, cfg, "a", "esc")

		_, err = parser.Parse([]byte("\uFEFF"+strings.Replace(source, "esc", "unknown", 1)), format)
		field, ok := errors.AsType[*diag.FieldError](err)
		require.True(t, ok, "%v", err)
		assert.NotContains(t, field.Location().Text, "\uFEFF")
	}
}

func TestWriteResolvedDVKPreservesTOMLMeaning(t *testing.T) {
	t.Parallel()

	path := writeIncludeFixture(t, t.TempDir(), "config.toml",
		"[global.actions]\nx = ' pause '\ny = [' _ ', 'a']\n\"a\u00A0b\" = 'c'\n[src]\ndef = 'a'\n[base]\ndef = [\"@a\u00A0b\"]\n")
	want, err := parser.LoadFile(path)
	require.NoError(t, err)

	var out strings.Builder
	require.NoError(t, parser.WriteResolvedFileAs(&out, path, formats.Auto, formats.DVK))
	got, err := parser.Parse([]byte(out.String()), formats.DVK)
	require.NoError(t, err, out.String())
	assert.Equal(t, want, got, out.String())
}

func TestParseFileAsIgnoresExtension(t *testing.T) {
	t.Parallel()

	if _, err := parser.ParseFileAs("config.dvk", []byte("[global.remaps]\nx = 'y'\n"), formats.TOML); err != nil {
		t.Fatalf("ParseFileAs(TOML) error = %v", err)
	}
	if _, err := parser.ParseFileAs("config.toml", []byte("global { remaps { x: y } }\n"), formats.DvorakZ); err != nil {
		t.Fatalf("ParseFileAs(DvorakZ) error = %v", err)
	}
}
