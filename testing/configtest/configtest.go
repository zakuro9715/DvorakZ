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

type fixtureKind uint8

const (
	validFixtures fixtureKind = iota
	errorFixtures
	warningFixtures
)

type fixture struct {
	input    string
	env      map[string]string
	expected string
}

type discoveredFixture struct {
	name     string
	path     string
	loadFile bool
}

func commentPrefix(path string) string {
	if strings.EqualFold(filepath.Ext(path), ".toml") {
		return "# "
	}
	return "// "
}

func readFixture(path string) (fixture, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return fixture{}, fmt.Errorf("read fixture %q: %w", path, err)
	}
	prefix := commentPrefix(path)
	marker, envMarker := prefix+"Expected:", prefix+"Env:"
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
	beforeExpected := lines[:divider]
	envDivider := slices.Index(beforeExpected, envMarker)
	var envMap map[string]string
	inputLines := beforeExpected
	if envDivider >= 0 {
		if slices.Contains(beforeExpected[envDivider+1:], envMarker) {
			return fixture{}, fmt.Errorf("%s: duplicate %q marker", path, envMarker)
		}
		var err error
		envMap, err = parseEnvLines(path, prefix, envDivider+2, beforeExpected[envDivider+1:])
		if err != nil {
			return fixture{}, err
		}
		inputLines = beforeExpected[:envDivider]
	}
	var input string
	if len(inputLines) > 0 {
		input = strings.Join(inputLines, "\n") + "\n"
	}
	return fixture{input: input, env: envMap, expected: want}, nil
}

func parseEnvLines(path, prefix string, startLine int, lines []string) (map[string]string, error) {
	envMap := make(map[string]string, len(lines))
	for i, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		comment, ok := strings.CutPrefix(line, prefix)
		if !ok {
			return nil, fmt.Errorf("%s:%d: env line must start with %q", path, startLine+i, prefix)
		}
		key, val, ok := strings.Cut(comment, "=")
		key = strings.TrimSpace(key)
		if !ok || key == "" {
			return nil, fmt.Errorf("%s:%d: env line must be KEY=VALUE", path, startLine+i)
		}
		envMap[key] = val
	}
	return envMap, nil
}

func run(t *testing.T, dir string, kind fixtureKind) error {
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
			case kind == validFixtures:
				err = checkValid(f, contents)
			case f.loadFile:
				err = checkError(f.path, filepath.FromSlash(contents.expected), contents.env, kind)
			default:
				err = checkSingleError(f.path, contents, t.TempDir(), kind)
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
		{pattern: filepath.Join(dir, "*", "*.dvorakz"), loadFile: false},
		{pattern: filepath.Join(dir, "*", "*", "config.toml"), loadFile: true},
		{pattern: filepath.Join(dir, "*", "*", "config.dvk"), loadFile: true},
		{pattern: filepath.Join(dir, "*", "*", "config.dvorakz"), loadFile: true},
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

func envLookupOption(vars map[string]string) parser.Option {
	return parser.WithLookupEnv(func(key string) (string, bool) {
		val, ok := vars[key]
		return val, ok
	})
}

func checkValid(f discoveredFixture, contents fixture) error {
	var cfg config.Config
	var err, warnings error
	opts := []parser.Option{envLookupOption(contents.env), parser.WithWarnings(func(found error) { warnings = found })}
	if f.loadFile {
		cfg, err = parser.LoadFile(f.path, opts...)
	} else {
		format := parser.FormatDVK
		if strings.EqualFold(filepath.Ext(f.path), ".toml") {
			format = parser.FormatTOML
		}
		cfg, err = parser.Parse([]byte(contents.input), format, opts...)
	}
	if err != nil {
		return fmt.Errorf("parse failed: %w", err)
	}
	if warnings != nil {
		return fmt.Errorf("unexpected warnings: %w", warnings)
	}
	if got := diag.FormatConfig(cfg); got != contents.expected {
		return fmt.Errorf("unexpected parsed config\n--- want ---\n%s\n--- got ---\n%s\n--- end ---", contents.expected, got)
	}
	return nil
}

func checkSingleError(path string, contents fixture, tempDir string, kind fixtureKind) error {
	filename := filepath.Base(path)
	configPath := filepath.Join(tempDir, filename)
	if err := os.WriteFile(configPath, []byte(contents.input), 0o600); err != nil {
		return fmt.Errorf("write temp fixture %q: %w", configPath, err)
	}
	want := strings.ReplaceAll(contents.expected, "["+filename+":", "["+configPath+":")
	return checkError(configPath, want, contents.env, kind)
}

func checkError(path, expected string, envVars map[string]string, kind fixtureKind) error {
	var warnings error
	_, err := parser.LoadFile(path, envLookupOption(envVars), parser.WithWarnings(func(found error) { warnings = found }))
	if kind == warningFixtures {
		if err != nil {
			return fmt.Errorf("parse failed: %w", err)
		}
		if warnings == nil {
			return errors.New("parser reported no warnings")
		}
		err = warnings
	}
	if err == nil {
		return errors.New("parser accepted an invalid configuration")
	}
	if got := diag.FormatError(err, false); got != expected {
		return fmt.Errorf("unexpected error output\n--- want ---\n%s\n--- got ---\n%s\n--- end ---", expected, got)
	}
	return nil
}
