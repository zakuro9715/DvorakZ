package parser

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	configerrors "github.com/zakuro9715/DvorakZ/config/errors"
)

func TestWriteResolvedFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeIncludeFixture(t, dir, "base.toml", "[base.remaps]\na = 'b'\nz = 'x'\n")
	path := writeIncludeFixture(t, dir, "config.toml", "include = 'base.toml'\n[base.remaps]\na = 'c'\n")

	var output strings.Builder
	if err := WriteResolvedFile(&output, path); err != nil {
		t.Fatal(err)
	}
	const want = `[base]
[base.remaps]
a = 'c'
z = 'x'

[meta]
default = 'base'
`
	if got := output.String(); got != want {
		t.Fatalf("output = %q, want %q", got, want)
	}
}

func TestWriteResolvedFileInlineActions(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := writeIncludeFixture(t, dir, "config.toml", "[global.remaps]\na = 'noop'\nb = ['10ms', '_']\n\n[global.remaps.c]\nsend-keys = 'x'\n")

	var output strings.Builder
	if err := WriteResolvedFile(&output, path); err != nil {
		t.Fatal(err)
	}
	parsed, err := Parse([]byte(output.String()))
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
	if err := WriteResolvedFile(&output, path); err != nil {
		t.Fatal(err)
	}
	parsed, err := Parse([]byte(output.String()))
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
	err := WriteResolvedFile(&output, path)
	if _, ok := errors.AsType[*configerrors.ValidationError](err); !ok {
		t.Fatalf("error = %v, want validation error", err)
	}
	if output.Len() != 0 {
		t.Fatalf("output = %q, want empty output", output.String())
	}
}

func TestWriteResolvedFileWriteError(t *testing.T) {
	t.Parallel()
	path := writeIncludeFixture(t, t.TempDir(), "config.toml", "[base]\n")
	if err := WriteResolvedFile(closedWriter{}, path); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("error = %v, want %v", err, io.ErrClosedPipe)
	}
}

type closedWriter struct{}

func (closedWriter) Write([]byte) (int, error) {
	return 0, io.ErrClosedPipe
}

func TestWriteResolvedFileMissing(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "missing.toml")
	var output strings.Builder
	if err := WriteResolvedFile(&output, path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("error = %v, want %v", err, os.ErrNotExist)
	}
	if output.Len() != 0 {
		t.Fatalf("output = %q, want empty output", output.String())
	}
}
