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

// sameInput compares the paths, targets, and bytes captured during the initial load.
func (c *WarningCheck) sameInput(other WarningCheck) bool {
	return c.path == other.path && c.format == other.format && c.canonicalRoot == other.canonicalRoot &&
		bytes.Equal(c.data, other.data) && maps.EqualFunc(c.includes, other.includes, func(a, b loadedInclude) bool {
		return a.canonical == b.canonical && bytes.Equal(a.data, b.data)
	})
}
