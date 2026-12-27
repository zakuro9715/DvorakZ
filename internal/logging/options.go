// Package logging defines the logging options shared by the CLI and remapping backend.
package logging

import "io"

// Level selects the detail included in diagnostic logs.
type Level uint8

const (
	// Debug logs configuration and remapping diagnostics.
	Debug Level = iota
	// Trace also logs every key input and output.
	Trace
)

// Options selects the diagnostic level and destination. A nil Output disables logging.
type Options struct {
	Output io.Writer
	Level  Level
}
