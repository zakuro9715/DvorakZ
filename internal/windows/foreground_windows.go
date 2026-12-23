//go:build windows

package windows

import (
	"fmt"
	"io"
	"syscall"
	"time"
	"unsafe"

	"github.com/zakuro9715/DvorakZ/keyboard"
)

const (
	eventSystemForeground          = 0x0003
	wineventOutOfContext           = 0x0000
	processQueryLimitedInformation = 0x1000
)

var (
	procGetForegroundWindow        procedure = user32.NewProc("GetForegroundWindow")
	procGetWindowThreadProcessID   procedure = user32.NewProc("GetWindowThreadProcessId")
	procSetWinEventHook            procedure = user32.NewProc("SetWinEventHook")
	procUnhookWinEvent             procedure = user32.NewProc("UnhookWinEvent")
	procQueryFullProcessImageNameW procedure = kernel32.NewProc("QueryFullProcessImageNameW")
)

// watchForeground reports the focused application now and on every focus change.
// Windows delivers changes through the message loop of the calling thread.
func watchForeground(simulated *keyboard.SimulatedKeyboard, timer *hookTimer, debugOutput io.Writer) (func(), error) {
	update := func(window uintptr) {
		path, err := foregroundPath(window)
		if err != nil {
			debugf(debugOutput, "identify focused application: %v", err)
		}
		if err := simulated.SetApplication(path, time.Now()); err != nil {
			debugf(debugOutput, "apply focused application: %v", err)
		}
		timer.sync(simulated.NextDeadline())
	}
	callback := func(_, _, window, _, _, _, _ uintptr) uintptr {
		update(window)
		return 0
	}
	hook, _, err := syscall.SyscallN(procSetWinEventHook.Addr(), eventSystemForeground, eventSystemForeground,
		0, syscall.NewCallback(callback), 0, 0, wineventOutOfContext)
	if hook == 0 {
		return nil, fmt.Errorf("install foreground event hook: %w", err)
	}
	window, _, _ := syscall.SyscallN(procGetForegroundWindow.Addr())
	update(window)
	return func() { _, _, _ = syscall.SyscallN(procUnhookWinEvent.Addr(), hook) }, nil
}

// foregroundPath returns the executable path of the process that owns window,
// or an empty path when no window has the focus.
func foregroundPath(window uintptr) (string, error) {
	if window == 0 {
		return "", nil
	}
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
