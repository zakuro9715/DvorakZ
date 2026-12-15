package env

import (
	"slices"
	"testing"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/config/parser"
	"github.com/zakuro9715/DvorakZ/internal/cli"
	"github.com/zakuro9715/DvorakZ/keyboard"
)

type discardOutput struct{}

func (discardOutput) Send(keyboard.Event) error {
	return nil
}

// Bench benchmarks simulating input events described by the DSL.
func (environment *Environment) Bench(input string) *Environment {
	environment.t.Helper()
	b, ok := environment.t.(*testing.B)
	if !ok {
		environment.t.Fatalf("Bench requires *testing.B, got %T", environment.t)
		return environment
	}
	steps := parseInputSteps(b, input)
	if len(steps) == 0 {
		b.Skip("no input events")
		return environment
	}

	k, clock := newBenchmarkKeyboard(b, environment.config, steps)
	b.ReportAllocs()
	for b.Loop() {
		runBenchmarkSteps(b, k, clock, steps)
	}
	return environment
}

func newBenchmarkKeyboard(b *testing.B, cfg config.Config, steps []inputStep) (*keyboard.SimulatedKeyboard, *fakeClock) {
	b.Helper()
	var clock *fakeClock
	var opts []keyboard.OptionFunc
	if slices.ContainsFunc(steps, func(step inputStep) bool { return step.wait > 0 }) {
		clock = newFakeClock(func(msg string) {
			b.Fatal(msg)
		})
		opts = append(opts,
			keyboard.WithAfterFunc(clock.AfterFunc),
			keyboard.WithErrorHandler(func(err error) {
				b.Fatalf("delayed event failed: %v", err)
			}),
		)
	}
	return keyboard.NewSimulatedKeyboard(cfg, discardOutput{}, opts...), clock
}

func runBenchmarkSteps(b *testing.B, k *keyboard.SimulatedKeyboard, clock *fakeClock, steps []inputStep) {
	b.Helper()
	for _, step := range steps {
		if step.wait > 0 {
			clock.Advance(step.wait)
			continue
		}
		for _, ev := range step.events {
			if _, err := k.Handle(ev); err != nil {
				b.Fatalf("simulate event %#v: %v", ev, err)
			}
		}
	}
	if err := k.Reset(); err != nil {
		b.Fatalf("reset keyboard: %v", err)
	}
	if clock != nil {
		clock.Reset()
	}
}

// BenchConfig benchmarks parsing and validating TOML configuration bytes.
// Path is used for diagnostics and resolving relative includes.
func BenchConfig(b *testing.B, path string, data []byte) {
	b.Helper()
	b.ReportAllocs()
	for b.Loop() {
		if _, err := parser.ParseFile(path, data); err != nil {
			b.Fatalf("\n%s", cli.FormatError(err, true))
		}
	}
}
