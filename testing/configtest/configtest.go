// Package configtest runs TOML-backed configuration parsing and error fixtures.
package configtest

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/config/format"
	"github.com/zakuro9715/DvorakZ/config/parser"
	"github.com/zakuro9715/DvorakZ/internal/cli"
)

const expectedMarker = "# Expected:"

type fixture struct {
	input    string
	expected string
}

type testingT interface {
	Helper()
	Fatalf(string, ...any)
	Errorf(string, ...any)
}

type discoveredFixture struct {
	name     string
	path     string
	loadFile bool
}

func readFixture(path string) (fixture, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return fixture{}, fmt.Errorf("read fixture %q: %w", path, err)
	}
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	divider := slices.Index(lines, expectedMarker)
	if divider < 0 {
		return fixture{}, fmt.Errorf("%s: missing %q marker", path, expectedMarker)
	}
	expected := lines[divider+1:]
	if slices.Contains(expected, expectedMarker) {
		return fixture{}, fmt.Errorf("%s: duplicate %q marker", path, expectedMarker)
	}
	for i, line := range expected {
		comment, ok := strings.CutPrefix(line, "# ")
		if !ok {
			return fixture{}, fmt.Errorf("%s:%d: expected line must start with %q", path, divider+i+2, "# ")
		}
		expected[i] = comment
	}
	want := strings.Join(expected, "\n")
	if strings.TrimSpace(want) == "" {
		return fixture{}, fmt.Errorf("%s: expected output is empty", path)
	}
	var input string
	if divider > 0 {
		input = strings.Join(lines[:divider], "\n") + "\n"
	}
	return fixture{input: input, expected: want}, nil
}

// RunValid runs valid configuration fixtures under dir, covering both
// single-file fixtures (<dir>/<category>/*.toml) and include suites (<dir>/<category>/<suite>/config.toml).
func RunValid(t *testing.T, dir string) error {
	t.Helper()
	fixtures, err := discoverFixtures(dir)
	if err != nil {
		return err
	}
	for _, f := range fixtures {
		t.Run(f.name, func(t *testing.T) {
			t.Parallel()
			runValidCase(t, f.path, f.loadFile)
		})
	}
	return nil
}

// RunErrors runs error configuration fixtures under dir, covering both
// single-file fixtures (<dir>/<category>/*.toml) and include suites (<dir>/<category>/<suite>/config.toml).
func RunErrors(t *testing.T, dir string) error {
	t.Helper()
	fixtures, err := discoverFixtures(dir)
	if err != nil {
		return err
	}
	for _, f := range fixtures {
		t.Run(f.name, func(t *testing.T) {
			t.Parallel()
			if f.loadFile {
				runIncludeErrorCase(t, f.path)
				return
			}
			runSingleErrorCase(t, f.path, t.TempDir())
		})
	}
	return nil
}

func discoverFixtures(dir string) ([]discoveredFixture, error) {
	prefix := filepath.ToSlash(filepath.Clean(dir)) + "/"
	specs := [...]struct {
		pattern  string
		loadFile bool
	}{
		{pattern: filepath.Join(dir, "*", "*.toml"), loadFile: false},
		{pattern: filepath.Join(dir, "*", "*", "config.toml"), loadFile: true},
	}

	var fixtures []discoveredFixture
	for _, spec := range specs {
		paths, err := filepath.Glob(spec.pattern)
		if err != nil {
			return nil, fmt.Errorf("find fixtures %q: %w", spec.pattern, err)
		}
		for _, path := range paths {
			target := path
			if spec.loadFile {
				target = filepath.Dir(path)
			}
			fixtures = append(fixtures, discoveredFixture{
				name:     strings.TrimPrefix(filepath.ToSlash(target), prefix),
				path:     path,
				loadFile: spec.loadFile,
			})
		}
	}
	if len(fixtures) == 0 {
		return nil, fmt.Errorf("no TOML fixtures found under %q", dir)
	}
	return fixtures, nil
}

func runValidCase(t testingT, path string, loadFile bool) {
	t.Helper()
	loadedFixture, err := readFixture(path)
	if err != nil {
		t.Fatalf("%v", err)
		return
	}
	var cfg config.Config
	if loadFile {
		cfg, err = parser.LoadFile(path)
	} else {
		cfg, err = parser.Parse([]byte(loadedFixture.input))
	}
	if err != nil {
		t.Fatalf("parse failed: %v", err)
		return
	}
	if got := format.Config(cfg); got != loadedFixture.expected {
		t.Errorf("unexpected parsed config\n--- want ---\n%s\n--- got ---\n%s\n--- end ---", loadedFixture.expected, got)
	}
}

func runSingleErrorCase(t testingT, path, tempDir string) {
	t.Helper()
	loadedFixture, err := readFixture(path)
	if err != nil {
		t.Fatalf("%v", err)
		return
	}
	filename := filepath.Base(path)
	configPath := filepath.Join(tempDir, filename)
	if err := os.WriteFile(configPath, []byte(loadedFixture.input), 0o600); err != nil {
		t.Fatalf("write temp fixture %q: %v", configPath, err)
		return
	}
	want := strings.ReplaceAll(loadedFixture.expected, "["+filename+":", "["+configPath+":")
	assertError(t, configPath, want)
}

func runIncludeErrorCase(t testingT, path string) {
	t.Helper()
	loadedFixture, err := readFixture(path)
	if err != nil {
		t.Fatalf("%v", err)
		return
	}
	assertError(t, path, filepath.FromSlash(loadedFixture.expected))
}

func assertError(t testingT, path, expected string) {
	t.Helper()
	err := cli.Run(context.Background(), []string{"dvorakz", "--config", path}, func(context.Context, config.Config, <-chan config.Config, io.Writer) error {
		t.Fatalf("runner called for invalid configuration")
		return nil
	})
	if err == nil {
		t.Fatalf("CLI accepted an invalid configuration")
		return
	}
	if got := cli.FormatError(err, false); got != expected {
		t.Errorf("unexpected error output\n--- want ---\n%s\n--- got ---\n%s\n--- end ---", expected, got)
	}
}
