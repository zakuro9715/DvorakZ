package parser

import (
	"bytes"
	"maps"
)

func (c *WarningCheck) warnings() error {
	if c.run != nil {
		c.issues = c.run()
		c.run = nil
	}
	if len(c.issues) == 0 {
		return nil
	}
	return newSortedValidationError(c.issues)
}

// sameInput compares the files loaded in the current environment. Files used only in other
// environments are not read again, since they may be on a slow or disconnected drive.
func (c *WarningCheck) sameInput(other WarningCheck) bool {
	return c.path == other.path && maps.EqualFunc(c.files, other.files, func(a, b envFile) bool {
		return bytes.Equal(a.source.data, b.source.data)
	})
}
