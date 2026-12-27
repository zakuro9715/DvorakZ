//go:build windows

package windows

import (
	"fmt"
	"io"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/keyboard"
)

const (
	eventSystemForeground          = 0x0003
	eventObjectNameChange          = 0x800C
	wineventOutOfContext           = 0x0000
	processQueryLimitedInformation = 0x1000

	// UWP applications run in their own process inside a frame owned by this host.
	frameHostSuffix = `\applicationframehost.exe`

	wmForegroundRetry       = wmTimerCallback + 1
	foregroundRetryInterval = 100 * time.Millisecond
	maxForegroundRetries    = 50

	consoleWindowClass = "ConsoleWindowClass"
	maxClassNameLength = 256
	maxTitleLength     = 1024
)

var (
	procGetForegroundWindow      procedure = user32.NewProc("GetForegroundWindow")
	procFindWindowExW            procedure = user32.NewProc("FindWindowExW")
	procGetClassNameW            procedure = user32.NewProc("GetClassNameW")
	procGetWindowThreadProcessID procedure = user32.NewProc("GetWindowThreadProcessId")
	procSetWinEventHook          procedure = user32.NewProc("SetWinEventHook")
	procUnhookWinEvent           procedure = user32.NewProc("UnhookWinEvent")
	// InternalGetWindowText reads the title without waiting for the window to respond.
	procInternalGetWindowText      procedure = user32.NewProc("InternalGetWindowText")
	procQueryFullProcessImageNameW procedure = kernel32.NewProc("QueryFullProcessImageNameW")

	coreWindowClass, _ = syscall.UTF16PtrFromString("Windows.UI.Core.CoreWindow")
)

// foregroundWatcher reports the focused application. It is used only on the hook thread.
type foregroundWatcher struct {
	simulated   *keyboard.SimulatedKeyboard
	timer       *hookTimer
	debugOutput io.Writer
	hook        uintptr
	titleHook   uintptr
	onTitle     uintptr
	window      uintptr
	announced   uintptr // The window of the last foreground event.
	waits       int     // Remaining retries until announced gets the focus.
	title       string
	hosted      bool
	logged      config.Window
	retries     int // Remaining retries until the focused application is identified.
	retryTimer  *time.Timer
}

// watchForeground reports the focused window now and whenever the focus or its title changes.
// Windows delivers changes through the message loop of the calling thread, which
// must call retry when it receives wmForegroundRetry.
func watchForeground(simulated *keyboard.SimulatedKeyboard, timer *hookTimer, debugOutput io.Writer) (*foregroundWatcher, error) {
	w := &foregroundWatcher{simulated: simulated, timer: timer, debugOutput: debugOutput}
	callback := func(_, _, window, _, _, _, _ uintptr) uintptr {
		w.announced = window
		// The event may be older than the window that a key press already synchronized.
		w.syncWindow()
		// It may also arrive before the window gets the focus, as with starting UWP applications.
		if window != w.window {
			w.waits = maxForegroundRetries
			w.scheduleRetry()
		}
		return 0
	}
	w.onTitle = syscall.NewCallback(func(_, _, window, object, child, _, _ uintptr) uintptr {
		// Zero object and child IDs denote the window itself.
		if window == w.window && int32(object) == 0 && int32(child) == 0 {
			// The window may have closed or lost the focus since the event was queued.
			w.syncWindow()
		}
		return 0
	})
	hook, _, err := syscall.SyscallN(procSetWinEventHook.Addr(), eventSystemForeground, eventSystemForeground,
		0, syscall.NewCallback(callback), 0, 0, wineventOutOfContext)
	if hook == 0 {
		return nil, fmt.Errorf("install foreground event hook: %w", err)
	}
	w.hook = hook
	w.syncWindow()
	return w, nil
}

// syncWindow applies changes whose events have not arrived yet.
// It keeps the last window while none has the focus, which happens briefly during activation,
// and while the user is choosing the next window in the task switcher.
func (w *foregroundWatcher) syncWindow() {
	window, _, _ := syscall.SyscallN(procGetForegroundWindow.Addr())
	switch {
	case window == 0, window != w.window && isTaskSwitcher(window):
		w.scheduleRetry()
	case window != w.window:
		w.focus(window)
	case w.hosted || windowTitle(window) != w.title:
		w.update()
	}
}

func (w *foregroundWatcher) focus(window uintptr) {
	w.stopRetry()
	w.window = window
	w.retries = maxForegroundRetries
	w.watchTitle()
	w.update()
}

// watchTitle limits title events to the thread of the focused window because they are frequent.
func (w *foregroundWatcher) watchTitle() {
	w.unwatchTitle()
	var processID uint32
	thread, _, _ := syscall.SyscallN(procGetWindowThreadProcessID.Addr(), w.window, uintptr(unsafe.Pointer(&processID)))
	if thread == 0 {
		return
	}
	// Windows reports the process attached to a console instead of the owner of its window.
	if class, _ := windowClass(w.window); class == consoleWindowClass {
		processID, thread = 0, 0
	}
	hook, _, err := syscall.SyscallN(procSetWinEventHook.Addr(), eventObjectNameChange, eventObjectNameChange,
		0, w.onTitle, uintptr(processID), thread, wineventOutOfContext)
	if hook == 0 {
		debugf(w.debugOutput, "install title event hook: %v", err)
	}
	w.titleHook = hook
}

func (w *foregroundWatcher) unwatchTitle() {
	if w.titleHook != 0 {
		_, _, _ = syscall.SyscallN(procUnhookWinEvent.Addr(), w.titleHook)
		w.titleHook = 0
	}
}

func (w *foregroundWatcher) retry() {
	if !w.retrying() {
		return
	}
	w.retries = max(w.retries-1, 0)
	w.waits = max(w.waits-1, 0)
	w.stopRetry()
	// The window may have closed since the retry was scheduled.
	w.syncWindow()
	w.scheduleRetry()
}

func (w *foregroundWatcher) retrying() bool {
	return w.retries > 0 || w.waits > 0 && w.announced != w.window
}

func (w *foregroundWatcher) update() {
	path, hosted, err := applicationPath(w.window)
	if hosted && !w.hosted {
		// The window of an identified application can be detached for a moment.
		w.retries = maxForegroundRetries
	}
	w.hosted = hosted
	// An application that still cannot be identified after the retries is unknown, not starting.
	pending := hosted && w.retries > 0
	if err != nil {
		debugf(w.debugOutput, "identify focused application: %v", err)
	}
	class, err := windowClass(w.window)
	if err != nil {
		debugf(w.debugOutput, "identify focused window: %v", err)
	}
	w.title = windowTitle(w.window)
	if focused := (config.Window{Exe: path, Class: class, Title: w.title}); focused != w.logged {
		debugf(w.debugOutput, "focused window: exe=%q class=%q title=%q", path, class, w.title)
		w.logged = focused
	}
	if err := w.simulated.SetApplication(config.Window{Handle: w.window, Exe: path, Class: class, Title: w.title, Pending: pending}, time.Now()); err != nil {
		debugf(w.debugOutput, "apply focused application: %v", err)
	}
	w.timer.sync(w.simulated.NextDeadline())
	if !hosted {
		w.retries = 0
		w.stopRetry()
	}
	w.scheduleRetry()
}

func (w *foregroundWatcher) scheduleRetry() {
	if w.retrying() && w.retryTimer == nil {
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
	w.unwatchTitle()
	_, _, _ = syscall.SyscallN(procUnhookWinEvent.Addr(), w.hook)
}

// isTaskSwitcher reports whether window is a shell window shown while switching windows.
func isTaskSwitcher(window uintptr) bool {
	class, _ := windowClass(window)
	switch class {
	case "XamlExplorerHostIslandWindow", // Windows 11
		"MultitaskingViewFrame", // Windows 10
		"ForegroundStaging":     // Takes the focus briefly before the task switcher opens.
		return true
	}
	return false
}

// windowTitle returns the title of window, or an empty title when it has none.
func windowTitle(window uintptr) string {
	var title [maxTitleLength + 1]uint16
	length, _, _ := syscall.SyscallN(procInternalGetWindowText.Addr(), window, uintptr(unsafe.Pointer(&title[0])), uintptr(len(title)))
	return syscall.UTF16ToString(title[:length])
}

// windowClass returns the class name of window.
func windowClass(window uintptr) (string, error) {
	var class [maxClassNameLength + 1]uint16
	length, _, err := syscall.SyscallN(procGetClassNameW.Addr(), window, uintptr(unsafe.Pointer(&class[0])), uintptr(len(class)))
	if length == 0 {
		return "", fmt.Errorf("get window class: %w", err)
	}
	return syscall.UTF16ToString(class[:length]), nil
}

// applicationPath returns the executable path of the application shown in window.
// Hosted reports that the path is empty because window is a UWP frame and the window
// of the application is not attached yet or cannot be identified.
func applicationPath(window uintptr) (path string, hosted bool, err error) {
	path, err = processPath(window)
	if err != nil || !strings.HasSuffix(strings.ToLower(path), frameHostSuffix) {
		return path, false, err
	}
	child, _, _ := syscall.SyscallN(procFindWindowExW.Addr(), window, 0, uintptr(unsafe.Pointer(coreWindowClass)), 0)
	if child == 0 {
		return "", true, nil
	}
	path, err = processPath(child)
	return path, err != nil, err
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
