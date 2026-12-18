//go:build windows

package windows

import (
	"errors"
	"fmt"
	"io"
	"runtime"
	"sync"
	"syscall"
	"unicode/utf16"
	"unsafe"

	"github.com/zakuro9715/DvorakZ/keyboard"
)

const (
	wmTrayIcon      = 0x8001
	wmTrayStop      = 0x8002
	wmRightButtonUp = 0x0205

	nimAdd     = 0
	nimDelete  = 2
	trayIconID = 1

	trayActive = 1
	trayPause  = 2
	trayResume = 3
	trayExit   = 4
)

var (
	shell32                         = syscall.NewLazyDLL("shell32.dll")
	notifyIcon            procedure = shell32.NewProc("Shell_NotifyIconW")
	getModuleHandle                 = kernel32.NewProc("GetModuleHandleW")
	registerClass                   = user32.NewProc("RegisterClassW")
	registerWindowMessage           = user32.NewProc("RegisterWindowMessageW")
	createWindow                    = user32.NewProc("CreateWindowExW")
	destroyWindow         procedure = user32.NewProc("DestroyWindow")
	defWindowProc                   = user32.NewProc("DefWindowProcW")
	dispatchMessage                 = user32.NewProc("DispatchMessageW")
	getTrayMessage                  = user32.NewProc("GetMessageW")
	loadIcon                        = user32.NewProc("LoadIconW")
	postMessage                     = user32.NewProc("PostMessageW")
	createPopupMenu                 = user32.NewProc("CreatePopupMenu")
	destroyMenu                     = user32.NewProc("DestroyMenu")
	appendMenu                      = user32.NewProc("AppendMenuW")
	getCursorPos                    = user32.NewProc("GetCursorPos")
	setForegroundWindow             = user32.NewProc("SetForegroundWindow")
	trackPopupMenu                  = user32.NewProc("TrackPopupMenu")
	endMenu               procedure = user32.NewProc("EndMenu")

	trayWindows        sync.Map
	trayClassName      = utf16z("DvorakZ.Tray")
	trayWindowCallback = syscall.NewCallback(trayWindowProc)
)

type windowClass struct {
	style                              uint32
	windowProc                         uintptr
	classExtra, windowExtra            int32
	instance, icon, cursor, background uintptr
	menuName, className                *uint16
}

type notifyIconData struct {
	size                uint32
	window              uintptr
	id, flags, callback uint32
	icon                uintptr
	tip                 [128]uint16
	state, stateMask    uint32
	info                [256]uint16
	version             uint32
	infoTitle           [64]uint16
	infoFlags           uint32
	guid                [16]byte
	balloonIcon         uintptr
}

type tray struct {
	keyboard           *keyboard.SimulatedKeyboard
	data               notifyIconData
	taskbarCreated     uintptr
	menuOpen, stopping bool
}

func utf16z(value string) []uint16 {
	return append(utf16.Encode([]rune(value)), 0)
}

var trayClass = sync.OnceValues(func() (uintptr, error) {
	instance, _, err := getModuleHandle.Call(0)
	if instance == 0 {
		return 0, fmt.Errorf("get tray module: %w", err)
	}
	class := windowClass{
		windowProc: trayWindowCallback,
		instance:   instance,
		className:  &trayClassName[0],
	}
	if result, _, err := registerClass.Call(uintptr(unsafe.Pointer(&class))); result == 0 {
		return 0, fmt.Errorf("register tray window class: %w", err)
	}
	return instance, nil
})

type trayStartup struct {
	window uintptr
	err    error
}

func startTray(simulated *keyboard.SimulatedKeyboard, debug io.Writer) func() {
	ready := make(chan trayStartup, 1)
	done := make(chan struct{})
	go func() {
		defer close(done)
		runTray(simulated, ready)
	}()
	startup := <-ready
	if startup.err != nil {
		debugf(debug, "start notification area icon: %v", startup.err)
	}
	return func() {
		if startup.window != 0 {
			_, _, _ = postMessage.Call(startup.window, wmTrayStop, 0, 0)
		}
		<-done
	}
}

func runTray(simulated *keyboard.SimulatedKeyboard, ready chan<- trayStartup) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	t, err := newTray(simulated)
	if err != nil {
		ready <- trayStartup{err: err}
		return
	}
	defer t.close()
	ready <- trayStartup{window: t.data.window}
	var msg message
	for !t.stopping {
		result, _, _ := getTrayMessage.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(result) <= 0 {
			return
		}
		_, _, _ = dispatchMessage.Call(uintptr(unsafe.Pointer(&msg)))
	}
}

func newTray(simulated *keyboard.SimulatedKeyboard) (*tray, error) {
	instance, err := trayClass()
	if err != nil {
		return nil, err
	}
	restartName := utf16z("TaskbarCreated")
	restart, _, err := registerWindowMessage.Call(uintptr(unsafe.Pointer(&restartName[0])))
	if restart == 0 {
		return nil, fmt.Errorf("register taskbar restart message: %w", err)
	}
	const idiApplication = 32512
	icon, _, err := loadIcon.Call(0, idiApplication)
	if icon == 0 {
		return nil, fmt.Errorf("load tray icon: %w", err)
	}
	window, _, err := createWindow.Call(
		0, uintptr(unsafe.Pointer(&trayClassName[0])), 0, 0,
		0, 0, 0, 0, 0, 0, instance, 0,
	)
	if window == 0 {
		return nil, fmt.Errorf("create tray window: %w", err)
	}

	const nifMessageIconTip = 0x07
	t := &tray{
		keyboard:       simulated,
		taskbarCreated: restart,
		data: notifyIconData{
			size:     uint32(unsafe.Sizeof(notifyIconData{})),
			window:   window,
			id:       trayIconID,
			flags:    nifMessageIconTip,
			callback: wmTrayIcon,
			icon:     icon,
		},
	}
	copy(t.data.tip[:], utf16z("DvorakZ"))
	trayWindows.Store(window, t)
	if !t.notify(nimAdd) {
		t.close()
		return nil, errors.New("register notification area icon: Shell_NotifyIconW failed")
	}
	return t, nil
}

func (t *tray) notify(operation uintptr) bool {
	result, _, _ := syscall.SyscallN(notifyIcon.Addr(), operation, uintptr(unsafe.Pointer(&t.data)))
	return result != 0
}

func (t *tray) close() {
	t.notify(nimDelete)
	trayWindows.Delete(t.data.window)
	_, _, _ = syscall.SyscallN(destroyWindow.Addr(), t.data.window)
}

func trayWindowProc(window, msg, wParam, lParam uintptr) uintptr {
	if value, ok := trayWindows.Load(window); ok {
		t := value.(*tray)
		switch msg {
		case wmTrayStop:
			t.stopping = true
			if t.menuOpen {
				_, _, _ = syscall.SyscallN(endMenu.Addr())
			}
			return 0
		case t.taskbarCreated:
			if !t.stopping {
				t.notify(nimAdd)
			}
			return 0
		case wmTrayIcon:
			if wParam == trayIconID && lParam == wmRightButtonUp && !t.stopping && !t.menuOpen {
				t.showMenu()
			}
			return 0
		}
	}
	result, _, _ := defWindowProc.Call(window, msg, wParam, lParam)
	return result
}

func (t *tray) showMenu() {
	menu, _, _ := createPopupMenu.Call()
	if menu == 0 {
		return
	}
	defer func() { _, _, _ = destroyMenu.Call(menu) }()
	status := "Paused"
	command, label := trayResume, "再開"
	if !t.keyboard.Paused() {
		status = "Running"
		command, label = trayPause, "一時停止"
	}
	statusFlags := uintptr(0)
	if !t.keyboard.Paused() {
		statusFlags = 0x0008 // MF_CHECKED
	}
	if !appendTrayItem(menu, trayActive, status, statusFlags) ||
		!appendTrayItem(menu, uintptr(command), label, 0) ||
		!appendTrayItem(menu, trayExit, "終了", 0) {
		return
	}
	var cursor point
	if result, _, _ := getCursorPos.Call(uintptr(unsafe.Pointer(&cursor))); result == 0 {
		return
	}

	window := t.data.window
	const tpmReturnCommandRightButton = 0x0102
	t.menuOpen = true
	_, _, _ = setForegroundWindow.Call(window)
	if t.stopping {
		t.menuOpen = false
		return
	}
	selected, _, _ := trackPopupMenu.Call(menu, tpmReturnCommandRightButton, uintptr(cursor.X), uintptr(cursor.Y), 0, window, 0)
	t.menuOpen = false
	// A posted WM_NULL lets subsequent notification area menus dismiss correctly.
	_, _, _ = postMessage.Call(window, 0, 0, 0)
	if !t.stopping {
		t.selectCommand(selected)
	}
}

func (t *tray) selectCommand(command uintptr) {
	switch command {
	case trayPause:
		t.keyboard.SetPaused(true)
	case trayResume:
		t.keyboard.SetPaused(false)
	case trayExit:
		t.keyboard.RequestExit()
	}
}

func appendTrayItem(menu, command uintptr, label string, flags uintptr) bool {
	text := utf16z(label)
	result, _, _ := appendMenu.Call(menu, flags, command, uintptr(unsafe.Pointer(&text[0])))
	return result != 0
}
