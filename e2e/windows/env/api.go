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

// Remapper is a running remapper process.
type Remapper struct {
	lines chan string   // Debug output, closed when reading stops.
	done  chan struct{} // Closed after the process exits.
}

// StartRemapper launches the remapper with the supplied configuration.
func StartRemapper(t *testing.T, exe, configText string) *Remapper {
	t.Helper()
	return startRemapper(t, exe, configText)
}

// WaitLog waits until the debug output has a line that contains text.
func (r *Remapper) WaitLog(t *testing.T, text string) {
	t.Helper()
	r.waitLog(t, text)
}

// WaitExit waits until the remapper exits.
func (r *Remapper) WaitExit(t *testing.T) {
	t.Helper()
	r.waitExit(t)
}

// AltTab switches from one window to the previous one with the Windows task switcher.
// Both windows must belong to the calling thread.
func AltTab(t *testing.T, from, to uintptr) {
	t.Helper()
	altTab(t, from, to)
}

// OpenSettings starts the Settings app, which is a UWP application, and waits until it has the focus.
func OpenSettings(t *testing.T) {
	t.Helper()
	openSettings(t)
}

// TapKey sends a key to the focused window of any process.
func TapKey(t *testing.T, scanCode uint16) {
	t.Helper()
	tapKey(t, scanCode)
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
