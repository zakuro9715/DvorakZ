// Package dvk parses DvorakZ .dvk configuration files.
package dvk

import (
	"github.com/zakuro9715/DvorakZ/config"
)

// LoadFile reads, parses, and validates a .dvk configuration file.
func LoadFile(path string) (config.Config, error) {
	return loadFile(path)
}

// Parse parses and validates .dvk configuration bytes.
func Parse(data []byte) (config.Config, error) {
	return parseFile("", data)
}

// ParseFile parses and validates .dvk configuration bytes and attaches path to diagnostics.
func ParseFile(path string, data []byte) (config.Config, error) {
	return parseFile(path, data)
}
