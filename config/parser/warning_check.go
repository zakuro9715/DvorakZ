package parser

import (
	"bytes"
	"maps"
)

func (c *WarningCheck) takeNext() func() error {
	next := c.next
	c.next = nil
	return next
}

// sameInput compares the root target and the files loaded in the current environment.
// Files used only in other environments are not read again, since they may be on a slow or disconnected drive.
func (c *WarningCheck) sameInput(other WarningCheck) bool {
	return c.path == other.path && c.canonicalRoot == other.canonicalRoot &&
		maps.EqualFunc(c.files, other.files, func(a, b envFile) bool {
			return bytes.Equal(a.source.data, b.source.data)
		})
}
