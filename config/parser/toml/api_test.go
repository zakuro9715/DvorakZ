package toml_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/config/diag"
	"github.com/zakuro9715/DvorakZ/config/parser/toml"
	"github.com/zakuro9715/DvorakZ/keys"
)

func TestParseTOMLSyntaxErrorIncludesLocationAndCause(t *testing.T) {
	_, err := toml.Parse([]byte("[global]\nremaps = { caps = \"ctrl\"\n"))
	syntax, ok := errors.AsType[*diag.SyntaxError](err)
	if !ok || errors.Unwrap(syntax) == nil {
		t.Fatalf("Parse() = %v, want syntax error with decoder cause", err)
	}
	if at := syntax.Location(); at.Line != 2 || at.Column < 1 || syntax.Error() == "" {
		t.Errorf("syntax error at %#v = %q, want line 2 and a message", at, syntax.Error())
	}
}

func key(name string) keys.Key {
	resolved, _ := keys.Lookup(name)
	return resolved
}

func assertDestination(t *testing.T, bindings config.Bindings, from, to string) {
	t.Helper()
	if got := bindings[key(from)]; got.Kind != config.RemapKey || got.Destination != keys.NewChord(key(to)) {
		t.Errorf("binding for %q = %#v, want key %q", from, got, to)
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
	if err := toml.WriteResolvedFile(&out, mainPath); err != nil {
		t.Fatalf("WriteResolvedFile() error = %v", err)
	}
	resolved := out.String()
	if !strings.Contains(resolved, "def-ctrl") || !strings.Contains(resolved, "def:0") {
		t.Fatalf("WriteResolvedFile() output missing shifting defs:\n%s", resolved)
	}
	loaded, err := toml.Parse([]byte(resolved))
	if err != nil {
		t.Fatalf("Parse(resolved) error = %v", err)
	}
	assertDestination(t, loaded.Layers["base"].ShiftedDefinitions[keys.Chord{Modifiers: keys.ModCtrl}], "1", "a")
	assertDestination(t, loaded.Layers["base"].ShiftedDefinitions[keys.NewChord(key("0"))], "2", "d")
}

func TestParseReportsInvalidKeyLocationInCRLFDefinition(t *testing.T) {
	input := "[meta]\r\ndefault = 'base'\r\n[src]\r\ndef = 'a b'\r\n[base]\r\ndef = \"\"\"\r\n a\r\n invalid-key\r\n\"\"\"\r\n"
	_, err := toml.Parse([]byte(input))
	field, ok := errors.AsType[*diag.FieldError](err)
	if !ok {
		t.Fatalf("Parse() = %v, want field error", err)
	}
	want := diag.Location{Line: 8, Column: 2, Length: 11, Text: " invalid-key"}
	if got := field.Location(); got != want {
		t.Errorf("Location() = %#v, want %#v", got, want)
	}
}

func TestLoadFileMissingPathReturnsErrNotExist(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing.toml")
	if _, err := toml.LoadFile(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("LoadFile() = %v, want missing file error", err)
	}
}

func TestParseFileResolvesRelativeInclude(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	child := filepath.Join(dir, "child.toml")
	if err := os.WriteFile(child, []byte("[global.remaps]\na = 'b'\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := toml.ParseFile(filepath.Join(dir, "config.toml"), []byte("include = 'child.toml'\n"))
	if err != nil {
		t.Fatal(err)
	}
	from := keys.NewChord(key("a"))
	if got := cfg.Global.Remaps[from]; got.Kind != config.RemapKey || got.Destination != keys.NewChord(key("b")) {
		t.Errorf("remap for a = %#v, want a key binding to b", got)
	}
}
