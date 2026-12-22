//go:build windows && e2e

package env

import (
	"testing"
)

// BuildRemapper compiles the Windows remapper into the test temporary directory.
func BuildRemapper(t *testing.T) string {
	t.Helper()
	return buildRemapper(t)
}

// NewReceiver creates a foreground window that records keyboard input.
func NewReceiver(t *testing.T) uintptr {
	t.Helper()
	return newReceiver(t)
}

// StartRemapper launches the remapper with the supplied configuration.
func StartRemapper(t *testing.T, exe, configText string) {
	t.Helper()
	startRemapper(t, exe, configText)
}

// AssertKey sends a key and checks the input received by the window.
func AssertKey(t *testing.T, window uintptr, source, destination uint16) {
	t.Helper()
	assertKey(t, window, source, destination)
}
