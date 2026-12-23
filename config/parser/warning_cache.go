package parser

import (
	"bytes"
	"os"
)

// includeSnapshot records the includes a result depends on, by the path used to load them.
type includeSnapshot struct {
	// targets holds canonical paths, or "" if the path could not be resolved.
	targets map[string]string
	// files holds contents, or nil if the file could not be read.
	files map[string][]byte
}

func newIncludeSnapshot() includeSnapshot {
	return includeSnapshot{targets: make(map[string]string), files: make(map[string][]byte)}
}

func (s includeSnapshot) unchanged() bool {
	// A link can point to another file with the same contents, which can add or remove a cycle.
	for path, want := range s.targets {
		if got, _ := canonicalPath(path); got != want {
			return false
		}
	}
	for path, want := range s.files {
		got := readRegularFile(path)
		if (got == nil) != (want == nil) || !bytes.Equal(got, want) {
			return false
		}
	}
	return true
}

// fresh reports whether the cached warnings still apply to the configuration.
func (c *WarningCache) fresh(path string, data []byte) bool {
	return c.includes.files != nil && c.path == path && bytes.Equal(c.data, data) && c.includes.unchanged()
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
