// Package gui implements the native Gio graphical user interface for the DvorakZ simulator.
package gui

import (
	"context"

	"github.com/zakuro9715/DvorakZ/config/formats"
	"github.com/zakuro9715/DvorakZ/internal/simulator/ui"
)

// Option configures the GUI simulator program.
type Option func(*runConfig)

type runConfig struct {
	customPath     string
	customSource   string
	configFormat   formats.Format
	keyboardLayout ui.KeyboardLayout
}

// WithInitialConfig sets the initial configuration loaded from path.
func WithInitialConfig(path, source string) Option {
	return func(c *runConfig) {
		c.customPath = path
		c.customSource = source
	}
}

// WithConfigFormat reads the initial configuration as format regardless of its extension.
func WithConfigFormat(format formats.Format) Option {
	return func(c *runConfig) {
		c.configFormat = format
	}
}

// WithKeyboardLayout interprets input using the named physical keyboard layout.
func WithKeyboardLayout(name string) (Option, error) {
	layout, err := ui.LookupKeyboardLayout(name)
	if err != nil {
		return nil, err
	}
	return func(c *runConfig) {
		c.keyboardLayout = layout
	}, nil
}

// Run starts the interactive Gio simulator window and blocks until exit or cancellation.
func Run(ctx context.Context, opts ...Option) error {
	return run(ctx, opts...)
}
