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

// Disposition tells the backend whether to deliver the original input.
type Disposition bool

// Disposition values identify whether the original input reaches the operating system.
const (
	PassThrough Disposition = false
	Consume     Disposition = true
)
