// Package logging defines the logging options shared by the CLI and remapping backend.
package logging

import "io"

// Options sets the debug log destination. A nil Output disables debug logging.
type Options struct {
	Output io.Writer
}
