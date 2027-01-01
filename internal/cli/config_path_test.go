package cli

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/internal/logging"
)

func TestResolveConfigPath(t *testing.T) {
	dir := t.TempDir()
	executable := filepath.Join(dir, "dvorakz.exe")
	assertDefault := func(name string) {
		t.Helper()
		path, err := resolveConfigPath(t.Context(), "", executable, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		if want := filepath.Join(dir, name); path != want {
			t.Errorf("resolveConfigPath() = %q, want %q", path, want)
		}
	}

	assertDefault("config.toml")
	dvorakzPath := filepath.Join(dir, "config.dvorakz")
	if err := os.WriteFile(dvorakzPath, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	assertDefault("config.dvorakz")
	if err := os.Remove(dvorakzPath); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.dvk"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	assertDefault("config.dvk")
	for _, name := range []string{"config.toml", "config.dvorakz"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	_, err := resolveConfigPath(t.Context(), "", executable, nil, nil)
	if err == nil || !strings.Contains(err.Error(), "--config") {
		t.Fatalf("expected --config guidance, got %v", err)
	}
	for _, name := range []string{"config.toml", "config.dvk", "config.dvorakz"} {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("expected %q in %v", name, err)
		}
	}

	path, err := resolveConfigPath(t.Context(), "custom.toml", "", nil, nil)
	if err != nil {
		t.Fatalf("resolveConfigPath() with explicit path error = %v", err)
	}
	if path != "custom.toml" {
		t.Errorf("resolveConfigPath() = %q, want custom.toml", path)
	}
}

func TestResolveConfigPathIgnoresDirectories(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "config.toml"), 0o700); err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(dir, "config.dvk")
	if err := os.WriteFile(want, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	path, err := resolveConfigPath(t.Context(), "", filepath.Join(dir, "dvorakz.exe"), nil, nil)
	if err != nil || path != want {
		t.Errorf("resolveConfigPath() = %q, %v, want %q", path, err, want)
	}
}

func TestResolveConfigPathStatError(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.dvorakz")
	if err := os.Symlink(path, path); err != nil {
		t.Skipf("cannot create a symbolic link: %v", err)
	}
	_, err := resolveConfigPath(t.Context(), "", filepath.Join(dir, "dvorakz.exe"), nil, nil)
	if err == nil || !strings.Contains(err.Error(), path) {
		t.Errorf("expected stat error for %q, got %v", path, err)
	}
}

func TestConfigPathArguments(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "custom config.toml")
	if err := os.WriteFile(path, []byte("[global.remaps]\na = 'b'\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)

	for _, tc := range []struct {
		name      string
		args      []string
		wantError string
	}{
		{name: "relative", args: []string{"custom config.toml", "--print-config", "--debug"}},
		{name: "absolute", args: []string{"--print-config", path}},
		{name: "config flag", args: []string{"--config", path, "--print-config"}},
		{name: "both forms", args: []string{"--config=", path}, wantError: "cannot combine a positional configuration file with --config"},
		{name: "multiple paths", args: []string{path, path}, wantError: "expected at most one configuration file"},
		{name: "no config with flag", args: []string{"--no-config", "--config", path}, wantError: "cannot combine --no-config with --config"},
		{name: "no config with format", args: []string{"--no-config", "--format=dvk"}, wantError: "cannot combine --no-config with --format"},
		{name: "no config with printing", args: []string{"--no-config", "--print-config"}, wantError: "cannot combine --no-config with --print-config"},
		{name: "no config with path", args: []string{"--no-config", path}, wantError: "cannot combine --no-config with a configuration file"},
		{name: "empty path", args: []string{""}, wantError: "configuration file path cannot be empty"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var output strings.Builder
			command := newCommand(nil)
			command.Writer = &output
			err := command.Run(t.Context(), append([]string{"dvorakz"}, tc.args...))
			if tc.wantError != "" {
				if err == nil || err.Error() != tc.wantError {
					t.Fatalf("got error %v, want %q", err, tc.wantError)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(output.String(), "a = 'b'") {
				t.Errorf("unexpected configuration output %q", output.String())
			}
		})
	}
}

func TestConfigFromStdin(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "base.dvk"), []byte("global { remaps { c: d } }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	const dvk = "include { base.dvk }\nglobal { remaps { a: b } }\n"
	run := func(input io.Reader, runner Runner, args ...string) (string, error) {
		var output strings.Builder
		command := newCommand(runner)
		command.Reader = input
		command.Writer = &output
		err := command.Run(t.Context(), append([]string{"dvorakz"}, args...))
		return output.String(), err
	}

	for _, args := range [][]string{{"--config", "-"}, {"-"}} {
		output, err := run(strings.NewReader(dvk), nil, append(args, "--print-config")...)
		if err != nil || !strings.Contains(output, "a: b") || !strings.Contains(output, "c: d") {
			t.Errorf("%q printed %q, %v, want both remaps", args, output, err)
		}
	}
	output, err := run(strings.NewReader("[global.remaps]\na = 'b'\n"), nil, "--format=toml", "--print-config", "-")
	if err != nil || !strings.Contains(output, "a = 'b'") {
		t.Errorf("TOML output = %q, %v", output, err)
	}

	started := false
	_, err = run(strings.NewReader(dvk), func(_ context.Context, cfg config.Config, _ <-chan config.Config, _ logging.Options) error {
		started = true
		if len(cfg.Global.Remaps) != 2 {
			t.Errorf("remaps = %v, want two", cfg.Global.Remaps)
		}
		return nil
	}, "-")
	if err != nil || !started {
		t.Errorf("started = %t, error = %v", started, err)
	}

	_, err = run(strings.NewReader("unknown {"), nil, "-")
	if err == nil || !strings.Contains(FormatError(err, false), "[<stdin>:1") {
		t.Errorf("error = %v, want <stdin> location", err)
	}
	_, err = run(iotest.ErrReader(errors.New("broken")), nil, "-")
	if err == nil || err.Error() != "read config from standard input: broken" {
		t.Errorf("error = %v, want read error", err)
	}
}

func TestIsConsoleRejectsOtherStreams(t *testing.T) {
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = reader.Close(), writer.Close() }()
	if isConsole(reader) || isConsole(strings.NewReader("")) {
		t.Error("expected only consoles to support interactive input")
	}
}

func TestResolveConfigPathRequiresExecutable(t *testing.T) {
	_, err := resolveConfigPath(t.Context(), "", "", nil, nil)
	if err == nil || !strings.Contains(err.Error(), "executable path is empty") {
		t.Errorf("resolveConfigPath() error = %v, want an empty executable path error", err)
	}
}
