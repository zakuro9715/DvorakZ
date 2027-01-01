//go:build windows

package windows

import (
	"bytes"
	"context"
	"io"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/internal/logging"
	"github.com/zakuro9715/DvorakZ/keyboard"
	"github.com/zakuro9715/DvorakZ/keys"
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

func TestSendText(t *testing.T) {
	// é is one UTF-16 code unit and 😀 is a surrogate pair.
	const text = "é😀"
	units := []uint16{0x00E9, 0xD83D, 0xDE00}
	for _, tc := range []struct {
		name  string
		level logging.Level
		sent  uintptr
		log   string
	}{
		{"debug", logging.Debug, 6, "dvorakz: debug: send text=\"é😀\"\n"},
		{"trace", logging.Trace, 6, "dvorakz: debug: output text=\"é😀\" sent\n"},
		{"partial", logging.Debug, 5, ""},
		{"failure", logging.Debug, 0, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			stubProcedure(t, &procSendInput, func(count uintptr, first *input, size uintptr) uintptr {
				calls++
				if count != uintptr(len(units)*2) || size != unsafe.Sizeof(*first) {
					t.Errorf("unexpected SendInput arguments: count=%d size=%d", count, size)
					return 0
				}
				for i, actual := range unsafe.Slice(first, count) {
					want := keyboardInput{ScanCode: units[i/2], Flags: keyeventfUnicode, ExtraInfo: injectionMarker}
					if i%2 == 1 {
						want.Flags |= keyeventfKeyUp
					}
					if actual.Type != inputKeyboard || actual.Ki != want {
						t.Errorf("input %d: got %+v, want %+v", i, actual, want)
					}
				}
				return tc.sent
			})
			var log bytes.Buffer
			err := output{logOptions: logging.Options{Output: &log, Level: tc.level}}.Send(keyboard.Event{Text: text})
			if (err != nil) != (tc.sent != 6) || calls != 1 || log.String() != tc.log {
				t.Fatalf("Send returned %v after %d calls with log %q", err, calls, log.String())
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
		t.Run(scenario, func(t *testing.T) { testRunScenario(t, scenario, logging.Debug) })
	}
	t.Run("trace keys", func(t *testing.T) { testRunScenario(t, "preclosed stop with events", logging.Trace) })
}

func testRunScenario(t *testing.T, scenario string, level logging.Level) {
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
	stubNoForeground(t)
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
	}, nil, nil), nil)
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

	err := run(ctx, cfg, nil, logging.Options{Output: debug, Level: level}, nil)
	wantReads, wantUninstalls, wantError := 1, 1, ""
	switch scenario {
	case "install failure":
		wantReads, wantUninstalls, wantError = 0, 0, "install low-level keyboard hook"
	case "read failure":
		wantError = "read Windows message"
	case "preclosed stop with events":
		wantReads = 2
		checkHookEvents(t, events, log.String(), level)
	}
	if (err == nil) != (wantError == "") || (err != nil && !strings.Contains(err.Error(), wantError)) {
		t.Errorf("Run returned %v, want error %q", err, wantError)
	}
	if installs != 1 || reads != wantReads || uninstalls != wantUninstalls {
		t.Errorf("got %d installs, %d reads and %d uninstalls, want 1, %d and %d", installs, reads, uninstalls, wantReads, wantUninstalls)
	}
}

func checkTraceEvents(t *testing.T, log string) {
	t.Helper()
	want := "input sc=0x1E vk=0x00 key=a (down)\noutput sc=0x1E key=a (down) passed through\n" +
		"input sc=0x4D vk=0x00 ext key=right (down)\noutput key=b (down) sent\n" +
		"input sc=0x4D vk=0x00 ext key=right (up)\noutput key=b (up) sent\n" +
		"input sc=0x2E vk=0x00 key=c (down)\noutput sc=0x2E key=c (down) passed through"
	var lines []string
	for line := range strings.SplitSeq(log, "\n") {
		line = strings.TrimPrefix(line, "dvorakz: debug: ")
		if strings.HasPrefix(line, "input ") || strings.HasPrefix(line, "output ") {
			lines = append(lines, line)
		}
	}
	if actual := strings.Join(lines, "\n"); actual != want {
		t.Errorf("trace events:\n%s\nwant:\n%s", actual, want)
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

func checkHookEvents(t *testing.T, events *hookEvents, log string, level logging.Level) {
	t.Helper()
	if events.sends != 3 || events.forwards != 4 {
		t.Errorf("got %d sends and %d forwards, want 3 and 4", events.sends, events.forwards)
	}
	if level == logging.Trace {
		checkTraceEvents(t, log)
		return
	}
	for _, line := range []string{
		"keyboard hook installed",
		"remap sc=0x4D key=right (down)",
		"remap sc=0x4D key=right (up)",
		"send key=b (down)",
		"send key=b (up)",
		"SendInput failed for sc=0x2E key=c:",
		"keyboard hook stopped",
	} {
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
	}, nil, nil), nil)
	updated := config.NewConfig("", config.NewLayer(nil, nil, config.Remaps{
		keys.NewChord(a): config.NewKeyBinding(c),
	}, nil, nil), nil)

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

	stop := watchUpdates(ctx, updates, simulated, threadID, nil)
	defer stop()

	// Two unbuffered sends ensure the first ReplaceConfig completed before testing.
	updates <- updated
	updates <- updated
	close(updates)

	if got, err := simulated.Handle(keyboard.Event{Key: a, Kind: keyboard.Press}, time.Now()); got != keyboard.Consume || err != nil {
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

func TestHookTimerSyncAndStop(t *testing.T) {
	posted := make(chan struct{}, 2)
	stubProcedure(t, &procPostThreadMessageW, func(thread, msg, _, _ uintptr) uintptr {
		if thread == threadID && msg == wmTimerCallback {
			posted <- struct{}{}
		}
		return 1
	})

	timer := &hookTimer{threadID: threadID}
	timer.sync(time.Now().Add(time.Millisecond), true)
	select {
	case <-posted:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for hookTimer post")
	}

	// Clearing deadline and stopping before callback fires suppresses further posts.
	timer.sync(time.Time{}, false)
	timer.sync(time.Now().Add(time.Hour), true)
	timer.stop()
	timer.sync(time.Now().Add(time.Millisecond), true)
	select {
	case <-posted:
		t.Fatal("unexpected post after hookTimer.stop")
	case <-time.After(20 * time.Millisecond):
	}
}

func TestRunDispatchesDelayedOutputOnHookThread(t *testing.T) {
	var log bytes.Buffer
	var callback uintptr
	timerPosted := make(chan struct{}, 1)

	stubNoForeground(t)
	stubProcedure(t, &procGetCurrentThreadID, func() uintptr { return threadID })
	stubProcedure(t, &procPeekMessageW, func(_ *message, _, _, _, _ uintptr) uintptr { return 0 })
	stubProcedure(t, &procSetWindowsHookExW, func(_, address, _, _ uintptr) uintptr {
		callback = address
		return hookID
	})
	stubProcedure(t, &procUnhookWindowsHookEx, func(_ uintptr) uintptr { return 1 })
	stubProcedure(t, &procPostThreadMessageW, func(thread, msg, _, _ uintptr) uintptr {
		if thread == threadID && msg == wmTimerCallback {
			select {
			case timerPosted <- struct{}{}:
			default:
			}
		}
		return 1
	})

	var sent []uint16
	stubProcedure(t, &procSendInput, func(_ uintptr, in *input, _ uintptr) uintptr {
		sent = append(sent, in.Ki.ScanCode)
		if len(sent) == 3 {
			// Fail delayed 'c' press to verify Tick error logOptions on the hook loop.
			return 0
		}
		return 1
	})

	reads := 0
	stubProcedure(t, &procGetMessageW, func(msg *message, _, _, _ uintptr) uintptr {
		reads++
		switch reads {
		case 1:
			down := keyboardHook{ScanCode: keys.A}
			up := keyboardHook{ScanCode: keys.A, Flags: 0x80}
			_, _, _ = syscall.SyscallN(callback, 0, wmKeyDown, uintptr(unsafe.Pointer(&down)))
			_, _, _ = syscall.SyscallN(callback, 0, wmKeyUp, uintptr(unsafe.Pointer(&up)))
			select {
			case <-timerPosted:
			case <-time.After(3 * time.Second):
				t.Error("timed out waiting for wmTimerCallback post")
				return 0
			}
			msg.Message = wmTimerCallback
			return 1
		default:
			return 0
		}
	})

	a := keys.Key{ScanCode: keys.A}
	b := keys.Key{ScanCode: keys.B}
	c := keys.Key{ScanCode: keys.C}
	cfg := config.NewConfig("", config.NewLayer(
		config.Actions{
			"delayed": config.NewMultiAction(
				config.NewSendKeysAction(keys.NewChord(b)),
				config.NewDelayAction(1*time.Millisecond),
				config.NewSendKeysAction(keys.NewChord(c)),
			),
		},
		nil,
		config.Remaps{keys.NewChord(a): config.NewActionBinding("delayed")},
		nil,
		nil,
	), nil)

	if err := run(context.Background(), cfg, nil, logging.Options{Output: &log}, nil); err != nil {
		t.Fatalf("Run() = %v", err)
	}
	wantSent := []uint16{keys.B, keys.B, keys.C}
	if !slices.Equal(sent, wantSent) {
		t.Errorf("sent scancodes = %v, want %v", sent, wantSent)
	}
	if !strings.Contains(log.String(), "delayed action failed") {
		t.Errorf("missing delayed error log:\n%s", log.String())
	}
}

func TestRunExitsOnExitAction(t *testing.T) {
	t.Run("without debug output", func(t *testing.T) { testRunExitAction(t, nil) })
	t.Run("stalled debug output", func(t *testing.T) {
		debug := &stalledWriter{release: make(chan struct{})}
		defer close(debug.release)
		testRunExitAction(t, debug)
	})
}

func testRunExitAction(t *testing.T, debug io.Writer) {
	t.Helper()
	var callback uintptr
	var unhooked bool
	var sent []keyboardInput
	quit := make(chan struct{}, 1)

	stubNoForeground(t)
	stubProcedure(t, &procGetCurrentThreadID, func() uintptr { return threadID })
	stubProcedure(t, &procPeekMessageW, func(_ *message, _, _, _, _ uintptr) uintptr { return 0 })
	stubProcedure(t, &procSetWindowsHookExW, func(_, address, _, _ uintptr) uintptr {
		callback = address
		return hookID
	})
	stubProcedure(t, &procUnhookWindowsHookEx, func(handle uintptr) uintptr {
		unhooked = handle == hookID
		return 1
	})
	stubProcedure(t, &procSendInput, func(_ uintptr, in *input, _ uintptr) uintptr {
		sent = append(sent, in.Ki)
		return 1
	})
	stubProcedure(t, &procPostThreadMessageW, func(thread, msg, _, _ uintptr) uintptr {
		if thread != threadID || msg != wmQuit {
			t.Errorf("unexpected message %#x to thread %d", msg, thread)
		}
		quit <- struct{}{}
		return 1
	})
	stubProcedure(t, &procGetMessageW, func(_ *message, _, _, _ uintptr) uintptr {
		down := keyboardHook{ScanCode: keys.A}
		if got, _, _ := syscall.SyscallN(callback, 0, wmKeyDown, uintptr(unsafe.Pointer(&down))); got != 1 {
			t.Errorf("exit trigger disposition = %d, want consumed", got)
		}
		select {
		case <-quit:
		case <-time.After(3 * time.Second):
			t.Error("timed out waiting for WM_QUIT")
		}
		return 0
	})

	cfg := config.NewConfig("", config.NewLayer(nil, nil, config.Remaps{
		keys.NewChord(keys.Key{ScanCode: keys.A}): config.NewInlineActionBinding(config.NewMultiAction(
			config.NewKeysAction(keys.NewChord(keys.Key{ScanCode: keys.B})),
			config.NewExitAction(),
		)),
	}, nil, nil), nil)
	if err := run(context.Background(), cfg, nil, logging.Options{Output: debug}, nil); err != nil {
		t.Fatalf("Run() = %v", err)
	}
	want := []keyboardInput{
		{ScanCode: keys.B, Flags: keyeventfScancode, ExtraInfo: injectionMarker},
		{ScanCode: keys.B, Flags: keyeventfScancode | keyeventfKeyUp, ExtraInfo: injectionMarker},
	}
	if !unhooked || !slices.Equal(sent, want) {
		t.Errorf("unhooked = %t, sent = %v, want true and %v", unhooked, sent, want)
	}
}

func TestFormatInputEvent(t *testing.T) {
	for _, tc := range []struct {
		name      string
		event     keyboardHook
		eventType string
		want      string
	}{
		{
			name:      "jis colon",
			event:     keyboardHook{ScanCode: keys.Quote, VirtualKey: 0xBA}, // VK_OEM_1
			eventType: "down",
			want:      "input sc=0x28 vk=0xBA key=quote (down)",
		},
		{
			name:      "extended key",
			event:     keyboardHook{ScanCode: keys.ArrowRight, VirtualKey: 0x27, Flags: keyeventfExtendedKey}, // VK_RIGHT
			eventType: "up",
			want:      "input sc=0x4D vk=0x27 ext key=right (up)",
		},
		{
			name:      "unsupported key",
			event:     keyboardHook{ScanCode: 0x7E, VirtualKey: 0xFF}, // unknown scan code
			eventType: "down",
			want:      "input sc=0x7E vk=0xFF key=0x7E (down, unsupported)",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			key := keys.New(uint16(tc.event.VirtualKey), uint16(tc.event.ScanCode), tc.event.Flags&keyeventfExtendedKey != 0)
			if got := formatInputEvent(&tc.event, key, tc.eventType); got != tc.want {
				t.Errorf("formatInputEvent() = %q, want %q", got, tc.want)
			}
		})
	}
}
