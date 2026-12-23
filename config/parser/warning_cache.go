package parser

import (
	"bytes"
	"os"
)

// fresh reports whether the cached warnings still apply to the configuration.
func (c *WarningCache) fresh(path string, data []byte) bool {
	if c.files == nil || c.path != path || !bytes.Equal(c.data, data) {
		return false
	}
	for file, want := range c.files {
		got := readRegularFile(file)
		if (got == nil) != (want == nil) || !bytes.Equal(got, want) {
			return false
		}
	}
	return true
}

// readRegularFile returns nil if path cannot be read as a regular file.
func readRegularFile(path string) []byte {
	// Opening a named pipe would block.
	if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
		return nil
	}
	data, _ := os.ReadFile(path)
	return data
}
