package parser

import (
	"io"

	"github.com/zakuro9715/DvorakZ/config"
)

// Option configures configuration parsing.
type Option func(*parseOptions)

// WithLookupEnv sets the environment variable lookup function used during conditional resolution.
func WithLookupEnv(fn func(string) (string, bool)) Option {
	return withLookupEnv(fn)
}

// WithWarnings also validates the configuration under other environment variable values and
// passes any problems found there to fn. It is called only when the configuration is valid
// in the current environment.
func WithWarnings(fn func(error)) Option {
	return withWarnings(fn)
}

// WarningCheck validates a configuration under other environment variable values on demand.
// The zero value is ready to use. It must not be shared between different environments or
// used concurrently.
type WarningCheck struct {
	path   string
	files  map[string]envFile
	run    func() []error
	issues []error
}

// Warnings returns the problems found in other environments for the last valid configuration.
// It reads included files that are inactive in the current environment, which can be slow.
// The result is kept until a file used in the current environment changes.
func (c *WarningCheck) Warnings() error {
	return c.warnings()
}

// WithWarningCheck prepares check for a valid configuration without running it.
func WithWarningCheck(check *WarningCheck) Option {
	return withWarningCheck(check)
}

// LoadFile reads, parses, and validates a configuration file.
func LoadFile(path string, opts ...Option) (config.Config, error) {
	return loadFile(path, opts...)
}

// WriteResolvedFile writes the validated configuration with includes and environment conditions expanded.
func WriteResolvedFile(w io.Writer, path string, opts ...Option) error {
	return writeResolvedFile(w, path, opts...)
}

// Parse decodes TOML and validates action references and configured bindings.
func Parse(data []byte, opts ...Option) (config.Config, error) {
	return parseFile("", data, opts...)
}

// ParseFile validates configuration bytes and attaches path to diagnostics.
func ParseFile(path string, data []byte, opts ...Option) (config.Config, error) {
	return parseFile(path, data, opts...)
}
