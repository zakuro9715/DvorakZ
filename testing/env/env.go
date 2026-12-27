// Package env provides helpers for testing and benchmarking keyboard configurations.
//
// Create an Environment with New, configure it with Config or LoadConfig,
// and use the event DSL with Simulate, Expect, Test, or Bench.
package env

import (
	"maps"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/keyboard"
	"github.com/zakuro9715/DvorakZ/keys"
	"github.com/zakuro9715/DvorakZ/testing/diff"
	"github.com/zakuro9715/DvorakZ/testing/internal/dsl"
)

// Environment applies keyboard events to a simulated keyboard and records its output.
type Environment struct {
	t           testingT
	now         time.Duration
	output      *recordingOutput
	clipboard   *recordingClipboard
	keyboard    *keyboard.SimulatedKeyboard
	config      config.Config
	formatter   *diff.Formatter
	color       bool
	exited      bool
	hasEnv      bool
	envVars     map[string]string
	inputEvents []keyboard.Event
	inputTokens []sourceToken
}

type testingT interface {
	Helper()
	Fatalf(string, ...any)
	Errorf(string, ...any)
}

func addDuration(base, delta time.Duration) (time.Duration, bool) {
	if delta > 0 && base > math.MaxInt64-delta {
		return 0, false
	}
	return base + delta, true
}

func newEnvironment(t testingT) *Environment {
	t.Helper()
	output := new(recordingOutput)
	clip := &recordingClipboard{output: output}
	return &Environment{
		t:         t,
		color:     true,
		output:    output,
		clipboard: clip,
		formatter: diff.NewFormatter(),
		keyboard:  keyboard.NewSimulatedKeyboard(config.Config{}, output, keyboard.WithClipboard(clip)),
	}
}

// Advance moves the simulated clock forward by d, executing due delayed actions until exit.
func (environment *Environment) Advance(d time.Duration) *Environment {
	environment.t.Helper()
	if environment.exited || d <= 0 {
		return environment
	}
	target, ok := addDuration(environment.now, d)
	if !ok {
		environment.t.Fatalf("simulated clock overflow advancing time")
		return environment
	}
	environment.now = target
	if err := environment.keyboard.Tick(time.Time{}.Add(target)); err != nil {
		environment.t.Fatalf("delayed event failed: %v", err)
	}
	environment.finishIfRequested()
	return environment
}

// DisableColor disables ANSI colors in diffs and configuration diagnostics.
func (environment *Environment) DisableColor() *Environment {
	environment.t.Helper()
	environment.formatter.DisableColor()
	environment.color = false
	return environment
}

// Env sets a single environment variable for subsequent configuration parsing.
func (environment *Environment) Env(key, value string) *Environment {
	environment.t.Helper()
	environment.hasEnv = true
	if environment.envVars == nil {
		environment.envVars = make(map[string]string)
	}
	environment.envVars[key] = value
	return environment
}

// EnvMap replaces the simulated environment variables for subsequent configuration parsing.
func (environment *Environment) EnvMap(vars map[string]string) *Environment {
	environment.t.Helper()
	environment.hasEnv = true
	environment.envVars = maps.Clone(vars)
	return environment
}

// Simulate sends input events described by the DSL to the simulated keyboard until exit.
func (environment *Environment) Simulate(text string) *Environment {
	environment.t.Helper()
	if environment.exited {
		return environment
	}
	_ = slices.ContainsFunc(parseInputSteps(environment.t, text), environment.simulateStep)
	return environment
}

func (environment *Environment) simulateStep(step inputStep) bool {
	environment.t.Helper()
	if step.clip == clipSet {
		environment.clipboard.set(environment.clipboard.EncodeText(step.clipText))
		return false
	}
	if step.clip == clipClear {
		environment.clipboard.set(nil)
		return false
	}
	if step.wait > 0 {
		environment.Advance(step.wait)
		return environment.exited
	}
	now := time.Time{}.Add(environment.now)
	if step.focus != (config.Window{}) {
		if err := environment.keyboard.SetApplication(step.focus, now); err != nil {
			environment.t.Fatalf("%s: %v", step.token, err)
		}
		return environment.finishIfRequested()
	}
	start := len(environment.inputEvents)
	for _, event := range step.events {
		environment.inputEvents = append(environment.inputEvents, event)
		handled, err := environment.keyboard.Handle(event, now)
		if err != nil {
			environment.t.Fatalf("simulate event %#v: %v", event, err)
		}
		if handled == keyboard.PassThrough {
			if err := environment.output.Send(event); err != nil {
				environment.t.Fatalf("record passthrough event %#v: %v", event, err)
			}
		}
		if environment.finishIfRequested() {
			return true
		}
	}
	environment.inputTokens = append(environment.inputTokens, sourceToken{
		text:  step.token,
		start: start,
		end:   len(environment.inputEvents),
	})
	return false
}

func (environment *Environment) finishIfRequested() bool {
	environment.t.Helper()
	select {
	case <-environment.keyboard.ExitRequested():
		environment.exited = true
		start := len(environment.output.events)
		if err := environment.keyboard.ReleaseAll(); err != nil {
			environment.t.Fatalf("release keys on exit: %v", err)
		}
		// ReleaseAll restores the clipboard before it releases keys.
		released := environment.output.events[start:]
		for len(released) > 0 && released[0].clip != clipNone {
			released = released[1:]
		}
		// It does not guarantee an order for the remaining held keys.
		slices.SortFunc(released, func(a, b recordedEvent) int {
			return strings.Compare(keys.Name(a.keyEvent.Key), keys.Name(b.keyEvent.Key))
		})
		return true
	default:
		return false
	}
}

// Test simulates input events and checks the recorded output.
func (environment *Environment) Test(input, expected string) *Environment {
	environment.t.Helper()
	return environment.Simulate(input).expect(expected)
}

// Expect checks that recorded events and exit status match the output DSL.
func (environment *Environment) Expect(text string) {
	environment.t.Helper()
	environment.expect(text)
}

func (environment *Environment) expect(text string) *Environment {
	want, wantExit := parseExpectedOutput(environment.t, text)
	if environment.exited != wantExit || !slices.Equal(environment.output.events, want) {
		actual := formatEvents(environment.output.events, environment.inputEvents, environment.inputTokens)
		if environment.exited {
			actual = strings.TrimSpace(actual + " " + exitToken)
		}
		difference := environment.formatter.FormatUnified(dsl.StripComments(text), actual)
		environment.t.Errorf("output events mismatch:\n%s", difference)
	}

	return environment
}

func (environment *Environment) replaceConfig(loaded config.Config) {
	environment.t.Helper()
	environment.config = loaded
	environment.keyboard.ReplaceConfig(loaded)
	environment.output.events = nil
	environment.clipboard.set(nil)
	environment.inputTokens = nil
	environment.inputEvents = nil
}

type recordingOutput struct {
	events []recordedEvent
}

func (output *recordingOutput) Send(event keyboard.Event) error {
	output.events = append(output.events, recordedEvent{keyEvent: event})
	return nil
}

type recordingClipboard struct {
	output   *recordingOutput
	items    []keyboard.ClipboardItem
	sequence uint32
}

func (c *recordingClipboard) Read() ([]keyboard.ClipboardItem, error) {
	return c.items, nil
}

func (c *recordingClipboard) Write(items []keyboard.ClipboardItem) error {
	c.set(items)
	c.output.events = append(c.output.events, recordedEvent{clip: clipSet, clipText: string(items[0].Data)})
	return nil
}

func (c *recordingClipboard) EncodeText(text string) []keyboard.ClipboardItem {
	return []keyboard.ClipboardItem{{Data: []byte(text)}}
}

func (c *recordingClipboard) Sequence() uint32 { return c.sequence }

func (c *recordingClipboard) set(items []keyboard.ClipboardItem) {
	c.items = items
	c.sequence++
}

func (c *recordingClipboard) Clear() error {
	c.set(nil)
	c.output.events = append(c.output.events, recordedEvent{clip: clipClear})
	return nil
}
