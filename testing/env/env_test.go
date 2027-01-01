package env

import (
	"errors"
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/keyboard"
)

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

func TestEnvironmentSimulatesExit(t *testing.T) {
	t.Run("immediate", func(t *testing.T) {
		New(t).Config("[global.remaps]\na = 'exit'\n").
			Test("C-a b", "ctrl:down exit # stop inside the chord").
			Simulate("b").Expect("ctrl:down exit")
	})

	t.Run("advance", func(t *testing.T) {
		environment := New(t).Config(`
[global.remaps]
a = [{ keys = 'c b' }, '10ms', 'exit']
x = ['20ms', { send-keys = 'y' }]
`)
		environment.Simulate("x a:down 9ms").Expect("c:down b:down")
		environment.Advance(time.Millisecond).Expect("c:down b:down b:up c:up exit")
		environment.Advance(time.Second).Simulate("z").Expect("c:down b:down b:up c:up exit")
	})

	t.Run("wait token", func(t *testing.T) {
		New(t).Config("[global.remaps]\na = ['10ms', 'exit']\n").
			Test("a 10ms b", "exit")
	})
}

func TestEnvironmentExitMismatch(t *testing.T) {
	for _, tc := range []struct {
		name, action, expected, diff string
	}{
		{"missing exit", "noop", "exit", "- exit\n+ "},
		{"unexpected exit", "exit", "", "- \n+ exit"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tester := new(mockTestingT)
			tester.On("Helper").Maybe()
			tester.On("Errorf", "output events mismatch:\n%s", []any{tc.diff}).Once()
			New(tester).DisableColor().Config(fmt.Sprintf("[global.remaps]\na = %q\n", tc.action)).
				Test("a", tc.expected)
			tester.AssertExpectations(t)
		})
	}
}

func TestEnvironmentReportsExitCleanupError(t *testing.T) {
	tester := new(mockTestingT)
	tester.On("Helper").Maybe()
	tester.On("Fatalf", "release keys on exit: %v", mock.MatchedBy(func(args []any) bool {
		return len(args) == 1 && fmt.Sprint(args[0]) == "release failed"
	})).Once()

	environment := New(tester)
	environment.keyboard = keyboard.NewSimulatedKeyboard(config.Config{}, failOnRelease{})
	environment.Config("[global.remaps]\na = [{ keys = 'b' }, 'exit']\n").Simulate("a")
	tester.AssertExpectations(t)
}

type failOnRelease struct{}

func (failOnRelease) Send(event keyboard.Event) error {
	if event.Kind == keyboard.Release {
		return errors.New("release failed")
	}
	return nil
}

func TestEnvironmentFocusErrors(t *testing.T) {
	t.Run("empty name", func(t *testing.T) {
		tester := new(mockTestingT)
		tester.On("Helper").Maybe()
		tester.On("Fatalf", "invalid focus %q", []any{"focus:"}).Once()
		New(tester).Simulate("focus:")
		tester.AssertExpectations(t)
	})

	t.Run("output failure", func(t *testing.T) {
		tester := new(mockTestingT)
		tester.On("Helper").Maybe()
		tester.On("Fatalf", "%s: %v", mock.MatchedBy(func(args []any) bool {
			return len(args) == 2 && args[0] == "focus:firefox.exe" && fmt.Sprint(args[1]) == "release failed"
		})).Once()
		environment := New(tester)
		environment.keyboard = keyboard.NewSimulatedKeyboard(config.Config{}, failOnRelease{})
		environment.Config(focusFlushConfig).Simulate("a focus:firefox.exe")
		tester.AssertExpectations(t)
	})
}

func TestEnvironmentExitsWhenFocusFlushesTap(t *testing.T) {
	New(t).Config(`
default = 'base'
[base.taps]
'a a' = 'exit'
'a a b' = 'd'
[firefox]
[[app]]
exe = 'firefox.exe'
layer = 'firefox'
`).Test("a a focus:firefox.exe c", "exit")
}

const focusFlushConfig = `
default = 'base'
[base.taps]
'a b' = 'c'
[firefox]
[[app]]
exe = 'firefox.exe'
layer = 'firefox'
`

func TestEnvironmentKeyErrors(t *testing.T) {
	for _, tc := range []struct {
		name, config, input, format string
	}{
		{"key event", "[global.remaps]\na = 'b'\n", "a:down a:up", "simulate event %#v: %v"},
		{"delayed event", "[global.remaps]\na = ['10ms', { send-keys = 'b' }]\n", "a 10ms", "delayed event failed: %v"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tester := new(mockTestingT)
			tester.On("Helper").Maybe()
			tester.On("Fatalf", tc.format, mock.MatchedBy(func(args []any) bool {
				return fmt.Sprint(args[len(args)-1]) == "release failed"
			})).Once()
			environment := New(tester)
			environment.keyboard = keyboard.NewSimulatedKeyboard(config.Config{}, failOnRelease{})
			environment.Config(tc.config).Simulate(tc.input)
			tester.AssertExpectations(t)
		})
	}
}

func TestEnvironmentAdvanceClockOverflow(t *testing.T) {
	tester := new(mockTestingT)
	tester.On("Helper").Maybe()
	tester.On("Fatalf", "simulated clock overflow advancing time", []any(nil)).Once()
	environment := New(tester).Advance(math.MaxInt64).Advance(1)
	tester.AssertExpectations(t)
	if environment.now != math.MaxInt64 {
		t.Errorf("now = %d, want the time before the overflow", environment.now)
	}
}
