package dvk

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/config/diag"
)

const expectedMarker = "# Expected:"

type fixture struct {
	input    string
	expected string
}

type discoveredFixture struct {
	name     string
	path     string
	loadFile bool
}

func TestValidFixtures(t *testing.T) {
	t.Parallel()
	runFixtures(t, filepath.Join("testdata", "valid"), false)
}

func TestErrorFixtures(t *testing.T) {
	t.Parallel()
	runFixtures(t, filepath.Join("testdata", "errors"), true)
}

func runFixtures(t *testing.T, dir string, wantError bool) {
	t.Helper()
	fixtures, err := discoverFixtures(dir)
	require.NoError(t, err)
	for _, f := range fixtures {
		t.Run(f.name, func(t *testing.T) {
			t.Parallel()
			contents, err := readFixture(f.path)
			require.NoError(t, err)
			switch {
			case !wantError:
				checkValidFixture(t, f, contents)
			case f.loadFile:
				checkErrorFixture(t, f.path, filepath.FromSlash(contents.expected))
			default:
				checkSingleErrorFixture(t, f.path, contents)
			}
		})
	}
}

func discoverFixtures(dir string) ([]discoveredFixture, error) {
	prefix := filepath.ToSlash(filepath.Clean(dir)) + "/"
	specs := [...]struct {
		pattern  string
		loadFile bool
	}{
		{pattern: filepath.Join(dir, "*", "*.dvk"), loadFile: false},
		{pattern: filepath.Join(dir, "*", "*", "config.dvk"), loadFile: true},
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
		return nil, fmt.Errorf("no DVK fixtures found under %q", dir)
	}
	return fixtures, nil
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

func checkValidFixture(t *testing.T, f discoveredFixture, contents fixture) {
	t.Helper()
	var cfg config.Config
	var err error
	if f.loadFile {
		cfg, err = LoadFile(f.path)
	} else {
		cfg, err = Parse([]byte(contents.input))
	}
	require.NoError(t, err)
	assert.Equal(t, contents.expected, diag.FormatConfig(cfg))
}

func checkSingleErrorFixture(t *testing.T, path string, contents fixture) {
	t.Helper()
	filename := filepath.Base(path)
	configPath := filepath.Join(t.TempDir(), filename)
	require.NoError(t, os.WriteFile(configPath, []byte(contents.input), 0o600))
	want := strings.ReplaceAll(contents.expected, "["+filename+":", "["+configPath+":")
	checkErrorFixture(t, configPath, want)
}

func checkErrorFixture(t *testing.T, path, expected string) {
	t.Helper()
	_, err := LoadFile(path)
	require.Error(t, err)
	assert.Equal(t, expected, diag.FormatError(err, false))
}
