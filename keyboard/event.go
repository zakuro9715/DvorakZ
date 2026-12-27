// Package keyboard provides platform-independent keyboard remapping primitives.
package keyboard

import "github.com/zakuro9715/DvorakZ/keys"

// EventKind describes a key transition.
type EventKind uint8

// EventKind values identify key press and release transitions.
const (
	Press EventKind = iota
	Release
)

// Event describes a key transition, or synthetic text input when Text is not empty.
// Key and Kind are unused for text input.
type Event struct {
	Key  keys.Key
	Kind EventKind
	Text string
}

// Output emits synthetic key and text events.
type Output interface {
	Send(Event) error
}

// ClipboardFormat classifies clipboard content.
type ClipboardFormat uint8

const (
	// ClipboardEmpty means that the clipboard has no content.
	ClipboardEmpty ClipboardFormat = iota
	// ClipboardText means that the clipboard has text.
	ClipboardText
	// ClipboardOther means that the clipboard has only non-text content, such as an image or files.
	ClipboardOther
)

// ClipboardContent is the part of the clipboard content that can be saved and restored.
type ClipboardContent struct {
	Format ClipboardFormat
	Text   string
	// Private excludes the text from clipboard history and cloud sync.
	Private bool
}

// Clipboard accesses the system clipboard.
type Clipboard interface {
	Read() (ClipboardContent, error)
	// Write replaces the clipboard with content, whose Format is ClipboardText.
	Write(content ClipboardContent) error
	Clear() error
}

// Disposition tells the backend whether to deliver the original input.
type Disposition bool

// Disposition values identify whether the original input reaches the operating system.
const (
	PassThrough Disposition = false
	Consume     Disposition = true
)
