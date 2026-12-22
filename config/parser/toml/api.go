// Package toml parses DvorakZ TOML configuration files.
package toml

import (
	"io"

	"github.com/zakuro9715/DvorakZ/config"
)

// LoadFile reads, parses, and validates a configuration file.
func LoadFile(path string) (config.Config, error) {
	return loadFile(path)
}

// WriteResolvedFile writes the validated configuration with includes expanded.
func WriteResolvedFile(w io.Writer, path string) error {
	return writeResolvedFile(w, path)
}

// Parse decodes TOML and validates action references and configured bindings.
func Parse(data []byte) (config.Config, error) {
	return parseFile("", data)
}

// ParseFile validates configuration bytes and attaches path to diagnostics.
func ParseFile(path string, data []byte) (config.Config, error) {
	return parseFile(path, data)
}
