package cli

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/zyedidia/highlight"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/config/diag"
	"github.com/zakuro9715/DvorakZ/config/formats"
	"github.com/zakuro9715/DvorakZ/internal/logging"
)

func TestPrintConfig(t *testing.T) {
	dir := t.TempDir()
	configToml := `
  include = 'middle.toml'
  [global.remaps]
  a = 'c'
`
	middleToml := `
  include = 'base.toml'
`
	baseToml := `
    [base]
[global.remaps]
a = 'b'
    `

	files := map[string]string{
		"config.toml": configToml,
		"middle.toml": middleToml,
		"base.toml":   baseToml,
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(dir, "config.toml")
	var output strings.Builder
	command := newCommand(func(context.Context, config.Config, <-chan config.Config, logging.Options) error {
		t.Fatal("print-config started the remapper")
		return nil
	})
	command.Writer = &output
	if err := command.Run(t.Context(), []string{"dvorakz", "--config", path, "--print-config", "--debug"}); err != nil {
		t.Fatal(err)
	}
	const want = `default = 'base'

[base]
[global]
[global.remaps]
a = 'c'
`
	if got := output.String(); got != want {
		t.Fatalf("stdout = %q, want %q", got, want)
	}
	t.Run("redirected output", func(t *testing.T) {
		t.Setenv("TERM", "xterm")
		t.Setenv("NO_COLOR", "")
		file, err := os.Create(filepath.Join(t.TempDir(), "output.toml"))
		if err != nil {
			t.Fatal(err)
		}
		if err := errors.Join(printConfig(file, path, formats.Auto, formats.Auto), file.Close()); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(file.Name())
		if err != nil {
			t.Fatal(err)
		}
		if got := string(data); got != want {
			t.Fatalf("redirected output = %q, want %q", got, want)
		}
	})
	output.Reset()
	if err := printHighlightedConfig(&output, path, formats.Auto, formats.Auto); err != nil {
		t.Fatal(err)
	}
	colored := output.String()
	ansi := regexp.MustCompile("\x1b\\[[0-9;]*m")
	if !ansi.MatchString(colored) {
		t.Fatalf("expected ANSI colors in %q", colored)
	}
	if got := ansi.ReplaceAllString(colored, ""); got != want {
		t.Fatalf("highlighted TOML = %q, want %q", got, want)
	}
}

func TestPrintHighlightedDVK(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.dvk")
	const want = "global {\n  remaps {\n    a: \",\"\n  }\n}\n"
	if err := os.WriteFile(path, []byte(want), 0o600); err != nil {
		t.Fatal(err)
	}
	var output strings.Builder
	if err := printHighlightedConfig(&output, path, formats.Auto, formats.Auto); err != nil {
		t.Fatal(err)
	}
	colored := output.String()
	for _, part := range []string{"\x1b[36mglobal {", "\x1b[33m    a:", "\x1b[32m\",\""} {
		if !strings.Contains(colored, part) {
			t.Errorf("highlighted DVK = %q, want %q", colored, part)
		}
	}
	if got := regexp.MustCompile("\x1b\\[[0-9;]*m").ReplaceAllString(colored, ""); got != want {
		t.Fatalf("highlighted DVK = %q, want %q", got, want)
	}
}

func TestFormatFlag(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	printAs := func(format string) (string, error) {
		var output strings.Builder
		command := newCommand(nil)
		command.Writer = &output
		err := command.Run(t.Context(), []string{"dvorakz", "--config", path, "--format", format, "--print-config"})
		return output.String(), err
	}
	for format, want := range map[string]string{
		"dvk":     "global {\n  remaps {\n    a: b\n  }\n}\n",
		"dvorakz": "global {\n  remaps {\n    a: b\n  }\n}\n",
		"toml":    "[global]\n[global.remaps]\na = 'b'\n",
	} {
		if err := os.WriteFile(path, []byte(want), 0o600); err != nil {
			t.Fatal(err)
		}
		if got, err := printAs(format); err != nil || got != want {
			t.Errorf("--format %s = %q, %v, want %q", format, got, err, want)
		}
	}
	for _, format := range []string{"", "yaml"} {
		if _, err := printAs(format); err == nil || !strings.Contains(err.Error(), "unsupported config format") {
			t.Errorf("--format %q error = %v, want unsupported format", format, err)
		}
	}
}

func TestPrintConfigFormat(t *testing.T) {
	const (
		dvk  = "global {\n  remaps {\n    a: b\n  }\n}\n"
		toml = "[global]\n[global.remaps]\na = 'b'\n"
	)
	dir := t.TempDir()
	for name, source := range map[string]string{"config.dvk": dvk, "config.dvorakz": dvk, "config.toml": toml} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(source), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	run := func(name string, args ...string) (string, error) {
		var output strings.Builder
		command := newCommand(nil)
		command.Writer = &output
		err := command.Run(t.Context(), append([]string{"dvorakz", "--config", filepath.Join(dir, name)}, args...))
		return output.String(), err
	}
	for _, test := range []struct{ name, flag, want string }{
		{"config.dvk", "--print-config", dvk},
		{"config.dvk", "--print-config=dvk", dvk},
		{"config.dvk", "--print-config=toml", toml},
		{"config.dvorakz", "--print-config", dvk},
		{"config.dvorakz", "--print-config=toml", toml},
		{"config.toml", "--print-config", toml},
		{"config.toml", "--print-config=dvk", dvk},
		{"config.toml", "--print-config=dvorakz", dvk},
	} {
		if got, err := run(test.name, test.flag); err != nil || got != test.want {
			t.Errorf("%s %s = %q, %v, want %q", test.name, test.flag, got, err, test.want)
		}
	}
	if _, err := run("config.dvk", "--print-config=yaml"); err == nil || !strings.Contains(err.Error(), "unsupported config format") {
		t.Errorf("--print-config=yaml error = %v, want unsupported format", err)
	}
	if _, err := run("config.dvk", "--print-config", "toml"); err == nil || !strings.Contains(err.Error(), "--print-config=<format>") {
		t.Errorf("--print-config toml error = %v, want usage hint", err)
	}
	var flag printFlag
	if err := flag.Set("false"); err != nil || flag.enabled {
		t.Errorf("--print-config=false = %+v, %v, want disabled", flag, err)
	}
	if got := (&printFlag{format: formats.DVK}); got.String() != "dvk" || got.Get() != *got {
		t.Errorf("printFlag = %q, %v", got.String(), got.Get())
	}
}

func TestPrintConfigInvalid(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte("[global]\nunknown = true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var output strings.Builder
	command := newCommand(nil)
	command.Writer = &output
	err := command.Run(t.Context(), []string{"dvorakz", "--config", path, "--print-config"})
	if _, ok := errors.AsType[*diag.ValidationError](err); !ok {
		t.Fatalf("expected validation error, got %v", err)
	}
	if output.Len() != 0 || !strings.Contains(FormatError(err, false), path+":2, 1") {
		t.Fatalf("stdout = %q, diagnostic = %q", output.String(), FormatError(err, false))
	}
}

func TestPrintHighlightedConfigInvalid(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte("[global]\nunknown = true\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	var output strings.Builder
	err := printHighlightedConfig(&output, path, formats.Auto, formats.Auto)
	if _, ok := errors.AsType[*diag.ValidationError](err); !ok {
		t.Fatalf("error = %v, want validation error", err)
	}
	if output.Len() != 0 {
		t.Fatalf("output = %q, want empty output", output.String())
	}
}

func TestPrintHighlightedConfigWriteError(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	if err := os.WriteFile(path, []byte("[base]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	output, err := os.Create(filepath.Join(dir, "output.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if err := output.Close(); err != nil {
		t.Fatal(err)
	}
	if err := printHighlightedConfig(output, path, formats.Auto, formats.Auto); !errors.Is(err, os.ErrClosed) {
		t.Fatalf("error = %v, want %v", err, os.ErrClosed)
	}
}

func TestHighlightConfigInvalidSyntax(t *testing.T) {
	got := highlightConfig("a = 1", func() (*highlight.Def, error) { return nil, errors.New("invalid syntax") })
	if got != "a = 1" {
		t.Errorf("highlightConfig() = %q, want the unchanged input", got)
	}
}
