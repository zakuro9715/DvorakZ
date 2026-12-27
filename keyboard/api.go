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

// NewSimulatedKeyboard creates a remapping engine.
func NewSimulatedKeyboard(cfg config.Config, output Output, opts ...Option) *SimulatedKeyboard {
	return newSimulatedKeyboard(cfg, output, opts...)
}
