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

// WarningCache keeps the result of WithWarnings until the configuration or a file it
// includes changes. The zero value is ready to use. It must not be shared between
// different environments or used concurrently.
type WarningCache struct {
	path     string
	data     []byte
	includes includeSnapshot
	issues   []error
}

// WithWarningCache makes WithWarnings reuse the result in cache while no file has changed.
func WithWarningCache(cache *WarningCache) Option {
	return withWarningCache(cache)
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
