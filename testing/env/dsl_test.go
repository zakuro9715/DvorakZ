package env

import "testing"

func TestEnvironmentSimulatesModifierDSL(t *testing.T) {
	New(t).Test("C-a C-S-M-0x30 C-- browser-back", `
ctrl:down a ctrl:up
ctrl:down shift:down alt:down b alt:up shift:up ctrl:up
ctrl:down minus ctrl:up browser-back
`)
	New(t).Test("ctrl:down a ctrl:up", "C-a")
}

func TestParseExpectedOutputRejectsInvalidTokens(t *testing.T) {
	for _, input := range []string{"a:hold", ":down", "unsupported", "C-", "C-a:down", "C-unsupported", "A-a", "A", "A:down", "C-A", "exit a", "exit exit", "unicode:"} {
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
