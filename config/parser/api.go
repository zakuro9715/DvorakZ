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
	FormatTOML Format = "toml"
)

// LoadFile reads, parses, and validates a configuration file.
// Paths with a .toml extension (case-insensitive) are parsed as TOML, known unsupported formats such as .yaml are rejected,
// and all other paths are parsed as .dvk.
func LoadFile(path string) (config.Config, error) {
	return loadFile(path, FormatAuto)
}

// LoadFileAs is like LoadFile, but parses the file as format regardless of its extension.
// Included files are still parsed according to their extensions.
func LoadFileAs(path string, format Format) (config.Config, error) {
	return loadFile(path, format)
}

// Parse parses and validates configuration bytes using the specified format.
func Parse(data []byte, format Format) (config.Config, error) {
	return parse(data, format)
}

// ParseFile parses and validates configuration bytes and attaches path to diagnostics.
// Paths with a .toml extension (case-insensitive) are parsed as TOML, known unsupported formats such as .yaml are rejected,
// and all other paths are parsed as .dvk.
func ParseFile(path string, data []byte) (config.Config, error) {
	return parseFile(path, data)
}

// WriteResolvedFile writes the validated configuration with includes expanded, in the format of the file.
func WriteResolvedFile(w io.Writer, path string) error {
	return writeResolvedFile(w, path, FormatAuto, FormatAuto)
}

// WriteResolvedFileAs is like WriteResolvedFile, but parses the file as input and writes it as output.
// FormatAuto selects input from the extension, and output from input.
// Settings that cannot be expressed in TOML, such as modifier chords in actions, are errors for TOML output.
func WriteResolvedFileAs(w io.Writer, path string, input, output Format) error {
	return writeResolvedFile(w, path, input, output)
}
