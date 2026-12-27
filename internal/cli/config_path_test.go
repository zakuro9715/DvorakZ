package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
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
	if err := os.WriteFile(filepath.Join(dir, "config.dvk"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	assertDefault("config.dvk")
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := resolveConfigPath(t.Context(), "", executable, nil, nil); err == nil || !strings.Contains(err.Error(), "--config") {
		t.Errorf("expected --config guidance, got %v", err)
	}

	path, err := resolveConfigPath(t.Context(), "custom.toml", "", nil, nil)
	if err != nil {
		t.Fatalf("resolveConfigPath() with explicit path error = %v", err)
	}
	if path != "custom.toml" {
		t.Errorf("resolveConfigPath() = %q, want custom.toml", path)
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
