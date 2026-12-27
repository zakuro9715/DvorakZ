// Package parser parses DvorakZ configuration files in .dvk and .toml formats.
package parser

import (
	"io"

	"github.com/zakuro9715/DvorakZ/config"
)

// Format identifies a configuration file format.
type Format string

// Supported configuration formats.
const (
	// FormatAuto selects the format from the file extension.
	FormatAuto Format = ""
	FormatDVK  Format = "dvk"
	// FormatDvorakZ is an alias for FormatDVK.
	FormatDvorakZ Format = "dvorakz"
	FormatTOML    Format = "toml"
)

// Canonical returns the underlying format for an alias.
func (f Format) Canonical() Format {
	if f == FormatDvorakZ {
		return FormatDVK
	}
	return f
}

// Option configures parsing and environment resolution.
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
	format        Format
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
// Paths with a .toml extension (case-insensitive) are parsed as TOML, known unsupported formats such as .yaml are rejected,
// and all other paths are parsed as .dvk.
func LoadFile(path string, opts ...Option) (config.Config, error) {
	return loadFile(path, FormatAuto, opts...)
}

// LoadFileAs is like LoadFile, but parses the file as format regardless of its extension.
// Included files are still parsed according to their extensions.
func LoadFileAs(path string, format Format, opts ...Option) (config.Config, error) {
	return loadFile(path, format, opts...)
}

// Parse parses and validates configuration bytes using the specified format.
func Parse(data []byte, format Format, opts ...Option) (config.Config, error) {
	return parse(data, format, opts...)
}

// ParseFile parses and validates configuration bytes and attaches path to diagnostics.
// Paths with a .toml extension (case-insensitive) are parsed as TOML, known unsupported formats such as .yaml are rejected,
// and all other paths are parsed as .dvk.
func ParseFile(path string, data []byte, opts ...Option) (config.Config, error) {
	return parseFile(path, data, opts...)
}

// WriteResolvedFile writes the validated configuration with includes and environment conditions expanded, in the format of the file.
func WriteResolvedFile(w io.Writer, path string, opts ...Option) error {
	return writeResolvedFile(w, path, FormatAuto, FormatAuto, opts...)
}

// WriteResolvedFileAs is like WriteResolvedFile, but parses the file as input and writes it as output.
// FormatAuto selects input from the extension, and output from input.
// Settings that cannot be expressed in TOML, such as reserved layer names or env-style names, are errors for TOML output.
func WriteResolvedFileAs(w io.Writer, path string, input, output Format, opts ...Option) error {
	return writeResolvedFile(w, path, input, output, opts...)
}
