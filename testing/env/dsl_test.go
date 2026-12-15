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
