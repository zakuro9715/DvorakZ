package env

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/keyboard"
	"github.com/zakuro9715/DvorakZ/keys"
	"github.com/zakuro9715/DvorakZ/testing/internal/dsl"
)

type inputStep struct {
	events   []keyboard.Event
	token    string
	wait     time.Duration
	focus    config.Window
	clip     clipOp
	clipText string
}

type clipOp uint8

const (
	clipNone clipOp = iota
	clipSet
	clipClear
)

// recordedEvent is a clipboard operation, or keyEvent if clip is clipNone.
type recordedEvent struct {
	clip     clipOp
	keyEvent keyboard.Event
	clipText string
}

type sourceToken struct {
	text       string
	start, end int
}

const (
	exitToken      = "exit"
	focusPrefix    = "focus:"
	unicodePrefix  = "unicode:"
	clipPrefix     = "clip:"
	clipClearToken = "clip:clear"
)

var modifierNames = map[string]string{
	"C": "ctrl",
	"S": "shift",
	"M": "alt",
}

func parseExpectedOutput(t testingT, text string) ([]recordedEvent, bool) {
	t.Helper()
	tokens := dsl.Tokens(text)
	exit := len(tokens) > 0 && tokens[len(tokens)-1] == exitToken
	if exit {
		tokens = tokens[:len(tokens)-1]
	}
	events := make([]recordedEvent, 0, len(tokens))
	for _, token := range tokens {
		if text, ok := strings.CutPrefix(token, unicodePrefix); ok && text != "" {
			events = append(events, recordedEvent{keyEvent: keyboard.Event{Text: text}})
			continue
		}
		if op, clipText, ok := parseClipToken(t, token); ok {
			events = append(events, recordedEvent{clip: op, clipText: clipText})
			continue
		}
		for _, ev := range parseEventToken(t, token) {
			events = append(events, recordedEvent{keyEvent: ev})
		}
	}
	return events, exit
}

func parseInputSteps(t testingT, text string) []inputStep {
	t.Helper()
	var steps []inputStep
	for _, token := range dsl.Tokens(text) {
		if op, clipText, ok := parseClipToken(t, token); ok {
			steps = append(steps, inputStep{clip: op, clipText: clipText, token: token})
			continue
		}
		if wait, isDuration, ok := parseDurationToken(token); isDuration {
			if !ok {
				t.Fatalf("invalid delay %q", token)
			}
			steps = append(steps, inputStep{wait: wait})
			continue
		}
		if target, isFocus := strings.CutPrefix(token, focusPrefix); isFocus {
			exe, rest, _ := strings.Cut(target, "|")
			class, title, _ := strings.Cut(rest, "|")
			focus := config.Window{Exe: exe, Class: class, Title: title}
			if focus == (config.Window{}) {
				t.Fatalf("invalid focus %q", token)
			}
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

func parseClipToken(t testingT, token string) (clipOp, string, bool) {
	t.Helper()
	rest, ok := strings.CutPrefix(token, clipPrefix)
	if !ok {
		return clipNone, "", false
	}
	if rest == "clear" {
		return clipClear, "", true
	}
	if !strings.HasPrefix(rest, `"`) {
		t.Fatalf("invalid clipboard token %q", token)
	}
	unquoted, err := strconv.Unquote(rest)
	if err != nil {
		t.Fatalf("invalid clipboard token %q: %v", token, err)
	}
	return clipSet, unquoted, true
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
	if name == "" || (hasAction && len(modifiers) > 0) {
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
	switch action {
	case "down":
		return []keyboard.Event{{Key: key, Kind: keyboard.Press}}
	case "up":
		return []keyboard.Event{{Key: key, Kind: keyboard.Release}}
	default:
		if keys.IsWheel(key) {
			delta, err := strconv.ParseInt(action, 10, 32)
			if err == nil && delta > 0 {
				return []keyboard.Event{{Key: key, Kind: keyboard.Press, Delta: int32(delta)}}
			}
		}
		t.Fatalf("invalid key event %q", token)
		return nil
	}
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

func parseKey(name string) (keys.Key, bool) {
	if len(name) > 2 && name[0] == '0' && (name[1] == 'x' || name[1] == 'X') {
		value, err := strconv.ParseUint(name[2:], 16, 16)
		return keys.Key{ScanCode: uint16(value)}, err == nil
	}
	return keys.Lookup(name)
}
