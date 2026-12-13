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
		{"scan press", keyboard.Event{Key: keys.Key{ScanCode: keys.A}}, keyboardInput{ScanCode: keys.A, Flags: keyeventfScancode}, 1},
		{
			"extended release",
			keyboard.Event{Key: keys.Key{ScanCode: keys.ArrowRight, Extended: true}, Kind: keyboard.Release},
			keyboardInput{ScanCode: keys.ArrowRight, Flags: keyeventfScancode | keyeventfExtendedKey | keyeventfKeyUp},
			1,
		},
		{
			"virtual key failure",
			keyboard.Event{Key: keys.Key{VirtualKeyCode: vkA, ScanCode: keys.B, Extended: true}, Kind: keyboard.Release},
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

	var callback uintptr
	peeks, installs, reads, uninstalls := 0, 0, 0, 0
	quit := make(chan uintptr, 1)
	stubProcedure(t, &procGetCurrentThreadID, func() uintptr { return threadID })
	stubProcedure(t, &procPeekMessageW, func(_ *message, _, _, _, _ uintptr) uintptr {
		peeks++
		return 0
	})
	stubProcedure(t, &procSetWindowsHookExW, func(kind, address, module, thread uintptr) uintptr {
		installs++
		if kind != whKeyboardLL || address == 0 || module != 0 || thread != 0 || (ctx.Done() != nil && peeks != 1) {
			t.Error("unexpected hook registration arguments or missing message queue")
		}
		callback = address
		if scenario == "install failure" {
			return 0
		}
		return hookID
	})
	stubProcedure(t, &procUnhookWindowsHookEx, func(handle uintptr) uintptr {
		uninstalls++
		if handle != hookID {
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
	cfg := config.NewConfig("", config.NewLayer(nil, nil, config.Remaps{
		keys.NewChord(arrow):                      config.NewKeyBinding(keys.Key{ScanCode: keys.B}),
		keys.NewChord(keys.Key{ScanCode: keys.C}): config.NewKeyBinding(keys.Key{ScanCode: keys.D}),
	}), nil)
	events := stubHookEvents(t)
	stubProcedure(t, &procGetMessageW, func(_ *message, _, _, _ uintptr) uintptr {
		reads++
		if scenario == "read failure" {
			return 0xffffffff
		}
		if scenario == "preclosed stop with events" && reads == 1 {
			driveHookEvents(t, callback, events)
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
	wantReads, wantUninstalls, wantError := 1, 1, ""
	switch scenario {
	case "install failure":
		wantReads, wantUninstalls, wantError = 0, 0, "install low-level keyboard hook"
	case "read failure":
		wantError = "read Windows message"
	case "preclosed stop with events":
		wantReads = 2
		checkHookEvents(t, events, log.String())
	}
	if (err == nil) != (wantError == "") || (err != nil && !strings.Contains(err.Error(), wantError)) {
		t.Errorf("Run returned %v, want error %q", err, wantError)
	}
	if installs != 1 || reads != wantReads || uninstalls != wantUninstalls {
		t.Errorf("got %d installs, %d reads and %d uninstalls, want 1, %d and %d", installs, reads, uninstalls, wantReads, wantUninstalls)
	}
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
	if events.sends != 3 || events.forwards != 4 {
		t.Errorf("got %d sends and %d forwards, want 3 and 4", events.sends, events.forwards)
	}
	for _, line := range []string{"keyboard hook installed", "remap sc=0x4D (down)", "remap sc=0x4D (up)", "SendInput failed", "keyboard hook stopped"} {
		if !strings.Contains(log, line) {
			t.Errorf("missing %q in log:\n%s", line, log)
		}
	}
}

type recordingOutput struct {
	events []keyboard.Event
}

func (o *recordingOutput) Send(event keyboard.Event) error {
	o.events = append(o.events, event)
	return nil
}

func TestWatchUpdates(t *testing.T) {
	a := keys.Key{ScanCode: keys.A}
	b := keys.Key{ScanCode: keys.B}
	c := keys.Key{ScanCode: keys.C}

	initial := config.NewConfig("", config.NewLayer(nil, nil, config.Remaps{
		keys.NewChord(a): config.NewKeyBinding(b),
	}), nil)
	updated := config.NewConfig("", config.NewLayer(nil, nil, config.Remaps{
		keys.NewChord(a): config.NewKeyBinding(c),
	}), nil)

	out := new(recordingOutput)
	simulated := keyboard.NewSimulatedKeyboard(initial, out)
	updates := make(chan config.Config)
	ctx, cancel := context.WithCancel(context.Background())
	quit := make(chan uintptr, 1)

	stubProcedure(t, &procPostThreadMessageW, func(thread, msg, _, _ uintptr) uintptr {
		if thread == threadID && msg == wmQuit {
			quit <- msg
		}
		return 1
	})

	stop := watchUpdates(ctx, updates, simulated, threadID)
	defer stop()

	// Two unbuffered sends ensure the first ReplaceConfig completed before testing.
	updates <- updated
	updates <- updated
	close(updates)

	if got, err := simulated.Handle(keyboard.Event{Key: a, Kind: keyboard.Press}); got != keyboard.Consume || err != nil {
		t.Fatalf("Handle(a down) = (%t, %v), want Consume", got, err)
	}
	if len(out.events) != 1 || out.events[0] != (keyboard.Event{Key: c, Kind: keyboard.Press}) {
		t.Errorf("events = %v, want [c:down]", out.events)
	}

	cancel()
	select {
	case <-quit:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for WM_QUIT")
	}
}
