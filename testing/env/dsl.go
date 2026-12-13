package env

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/zakuro9715/DvorakZ/internal/keyboard"
	"github.com/zakuro9715/DvorakZ/internal/keys"
)

const maxDelayMillis = math.MaxInt64 / int64(time.Millisecond)

type inputStep struct {
	events []keyboard.Event
	token  string
	wait   time.Duration
}

type sourceToken struct {
	text       string
	start, end int
}

var modifierNames = map[string]string{
	"C": "ctrl",
	"S": "shift",
	"M": "alt",
}

func parseEvents(t testingT, text string) []keyboard.Event {
	t.Helper()
	var events []keyboard.Event
	for token := range strings.FieldsSeq(stripComments(text)) {
		events = append(events, parseEventToken(t, token)...)
	}
	return events
}

func parseInputSteps(t testingT, text string) []inputStep {
	t.Helper()
	var steps []inputStep
	for token := range strings.FieldsSeq(stripComments(text)) {
		if wait, isDuration, ok := parseDurationToken(token); isDuration {
			if !ok {
				t.Fatalf("invalid delay %q", token)
			}
			steps = append(steps, inputStep{wait: wait})
			continue
		}
		steps = append(steps, inputStep{
			events: parseEventToken(t, token),
			token:  token,
		})
	}
	return steps
}

func parseDurationToken(token string) (time.Duration, bool, bool) {
	raw, hasSuffix := strings.CutSuffix(token, "ms")
	if !hasSuffix || raw == "" {
		return 0, false, false
	}
	for i := range len(raw) {
		if raw[i] < '0' || raw[i] > '9' {
			return 0, false, false
		}
	}
	ms, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || ms <= 0 || ms > maxDelayMillis {
		return 0, true, false
	}
	return time.Duration(ms) * time.Millisecond, true, true
}

func parseEventToken(t testingT, token string) []keyboard.Event {
	t.Helper()
	name, action, hasAction := strings.Cut(token, ":")
	name, modifiers := parseModifiers(name)
	if name == "" || (hasAction && (len(modifiers) > 0 || (action != "down" && action != "up"))) {
		t.Fatalf("invalid key event %q", token)
	}
	key, ok := parseKey(name)
	if !ok {
		t.Fatalf("unsupported key %q", name)
	}
	if !hasAction {
		events := make([]keyboard.Event, 0, len(modifiers)*2+2)
		for _, modifier := range modifiers {
			events = append(events, keyboard.Event{Key: modifier, Kind: keyboard.Press})
		}
		events = append(events, keyboard.Event{Key: key}, keyboard.Event{Key: key, Kind: keyboard.Release})
		for _, modifier := range slices.Backward(modifiers) {
			events = append(events, keyboard.Event{Key: modifier, Kind: keyboard.Release})
		}
		return events
	}
	kind := keyboard.Press
	if action == "up" {
		kind = keyboard.Release
	}
	return []keyboard.Event{{Key: key, Kind: kind}}
}

func parseModifiers(name string) (string, []keys.Key) {
	var modifiers []keys.Key
	for {
		prefix, rest, found := strings.Cut(name, "-")
		modifier, ok := modifierNames[prefix]
		if !found || !ok {
			return name, modifiers
		}
		key, _ := keys.Lookup(modifier)
		modifiers = append(modifiers, key)
		name = rest
	}
}

func stripComments(text string) string {
	lines := strings.Split(text, "\n")
	for index, line := range lines {
		if before, _, found := strings.Cut(line, "#"); found {
			lines[index] = before
		}
	}
	return strings.Join(lines, "\n")
}

func parseKey(name string) (keys.Key, bool) {
	if strings.HasPrefix(strings.ToLower(name), "0x") {
		value, err := strconv.ParseUint(name[2:], 16, 16)
		return keys.Key{ScanCode: uint16(value)}, err == nil
	}
	return keys.Lookup(name)
}
