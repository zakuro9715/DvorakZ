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

// Event describes a key transition.
type Event struct {
	Key  keys.Key
	Kind EventKind
}

// Output emits synthetic key events.
type Output interface {
	Send(Event) error
}

// Clipboard reads and writes system clipboard text.
type Clipboard interface {
	ReadText() (text string, ok bool, err error)
	WriteText(text string) error
	Clear() error
}

// Disposition tells the backend whether to deliver the original input.
type Disposition bool

// Disposition values identify whether the original input reaches the operating system.
const (
	PassThrough Disposition = false
	Consume     Disposition = true
)
