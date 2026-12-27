package env

import (
	"testing"

	"github.com/zakuro9715/DvorakZ/keyboard"
	"github.com/zakuro9715/DvorakZ/keys"
)

func TestEnvironmentSimulatesModifierDSL(t *testing.T) {
	New(t).Test("C-a C-S-M-0x30 C-- browser-back", `
ctrl:down a ctrl:up
ctrl:down shift:down alt:down b alt:up shift:up ctrl:up
ctrl:down minus ctrl:up browser-back
`)
	New(t).Test("ctrl:down a ctrl:up", "C-a")
	New(t).Test("wheelup:60 wheeldown:360", "wheelup:60 wheeldown:360")
}

func TestParseExpectedOutputRejectsInvalidTokens(t *testing.T) {
	for _, input := range []string{"a:hold", ":down", "unsupported", "C-", "C-a:down", "C-unsupported", "A-a", "A", "A:down", "C-A", "exit a", "exit exit", "unicode:", "wheelup:0", "wheelup:-10", "wheelup:abc", "C-wheelup:120"} {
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

func TestFormatEventsWithWheelDelta(t *testing.T) {
	got := formatEvents([]keyboard.Event{
		{Key: keys.Key{Wheel: keys.WheelUp}, Kind: keyboard.Press, Delta: 60},
		{Key: keys.Key{Wheel: keys.WheelUp}, Kind: keyboard.Release},
	}, nil, nil)
	if want := "wheelup:60 wheelup:up"; got != want {
		t.Fatalf("formatEvents() = %q, want %q", got, want)
	}
}
