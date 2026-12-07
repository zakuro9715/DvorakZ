package env

import (
	"slices"
	"strconv"
	"strings"

	"github.com/zakuro9715/DvorakZ/internal/keyboard"
	"github.com/zakuro9715/DvorakZ/internal/keys"
)

type sourceToken struct {
	text       string
	start, end int
}

var modifierNames = map[string]string{
	"C": "ctrl",
	"S": "shift",
	"M": "alt",
}

func parseEvents(t testingT, text string) ([]keyboard.Event, []sourceToken) {
	t.Helper()
	var events []keyboard.Event
	var tokens []sourceToken
	for token := range strings.FieldsSeq(stripComments(text)) {
		name, action, hasAction := strings.Cut(token, ":")
		name, modifiers := parseModifiers(name)
		if name == "" || (hasAction && (len(modifiers) > 0 || (action != "down" && action != "up"))) {
			t.Fatalf("invalid key event %q", token)
		}
		key, ok := parseKey(name)
		if !ok {
			t.Fatalf("unsupported key %q", name)
		}
		code := keyboard.Code{Key: key}
		start := len(events)
		if !hasAction {
			for _, modifier := range modifiers {
				events = append(events, keyboard.Event{Code: modifier, Kind: keyboard.Press})
			}
			events = append(events, keyboard.Event{Code: code}, keyboard.Event{Code: code, Kind: keyboard.Release})
			for _, modifier := range slices.Backward(modifiers) {
				events = append(events, keyboard.Event{Code: modifier, Kind: keyboard.Release})
			}
		} else {
			var kind keyboard.OutputKind = keyboard.Press
			if action == "up" {
				kind = keyboard.Release
			}
			events = append(events, keyboard.Event{Code: code, Kind: kind})
		}
		tokens = append(tokens, sourceToken{token, start, len(events)})
	}
	return events, tokens
}

func parseModifiers(name string) (string, []keyboard.Code) {
	var modifiers []keyboard.Code
	for {
		prefix, rest, found := strings.Cut(name, "-")
		modifier, ok := modifierNames[prefix]
		if !found || !ok {
			return name, modifiers
		}
		key, _ := keys.Lookup(modifier)
		modifiers = append(modifiers, keyboard.Code{Key: key})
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
