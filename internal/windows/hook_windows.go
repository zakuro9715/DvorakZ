//go:build windows

// Package windows implements the low-level Windows keyboard hook and SendInput output.
package windows

import (
	"context"
	"fmt"
	"io"
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/keyboard"
	"github.com/zakuro9715/DvorakZ/internal/tray"
	"github.com/zakuro9715/DvorakZ/keys"
)

const (
	whKeyboardLL = 13

	wmQuit          = 0x0012
	wmTimerCallback = 0x8000 // WM_APP

	inputKeyboard        = 1
	keyeventfScancode    = 0x0008
	keyeventfExtendedKey = 0x0001
	keyeventfKeyUp       = 0x0002
	injectionMarker      = 0x44564B52
)

type procedure interface{ Addr() uintptr }

var (
	user32                            = syscall.NewLazyDLL("user32.dll")
	kernel32                          = syscall.NewLazyDLL("kernel32.dll")
	procCallNextHookEx      procedure = user32.NewProc("CallNextHookEx")
	procGetMessageW         procedure = user32.NewProc("GetMessageW")
	procPeekMessageW        procedure = user32.NewProc("PeekMessageW")
	procPostThreadMessageW  procedure = user32.NewProc("PostThreadMessageW")
	procSendInput           procedure = user32.NewProc("SendInput")
	procSetWindowsHookExW   procedure = user32.NewProc("SetWindowsHookExW")
	procUnhookWindowsHookEx procedure = user32.NewProc("UnhookWindowsHookEx")
	procGetCurrentThreadID  procedure = kernel32.NewProc("GetCurrentThreadId")
)

type keyboardInput struct {
	VirtualKey uint16
	ScanCode   uint16
	Flags      uint32
	Time       uint32
	ExtraInfo  uintptr
}

type keyboardHook struct {
	VirtualKey uint32
	ScanCode   uint32
	Flags      uint32
	Time       uint32
	ExtraInfo  uintptr
}

type message struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Point   point
	_       uint32
}

type point struct {
	X int32
	Y int32
}

type output struct{}

func (o output) Send(event keyboard.Event) error {
	flags := uint32(0)
	inputKey := keyboardInput{ExtraInfo: injectionMarker}
	if event.Key.VirtualKeyCode != 0 {
		inputKey.VirtualKey = event.Key.VirtualKeyCode
	} else {
		flags |= keyeventfScancode
		inputKey.ScanCode = event.Key.ScanCode
		if event.Key.Extended {
			flags |= keyeventfExtendedKey
		}
	}
	if event.Kind == keyboard.Release {
		flags |= keyeventfKeyUp
	}
	inputKey.Flags = flags
	eventInput := input{
		Type: inputKeyboard,
		Ki:   inputKey,
	}
	sent, _, err := syscall.SyscallN(procSendInput.Addr(), 1, uintptr(unsafe.Pointer(&eventInput)), unsafe.Sizeof(eventInput))
	if sent == 0 {
		return err
	}
	return nil
}

// Run intercepts and remaps key events until the context is canceled or exit is requested.
func Run(ctx context.Context, cfg config.Config, updates <-chan config.Config, debugOutput io.Writer) error {
	return run(ctx, cfg, updates, debugOutput, tray.Start)
}

func run(ctx context.Context, cfg config.Config, updates <-chan config.Config, debugOutput io.Writer, startTray func(*keyboard.SimulatedKeyboard) func()) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	threadID, _, _ := syscall.SyscallN(procGetCurrentThreadID.Addr())
	debugf(debugOutput, "keyboard hook starting on thread %d", threadID)
	dispatcher := &hookDispatcher{threadID: threadID}
	simulated := keyboard.NewSimulatedKeyboard(
		cfg,
		output{},
		keyboard.WithAfterFunc(dispatcher.AfterFunc),
		keyboard.WithErrorHandler(func(err error) {
			debugf(debugOutput, "delayed SendInput failed: %v", err)
		}),
	)
	defer func() {
		dispatcher.close()
		if err := simulated.ReleaseAll(); err != nil {
			debugf(debugOutput, "release simulated keys: %v", err)
		}
	}()
	if startTray != nil {
		defer startTray(simulated)()
	}
	callback := func(rawCode uintptr, wParam uintptr, event *keyboardHook) uintptr {
		return handleHookEvent(simulated, debugOutput, rawCode, wParam, event)
	}

	var msg message
	// Ensure a thread message queue exists before PostThreadMessageW is called for timer callbacks or WM_QUIT.
	_, _, _ = syscall.SyscallN(procPeekMessageW.Addr(), uintptr(unsafe.Pointer(&msg)), 0, 0, 0, 0)
	hook, _, err := syscall.SyscallN(procSetWindowsHookExW.Addr(), whKeyboardLL, syscall.NewCallback(callback), 0, 0)
	if hook == 0 {
		return fmt.Errorf("install low-level keyboard hook: %w", err)
	}
	debugf(debugOutput, "keyboard hook installed")
	defer func() {
		_, _, _ = syscall.SyscallN(procUnhookWindowsHookEx.Addr(), hook)
		debugf(debugOutput, "keyboard hook stopped")
	}()

	defer watchUpdates(ctx, updates, simulated, threadID)()

	for {
		result, _, err := syscall.SyscallN(procGetMessageW.Addr(), uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		switch int32(result) {
		case -1:
			return fmt.Errorf("read Windows message: %w", err)
		case 0:
			return nil
		default:
			if msg.Message == wmTimerCallback {
				dispatcher.drain()
			}
		}
	}
}

type hookDispatcher struct {
	threadID uintptr
	mu       sync.Mutex
	closed   bool
	posted   bool
	queue    []func()
}

//nolint:ireturn // Matches keyboard.AfterFunc signature returning keyboard.Timer.
func (d *hookDispatcher) AfterFunc(delay time.Duration, f func()) keyboard.Timer {
	return time.AfterFunc(delay, func() {
		d.enqueue(f)
	})
}

func (d *hookDispatcher) enqueue(f func()) {
	d.mu.Lock()
	if d.closed {
		d.mu.Unlock()
		return
	}
	d.queue = append(d.queue, f)
	shouldPost := !d.posted
	d.posted = true
	d.mu.Unlock()
	if shouldPost {
		_, _, _ = syscall.SyscallN(procPostThreadMessageW.Addr(), d.threadID, wmTimerCallback, 0, 0)
	}
}

func (d *hookDispatcher) drain() {
	for {
		d.mu.Lock()
		if len(d.queue) == 0 {
			d.posted = false
			d.mu.Unlock()
			return
		}
		batch := d.queue
		d.queue = nil
		d.mu.Unlock()
		for _, fn := range batch {
			fn()
		}
	}
}

func (d *hookDispatcher) close() {
	d.mu.Lock()
	d.closed = true
	d.queue = nil
	d.mu.Unlock()
}

func handleHookEvent(simulated *keyboard.SimulatedKeyboard, debugOutput io.Writer, rawCode, wParam uintptr, event *keyboardHook) uintptr {
	code := int(int32(rawCode))
	if code < 0 || event.ExtraInfo == injectionMarker {
		return callNext(code, wParam, event)
	}

	keyUp := event.Flags&0x80 != 0
	kind := keyboard.Press
	eventType := "down"
	if keyUp {
		kind = keyboard.Release
		eventType = "up"
	}
	key := keys.New(uint16(event.VirtualKey), uint16(event.ScanCode), event.Flags&keyeventfExtendedKey != 0)
	handled, err := simulated.Handle(keyboard.Event{Key: key, Kind: kind})
	if err != nil {
		debugf(debugOutput, "SendInput failed for sc=0x%02X: %v", event.ScanCode, err)
	}
	if handled == keyboard.PassThrough {
		return callNext(code, wParam, event)
	}
	debugf(debugOutput, "remap sc=0x%02X (%s)", event.ScanCode, eventType)
	return 1
}

func watchUpdates(ctx context.Context, updates <-chan config.Config, simulated *keyboard.SimulatedKeyboard, threadID uintptr) func() {
	done := make(chan struct{})
	joined := make(chan struct{})
	go func() {
		defer close(joined)
	watch:
		for {
			select {
			case <-ctx.Done():
				break watch
			case <-simulated.ExitRequested():
				break watch
			case <-done:
				return
			case cfg, ok := <-updates:
				if ok {
					simulated.ReplaceConfig(cfg)
				} else {
					updates = nil
				}
			}
		}
		_, _, _ = syscall.SyscallN(procPostThreadMessageW.Addr(), threadID, wmQuit, 0, 0)
	}()
	return func() { close(done); <-joined }
}

func callNext(code int, wParam uintptr, event *keyboardHook) uintptr {
	result, _, _ := syscall.SyscallN(procCallNextHookEx.Addr(), 0, uintptr(code), wParam, uintptr(unsafe.Pointer(event)))
	return result
}

func debugf(output io.Writer, format string, args ...any) {
	if output != nil {
		_, _ = fmt.Fprintf(output, "dvorakz: debug: "+format+"\n", args...)
	}
}
