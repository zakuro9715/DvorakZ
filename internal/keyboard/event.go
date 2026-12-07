package keyboard

import "github.com/zakuro9715/DvorakZ/internal/keys"

// EventKind describes a physical input transition.
type EventKind uint8

// EventKind values identify physical input transitions.
const (
	Press = iota
	Release
	Repeat
	Tap EventKind = iota
)

// Code identifies a key in the backend's input or output namespace.
type Code struct {
	Key    keys.Key
	Native int
}

// InputKey pairs a physical code with its configurable key name.
type InputKey struct {
	Code Code
	Key  keys.Key
	// ImmediateModifier keeps an unmapped modifier visible to non-keyboard input.
	ImmediateModifier bool
}

// InputEvent describes a physical key transition.
type InputEvent struct {
	InputKey
	Kind EventKind
}

// OutputKind describes an emitted press, release or repeat.
type OutputKind uint8

// Event describes a transition sent to the output.
type Event struct {
	Code Code
	Kind OutputKind
}

// Output translates configured keys and emits resolved events.
type Output interface {
	Resolve(keys.Key) (Code, bool)
	Send(Event) error
}

// Mode selects how unmodified input reaches the operating system.
type Mode uint8

// Mode values identify how unmodified input reaches the operating system.
const (
	Intercept Mode = iota
	Forward
)

// Disposition tells the backend whether to deliver the original input.
type Disposition bool

// Disposition values identify whether the original input reaches the operating system.
const (
	PassThrough Disposition = false
	Consume     Disposition = true
)
