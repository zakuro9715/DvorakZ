// Package keyboard provides platform-independent keyboard remapping primitives.
package keyboard

import (
	"errors"

	"github.com/zakuro9715/DvorakZ/keys"
)

// EventKind describes a key transition.
type EventKind uint8

// EventKind values identify key press and release transitions.
const (
	Press EventKind = iota
	Release
)

// Event describes a key or mouse transition, or synthetic text input when Text is not empty.
// Key and Kind are unused for text input.
type Event struct {
	Key   keys.Key
	Kind  EventKind
	Delta int32
	Text  string
}

// Output emits synthetic key and text events.
type Output interface {
	Send(Event) error
}

// ClipboardItem is the data of one clipboard format. Its encoding is private to the Clipboard.
type ClipboardItem struct {
	Format uint32
	Data   []byte
}

// ErrClipboardCleared means that a failed write already removed the previous content.
var ErrClipboardCleared = errors.New("clipboard was cleared")

// ErrClipboardChanged means that a write kept the content because its sequence did not match.
var ErrClipboardChanged = errors.New("clipboard was changed")

// Clipboard accesses the system clipboard.
type Clipboard interface {
	// Read returns every format that Write can restore, or nothing for an empty clipboard.
	Read() ([]ClipboardItem, error)
	// Write replaces the clipboard with items returned by Read or EncodeText, or clears it if
	// there are none. Its error wraps ErrClipboardCleared if the previous content is lost.
	// If sequence is not 0, Write fails with ErrClipboardChanged unless it matches Sequence once
	// no other application can change the clipboard.
	Write(items []ClipboardItem, sequence uint32) error
	// EncodeText returns the items that represent text.
	EncodeText(text string) []ClipboardItem
	// Sequence returns a number that changes whenever the clipboard content changes.
	Sequence() uint32
}

// Disposition tells the backend whether to deliver the original input.
type Disposition bool

// Disposition values identify whether the original input reaches the operating system.
const (
	PassThrough Disposition = false
	Consume     Disposition = true
)
