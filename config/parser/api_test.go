package parser_test

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/config/diag"
	"github.com/zakuro9715/DvorakZ/config/parser"
	"github.com/zakuro9715/DvorakZ/keys"
)

func TestParseWarnsWhenConditionalIncludeHasNoPath(t *testing.T) {
	t.Parallel()
	const source = "'include:env:X=1' = 'child.toml'\n"
	var warnings error
	_, err := parser.Parse([]byte(source),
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
	if _, err := parser.Parse([]byte(`include = "base.toml"`)); err == nil || !strings.Contains(err.Error(), "requires a configuration file path") {
		t.Fatalf("Parse() error = %v", err)
	}
}

func TestParseTOMLSyntaxErrorIncludesLocationAndCause(t *testing.T) {
	_, err := parser.Parse([]byte("[global]\nremaps = { caps = \"ctrl\"\n"))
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
	_, err := parser.Parse([]byte(input))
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
	cfg, err := parser.Parse([]byte(tomlText))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	got := cfg.Global.Remaps[keys.NewChord(keyA)]
	if got.Destination != keys.NewChord(keyC) {
		t.Fatalf("remap for a = %#v, want c", got)
	}

	cfgNilOpt, err := parser.Parse([]byte(tomlText), nil, parser.WithLookupEnv(nil))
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
	parsed, err := parser.Parse([]byte(output.String()))
	if err != nil {
		t.Fatalf("resolved output is invalid: %v\n%s", err, output.String())
	}
	if got, want := diag.FormatConfig(parsed), diag.FormatConfig(loaded); got != want {
		t.Errorf("resolved config = %s\nwant %s", got, want)
	}
}

func TestWriteResolvedFileDefaultLayerTable(t *testing.T) {
	t.Parallel()
	const defaultTable = "[default.remaps]\na = 'b'\n"
	const namedLayer = "default = 'base'\n[base.remaps]\na = 'c'\n"
	tests := []struct {
		name       string
		included   string
		root       string
		wantLayer  string
		wantRemaps int
	}{
		{"merge tables", defaultTable, "[default.remaps]\nb = 'c'\n", "default", 2},
		{"table overrides name", namedLayer, defaultTable, "default", 1},
		{"name overrides table", defaultTable, namedLayer, "base", 1},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			writeIncludeFixture(t, dir, "included.toml", test.included)
			path := writeIncludeFixture(t, dir, "config.toml", "include = 'included.toml'\n"+test.root)

			var output strings.Builder
			if err := parser.WriteResolvedFile(&output, path); err != nil {
				t.Fatal(err)
			}
			parsed, err := parser.Parse([]byte(output.String()))
			if err != nil {
				t.Fatalf("re-parse resolved output: %v\n%s", err, output.String())
			}
			if parsed.DefaultLayer != test.wantLayer {
				t.Errorf("default layer = %q, want %q", parsed.DefaultLayer, test.wantLayer)
			}
			if got := len(parsed.Layers[test.wantLayer].Remaps); got != test.wantRemaps {
				t.Errorf("remap count = %d, want %d", got, test.wantRemaps)
			}
			_, hasDefaultTable := parsed.Layers["default"]
			if hasDefaultTable != (test.wantLayer == "default") {
				t.Errorf("unexpected default table presence in resolved output:\n%s", output.String())
			}
		})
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
	parsed, err := parser.Parse([]byte(output.String()))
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
	parsed, err := parser.Parse([]byte(output.String()))
	if err != nil {
		t.Fatalf("re-parse resolved output error = %v\n%s", err, output.String())
	}
	if len(parsed.Layers["base"].Definition) != 3 {
		t.Fatalf("len(base.Definition) = %d, want 3", len(parsed.Layers["base"].Definition))
	}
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
