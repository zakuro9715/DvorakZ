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

// CopyExecutable copies the test executable under a distinct name.
func CopyExecutable(t *testing.T, executable string) string {
	t.Helper()
	return copyExecutable(t, executable)
}

// NewOtherWindow waits for the parent to grant foreground access and creates a window.
func NewOtherWindow(t *testing.T) uintptr {
	t.Helper()
	return newOtherWindow(t)
}

// RunOtherWindow runs a window test in a separate executable.
func RunOtherWindow(t *testing.T, executable, testName string) {
	t.Helper()
	runOtherWindow(t, executable, testName)
}

// FocusWindow activates a window from its owning thread.
func FocusWindow(t *testing.T, window uintptr) {
	t.Helper()
	focusWindow(t, window)
}

// AssertKeyAfterFocus allows the previous mapping while the foreground event is pending.
func AssertKeyAfterFocus(t *testing.T, window uintptr, source, destination, previous uint16) {
	t.Helper()
	assertKeyAfterFocus(t, window, source, destination, previous)
}
