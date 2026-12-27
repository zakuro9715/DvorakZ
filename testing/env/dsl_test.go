package env

import (
	"testing"

	"github.com/stretchr/testify/mock"
)

func TestEnvironmentSimulatesModifierDSL(t *testing.T) {
	New(t).Test("C-a C-S-M-0x30 C-- browser-back", `
ctrl:down a ctrl:up
ctrl:down shift:down alt:down b alt:up shift:up ctrl:up
ctrl:down minus ctrl:up browser-back
`)
	New(t).Test("ctrl:down a ctrl:up", "C-a")
}

func TestParseExpectedOutputRejectsInvalidTokens(t *testing.T) {
	for _, input := range []string{"a:hold", ":down", "unsupported", "C-", "C-a:down", "C-unsupported", "A-a", "A", "A:down", "C-A", "exit a", "exit exit", "unicode:", "clip:foo", `clip:"\q"`, `clip:"unterminated`} {
		t.Run(input, func(t *testing.T) {
			testingT := panicTestingT{}
			defer func() {
				if recover() == nil {
					t.Fatal("parseExpectedOutput accepted an invalid token")
				}
			}()
			parseExpectedOutput(&testingT, input)
		})
	}
}

func TestEnvironmentSimulatesClipboardDSL(t *testing.T) {
	New(t).Config(`
[global.actions]
paste = ["clipboard-save", { clipboard = "hi #1\nline2" }, "ctrl v", "10ms", "clipboard-restore"]
clr = "clipboard-clear"

[global.remaps]
a = "@paste"
b = "@clr"
`).Test(`clip:"orig text" a 10ms clip:"after \"quote\"" clip:clear b`, `clip:"hi #1\nline2" ctrl:down v:down clip:"orig text" v:up ctrl:up clip:clear`)

	tester := new(mockTestingT)
	tester.On("Helper").Maybe()
	tester.On("Fatalf", mock.Anything, mock.Anything).Maybe()
	var got string
	tester.On("Errorf", mock.Anything, mock.Anything).Once().
		Run(func(call mock.Arguments) {
			got = call.String(0)
			if args := call.Get(1).([]any); len(args) > 0 {
				got = args[0].(string)
			}
		})
	New(tester).DisableColor().Config(`
[global.remaps]
a = { clipboard = "hello" }
b = "clipboard-clear"
`).Test("a b c:down", `clip:"wrong"`)
	if got == "" {
		t.Fatal("expected mismatch diff")
	}
	tester.AssertExpectations(t)
}

func TestParseInputStepsRejectsInvalidDelayTokens(t *testing.T) {
	for _, input := range []string{"0ms", "-5ms", "-.5s", "99999999999999h", "10mms", "-s", "exit"} {
		t.Run(input, func(t *testing.T) {
			testingT := panicTestingT{}
			defer func() {
				if recover() == nil {
					t.Fatalf("parseInputSteps accepted invalid input %q", input)
				}
			}()
			parseInputSteps(&testingT, input)
		})
	}
}

func TestUnicodeDSL(t *testing.T) {
	environment := New(t).Config(`global.remaps = { a = { unicode = "é" } }`).Test("a b", "unicode:é b")
	if got := formatEvents(environment.output.events, nil, nil); got != "unicode:é b" {
		t.Fatalf("formatEvents returned %q", got)
	}
}
