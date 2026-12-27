//go:build windows && e2e

package env

import (
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/zakuro9715/DvorakZ/keys"
)

var (
	getClassName = user32.NewProc("GetClassNameW")
	postMessage  = user32.NewProc("PostMessageW")
	shellExecute = syscall.NewLazyDLL("shell32.dll").NewProc("ShellExecuteW")
)

func altTab(t *testing.T, from, to uintptr) {
	t.Helper()
	focusWindow(t, from)

	sendEvent(t, keys.LeftAlt, false)
	altHeld := true
	releaseAlt := func() {
		if altHeld {
			altHeld = false
			sendEvent(t, keys.LeftAlt, true)
		}
	}
	defer releaseAlt()
	tapKey(t, keys.Tab)
	// The switcher must take the focus. Otherwise, the test would not cover it.
	switcher := waitForeground(t, "the task switcher", func(window uintptr) bool {
		switch className(window) {
		case "XamlExplorerHostIslandWindow", "MultitaskingViewFrame":
			return true
		default:
			return false
		}
	})
	t.Logf("task switcher: class=%q", className(switcher))
	releaseAlt()

	// Confirm the highlighted window if the switcher stays open after Alt is released.
	pumpMessages(500 * time.Millisecond)
	if foreground, _, _ := getForeground.Call(); foreground == switcher {
		tapKey(t, keys.Enter)
	}
	waitForeground(t, "the window selected with Alt+Tab", func(window uintptr) bool { return window == to })
	_, _, _ = setFocus.Call(to)
	// Discard the messages of Alt and Tab.
	pumpMessages(100 * time.Millisecond)
}

func openSettings(t *testing.T) {
	t.Helper()
	const (
		showNormal = 1
		wmClose    = 0x0010
	)
	uri, err := syscall.UTF16PtrFromString("ms-settings:")
	if err != nil {
		t.Fatal(err)
	}
	// Values up to 32 are errors.
	if result, _, err := shellExecute.Call(0, 0, uintptr(unsafe.Pointer(uri)), 0, 0, showNormal); result <= 32 {
		t.Fatalf("open Settings: %v (%d)", err, result)
	}
	window := waitForeground(t, "Settings", func(window uintptr) bool {
		return className(window) == "ApplicationFrameWindow"
	})
	t.Cleanup(func() { _, _, _ = postMessage.Call(window, wmClose, 0, 0) })
}

// waitForeground waits until a window that matches gets the focus and returns it.
func waitForeground(t *testing.T, name string, matches func(window uintptr) bool) uintptr {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		window, _, _ := getForeground.Call()
		if window != 0 && matches(window) {
			return window
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s (foreground %#x, class %q)", name, window, className(window))
		}
		pumpMessages(10 * time.Millisecond)
	}
}

// pumpMessages keeps the windows of the calling thread responsive for the duration.
func pumpMessages(duration time.Duration) {
	const pmRemove = 0x0001
	for deadline := time.Now().Add(duration); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		var msg keyboardMessage
		for {
			pending, _, _ := peekMessage.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0, pmRemove)
			if pending == 0 {
				break
			}
			_, _, _ = dispatchMessage.Call(uintptr(unsafe.Pointer(&msg)))
		}
	}
}

func tapKey(t *testing.T, scanCode uint16) {
	t.Helper()
	sendEvent(t, scanCode, false)
	sendEvent(t, scanCode, true)
}

func sendEvent(t *testing.T, scanCode uint16, up bool) {
	t.Helper()
	const (
		inputKeyboard = 1
		keyUpFlag     = 0x0002
		scanCodeFlag  = 0x0008
	)
	input := keyboardInput{kind: inputKeyboard, scanCode: scanCode, flags: scanCodeFlag}
	if up {
		input.flags |= keyUpFlag
	}
	if sent, _, err := sendInput.Call(1, uintptr(unsafe.Pointer(&input)), unsafe.Sizeof(input)); sent != 1 {
		t.Errorf("send scan code %#02x (up: %t): %v", scanCode, up, err)
	}
}

func className(window uintptr) string {
	var class [257]uint16
	length, _, _ := getClassName.Call(window, uintptr(unsafe.Pointer(&class[0])), uintptr(len(class)))
	return syscall.UTF16ToString(class[:length])
}
