// Package behavior runs TOML-backed keyboard behavior tests.
//
// Each fixture contains a DvorakZ configuration followed by commented Input
// and Output sections using the event DSL from package env.
package behavior

import (
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"testing"

	"github.com/zakuro9715/DvorakZ/testing/env"
)

// Run discovers TOML fixtures in fixtures and runs each fixture as a subtest.
//
// Fixtures must contain an "# Input:" marker followed by an "# Output:"
// marker. Non-empty lines in either section must start with "# ".
func Run(t *testing.T, fixtures fs.FS) error {
	t.Helper()

	entries, err := fs.ReadDir(fixtures, ".")
	if err != nil {
		return fmt.Errorf("find behavior fixtures: %w", err)
	}
	paths := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		if strings.HasSuffix(entry.Name(), ".toml") {
			paths = append(paths, entry.Name())
		}
	}
	if len(paths) == 0 {
		return errors.New("no TOML fixtures found")
	}

	for _, path := range paths {
		data, err := fs.ReadFile(fixtures, path)
		if err != nil {
			return fmt.Errorf("read behavior fixture %q: %w", path, err)
		}
		configText, input, output, err := parseFixture(string(data))
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}

		t.Run(path, func(t *testing.T) {
			runFixture(env.New(t), path, configText, input, output)
		})
	}
	return nil
}

func runFixture(environment *env.Environment, path, configText, input, output string) {
	environment.ConfigSource(path, configText).Test(input, output)
}

func parseFixture(text string) (config, input, output string, err error) {
	const (
		inputMarker  = "# Input:"
		outputMarker = "# Output:"
	)
	var sections [3]strings.Builder
	section := 0
	for index, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		switch line {
		case inputMarker, outputMarker:
			if (section == 0 && line == inputMarker) || (section == 1 && line == outputMarker) {
				section++
				continue
			}
			return "", "", "", fmt.Errorf("line %d: unexpected %s marker", index+1, line)
		}
		if section > 0 && strings.TrimSpace(line) != "" {
			var ok bool
			line, ok = strings.CutPrefix(line, "# ")
			if !ok {
				return "", "", "", fmt.Errorf("line %d: event DSL lines must start with %q", index+1, "# ")
			}
		}
		sections[section].WriteString(line)
		sections[section].WriteByte('\n')
	}
	if section < 2 {
		return "", "", "", fmt.Errorf("expected %q followed by %q", inputMarker, outputMarker)
	}
	return sections[0].String(), sections[1].String(), sections[2].String(), nil
}
