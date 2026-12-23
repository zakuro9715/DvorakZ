//go:build windows

package windows

import (
	"fmt"
	"io"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"github.com/zakuro9715/DvorakZ/keyboard"
)

const (
	eventSystemForeground          = 0x0003
	wineventOutOfContext           = 0x0000
	processQueryLimitedInformation = 0x1000

	// UWP applications run in their own process inside a frame owned by this host.
	frameHostSuffix = `\applicationframehost.exe`

	wmForegroundRetry       = wmTimerCallback + 1
	foregroundRetryInterval = 100 * time.Millisecond
	maxForegroundRetries    = 50

	maxClassNameLength = 256
)

var (
	procGetForegroundWindow        procedure = user32.NewProc("GetForegroundWindow")
	procFindWindowExW              procedure = user32.NewProc("FindWindowExW")
	procGetClassNameW              procedure = user32.NewProc("GetClassNameW")
	procGetWindowThreadProcessID   procedure = user32.NewProc("GetWindowThreadProcessId")
	procSetWinEventHook            procedure = user32.NewProc("SetWinEventHook")
	procUnhookWinEvent             procedure = user32.NewProc("UnhookWinEvent")
	procQueryFullProcessImageNameW procedure = kernel32.NewProc("QueryFullProcessImageNameW")

	coreWindowClass, _ = syscall.UTF16PtrFromString("Windows.UI.Core.CoreWindow")
)

// foregroundWatcher reports the focused application. It is used only on the hook thread.
type foregroundWatcher struct {
	simulated   *keyboard.SimulatedKeyboard
	timer       *hookTimer
	debugOutput io.Writer
	hook        uintptr
	window      uintptr
	logged      string
	retries     int
	retryTimer  *time.Timer
}

// watchForeground reports the focused application now and on every focus change.
// Windows delivers changes through the message loop of the calling thread, which
// must call retry when it receives wmForegroundRetry.
func watchForeground(simulated *keyboard.SimulatedKeyboard, timer *hookTimer, debugOutput io.Writer) (*foregroundWatcher, error) {
	w := &foregroundWatcher{simulated: simulated, timer: timer, debugOutput: debugOutput}
	callback := func(_, _, window, _, _, _, _ uintptr) uintptr {
		w.focus(window)
		return 0
	}
	hook, _, err := syscall.SyscallN(procSetWinEventHook.Addr(), eventSystemForeground, eventSystemForeground,
		0, syscall.NewCallback(callback), 0, 0, wineventOutOfContext)
	if hook == 0 {
		return nil, fmt.Errorf("install foreground event hook: %w", err)
	}
	w.hook = hook
	window, _, _ := syscall.SyscallN(procGetForegroundWindow.Addr())
	w.focus(window)
	return w, nil
}

func (w *foregroundWatcher) focus(window uintptr) {
	w.window = window
	w.retries = maxForegroundRetries
	w.update()
}

func (w *foregroundWatcher) retry() {
	if w.retries > 0 {
		w.retries--
		w.update()
	}
}

func (w *foregroundWatcher) update() {
	w.stopRetry()
	path, hosted, err := applicationPath(w.window)
	if err != nil {
		debugf(w.debugOutput, "identify focused application: %v", err)
	}
	class, err := windowClass(w.window)
	if err != nil {
		debugf(w.debugOutput, "identify focused window: %v", err)
	}
	if focused := fmt.Sprintf("exe=%q class=%q", path, class); focused != w.logged {
		debugf(w.debugOutput, "focused window: %s", focused)
		w.logged = focused
	}
	if err := w.simulated.SetApplication(path, class, time.Now()); err != nil {
		debugf(w.debugOutput, "apply focused application: %v", err)
	}
	w.timer.sync(w.simulated.NextDeadline())
	if !hosted {
		w.retries = 0
	}
	if w.retries > 0 {
		threadID := w.timer.threadID
		w.retryTimer = time.AfterFunc(foregroundRetryInterval, func() {
			_, _, _ = syscall.SyscallN(procPostThreadMessageW.Addr(), threadID, wmForegroundRetry, 0, 0)
		})
	}
}

func (w *foregroundWatcher) stopRetry() {
	if w.retryTimer != nil {
		w.retryTimer.Stop()
		w.retryTimer = nil
	}
}

func (w *foregroundWatcher) stop() {
	w.stopRetry()
	_, _, _ = syscall.SyscallN(procUnhookWinEvent.Addr(), w.hook)
}

// windowClass returns the class name of window, or an empty name when no window has the focus.
func windowClass(window uintptr) (string, error) {
	if window == 0 {
		return "", nil
	}
	var class [maxClassNameLength + 1]uint16
	length, _, err := syscall.SyscallN(procGetClassNameW.Addr(), window, uintptr(unsafe.Pointer(&class[0])), uintptr(len(class)))
	if length == 0 {
		return "", fmt.Errorf("get window class: %w", err)
	}
	return syscall.UTF16ToString(class[:length]), nil
}

// applicationPath returns the executable path of the application shown in window,
// or an empty path when no window has the focus. Hosted reports that the path is
// the UWP frame host because the window of the application is not attached yet.
func applicationPath(window uintptr) (path string, hosted bool, err error) {
	if window == 0 {
		return "", false, nil
	}
	path, err = processPath(window)
	if err != nil || !strings.HasSuffix(strings.ToLower(path), frameHostSuffix) {
		return path, false, err
	}
	child, _, _ := syscall.SyscallN(procFindWindowExW.Addr(), window, 0, uintptr(unsafe.Pointer(coreWindowClass)), 0)
	if child == 0 {
		return path, true, nil
	}
	path, err = processPath(child)
	return path, false, err
}

// processPath returns the executable path of the process that owns window.
func processPath(window uintptr) (string, error) {
	var processID uint32
	thread, _, err := syscall.SyscallN(procGetWindowThreadProcessID.Addr(), window, uintptr(unsafe.Pointer(&processID)))
	if thread == 0 {
		return "", fmt.Errorf("get window process: %w", err)
	}
	process, openErr := syscall.OpenProcess(processQueryLimitedInformation, false, processID)
	if openErr != nil {
		return "", fmt.Errorf("open process %d: %w", processID, openErr)
	}
	defer func() { _ = syscall.CloseHandle(process) }()

	path := make([]uint16, syscall.MAX_LONG_PATH)
	size := uint32(len(path))
	ok, _, err := syscall.SyscallN(procQueryFullProcessImageNameW.Addr(), uintptr(process), 0,
		uintptr(unsafe.Pointer(&path[0])), uintptr(unsafe.Pointer(&size)))
	if ok == 0 {
		return "", fmt.Errorf("get executable path of process %d: %w", processID, err)
	}
	return syscall.UTF16ToString(path[:size]), nil
}
