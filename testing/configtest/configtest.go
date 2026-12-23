// Package configtest runs configuration parsing and error fixtures.
package configtest

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/config/diag"
	"github.com/zakuro9715/DvorakZ/config/parser"
)

type fixture struct {
	input    string
	expected string
}

type discoveredFixture struct {
	name     string
	path     string
	loadFile bool
}

func expectedCommentSyntax(path string) (marker, prefix string) {
	if strings.EqualFold(filepath.Ext(path), ".toml") {
		return "# Expected:", "# "
	}
	return "// Expected:", "// "
}

func readFixture(path string) (fixture, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return fixture{}, fmt.Errorf("read fixture %q: %w", path, err)
	}
	marker, prefix := expectedCommentSyntax(path)
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	divider := slices.Index(lines, marker)
	if divider < 0 {
		return fixture{}, fmt.Errorf("%s: missing %q marker", path, marker)
	}
	expected := lines[divider+1:]
	if slices.Contains(expected, marker) {
		return fixture{}, fmt.Errorf("%s: duplicate %q marker", path, marker)
	}
	for i, line := range expected {
		comment, ok := strings.CutPrefix(line, prefix)
		if !ok {
			return fixture{}, fmt.Errorf("%s:%d: expected line must start with %q", path, divider+i+2, prefix)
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

func run(t *testing.T, dir string, wantError bool) error {
	t.Helper()
	fixtures, err := discoverFixtures(dir)
	if err != nil {
		return err
	}
	for _, f := range fixtures {
		t.Run(f.name, func(t *testing.T) {
			t.Parallel()
			contents, err := readFixture(f.path)
			if err != nil {
				t.Fatal(err)
			}
			switch {
			case !wantError:
				err = checkValid(f, contents)
			case f.loadFile:
				err = checkError(f.path, filepath.FromSlash(contents.expected))
			default:
				err = checkSingleError(f.path, contents, t.TempDir())
			}
			if err != nil {
				t.Fatal(err)
			}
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
		{pattern: filepath.Join(dir, "*", "*.dvk"), loadFile: false},
		{pattern: filepath.Join(dir, "*", "*", "config.toml"), loadFile: true},
		{pattern: filepath.Join(dir, "*", "*", "config.dvk"), loadFile: true},
	}

	var fixtures []discoveredFixture
	for _, spec := range specs {
		paths, err := filepath.Glob(spec.pattern)
		if err != nil {
			return nil, fmt.Errorf("find fixtures %q: %w", spec.pattern, err)
		}
		for _, path := range paths {
			fixtures = append(fixtures, discoveredFixture{
				name:     strings.TrimPrefix(filepath.ToSlash(path), prefix),
				path:     path,
				loadFile: spec.loadFile,
			})
		}
	}
	if len(fixtures) == 0 {
		return nil, fmt.Errorf("no config fixtures found under %q", dir)
	}
	return fixtures, nil
}

func checkValid(f discoveredFixture, contents fixture) error {
	var cfg config.Config
	var err error
	if f.loadFile {
		cfg, err = parser.LoadFile(f.path)
	} else {
		format := parser.FormatDVK
		if strings.EqualFold(filepath.Ext(f.path), ".toml") {
			format = parser.FormatTOML
		}
		cfg, err = parser.Parse([]byte(contents.input), format)
	}
	if err != nil {
		return fmt.Errorf("parse failed: %w", err)
	}
	if got := diag.FormatConfig(cfg); got != contents.expected {
		return fmt.Errorf("unexpected parsed config\n--- want ---\n%s\n--- got ---\n%s\n--- end ---", contents.expected, got)
	}
	return nil
}

func checkSingleError(path string, contents fixture, tempDir string) error {
	filename := filepath.Base(path)
	configPath := filepath.Join(tempDir, filename)
	if err := os.WriteFile(configPath, []byte(contents.input), 0o600); err != nil {
		return fmt.Errorf("write temp fixture %q: %w", configPath, err)
	}
	want := strings.ReplaceAll(contents.expected, "["+filename+":", "["+configPath+":")
	return checkError(configPath, want)
}

func checkError(path, expected string) error {
	_, err := parser.LoadFile(path)
	if err == nil {
		return errors.New("parser accepted an invalid configuration")
	}
	if got := diag.FormatError(err, false); got != expected {
		return fmt.Errorf("unexpected error output\n--- want ---\n%s\n--- got ---\n%s\n--- end ---", expected, got)
	}
	return nil
}
