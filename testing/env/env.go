// Package env provides helpers for testing keyboard configurations.
//
// Create an Environment with New, configure it with Config or LoadConfig,
// and use the event DSL with Simulate, Expect, or Test.
package env

import (
	"slices"
	"time"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/keyboard"
	"github.com/zakuro9715/DvorakZ/testing/diff"
)

// Environment applies keyboard events to a simulated keyboard and records its output.
type Environment struct {
	t           testingT
	clock       *fakeClock
	output      *recordingOutput
	keyboard    *keyboard.SimulatedKeyboard
	config      config.Config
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
	if !slices.Equal(environment.output.events, want) {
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
	environment.config = loaded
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
