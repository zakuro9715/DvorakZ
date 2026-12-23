// Package dvk parses DvorakZ .dvk configuration files.
package dvk

import (
	"io"

	"github.com/zakuro9715/DvorakZ/config"
)

// LoadFile reads, parses, and validates a .dvk configuration file.
func LoadFile(path string) (config.Config, error) {
	_, loaded, err := loadFile(path, false)
	return loaded, err
}

// Parse parses and validates .dvk configuration bytes.
func Parse(data []byte) (config.Config, error) {
	return ParseFile("", data)
}

// ParseFile parses and validates .dvk configuration bytes and attaches path to diagnostics.
func ParseFile(path string, data []byte) (config.Config, error) {
	_, loaded, err := parseFile(path, data, false)
	return loaded, err
}

// LoadTOMLFile reads, parses, and validates a TOML configuration file.
func LoadTOMLFile(path string) (config.Config, error) {
	_, loaded, err := loadFile(path, true)
	return loaded, err
}

// ParseTOMLFile parses and validates TOML configuration bytes and attaches path to diagnostics.
func ParseTOMLFile(path string, data []byte) (config.Config, error) {
	_, loaded, err := parseFile(path, data, true)
	return loaded, err
}

// WriteResolvedTOMLFile writes the validated TOML configuration with includes expanded.
func WriteResolvedTOMLFile(w io.Writer, path string) error {
	return writeResolvedTOMLFile(w, path)
}
