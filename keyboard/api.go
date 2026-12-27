package keyboard

import (
	"github.com/zakuro9715/DvorakZ/config"
)

// Option configures a SimulatedKeyboard.
type Option func(*SimulatedKeyboard)

// WithClipboard configures the clipboard implementation used by clipboard actions.
func WithClipboard(clipboard Clipboard) Option {
	return withClipboard(clipboard)
}

// WithClipboardQueue runs clipboard operations through enqueue instead of inline.
// enqueue must return without running the job. Jobs must run one at a time in order,
// and Tick must be called after each one to resume the waiting key press.
func WithClipboardQueue(enqueue func(job func())) Option {
	return withClipboardQueue(enqueue)
}

// NewSimulatedKeyboard creates a remapping engine.
func NewSimulatedKeyboard(cfg config.Config, output Output, opts ...Option) *SimulatedKeyboard {
	return newSimulatedKeyboard(cfg, output, opts...)
}
