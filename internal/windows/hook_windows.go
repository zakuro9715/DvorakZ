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
	"unicode/utf16"
	"unsafe"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/internal/logging"
	"github.com/zakuro9715/DvorakZ/keyboard"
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
	keyeventfUnicode     = 0x0004
	injectionMarker      = 0x44564B52
)

type procedure interface{ Addr() uintptr }

var (
	user32                            = syscall.NewLazyDLL("user32.dll")
	kernel32                          = syscall.NewLazyDLL("kernel32.dll")
	procCallNextHookEx      procedure = user32.NewProc("CallNextHookEx")
	procGetMessageW         procedure = user32.NewProc("GetMessageW")
	procGetSystemMetrics    procedure = user32.NewProc("GetSystemMetrics")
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

type output struct {
	logOptions logging.Options
}

func (o output) Send(event keyboard.Event) error {
	if event.Text != "" {
		return o.sendText(event.Text)
	}
	if keys.IsMouse(event.Key) {
		return sendMouse(event, o.logOptions)
	}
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
	eventType := eventTypeName(event.Kind)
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
	if o.logOptions.Level == logging.Trace {
		debugf(o.logOptions.Output, "output key=%s (%s) sent", keys.Name(event.Key), eventType)
	} else if o.logOptions.Output != nil {
		debugf(o.logOptions.Output, "send key=%s (%s)", keys.Name(event.Key), eventType)
	}
	return nil
}

func (o output) sendText(text string) error {
	units := utf16.Encode([]rune(text))
	inputs := make([]input, 0, len(units)*2)
	for _, unit := range units {
		key := keyboardInput{ScanCode: unit, Flags: keyeventfUnicode, ExtraInfo: injectionMarker}
		inputs = append(inputs, input{Type: inputKeyboard, Ki: key})
		key.Flags |= keyeventfKeyUp
		inputs = append(inputs, input{Type: inputKeyboard, Ki: key})
	}
	// Send everything in one call so that other input cannot split a surrogate pair.
	sent, _, err := syscall.SyscallN(procSendInput.Addr(), uintptr(len(inputs)), uintptr(unsafe.Pointer(&inputs[0])), unsafe.Sizeof(inputs[0]))
	if sent != uintptr(len(inputs)) {
		return fmt.Errorf("sent %d of %d text input events: %w", sent, len(inputs), err)
	}
	if o.logOptions.Level == logging.Trace {
		debugf(o.logOptions.Output, "output text=%q sent", text)
	} else {
		debugf(o.logOptions.Output, "send text=%q", text)
	}
	return nil
}

func run(ctx context.Context, cfg config.Config, updates <-chan config.Config, logOptions logging.Options, startTray func(*keyboard.SimulatedKeyboard) func()) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	if logOptions.Output != nil {
		w := newDebugWriter(logOptions.Output)
		defer w.close()
		logOptions.Output = w
	}

	threadID, _, _ := syscall.SyscallN(procGetCurrentThreadID.Addr())
	debugf(logOptions.Output, "keyboard hook starting on thread %d", threadID)
	timer := &hookTimer{threadID: threadID}
	clipboardJobs := startClipboardWorker(timer.post)
	simulated := keyboard.NewSimulatedKeyboard(
		cfg,
		output{logOptions: logOptions},
		keyboard.WithClipboard(&winClipboard{logOptions: logOptions}),
		keyboard.WithClipboardQueue(clipboardJobs.enqueue),
	)
	defer func() {
		timer.stop()
		if err := simulated.ReleaseAll(); err != nil {
			debugf(logOptions.Output, "release simulated keys: %v", err)
		}
		// The last job performs a pending clipboard restore.
		finishClipboardJobs(clipboardJobs, simulated, logOptions.Output)
	}()
	if startTray != nil {
		defer startTray(simulated)()
	}
	var foreground *foregroundWatcher
	callback := func(rawCode uintptr, wParam uintptr, event *keyboardHook) uintptr {
		return handleHookEvent(simulated, timer, foreground, logOptions, rawCode, wParam, event)
	}

	var msg message
	// Ensure a thread message queue exists before PostThreadMessageW is called for timer callbacks or WM_QUIT.
	_, _, _ = syscall.SyscallN(procPeekMessageW.Addr(), uintptr(unsafe.Pointer(&msg)), 0, 0, 0, 0)
	hook, _, hookErr := syscall.SyscallN(procSetWindowsHookExW.Addr(), whKeyboardLL, syscall.NewCallback(callback), 0, 0)
	if hook == 0 {
		return fmt.Errorf("install low-level keyboard hook: %w", hookErr)
	}
	debugf(logOptions.Output, "keyboard hook installed")
	defer func() {
		_, _, _ = syscall.SyscallN(procUnhookWindowsHookEx.Addr(), hook)
		debugf(logOptions.Output, "keyboard hook stopped")
	}()

	foreground = watchForeground(simulated, timer, logOptions.Output)
	defer foreground.stop()

	mouseHooks := newMouseHookManager(simulated, timer, &foreground, logOptions)
	mouseHooks.want.Store(usesMouseInput(cfg))
	if err := mouseHooks.sync(); err != nil {
		return err
	}
	defer mouseHooks.stop()

	defer watchUpdates(ctx, updates, simulated, threadID, func(nextCfg config.Config) {
		mouseHooks.want.Store(usesMouseInput(nextCfg))
		mouseHooks.postSync()
	})()

	for {
		result, _, err := syscall.SyscallN(procGetMessageW.Addr(), uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		switch int32(result) {
		case -1:
			return fmt.Errorf("read Windows message: %w", err)
		case 0:
			return nil
		default:
			switch msg.Message {
			case wmForegroundRetry:
				foreground.retry()
			case wmTimerCallback:
				if err := simulated.Tick(time.Now()); err != nil {
					debugf(logOptions.Output, "delayed action failed: %v", err)
				}
				timer.sync(simulated.NextDeadline())
			case wmSyncMouseHook:
				mouseHooks.syncOrRetry()
			}
		}
	}
}

type hookTimer struct {
	threadID uintptr
	mu       sync.Mutex
	closed   bool
	timer    *time.Timer
	gen      uint64
}

func (t *hookTimer) sync(deadline time.Time, ok bool) {
	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		return
	}
	if t.timer != nil {
		t.timer.Stop()
		t.timer = nil
	}
	t.gen++
	if !ok {
		t.mu.Unlock()
		return
	}
	gen := t.gen
	delay := max(0, time.Until(deadline))
	t.timer = time.AfterFunc(delay, func() {
		t.mu.Lock()
		stale := t.closed || t.gen != gen
		t.mu.Unlock()
		if !stale {
			_, _, _ = syscall.SyscallN(procPostThreadMessageW.Addr(), t.threadID, wmTimerCallback, 0, 0)
		}
	})
	t.mu.Unlock()
}

// post requests a Tick on the hook thread.
func (t *hookTimer) post() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.closed {
		_, _, _ = syscall.SyscallN(procPostThreadMessageW.Addr(), t.threadID, wmTimerCallback, 0, 0)
	}
}

func (t *hookTimer) stop() {
	t.mu.Lock()
	t.closed = true
	t.gen++
	if t.timer != nil {
		t.timer.Stop()
		t.timer = nil
	}
	t.mu.Unlock()
}

func handleHookEvent(simulated *keyboard.SimulatedKeyboard, timer *hookTimer, foreground *foregroundWatcher, logOptions logging.Options, rawCode, wParam uintptr, event *keyboardHook) uintptr {
	code := int(int32(rawCode))
	if code < 0 || event.ExtraInfo == injectionMarker {
		return callNext(code, wParam, event)
	}

	// Foreground notifications can arrive after keyboard input.
	if foreground != nil {
		foreground.syncWindow()
	}
	keyUp := event.Flags&0x80 != 0
	kind := keyboard.Press
	if keyUp {
		kind = keyboard.Release
	}
	eventType := eventTypeName(kind)
	key := keys.New(uint16(event.VirtualKey), uint16(event.ScanCode), event.Flags&keyeventfExtendedKey != 0)
	if logOptions.Level == logging.Trace {
		debugf(logOptions.Output, "%s", formatInputEvent(event, key, eventType))
	}
	handled, err := simulated.Handle(keyboard.Event{Key: key, Kind: kind}, time.Now())
	timer.sync(simulated.NextDeadline())
	if err != nil {
		debugf(logOptions.Output, "SendInput failed for sc=0x%02X key=%s: %v", event.ScanCode, keys.Name(key), err)
	}
	if handled == keyboard.PassThrough {
		if logOptions.Level == logging.Trace {
			debugf(logOptions.Output, "output sc=0x%02X key=%s (%s) passed through", event.ScanCode, keys.Name(key), eventType)
		}
		return callNext(code, wParam, event)
	}
	if logOptions.Output != nil {
		debugf(logOptions.Output, "remap sc=0x%02X key=%s (%s)", event.ScanCode, keys.Name(key), eventType)
	}
	return 1
}

func watchUpdates(ctx context.Context, updates <-chan config.Config, simulated *keyboard.SimulatedKeyboard, threadID uintptr, onConfig func(config.Config)) func() {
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
					if onConfig != nil {
						onConfig(cfg)
					}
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

func eventTypeName(kind keyboard.EventKind) string {
	if kind == keyboard.Release {
		return "up"
	}
	return "down"
}

func formatInputEvent(event *keyboardHook, key keys.Key, eventType string) string {
	ext := ""
	if event.Flags&keyeventfExtendedKey != 0 {
		ext = " ext"
	}
	name := keys.Name(key)
	state := eventType
	if _, ok := keys.Lookup(name); !ok {
		state += ", unsupported"
	}
	return fmt.Sprintf("input sc=0x%02X vk=0x%02X%s key=%s (%s)", event.ScanCode, event.VirtualKey, ext, name, state)
}

func debugf(output io.Writer, format string, args ...any) {
	if output != nil {
		_, _ = fmt.Fprintf(output, "dvorakz: debug: "+format+"\n", args...)
	}
}
