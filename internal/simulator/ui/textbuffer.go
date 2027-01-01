package ui

import (
	"maps"
	"slices"
	"strings"
	"unicode/utf16"

	"github.com/rivo/uniseg"

	"github.com/zakuro9715/DvorakZ/internal/simulator"
)

// MaxLogEntries is the maximum number of simulator events kept in frontend logs.
const MaxLogEntries = 300

const (
	eventPress   = "press"
	eventRelease = "release"
)

// TextBuffer simulates basic printable text output, cursor navigation, and editing.
type TextBuffer struct {
	text     string
	cursor   int
	capsLock bool
}

// Text returns the current buffer string.
func (b TextBuffer) Text() string { return b.text }

// Cursor returns the current UTF-8 byte cursor offset.
func (b TextBuffer) Cursor() int { return b.cursor }

// CursorUTF16 returns the current cursor offset in UTF-16 code units.
func (b TextBuffer) CursorUTF16() int {
	return len(utf16.Encode([]rune(b.text[:b.cursor])))
}

// CapsLock reports whether Caps Lock state is active in the preview buffer.
func (b TextBuffer) CapsLock() bool { return b.capsLock }

// Clear resets the buffer text and cursor while keeping Caps Lock state.
func (b *TextBuffer) Clear() {
	b.text = ""
	b.cursor = 0
}

// Insert inserts text at the current cursor position.
func (b *TextBuffer) Insert(s string) {
	b.text = b.text[:b.cursor] + s + b.text[b.cursor:]
	b.cursor += len(s)
}

// ApplyUpdate replays events into the buffer starting from prevOutput.
func (b *TextBuffer) ApplyUpdate(prevOutput map[string]bool, events []simulator.LogEvent, layout KeyboardLayout) {
	replayOutput := maps.Clone(prevOutput)
	if replayOutput == nil {
		replayOutput = make(map[string]bool)
	}
	for _, ev := range events {
		b.ApplyOutputEvent(ev, replayOutput, layout)
	}
}

// ApplyOutputEvent applies a simulator log event to the text preview and tracks held output keys.
func (b *TextBuffer) ApplyOutputEvent(ev simulator.LogEvent, replayOutput map[string]bool, layout KeyboardLayout) {
	b.Insert(ev.Text)
	if (ev.Source == simulator.SourceSynthetic || ev.Source == simulator.SourcePassthrough) && ev.Key != "" {
		switch ev.Kind {
		case eventPress:
			// Holding Caps Lock repeats the press but toggles only once.
			repeatedCaps := ev.Key == KeyCaps && replayOutput[ev.Key]
			replayOutput[ev.Key] = true
			if !repeatedCaps {
				b.ApplyOutputKey(ev.Key, replayOutput, layout)
			}
		case eventRelease:
			delete(replayOutput, ev.Key)
		}
	}
}

// ApplyOutputKey updates the buffer for a single output key press.
func (b *TextBuffer) ApplyOutputKey(keyName string, outputPressed map[string]bool, layout KeyboardLayout) {
	if keyName == KeyCaps {
		b.capsLock = !b.capsLock
		return
	}
	if hasNonTextModifier(outputPressed) {
		return
	}

	switch keyName {
	case KeyBspc:
		start := b.previousCursor()
		b.text = b.text[:start] + b.text[b.cursor:]
		b.cursor = start
	case KeyDel:
		b.text = b.text[:b.cursor] + b.text[b.nextCursor():]
	case KeyLeft:
		b.cursor = b.previousCursor()
	case KeyRight:
		b.cursor = b.nextCursor()
	case KeyHome:
		idx := strings.LastIndexByte(b.text[:b.cursor], '\n')
		b.cursor = idx + 1
	case KeyEnd:
		idx := strings.IndexByte(b.text[b.cursor:], '\n')
		if idx < 0 {
			b.cursor = len(b.text)
		} else {
			b.cursor += idx
		}
	case KeyEnter, "kpenter":
		b.Insert("\n")
	case KeyTab:
		b.Insert("  ")
	case KeySpace:
		b.Insert(" ")
	default:
		shifted := outputPressed[KeyShift] || outputPressed[KeyRShift]
		if ch, ok := layout.OutputChar(keyName, shifted, b.capsLock); ok {
			b.Insert(ch)
		}
	}
}

func (b *TextBuffer) previousCursor() int {
	start := 0
	for end := 0; end < b.cursor; {
		start = end
		cluster, _, _, _ := uniseg.FirstGraphemeClusterInString(b.text[end:], -1)
		end += len(cluster)
	}
	return start
}

func (b *TextBuffer) nextCursor() int {
	cluster, _, _, _ := uniseg.FirstGraphemeClusterInString(b.text[b.cursor:], -1)
	return b.cursor + len(cluster)
}

func hasNonTextModifier(pressed map[string]bool) bool {
	for _, mod := range []string{KeyCtrl, KeyRCtrl, KeyAlt, KeyRAlt, KeyLMet, KeyRMet} {
		if pressed[mod] {
			return true
		}
	}
	return false
}

func filterLogEvents(events []simulator.LogEvent, outputOnly bool) []simulator.LogEvent {
	if !outputOnly {
		return events
	}
	filtered := make([]simulator.LogEvent, 0, len(events))
	for _, ev := range events {
		if ev.Source != simulator.SourceInput {
			filtered = append(filtered, ev)
		}
	}
	return filtered
}

func appendLogEvents(events, added []simulator.LogEvent) []simulator.LogEvent {
	if len(added) == 0 {
		return events
	}
	events = append(events, added...)
	if len(events) > MaxLogEntries {
		events = slices.Clone(events[len(events)-MaxLogEntries:])
	}
	return events
}
