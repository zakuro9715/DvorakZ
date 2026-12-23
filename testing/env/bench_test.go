package env

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/zakuro9715/DvorakZ/keyboard"
)

func runBench(t *testing.T, fn func(*testing.B)) bool {
	t.Helper()
	var failed bool
	testing.Benchmark(func(b *testing.B) {
		b.Helper()
		defer func() {
			failed = b.Failed()
		}()
		fn(b)
	})
	return failed
}

func TestEnvironmentBench(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		config string
		input  string
	}{
		{
			name:   "remap",
			config: "[global]\nremaps = { a = \"b\" }\n",
			input:  "a",
		},
		{
			name: "delay",
			config: `[global.actions]
delayed = [{ send-keys = "a" }, { delay = "10ms" }, { send-keys = "b" }]

[global.remaps]
1 = "@delayed"
`,
			input: "1 10ms",
		},
		{
			name: "layer-switch",
			config: `[meta]
default = "first"

[global.actions]
to-second = { layer-switch = "second" }

[global.remaps]
1 = "@to-second"

[first.remaps]
a = "b"

[second.remaps]
a = "c"
`,
			input: "1 a",
		},
		{
			name:   "focus",
			config: focusFlushConfig,
			input:  "a focus:firefox.exe a",
		},
		{
			name:   "empty-input",
			config: "",
			input:  "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if runBench(t, func(b *testing.B) {
				b.Helper()
				Config(b, tt.config).Bench(tt.input)
			}) {
				t.Fatalf("Bench(%q) failed", tt.name)
			}
		})
	}
}

func TestEnvironmentBenchRequiresTestingB(t *testing.T) {
	t.Parallel()

	tester := new(mockTestingT)
	tester.On("Helper").Maybe()
	tester.On("Fatalf", "Bench requires *testing.B, got %T", []any{tester}).Once()

	New(tester).Bench("a")
	tester.AssertExpectations(t)
}

func TestEnvironmentBenchClockOverflow(t *testing.T) {
	t.Parallel()

	if !runBench(t, func(b *testing.B) {
		b.Helper()
		New(b).Bench("2562047h47m16.854775807s 1ns")
	}) {
		t.Fatal("Bench succeeded after simulated clock overflow")
	}
}

func TestBenchmarkKeyboardDelayWithoutWait(t *testing.T) {
	t.Parallel()

	if runBench(t, func(b *testing.B) {
		b.Helper()
		cfg := Config(b, `[global.actions]
delayed = [{ send-keys = "a" }, { delay = "10ms" }, { send-keys = "b" }]

[global.remaps]
1 = "@delayed"
`).config
		k := keyboard.NewSimulatedKeyboard(cfg, discardOutput{})
		for _, step := range parseInputSteps(b, "1") {
			for _, event := range step.events {
				if _, err := k.Handle(event, time.Time{}); err != nil {
					b.Fatal(err)
				}
			}
		}
		if _, ok := k.NextDeadline(); !ok {
			b.Fatal("expected a pending delay at time zero")
		}
		runBenchmarkSteps(b, k, nil)
		if _, ok := k.NextDeadline(); ok {
			b.Fatal("expected the pending delay to be cleared between iterations")
		}
	}) {
		t.Fatal("benchmark keyboard did not reset the simulated delay")
	}
}

func TestRunBenchmarkStepsOutputError(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		config string
		input  string
	}{
		{name: "focus", config: focusFlushConfig, input: "a focus:firefox.exe"},
		{name: "handle release", config: "[global.remaps]\na = 'b'\n", input: "a"},
		{name: "reset held key", config: "[global.remaps]\na = 'b'\n", input: "a:down"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if !runBench(t, func(b *testing.B) {
				b.Helper()
				cfg := Config(b, tt.config).config
				steps := parseInputSteps(b, tt.input)
				k := keyboard.NewSimulatedKeyboard(cfg, failOnRelease{})
				runBenchmarkSteps(b, k, steps)
			}) {
				t.Fatal("runBenchmarkSteps succeeded after output failed")
			}
		})
	}
}

func TestBenchConfig(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	includedPath := filepath.Join(dir, "included.toml")
	if err := os.WriteFile(includedPath, []byte("[global]\nremaps = { a = \"b\" }\n"), 0o600); err != nil {
		t.Fatalf("write included config: %v", err)
	}
	configPath := filepath.Join(dir, "config.toml")

	tests := []struct {
		name     string
		path     string
		data     []byte
		wantFail bool
	}{
		{
			name: "valid",
			path: "case.toml",
			data: []byte("[global]\nremaps = { a = \"b\" }\n"),
		},
		{
			name: "include",
			path: configPath,
			data: []byte("include = \"included.toml\"\n"),
		},
		{
			name:     "invalid syntax",
			path:     "case.toml",
			data:     []byte("[global\n"),
			wantFail: true,
		},
		{
			name:     "invalid config",
			path:     "case.toml",
			data:     []byte("[global]\nremaps = { a = 2 }\n"),
			wantFail: true,
		},
		{
			name:     "missing include",
			path:     configPath,
			data:     []byte("include = \"missing.toml\"\n"),
			wantFail: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			gotFail := runBench(t, func(b *testing.B) {
				b.Helper()
				BenchConfig(b, tt.path, tt.data)
			})
			if gotFail != tt.wantFail {
				t.Fatalf("failed = %t, want %t", gotFail, tt.wantFail)
			}
		})
	}
}
