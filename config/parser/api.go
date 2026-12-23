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

// WarningCheck provides checks for problems in other environments, to be run separately from
// loading. The zero value is ready to use. It must not be shared between different
// environments or used concurrently.
type WarningCheck struct {
	path          string
	canonicalRoot string
	data          []byte
	includes      map[string]loadedInclude
	next          func() error
}

// Next returns a check of the last valid configuration, or nil if there is nothing new to
// check since the previous call. The check returns the problems found, if any. It reuses
// loaded includes and reads additional includes from disk. It can run while other
// configurations are loaded.
func (c *WarningCheck) Next() func() error {
	return c.takeNext()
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
