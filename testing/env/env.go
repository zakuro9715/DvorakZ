// Package env provides helpers for testing keyboard configurations.
//
// Create an Environment with New, configure it with Config or LoadConfig,
// and use the event DSL with Simulate, Expect, or Test.
package env

import (
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"time"

	"github.com/zakuro9715/DvorakZ/internal/cli"
	"github.com/zakuro9715/DvorakZ/internal/config"
	"github.com/zakuro9715/DvorakZ/internal/config/parser"
	"github.com/zakuro9715/DvorakZ/internal/keyboard"
	"github.com/zakuro9715/DvorakZ/internal/keys"
	"github.com/zakuro9715/DvorakZ/testing/diff"
)

// Environment applies keyboard events to a simulated keyboard and records its output.
type Environment struct {
	t           testingT
	clock       *fakeClock
	output      *recordingOutput
	keyboard    *keyboard.SimulatedKeyboard
	formatter   *diff.Formatter
	color       bool
	inputEvents []keyboard.Event
	inputTokens []sourceToken
}

type testingT interface {
	Helper()
	Fatalf(string, ...any)
	Errorf(string, ...any)
}

// New returns a new testing environment with an empty configuration.
func New(t testingT) *Environment {
	t.Helper()
	clock := newFakeClock(func(msg string) {
		t.Fatalf("%s", msg)
	})
	output := new(recordingOutput)
	environment := &Environment{
		t:         t,
		clock:     clock,
		color:     true,
		output:    output,
		formatter: diff.NewFormatter(),
		keyboard: keyboard.NewSimulatedKeyboard(
			config.Config{},
			output,
			keyboard.WithAfterFunc(clock.AfterFunc),
			keyboard.WithErrorHandler(func(err error) {
				t.Fatalf("delayed event failed: %v", err)
			}),
		),
	}
	return environment
}

// Advance moves the simulated clock forward by d, executing due delayed actions.
func (environment *Environment) Advance(d time.Duration) *Environment {
	environment.t.Helper()
	environment.clock.Advance(d)
	return environment
}

// DisableColor disables ANSI colors in diffs and configuration diagnostics.
func (environment *Environment) DisableColor() *Environment {
	environment.t.Helper()
	environment.formatter.DisableColor()
	environment.color = false
	return environment
}

// Config configures the environment from TOML text.
func Config(t testingT, text string) *Environment {
	t.Helper()
	return New(t).Config(text)
}

// Config configures the environment from TOML text.
func (environment *Environment) Config(text string) *Environment {
	environment.t.Helper()
	return environment.ConfigSource("<input>", text)
}

// ConfigSource configures the environment from TOML text and names its source in diagnostics.
func (environment *Environment) ConfigSource(path, text string) *Environment {
	environment.t.Helper()
	loaded, err := parser.ParseFile(path, []byte(text))
	if err != nil {
		environment.t.Fatalf("\n%s", cli.FormatError(err, environment.color))
	}
	environment.replaceConfig(loaded)
	return environment
}

// LoadConfig configures the environment from a file relative to the calling test source.
func LoadConfig(t testingT, path string) *Environment {
	t.Helper()
	return New(t).loadConfig(path, 2)
}

// LoadConfig configures the environment from a file relative to the calling test source.
func (environment *Environment) LoadConfig(path string) *Environment {
	environment.t.Helper()
	return environment.loadConfig(path, 2)
}

func (environment *Environment) loadConfig(path string, callerSkip int) *Environment {
	environment.t.Helper()
	_, file, _, ok := runtime.Caller(callerSkip)
	if !ok {
		environment.t.Fatalf("locate test source for config %q", path)
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(filepath.Dir(file), path)
	}
	path = filepath.ToSlash(path)
	loaded, err := parser.LoadFile(path)
	if err != nil {
		environment.t.Fatalf("\n%s", cli.FormatError(err, environment.color))
	}
	environment.replaceConfig(loaded)
	return environment
}

// Simulate sends input events described by the DSL to the simulated keyboard.
func (environment *Environment) Simulate(text string) *Environment {
	environment.t.Helper()
	for _, step := range parseInputSteps(environment.t, text) {
		if step.wait > 0 {
			environment.clock.Advance(step.wait)
			continue
		}
		start := len(environment.inputEvents)
		environment.inputEvents = append(environment.inputEvents, step.events...)
		environment.inputTokens = append(environment.inputTokens, sourceToken{
			text:  step.token,
			start: start,
			end:   len(environment.inputEvents),
		})
		for _, event := range step.events {
			handled, err := environment.keyboard.Handle(event)
			if err != nil {
				environment.t.Fatalf("simulate event %#v: %v", event, err)
			}
			if handled == keyboard.PassThrough {
				if err := environment.output.Send(event); err != nil {
					environment.t.Fatalf("record passthrough event %#v: %v", event, err)
				}
			}
		}
	}
	return environment
}

// Test simulates input events and checks the recorded output.
func (environment *Environment) Test(input, expected string) *Environment {
	environment.t.Helper()
	return environment.Simulate(input).expect(expected)
}

// Expect checks that the recorded output matches events described by the DSL.
func (environment *Environment) Expect(text string) {
	environment.t.Helper()
	environment.expect(text)
}

func (environment *Environment) expect(text string) *Environment {
	want := parseEvents(environment.t, text)
	if !reflect.DeepEqual(environment.output.events, want) {
		difference := environment.formatter.FormatUnified(
			stripComments(text),
			formatEvents(environment.output.events, environment.inputEvents, environment.inputTokens),
		)
		environment.t.Errorf("output events mismatch:\n%s", difference)
	}

	return environment
}

func (environment *Environment) replaceConfig(loaded config.Config) {
	environment.t.Helper()
	environment.keyboard.ReplaceConfig(loaded)
	environment.output.events = nil
	environment.inputTokens = nil
	environment.inputEvents = nil
}

type recordingOutput struct {
	events []keyboard.Event
}

func (output *recordingOutput) Send(event keyboard.Event) error {
	output.events = append(output.events, event)
	return nil
}

func formatEvents(events, sourceEvents []keyboard.Event, sourceTokens []sourceToken) string {
	tokens := make([]string, 0, len(events))
	sourceIndex := 0
	for index := 0; index < len(events); index++ {
		for sourceIndex < len(sourceTokens) && sourceTokens[sourceIndex].start < index {
			sourceIndex++
		}
		if sourceIndex < len(sourceTokens) && sourceTokens[sourceIndex].start == index {
			token := sourceTokens[sourceIndex]
			length := token.end - token.start
			if index+length <= len(events) &&
				reflect.DeepEqual(events[index:index+length], sourceEvents[token.start:token.end]) {
				tokens = append(tokens, token.text)
				index += length - 1
				continue
			}
		}

		event := events[index]
		key := keys.Name(event.Key)
		length := eventTokenLength(events, index)
		switch {
		case length == 2:
			tokens = append(tokens, key)
			index += length - 1
		case event.Kind == keyboard.Release:
			tokens = append(tokens, key+":up")
		default:
			tokens = append(tokens, key+":down")
		}
	}
	return strings.Join(tokens, " ")
}

func eventTokenLength(events []keyboard.Event, index int) int {
	if index+1 < len(events) &&
		events[index].Kind != keyboard.Release &&
		events[index+1].Key == events[index].Key &&
		events[index+1].Kind == keyboard.Release {
		return 2
	}
	return 1
}
