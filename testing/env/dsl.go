package env

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/keyboard"
	"github.com/zakuro9715/DvorakZ/keys"
)

type inputStep struct {
	events []keyboard.Event
	token  string
	wait   time.Duration
	focus  config.Window
}

type sourceToken struct {
	text       string
	start, end int
}

const (
	exitToken     = "exit"
	focusPrefix   = "focus:"
	startedPrefix = "started:"
	pendingExe    = "?"
	overdueExe    = "??"
)

var modifierNames = map[string]string{
	"C": "ctrl",
	"S": "shift",
	"M": "alt",
}

func parseExpectedOutput(t testingT, text string) ([]keyboard.Event, bool) {
	t.Helper()
	tokens := strings.Fields(stripComments(text))
	exit := len(tokens) > 0 && tokens[len(tokens)-1] == exitToken
	if exit {
		tokens = tokens[:len(tokens)-1]
	}
	events := make([]keyboard.Event, 0, len(tokens))
	for _, token := range tokens {
		events = append(events, parseEventToken(t, token)...)
	}
	return events, exit
}

func parseInputSteps(t testingT, text string) []inputStep {
	t.Helper()
	return parseInputStepsWithHandle(t, text, new(uintptr))
}

func parseInputStepsWithHandle(t testingT, text string, handle *uintptr) []inputStep {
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
		target, isFocus := strings.CutPrefix(token, focusPrefix)
		started, isStarted := strings.CutPrefix(token, startedPrefix)
		if isFocus || isStarted {
			if isFocus {
				*handle++
			} else {
				target = started
			}
			exe, rest, _ := strings.Cut(target, "|")
			class, title, _ := strings.Cut(rest, "|")
			focus := config.Window{Exe: exe, Class: class, Title: title}
			if exe == pendingExe || exe == overdueExe {
				focus.Exe, focus.Pending, focus.Overdue = "", true, exe == overdueExe
			}
			if focus == (config.Window{}) {
				t.Fatalf("invalid focus %q", token)
			}
			focus.Handle = *handle
			steps = append(steps, inputStep{focus: focus, token: token})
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
	if !isDurationToken(token) {
		return 0, false, false
	}
	d, err := time.ParseDuration(token)
	if err != nil || d <= 0 {
		return 0, true, false
	}
	return d, true, true
}

func isDurationToken(token string) bool {
	if len(token) < 2 {
		return false
	}
	last := token[len(token)-1]
	if last != 's' && last != 'm' && last != 'h' {
		return false
	}
	rest := token
	if rest[0] == '+' || rest[0] == '-' {
		rest = rest[1:]
	}
	if len(rest) < 2 {
		return false
	}
	if rest[0] == '.' {
		return len(rest) >= 3 && rest[1] >= '0' && rest[1] <= '9'
	}
	return rest[0] >= '0' && rest[0] <= '9'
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
	if len(name) > 2 && name[0] == '0' && (name[1] == 'x' || name[1] == 'X') {
		value, err := strconv.ParseUint(name[2:], 16, 16)
		return keys.Key{ScanCode: uint16(value)}, err == nil
	}
	return keys.Lookup(name)
}
