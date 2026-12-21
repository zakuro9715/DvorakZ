package configtests

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/internal/cli"
)

func TestConfigErrors(t *testing.T) {
	paths, err := filepath.Glob("fixtures/*/*.toml")
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) == 0 {
		t.Fatal("no TOML fixtures found")
	}
	for _, path := range paths {
		name := strings.TrimPrefix(filepath.ToSlash(path), "fixtures/")
		t.Run(name, func(t *testing.T) {
			input, want := readFixture(t, path)
			filename := filepath.Base(path)
			configPath := filepath.Join(t.TempDir(), filename)
			if err := os.WriteFile(configPath, []byte(input), 0o600); err != nil {
				t.Fatal(err)
			}
			want = strings.ReplaceAll(want, "["+filename+":", "["+configPath+":")

			assertConfigError(t, configPath, want)
		})
	}
}

func TestIncludeConfigErrors(t *testing.T) {
	paths, err := filepath.Glob("includes/*/config.toml")
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) == 0 {
		t.Fatal("no include error fixtures found")
	}
	for _, path := range paths {
		t.Run(filepath.Base(filepath.Dir(path)), func(t *testing.T) {
			_, want := readFixture(t, path)
			assertConfigError(t, path, filepath.FromSlash(want))
		})
	}
}

func TestMissingIncludeConfigError(t *testing.T) {
	input, want := readFixture(t, "includes/missing.toml")
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	if err := os.WriteFile(path, []byte(input), 0o600); err != nil {
		t.Fatal(err)
	}

	missing := filepath.Join(dir, "missing.toml")
	_, err := filepath.EvalSymlinks(missing)
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected a missing fixture file, got %v", err)
	}
	// Filesystem details vary by platform and temporary directory.
	want = strings.NewReplacer("<config>", path, "<include>", strconv.Quote(missing), "<filesystem error>", err.Error()).Replace(want)
	assertConfigError(t, path, want)
}

func assertConfigError(t *testing.T, path, want string) {
	t.Helper()
	err := cli.Run(context.Background(), []string{"dvorakz", "--config", path}, func(context.Context, config.Config, <-chan config.Config, io.Writer) error {
		t.Fatal("runner called for invalid configuration")
		return nil
	})
	if err == nil {
		t.Fatal("CLI accepted an invalid configuration")
	}
	if got := cli.FormatError(err, false); got != want {
		t.Errorf("unexpected error output\n--- want ---\n%s\n--- got ---\n%s\n--- end ---", want, got)
	}
}

func readFixture(t *testing.T, path string) (input, want string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	const marker = "# Output:"
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	divider := slices.Index(lines, marker)
	if divider < 0 {
		t.Fatalf("%s: missing %q marker", path, marker)
	}
	expected := lines[divider+1:]
	if slices.Contains(expected, marker) {
		t.Fatalf("%s: duplicate %q marker", path, marker)
	}
	for i, line := range expected {
		comment, ok := strings.CutPrefix(line, "# ")
		if !ok {
			t.Fatalf("%s:%d: expected output line must start with %q", path, divider+i+2, "# ")
		}
		expected[i] = comment
	}
	want = strings.Join(expected, "\n")
	if strings.TrimSpace(want) == "" {
		t.Fatalf("%s: expected output is empty", path)
	}
	if divider > 0 {
		input = strings.Join(lines[:divider], "\n") + "\n"
	}
	return input, want
}
