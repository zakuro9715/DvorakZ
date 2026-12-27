package env

import (
	"testing"
	"time"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/config/diag"
	"github.com/zakuro9715/DvorakZ/config/parser"
	"github.com/zakuro9715/DvorakZ/keyboard"
)

type discardOutput struct{}

func (discardOutput) Send(keyboard.Event) error {
	return nil
}

type discardClipboard struct{}

func (discardClipboard) Read() ([]keyboard.ClipboardItem, error)    { return nil, nil }
func (discardClipboard) Write([]keyboard.ClipboardItem) error       { return nil }
func (discardClipboard) EncodeText(string) []keyboard.ClipboardItem { return nil }
func (discardClipboard) Sequence() uint32                           { return 0 }
func (discardClipboard) Clear() error                               { return nil }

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

	b.ReportAllocs()
	// Batch setup to amortize the timer and allocation counter reads.
	var iterations [64]*keyboard.SimulatedKeyboard
	for i := 0; b.Loop(); i++ {
		slot := i % len(iterations)
		if slot == 0 {
			b.StopTimer()
			for j := range iterations {
				iterations[j] = keyboard.NewSimulatedKeyboard(environment.config, discardOutput{}, keyboard.WithClipboard(discardClipboard{}))
			}
			b.StartTimer()
		}
		runBenchmarkSteps(b, iterations[slot], steps)
	}
	return environment
}

func runBenchmarkSteps(b *testing.B, k *keyboard.SimulatedKeyboard, steps []inputStep) {
	b.Helper()
	var now time.Duration
	for _, step := range steps {
		if step.clip != clipNone {
			continue
		}
		if step.wait > 0 {
			target, ok := addDuration(now, step.wait)
			if !ok {
				b.Fatalf("simulated clock overflow advancing time")
			}
			now = target
			if err := k.Tick(time.Time{}.Add(now)); err != nil {
				b.Fatalf("delayed event failed: %v", err)
			}
			continue
		}
		nowTime := time.Time{}.Add(now)
		if step.focus != (config.Window{}) {
			if err := k.SetApplication(step.focus, nowTime); err != nil {
				b.Fatalf("%s: %v", step.token, err)
			}
			continue
		}
		for _, ev := range step.events {
			if _, err := k.Handle(ev, nowTime); err != nil {
				b.Fatalf("simulate event %#v: %v", ev, err)
			}
		}
	}
	if err := k.ReleaseAll(); err != nil {
		b.Fatalf("release keyboard: %v", err)
	}
}

func benchConfig(b *testing.B, path string, data []byte, opts ...parser.Option) {
	b.Helper()
	b.ReportAllocs()
	for b.Loop() {
		if _, err := parser.ParseFile(path, data, opts...); err != nil {
			b.Fatalf("\n%s", diag.FormatError(err, true))
		}
	}
}
