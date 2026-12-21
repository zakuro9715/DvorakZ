// Package behavior runs TOML-backed keyboard behavior tests and benchmarks.
//
// Each fixture contains a DvorakZ configuration followed by commented Input
// and Output sections using the event DSL from package env.
package behavior

import (
	"errors"
	"fmt"
	"io/fs"
	"math/rand/v2"
	"path"
	"strings"
	"testing"

	"github.com/zakuro9715/DvorakZ/testing/env"
)

const (
	mutationAttempts = 5
	alphabet         = "abcdefghijklmnopqrstuvwxyz0123456789"
)

type fixture struct {
	path   string
	config string
	input  string
	output string
}

// Run discovers TOML fixtures in fixtures and runs each fixture as a subtest.
//
// Directories select where to look for fixtures. The default is the root.
//
// Fixtures must contain an "# Input:" marker followed by an "# Output:"
// marker. Non-empty lines in either section must start with "# ".
// Passing fixtures must detect a mismatch within five mutations each of the input and output.
func Run(t *testing.T, fixtures fs.FS, directories ...string) error {
	t.Helper()

	loaded, err := loadFixtures(fixtures, directories)
	if err != nil {
		return err
	}

	for _, f := range loaded {
		t.Run(f.path, func(t *testing.T) {
			runFixture(env.New(t), f.path, f.config, f.input, f.output)
			if t.Failed() {
				return
			}
			random := rand.New(rand.NewPCG(1, 2))
			t.Run("mutate-input", func(t *testing.T) {
				runMutation(t, f.path, f.config, func() (string, string) {
					return mutateEvents(f.input, random), f.output
				})
			})
			t.Run("mutate-output", func(t *testing.T) {
				runMutation(t, f.path, f.config, func() (string, string) {
					return f.input, mutateEvents(f.output, random)
				})
			})
		})
	}
	return nil
}

// Bench discovers TOML fixtures in fixtures and benchmarks configuration parsing
// and keyboard event handling for each fixture as sub-benchmarks.
// Directories select where to look for fixtures. The default is the root.
func Bench(b *testing.B, fixtures fs.FS, directories ...string) error {
	b.Helper()

	loaded, err := loadFixtures(fixtures, directories)
	if err != nil {
		return err
	}

	for _, f := range loaded {
		b.Run(f.path, func(b *testing.B) {
			b.Run("config", func(b *testing.B) {
				env.BenchConfig(b, f.path, []byte(f.config))
			})
			b.Run("keyboard", func(b *testing.B) {
				env.New(b).ConfigSource(f.path, f.config).Bench(f.input)
			})
		})
	}
	return nil
}

func loadFixtures(fixtures fs.FS, directories []string) ([]fixture, error) {
	if len(directories) == 0 {
		directories = []string{"."}
	}
	var paths []string
	for _, directory := range directories {
		entries, err := fs.ReadDir(fixtures, directory)
		if err != nil {
			return nil, fmt.Errorf("find behavior fixtures: %w", err)
		}
		for _, entry := range entries {
			if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".toml") {
				paths = append(paths, path.Join(directory, entry.Name()))
			}
		}
	}
	if len(paths) == 0 {
		return nil, errors.New("no TOML fixtures found")
	}

	loaded := make([]fixture, 0, len(paths))
	for _, path := range paths {
		data, err := fs.ReadFile(fixtures, path)
		if err != nil {
			return nil, fmt.Errorf("read behavior fixture %q: %w", path, err)
		}
		configText, input, output, err := parseFixture(string(data))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		loaded = append(loaded, fixture{
			path:   path,
			config: configText,
			input:  input,
			output: output,
		})
	}
	return loaded, nil
}

func runFixture(environment *env.Environment, path, configText, input, output string) {
	environment.ConfigSource(path, configText).Test(input, output)
}

func runMutation(t *testing.T, path, configText string, mutate func() (input, output string)) {
	t.Helper()
	var input, output string
	for range mutationAttempts {
		input, output = mutate()
		recorder := &mismatchRecorder{T: t}
		runFixture(env.New(recorder), path, configText, input, output)
		if recorder.mismatch {
			return
		}
	}
	t.Errorf("all %d mutations matched expected output (last input %q, expected output %q)", mutationAttempts, input, output)
}

// Environment reports output mismatches with Errorf and setup failures with Fatalf.
type mismatchRecorder struct {
	*testing.T
	mismatch bool
}

func (recorder *mismatchRecorder) Errorf(string, ...any) {
	recorder.mismatch = true
}

func mutateEvents(events string, random *rand.Rand) string {
	var tokens []string
	for line := range strings.SplitSeq(events, "\n") {
		content, _, _ := strings.Cut(line, "#")
		tokens = append(tokens, strings.Fields(content)...)
	}

	if len(tokens) == 0 {
		return string(alphabet[random.IntN(len(alphabet))])
	}
	index := random.IntN(len(tokens))
	choices := alphabet
	if len(tokens[index]) == 1 {
		choices = strings.Replace(alphabet, tokens[index], "", 1)
	}
	tokens[index] = string(choices[random.IntN(len(choices))])
	return strings.Join(tokens, " ")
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
