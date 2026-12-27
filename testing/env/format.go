package env

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/zakuro9715/DvorakZ/keyboard"
	"github.com/zakuro9715/DvorakZ/keys"
)

func formatEvents(events []recordedEvent, sourceEvents []keyboard.Event, sourceTokens []sourceToken) string {
	tokens := make([]string, 0, len(events))
	sourceIndex := 0
	for index := 0; index < len(events); index++ {
		event := events[index]
		if event.kind == recordedClipWrite {
			tokens = append(tokens, clipPrefix+strconv.Quote(event.clipText))
			continue
		}
		if event.kind == recordedClipClear {
			tokens = append(tokens, clipClearToken)
			continue
		}
		text, length, next, ok := matchSourceToken(events, sourceEvents, sourceTokens, index, sourceIndex)
		sourceIndex = next
		if ok {
			tokens = append(tokens, text)
			index += length - 1
			continue
		}

		if event.keyEvent.Text != "" {
			tokens = append(tokens, unicodePrefix+event.keyEvent.Text)
			continue
		}
		key := keys.Name(event.keyEvent.Key)
		tokenLen := eventTokenLength(events, index)
		switch {
		case event.keyEvent.Delta != 0:
			tokens = append(tokens, fmt.Sprintf("%s:%d", key, event.keyEvent.Delta))
		case tokenLen == 2:
			tokens = append(tokens, key)
			index += tokenLen - 1
		case event.keyEvent.Kind == keyboard.Release:
			tokens = append(tokens, key+":up")
		default:
			tokens = append(tokens, key+":down")
		}
	}
	return strings.Join(tokens, " ")
}

func matchSourceToken(events []recordedEvent, sourceEvents []keyboard.Event, sourceTokens []sourceToken, index, sourceIndex int) (string, int, int, bool) {
	for sourceIndex < len(sourceTokens) && sourceTokens[sourceIndex].start < index {
		sourceIndex++
	}
	if sourceIndex >= len(sourceTokens) || sourceTokens[sourceIndex].start != index {
		return "", 0, sourceIndex, false
	}
	token := sourceTokens[sourceIndex]
	length := token.end - token.start
	if index+length > len(events) {
		return "", 0, sourceIndex, false
	}
	for i := range length {
		ev := events[index+i]
		if ev.kind != recordedKey || ev.keyEvent != sourceEvents[token.start+i] {
			return "", 0, sourceIndex, false
		}
	}
	return token.text, length, sourceIndex, true
}

func eventTokenLength(events []recordedEvent, index int) int {
	if index+1 < len(events) &&
		events[index].kind == recordedKey &&
		events[index].keyEvent.Delta == 0 &&
		events[index+1].kind == recordedKey &&
		events[index+1].keyEvent.Delta == 0 &&
		events[index].keyEvent.Kind != keyboard.Release &&
		events[index+1].keyEvent.Key == events[index].keyEvent.Key &&
		events[index+1].keyEvent.Kind == keyboard.Release {
		return 2
	}
	return 1
}
