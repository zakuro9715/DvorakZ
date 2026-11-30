package tests

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zakuro9715/DvorakZ/testing/env"
)

func TestConfigAndBehavior(t *testing.T) {
	paths, err := filepath.Glob("*.toml")
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) == 0 {
		t.Fatal("no TOML fixtures found")
	}
	for _, path := range paths {
		t.Run(path, func(t *testing.T) {
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			config, input, output := readBehaviorFixture(t, string(data))

			env.Config(t, config).Test(input, output)
		})
	}
}

func readBehaviorFixture(t *testing.T, text string) (config, input, output string) {
	t.Helper()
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
			t.Fatalf("line %d: unexpected %s marker", index+1, line)
		}
		if section > 0 && strings.TrimSpace(line) != "" {
			var ok bool
			line, ok = strings.CutPrefix(line, "# ")
			if !ok {
				t.Fatalf("line %d: event DSL lines must start with %q", index+1, "# ")
			}
		}
		sections[section].WriteString(line)
		sections[section].WriteByte('\n')
	}
	if section < 2 {
		t.Fatalf("expected %q followed by %q", inputMarker, outputMarker)
	}
	return sections[0].String(), sections[1].String(), sections[2].String()
}
