// Package behavior runs configuration-backed keyboard behavior tests and benchmarks.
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

	"github.com/zakuro9715/DvorakZ/config/parser"
	"github.com/zakuro9715/DvorakZ/testing/env"
)

const (
	mutationAttempts = 5
	alphabet         = "abcdefghijklmnopqrstuvwxyz0123456789"
)

type fixture struct {
	path   string
	config string
	env    map[string]string
	input  string
	output string
}

func run(t *testing.T, fixtures fs.FS, directories ...string) error {
	t.Helper()

	loaded, err := loadFixtures(fixtures, directories)
	if err != nil {
		return err
	}

	for _, f := range loaded {
		t.Run(f.path, func(t *testing.T) {
			runFixture(env.New(t), f.path, f.config, f.env, f.input, f.output)
			if t.Failed() {
				return
			}
			random := rand.New(rand.NewPCG(1, 2))
			t.Run("mutate-input", func(t *testing.T) {
				runMutation(t, f.path, f.config, f.env, func() (string, string) {
					return mutateEvents(f.input, random), f.output
				})
			})
			t.Run("mutate-output", func(t *testing.T) {
				runMutation(t, f.path, f.config, f.env, func() (string, string) {
					return f.input, mutateEvents(f.output, random)
				})
			})
		})
	}
	return nil
}

func bench(b *testing.B, fixtures fs.FS, directories ...string) error {
	b.Helper()

	loaded, err := loadFixtures(fixtures, directories)
	if err != nil {
		return err
	}

	for _, f := range loaded {
		b.Run(f.path, func(b *testing.B) {
			b.Run("config", func(b *testing.B) {
				envMap := f.env
				env.BenchConfig(b, f.path, []byte(f.config), parser.WithLookupEnv(func(key string) (string, bool) {
					val, ok := envMap[key]
					return val, ok
				}))
			})
			b.Run("keyboard", func(b *testing.B) {
				env.New(b).EnvMap(f.env).ConfigSource(f.path, f.config).Bench(f.input)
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
			if !entry.IsDir() && (path.Ext(entry.Name()) == ".toml" || path.Ext(entry.Name()) == ".dvk") {
				paths = append(paths, path.Join(directory, entry.Name()))
			}
		}
	}
	if len(paths) == 0 {
		return nil, errors.New("no behavior fixtures found")
	}

	loaded := make([]fixture, 0, len(paths))
	for _, fixturePath := range paths {
		data, err := fs.ReadFile(fixtures, fixturePath)
		if err != nil {
			return nil, fmt.Errorf("read behavior fixture %q: %w", fixturePath, err)
		}
		configText, envVars, input, output, err := parseFixture(string(data), path.Ext(fixturePath))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", fixturePath, err)
		}
		loaded = append(loaded, fixture{
			path:   fixturePath,
			config: configText,
			env:    envVars,
			input:  input,
			output: output,
		})
	}
	return loaded, nil
}

func runFixture(environment *env.Environment, path, configText string, envVars map[string]string, input, output string) {
	environment.EnvMap(envVars).ConfigSource(path, configText).Test(input, output)
}

func runMutation(t *testing.T, path, configText string, envVars map[string]string, mutate func() (input, output string)) {
	t.Helper()
	var input, output string
	for range mutationAttempts {
		input, output = mutate()
		recorder := &mismatchRecorder{T: t}
		runFixture(env.New(recorder), path, configText, envVars, input, output)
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
		tokens = append(tokens, splitDSLTokens(line)...)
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

func splitDSLTokens(line string) []string {
	var tokens []string
	var buf strings.Builder
	inQuote := false
	for i := 0; i < len(line); i++ {
		ch := line[i]
		if inQuote {
			buf.WriteByte(ch)
			if ch == '\\' && i+1 < len(line) {
				i++
				buf.WriteByte(line[i])
				continue
			}
			if ch == '"' {
				inQuote = false
			}
			continue
		}
		if ch == '#' {
			break
		}
		switch ch {
		case ' ', '\t', '\r':
			if buf.Len() > 0 {
				tokens = append(tokens, buf.String())
				buf.Reset()
			}
		case '"':
			inQuote = true
			buf.WriteByte(ch)
		default:
			buf.WriteByte(ch)
		}
	}
	if buf.Len() > 0 {
		tokens = append(tokens, buf.String())
	}
	return tokens
}

func parseFixture(text, extension string) (config string, envVars map[string]string, input, output string, err error) {
	commentPrefix := "# "
	if extension == ".dvk" {
		commentPrefix = "// "
	}
	envMarker := commentPrefix + "Env:"
	inputMarker := commentPrefix + "Input:"
	outputMarker := commentPrefix + "Output:"
	var configBuf, inputBuf, outputBuf strings.Builder
	envVars = make(map[string]string)
	section := 0
	seenEnv := false
	for index, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		switch line {
		case envMarker:
			if section != 0 || seenEnv {
				return "", nil, "", "", fmt.Errorf("line %d: unexpected %s marker", index+1, line)
			}
			section, seenEnv = 1, true
			continue
		case inputMarker:
			if section > 1 {
				return "", nil, "", "", fmt.Errorf("line %d: unexpected %s marker", index+1, line)
			}
			section = 2
			continue
		case outputMarker:
			if section != 2 {
				return "", nil, "", "", fmt.Errorf("line %d: unexpected %s marker", index+1, line)
			}
			section = 3
			continue
		}
		if err := appendFixtureLine(index+1, section, line, commentPrefix, envVars, &configBuf, &inputBuf, &outputBuf); err != nil {
			return "", nil, "", "", err
		}
	}
	if section < 3 {
		return "", nil, "", "", fmt.Errorf("expected %q followed by %q", inputMarker, outputMarker)
	}
	if !seenEnv {
		envVars = nil
	}
	return configBuf.String(), envVars, inputBuf.String(), outputBuf.String(), nil
}

func appendFixtureLine(lineNum, section int, line, commentPrefix string, envVars map[string]string, configBuf, inputBuf, outputBuf *strings.Builder) error {
	if section == 1 {
		return parseBehaviorEnvLine(lineNum, line, commentPrefix, envVars)
	}
	if section >= 2 && strings.TrimSpace(line) != "" {
		var ok bool
		line, ok = strings.CutPrefix(line, commentPrefix)
		if !ok {
			return fmt.Errorf("line %d: event DSL lines must start with %q", lineNum, commentPrefix)
		}
	}
	switch section {
	case 0:
		configBuf.WriteString(line)
		configBuf.WriteByte('\n')
	case 2:
		inputBuf.WriteString(line)
		inputBuf.WriteByte('\n')
	case 3:
		outputBuf.WriteString(line)
		outputBuf.WriteByte('\n')
	}
	return nil
}

func parseBehaviorEnvLine(lineNum int, line, commentPrefix string, envVars map[string]string) error {
	if strings.TrimSpace(line) == "" {
		return nil
	}
	comment, ok := strings.CutPrefix(line, commentPrefix)
	if !ok {
		return fmt.Errorf("line %d: env lines must start with %q", lineNum, commentPrefix)
	}
	key, val, ok := strings.Cut(comment, "=")
	key = strings.TrimSpace(key)
	if !ok || key == "" {
		return fmt.Errorf("line %d: env lines must be KEY=VALUE", lineNum)
	}
	envVars[key] = val
	return nil
}
