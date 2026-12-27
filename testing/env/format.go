package env

import (
	"fmt"
	"slices"
	"strings"

	"github.com/zakuro9715/DvorakZ/keyboard"
	"github.com/zakuro9715/DvorakZ/keys"
)

func formatEvents(events, sourceEvents []keyboard.Event, sourceTokens []sourceToken) string {
	tokens := make([]string, 0, len(events))
	sourceIndex := 0
	for index := 0; index < len(events); index++ {
		text, length, next, ok := matchSourceToken(events, sourceEvents, sourceTokens, index, sourceIndex)
		sourceIndex = next
		if ok {
			tokens = append(tokens, text)
			index += length - 1
			continue
		}

		event := events[index]
		if event.Text != "" {
			tokens = append(tokens, unicodePrefix+event.Text)
			continue
		}
		key := keys.Name(event.Key)
		tokenLen := eventTokenLength(events, index)
		switch {
		case event.Delta != 0:
			tokens = append(tokens, fmt.Sprintf("%s:%d", key, event.Delta))
		case tokenLen == 2:
			tokens = append(tokens, key)
			index += tokenLen - 1
		case event.Kind == keyboard.Release:
			tokens = append(tokens, key+":up")
		default:
			tokens = append(tokens, key+":down")
		}
	}
	return strings.Join(tokens, " ")
}

func matchSourceToken(events, sourceEvents []keyboard.Event, sourceTokens []sourceToken, index, sourceIndex int) (string, int, int, bool) {
	for sourceIndex < len(sourceTokens) && sourceTokens[sourceIndex].start < index {
		sourceIndex++
	}
	if sourceIndex >= len(sourceTokens) || sourceTokens[sourceIndex].start != index {
		return "", 0, sourceIndex, false
	}
	token := sourceTokens[sourceIndex]
	length := token.end - token.start
	if index+length > len(events) || !slices.Equal(events[index:index+length], sourceEvents[token.start:token.end]) {
		return "", 0, sourceIndex, false
	}
	return token.text, length, sourceIndex, true
}

func eventTokenLength(events []keyboard.Event, index int) int {
	if events[index].Delta == 0 &&
		index+1 < len(events) &&
		events[index].Kind != keyboard.Release &&
		events[index+1].Key == events[index].Key &&
		events[index+1].Delta == 0 &&
		events[index+1].Kind == keyboard.Release {
		return 2
	}
	return 1
}
