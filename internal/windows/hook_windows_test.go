//go:build windows

package windows

import (
	"bytes"
	"context"
	"io"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/zakuro9715/DvorakZ/internal/config"
	"github.com/zakuro9715/DvorakZ/internal/keyboard"
	"github.com/zakuro9715/DvorakZ/internal/keys"
)

type callbackAddress uintptr

func (address callbackAddress) Addr() uintptr { return uintptr(address) }

// Stub the address used by the real syscall. These tests run serially.
func stubProcedure(t *testing.T, slot *procedure, callback any) {
	t.Helper()
	original := *slot
	*slot = callbackAddress(syscall.NewCallback(callback))
	t.Cleanup(func() { *slot = original })
}

func TestSend(t *testing.T) {
	const vkA = 0x41 // A
	// Verify the native INPUT layout and both outcomes of SendInput.
	for _, tc := range []struct {
		name  string
		event keyboard.Event
		want  keyboardInput
		sent  uintptr
	}{
		{"scan press", keyboard.Event{Code: keyboard.Code{Key: keys.Key{ScanCode: keys.A}}}, keyboardInput{ScanCode: keys.A, Flags: keyeventfScancode}, 1},
		{
			"extended release",
			keyboard.Event{Code: keyboard.Code{Key: keys.Key{ScanCode: keys.ArrowRight, Extended: true}}, Kind: keyboard.Release},
			keyboardInput{ScanCode: keys.ArrowRight, Flags: keyeventfScancode | keyeventfExtendedKey | keyeventfKeyUp},
			1,
		},
		{
			"virtual key failure",
			keyboard.Event{Code: keyboard.Code{Key: keys.Key{VirtualKeyCode: vkA, ScanCode: keys.B, Extended: true}}, Kind: keyboard.Release},
			keyboardInput{VirtualKey: vkA, Flags: keyeventfKeyUp},
			0,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			stubProcedure(t, &procSendInput, func(count uintptr, actual *input, size uintptr) uintptr {
				calls++
				want := tc.want
				want.ExtraInfo = injectionMarker
				wantSize := 28 + 3*(unsafe.Sizeof(uintptr(0))-4)
				if count != 1 || size != wantSize || actual.Type != inputKeyboard || actual.Ki != want {
					t.Errorf("unexpected SendInput arguments: count=%d size=%d input=%+v", count, size, actual)
				}
				return tc.sent
			})
			if err := (output{}).Send(tc.event); (err != nil) != (tc.sent == 0) || calls != 1 {
				t.Fatalf("Send returned %v after %d calls", err, calls)
			}
		})
	}
}

const (
	threadID      = 21
	hookID        = 42
	forwardResult = 17
	wmKeyDown     = 0x100
	wmKeyUp       = 0x101
)

func TestRun(t *testing.T) {
	for _, scenario := range []string{"install failure", "read failure", "quit without stop channel", "preclosed stop with events"} {
		t.Run(scenario, func(t *testing.T) { testRunScenario(t, scenario) })
	}
}

func testRunScenario(t *testing.T, scenario string) {
	t.Helper()
	var log bytes.Buffer
	var debug io.Writer = &log
	ctx := context.Background()
	switch scenario {
	case "quit without stop channel":
		debug = nil
	case "preclosed stop with events":
		var cancel context.CancelFunc
		ctx, cancel = context.WithCancel(ctx)
		cancel()
	default:
		var cancel context.CancelFunc
		ctx, cancel = context.WithCancel(ctx)
		defer cancel()
	}

	callbacks := make(map[uintptr]uintptr)
	peeks, installs, reads, uninstalls := 0, 0, 0, 0
	quit := make(chan uintptr, 1)
	stubProcedure(t, &procGetCurrentThreadID, func() uintptr { return threadID })
	stubProcedure(t, &procPeekMessageW, func(_ *message, _, _, _, _ uintptr) uintptr {
		peeks++
		return 0
	})
	stubProcedure(t, &procSetWindowsHookExW, func(kind, address, module, thread uintptr) uintptr {
		installs++
		if !validHookRegistration(kind, address, module, thread) || (ctx.Done() != nil && peeks != 1) {
			t.Error("unexpected hook registration arguments or missing message queue")
		}
		callbacks[kind] = address
		if scenario == "install failure" {
			return 0
		}
		return hookID + kind - whKeyboardLL
	})
	stubProcedure(t, &procUnhookWindowsHookEx, func(handle uintptr) uintptr {
		uninstalls++
		if handle != hookID && handle != hookID+1 {
			t.Errorf("uninstalled handle %d, want %d", handle, hookID)
		}
		return 1
	})
	stubProcedure(t, &procPostThreadMessageW, func(thread, msg, wParam, lParam uintptr) uintptr {
		if thread != threadID || msg != wmQuit || wParam != 0 || lParam != 0 {
			t.Error("unexpected quit message")
		}
		quit <- msg
		return 1
	})

	arrow := keys.Key{ScanCode: keys.ArrowRight, Extended: true}
	cfg := config.Config{DefaultLayer: "base", Global: config.Layer{Remaps: config.Bindings{
		{Key: arrow}:                      {Kind: config.RemapKey, Destination: keys.Chord{Key: keys.Key{ScanCode: keys.B}}},
		{Key: keys.Key{ScanCode: keys.C}}: {Kind: config.RemapKey, Destination: keys.Chord{Key: keys.Key{ScanCode: keys.D}}},
	}}}
	cfg.Layers = map[string]config.Layer{
		"base": {},
		"inactive": {Remaps: config.Bindings{
			{Key: keys.Key{ScanCode: keys.H}, Modifiers: keys.ModAnyShift}: {
				Kind: config.RemapKey, Destination: keys.Chord{Key: keys.Key{ScanCode: keys.B}},
			},
		}},
	}
	events := stubHookEvents(t)
	stubProcedure(t, &procGetMessageW, func(_ *message, _, _, _ uintptr) uintptr {
		reads++
		if scenario == "read failure" {
			return 0xffffffff
		}
		if scenario == "preclosed stop with events" && reads == 1 {
			driveHookEvents(t, callbacks[whKeyboardLL], events)
			return 1
		}
		if scenario == "preclosed stop with events" {
			select {
			case <-quit:
			case <-time.After(3 * time.Second):
				t.Error("timed out waiting for WM_QUIT")
			}
		}
		return 0
	})

	err := Run(ctx, cfg, nil, debug)
	wantReads, wantInstalls, wantUninstalls, wantError := 1, 2, 2, ""
	switch scenario {
	case "install failure":
		wantReads, wantInstalls, wantUninstalls, wantError = 0, 1, 0, "install low-level keyboard hook"
	case "read failure":
		wantError = "read Windows message"
	case "preclosed stop with events":
		wantReads = 2
		checkHookEvents(t, events, log.String())
	}
	if (err == nil) != (wantError == "") || (err != nil && !strings.Contains(err.Error(), wantError)) {
		t.Errorf("Run returned %v, want error %q", err, wantError)
	}
	if installs != wantInstalls || reads != wantReads || uninstalls != wantUninstalls {
		t.Errorf("got %d installs, %d reads and %d uninstalls, want %d, %d and %d", installs, reads, uninstalls, wantInstalls, wantReads, wantUninstalls)
	}
}

func validHookRegistration(kind, address, module, thread uintptr) bool {
	return (kind == whKeyboardLL || kind == whMouseLL) && address != 0 && module == 0 && thread == 0
}

type hookEvents struct {
	sends, forwards               int
	expectedEvent                 *keyboardHook
	expectedCode, expectedMessage uintptr
}

func stubHookEvents(t *testing.T) *hookEvents {
	t.Helper()
	// Drive the callback installed by Run and observe its native send and forward calls.
	events := new(hookEvents)
	stubProcedure(t, &procCallNextHookEx, func(handle, code, wParam uintptr, event *keyboardHook) uintptr {
		events.forwards++
		if handle != 0 || int32(code) != int32(events.expectedCode) || wParam != events.expectedMessage || event != events.expectedEvent {
			t.Error("next hook received different callback arguments")
		}
		return forwardResult
	})
	stubProcedure(t, &procSendInput, func(_ uintptr, input *input, _ uintptr) uintptr {
		events.sends++
		scan, flags := uint16(keys.B), uint32(keyeventfScancode)
		switch events.sends {
		case 2:
			flags |= keyeventfKeyUp
		case 3:
			scan = keys.D
		}
		if input.Ki.ScanCode != scan || input.Ki.Flags != flags || input.Ki.ExtraInfo != injectionMarker {
			t.Errorf("unexpected remapped input: %+v", input.Ki)
		}
		if events.sends == 3 {
			return 0
		}
		return 1
	})

	return events
}

func driveHookEvents(t *testing.T, callback uintptr, events *hookEvents) {
	t.Helper()
	for _, event := range []struct {
		code, msg uintptr
		key       keyboardHook
		want      uintptr
	}{
		{0xffffffff, wmKeyDown, keyboardHook{}, forwardResult},
		{0, wmKeyDown, keyboardHook{ScanCode: keys.C, ExtraInfo: injectionMarker}, forwardResult},
		{0, wmKeyDown, keyboardHook{ScanCode: keys.A}, forwardResult},
		{0, wmKeyDown, keyboardHook{ScanCode: keys.LeftShift}, forwardResult},
		{0, wmKeyUp, keyboardHook{ScanCode: keys.LeftShift, Flags: 0x80}, forwardResult},
		{0, wmKeyDown, keyboardHook{ScanCode: keys.RightShift}, forwardResult},
		{0, wmKeyUp, keyboardHook{ScanCode: keys.RightShift, Flags: 0x80}, forwardResult},
		{0, wmKeyDown, keyboardHook{ScanCode: keys.ArrowRight, Flags: 0x01}, 1},
		{0, wmKeyUp, keyboardHook{ScanCode: keys.ArrowRight, Flags: 0x81}, 1},
		{0, wmKeyDown, keyboardHook{ScanCode: keys.C}, forwardResult},
	} {
		events.expectedCode, events.expectedMessage, events.expectedEvent = event.code, event.msg, &event.key
		got, _, _ := syscall.SyscallN(callback, event.code, event.msg, uintptr(unsafe.Pointer(events.expectedEvent)))
		if got != event.want {
			t.Errorf("callback returned %d, want %d for %+v", got, event.want, event.key)
		}
	}
}

func checkHookEvents(t *testing.T, events *hookEvents, log string) {
	t.Helper()
	if events.sends != 3 || events.forwards != 8 {
		t.Errorf("got %d sends and %d forwards, want 3 and 8", events.sends, events.forwards)
	}
	for _, line := range []string{"keyboard hook installed", "remap sc=0x4D (down)", "remap sc=0x4D (up)", "SendInput failed", "keyboard hook stopped"} {
		if !strings.Contains(log, line) {
			t.Errorf("missing %q in log:\n%s", line, log)
		}
	}
}

func TestPointerRecoveryConsumesOnlyAffectedGestures(t *testing.T) {
	var pointer pointerRecovery
	retries := 0
	recoverModifiers := func() bool {
		retries++
		return retries <= 2
	}
	for _, step := range []struct {
		message uintptr
		data    uint32
		consume bool
	}{
		{wmXButtonDown, 1 << 16, true},
		{wmXButtonUp, 2 << 16, false},
		{wmMouseWheel, 0, true},
		{wmXButtonUp, 1 << 16, true},
		{wmLeftButtonDown, 0, false},
		{wmLeftButtonUp, 0, false},
	} {
		if got := pointer.consume(step.message, step.data, recoverModifiers); got != step.consume {
			t.Errorf("message %#x, data %#x: consume = %t, want %t", step.message, step.data, got, step.consume)
		}
	}
	if retries != 3 {
		t.Errorf("attempts = %d, want 3", retries)
	}
}

func TestPointerRecoveryPreservesForwardedButtonRelease(t *testing.T) {
	var pointer pointerRecovery
	pending := false
	recoverModifiers := func() bool { return pending }
	if pointer.consume(wmLeftButtonDown, 0, recoverModifiers) {
		t.Fatal("initial button down must pass through")
	}
	pending = true
	if !pointer.consume(wmLeftButtonDown, 0, recoverModifiers) {
		t.Fatal("repeated button down must be consumed during cleanup")
	}
	if pointer.consume(wmLeftButtonUp, 0, recoverModifiers) {
		t.Fatal("button up must reach the application that received the initial down")
	}
	if !pointer.consume(wmLeftButtonDown, 0, recoverModifiers) ||
		!pointer.consume(wmLeftButtonUp, 0, recoverModifiers) {
		t.Fatal("both events of a subsequent blocked click must be consumed")
	}
}
