package env

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
)

func TestEnvironmentSimulatesRemapsAndDSL(t *testing.T) {
	New(t).
		Config(`
[global]
remaps = { a = "b", "0" = "c" }
`).
		Simulate(`
# ordinary keys expand to down and up
a 0x0B:down 0x0B:up
`).
		Expect("b c:down c:up")
}

func TestPackageHelpers(t *testing.T) {
	Config(t, `
[global]
remaps = { a = "b" }
`).Test("a", "b")

	LoadConfig(t, "testdata/config.toml").Test("a", "b")
}

func TestEnvironmentSimulatesModifierDSL(t *testing.T) {
	New(t).Test("C-a C-S-M-0x30 C-- browser-back", `
ctrl:down a ctrl:up
ctrl:down shift:down alt:down b alt:up shift:up ctrl:up
ctrl:down minus ctrl:up browser-back
`)
	New(t).Test("ctrl:down a ctrl:up", "C-a")
}

func TestEnvironmentSimulatesActions(t *testing.T) {
	New(t).
		Config(`
[global]
remaps = { a = "@emit", b = "@disabled" }

[global.actions]
emit = { send-keys = ["ctrl", "c"] }
disabled = { noop = [] }
`).
		Simulate("a b").
		Expect("ctrl c")
}

func TestEnvironmentSimulatesRepeatedPress(t *testing.T) {
	New(t).
		Simulate("a:down a:down").
		Expect("a:down a:down")
}

func TestEnvironmentLoadsConfigRelativeToTestSource(t *testing.T) {
	New(t).LoadConfig("testdata/config.toml").Simulate("a").Expect("b")
}

func TestConfigSourceReportsNamedDiagnostic(t *testing.T) {
	tester := new(mockTestingT)
	tester.On("Helper").Maybe()
	tester.On("Fatalf", "\n%s", []any{`[case.toml:2, 16]: invalid remap destination: expected string, table, or array, got number
   2 | remaps = { a = 2 }
     |                ^`}).Once()

	New(tester).DisableColor().ConfigSource("case.toml", "[global]\nremaps = { a = 2 }\n")
	tester.AssertExpectations(t)
}

func TestLoadConfigReportsCLIDiagnostics(t *testing.T) {
	missingPath := filepath.ToSlash(filepath.Join(t.TempDir(), "missing.toml"))
	_, readErr := os.ReadFile(missingPath)
	if readErr == nil {
		t.Fatal("expected a missing file")
	}

	for _, test := range []struct {
		name string
		path string
		text string
		want string
	}{
		{
			name: "syntax error",
			path: "missing-toml-value.toml",
			text: "[global.remaps]\na =\n",
			want: `[{path}:2, 4]: unexpected character U+000A at start of value
   2 | a =
     |    ^`,
		},
		{
			name: "multiple validation errors",
			path: "multiple-validation-errors.toml",
			text: "[global]\nhotkeys = []\nremaps = [{ unknown = 'ctrl' }]\n",
			want: `[{path}:2, 1]: unsupported [global] field "hotkeys"
   2 | hotkeys = []
     | ^^^^^^^
[{path}:3, 13]: unsupported remap source key "unknown"
   3 | remaps = [{ unknown = 'ctrl' }]
     |             ^^^^^^^`,
		},
		{
			name: "missing file",
			path: missingPath,
			want: fmt.Sprintf("dvorakz: read config %q: %v", missingPath, readErr),
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			path := test.path
			if test.text != "" {
				path = filepath.ToSlash(filepath.Join(t.TempDir(), test.path))
				if err := os.WriteFile(path, []byte(test.text), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			tester := new(mockTestingT)
			tester.On("Helper").Maybe()
			want := strings.ReplaceAll(test.want, "{path}", path)
			tester.On("Fatalf", "\n%s", []any{want}).Once()

			New(tester).DisableColor().LoadConfig(path)
			tester.AssertExpectations(t)
		})
	}
}

func TestEnvironmentTestCombinesSimulateAndExpect(t *testing.T) {
	New(t).
		Config(`[global]
remaps = { a = "b" }
`).
		Test("a", "b")
}

func TestEnvironmentAppliesDefinitionsInOrder(t *testing.T) {
	New(t).
		Config(`
[global]
remaps = { a = "b" }

[src]
def = ["a", "b", "c"]

[layer]
def = ["e", "f", "g"]
remaps = { f = "x" }
`).
		Test("a b", "x x")
}

func TestEnvironmentTestReportsMismatch(t *testing.T) {
	tester := new(mockTestingT)
	tester.On("Helper").Maybe()
	tester.On("Fatalf", mock.Anything, mock.Anything).Maybe()

	var got string
	tester.On("Errorf", mock.Anything, mock.Anything).Once().
		Run(func(call mock.Arguments) {
			got = fmt.Sprintf(call.String(0), call.Get(1).([]any)...)
		})

	New(tester).
		DisableColor().
		Config(`[global]
remaps = { a = "b" }
`).
		Test(`e
a
d
a`, `e
c # expected remap
d
f`)

	want := `output events mismatch:
  e
- c
+ b
  d
- f
+ b`
	if got != want {
		t.Errorf("error = %q, want %q", got, want)
	}
	tester.AssertExpectations(t)
}

func TestEnvironmentMismatchPreservesSimulateTokens(t *testing.T) {
	tester := new(mockTestingT)
	tester.On("Helper").Maybe()
	tester.On("Errorf", mock.Anything, mock.Anything).Once().
		Run(func(call mock.Arguments) {
			got := fmt.Sprintf(call.String(0), call.Get(1).([]any)...)
			if got != "output events mismatch:\n- 0x42\n+ a:down a:up 0x43" {
				t.Errorf("error = %q", got)
			}
		})

	New(tester).
		DisableColor().
		Simulate("a:down a:up").
		Simulate("0x43").
		Expect("0x42")
	tester.AssertExpectations(t)
}

func TestParseEventsRejectsInvalidTokens(t *testing.T) {
	for _, input := range []string{"a:hold", ":down", "unsupported", "C-", "C-a:down", "C-unsupported", "A-a"} {
		t.Run(input, func(t *testing.T) {
			testingT := panicTestingT{}
			defer func() {
				if recover() == nil {
					t.Fatal("parseEvents did not reject invalid input")
				}
			}()
			parseEvents(&testingT, input)
		})
	}
}

func TestEnvironmentSimulatesDelayDSLAndAdvance(t *testing.T) {
	environment := New(t).
		Config(`
[global.actions]
seq = [{ send-keys = "a" }, "50ms", { send-keys = "b" }, ".5s", { send-keys = "c" }]

[global.remaps]
x = "@seq"
`)
	environment.Simulate("x 49ms d").Expect("a d")
	environment.Advance(1 * time.Millisecond).Expect("a d b")
	environment.Simulate(".5s .").Expect("a d b c .")
}

func TestParseInputStepsRejectsInvalidDelayTokens(t *testing.T) {
	for _, input := range []string{"0ms", "-5ms", "-.5s", "99999999999999h", "10mms", "-s"} {
		t.Run(input, func(t *testing.T) {
			testingT := panicTestingT{}
			defer func() {
				if recover() == nil {
					t.Fatalf("parseInputSteps(%q) did not reject invalid delay", input)
				}
			}()
			parseInputSteps(&testingT, input)
		})
	}
}

func TestFakeClockPreventsOverflowAndHandlesEdges(t *testing.T) {
	// 1. Scheduling overflow in Environment reports fatal and does not emit timer output.
	t.Run("schedule overflow", func(t *testing.T) {
		tester := new(mockTestingT)
		tester.On("Helper").Maybe()
		tester.On("Fatalf", "%s", []any{"simulated clock overflow scheduling delay"}).Once()

		environment := New(tester).Config(`
[global.actions]
late = ["1h", { send-keys = "b" }]

[global.remaps]
x = "@late"
`)
		environment.Simulate("2562047h x 1s")
		tester.AssertExpectations(t)
		if len(environment.output.events) != 0 {
			t.Fatalf("overflowed schedule emitted %v, want none", environment.output.events)
		}
	})

	// 2. Advancing past math.MaxInt64 reports fatal without wrapping clock or firing timers.
	t.Run("advance overflow", func(t *testing.T) {
		tester := new(mockTestingT)
		tester.On("Helper").Maybe()
		tester.On("Fatalf", "%s", []any{"simulated clock overflow advancing time"}).Once()

		environment := New(tester)
		environment.Simulate("2562047h 1h")
		tester.AssertExpectations(t)
	})

	// 3. Direct fakeClock edge behaviors: Stop twice, Advance(0), and preserved state on overflow.
	t.Run("clock unit edges", func(t *testing.T) {
		var overflows []string
		clock := newFakeClock(func(msg string) {
			overflows = append(overflows, msg)
		})
		fired := false
		timer := clock.AfterFunc(10*time.Millisecond, func() { fired = true })
		clock.Advance(0)
		if !timer.Stop() || timer.Stop() {
			t.Fatal("Stop() should return true once, then false")
		}
		clock.Advance(20 * time.Millisecond)
		if fired {
			t.Fatal("stopped timer fired")
		}

		clock.Advance(2562047 * time.Hour)
		before := clock.now
		overflowTimer := clock.AfterFunc(1*time.Hour, func() { fired = true })
		if overflowTimer.Stop() {
			t.Fatal("overflowed timer should not be active")
		}
		clock.Advance(1 * time.Hour)
		if clock.now != before || fired || len(overflows) != 2 {
			t.Fatalf("after overflow: now=%v want=%v, fired=%t, overflows=%v", clock.now, before, fired, overflows)
		}
	})
}

type mockTestingT struct {
	mock.Mock
}

func (tester *mockTestingT) Helper() {
	tester.Called()
}

func (tester *mockTestingT) Errorf(format string, args ...any) {
	tester.Called(format, args)
}

func (tester *mockTestingT) Fatalf(format string, args ...any) {
	tester.Called(format, args)
}

type panicTestingT struct{}

func (*panicTestingT) Helper() {}

func (*panicTestingT) Errorf(string, ...any) {}

func (*panicTestingT) Fatalf(string, ...any) {
	panic("test fatal")
}
