//go:build windows

package windows

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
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

func stubSwapButton(t *testing.T, swapped uintptr) {
	t.Helper()
	stubProcedure(t, &procGetSystemMetrics, func(index uintptr) uintptr {
		if index != smSwapButton {
			t.Errorf("GetSystemMetrics(%d), want SM_SWAPBUTTON", index)
		}
		return swapped
	})
}

func TestSendMouseWithSwappedButtons(t *testing.T) {
	stubSwapButton(t, 1)
	var got uint32
	stubProcedure(t, &procSendInput, func(_ uintptr, in *mouseEventInput, _ uintptr) uintptr {
		got = in.Mi.Flags
		return 1
	})
	for _, tc := range []struct {
		button uint16
		kind   keyboard.EventKind
		want   uint32
	}{
		{keys.VirtualKeyMouseLeft, keyboard.Press, mouseeventfRightDown},
		{keys.VirtualKeyMouseLeft, keyboard.Release, mouseeventfRightUp},
		{keys.VirtualKeyMouseRight, keyboard.Press, mouseeventfLeftDown},
		{keys.VirtualKeyMouseRight, keyboard.Release, mouseeventfLeftUp},
		{keys.VirtualKeyMouseMiddle, keyboard.Press, mouseeventfMiddleDown},
	} {
		event := keyboard.Event{Key: keys.Key{VirtualKeyCode: tc.button}, Kind: tc.kind}
		if err := (output{}).Send(event); err != nil || got != tc.want {
			t.Errorf("Send(%v) = %v with flags %#x, want %#x", event, err, got, tc.want)
		}
	}
}

func TestSendMouse(t *testing.T) {
	stubSwapButton(t, 0)
	wantSize := 28 + 3*(unsafe.Sizeof(uintptr(0))-4)
	negDelta := func(v int32) uint32 { return uint32(-v) }
	tests := []struct {
		name     string
		event    keyboard.Event
		want     mouseInput
		sent     uintptr
		level    logging.Level
		wantLog  string
		wantNoIO bool
	}{
		{
			name:    "left press",
			event:   keyboard.Event{Key: keys.Key{VirtualKeyCode: keys.VirtualKeyMouseLeft}, Kind: keyboard.Press},
			want:    mouseInput{Flags: mouseeventfLeftDown},
			sent:    1,
			level:   logging.Debug,
			wantLog: "send key=mouseleft (down)",
		},
		{
			name:    "left release trace",
			event:   keyboard.Event{Key: keys.Key{VirtualKeyCode: keys.VirtualKeyMouseLeft}, Kind: keyboard.Release},
			want:    mouseInput{Flags: mouseeventfLeftUp},
			sent:    1,
			level:   logging.Trace,
			wantLog: "output key=mouseleft (up) sent",
		},
		{
			name:  "right press",
			event: keyboard.Event{Key: keys.Key{VirtualKeyCode: keys.VirtualKeyMouseRight}, Kind: keyboard.Press},
			want:  mouseInput{Flags: mouseeventfRightDown},
			sent:  1,
		},
		{
			name:  "right release",
			event: keyboard.Event{Key: keys.Key{VirtualKeyCode: keys.VirtualKeyMouseRight}, Kind: keyboard.Release},
			want:  mouseInput{Flags: mouseeventfRightUp},
			sent:  1,
		},
		{
			name:  "middle press",
			event: keyboard.Event{Key: keys.Key{VirtualKeyCode: keys.VirtualKeyMouseMiddle}, Kind: keyboard.Press},
			want:  mouseInput{Flags: mouseeventfMiddleDown},
			sent:  1,
		},
		{
			name:  "middle release",
			event: keyboard.Event{Key: keys.Key{VirtualKeyCode: keys.VirtualKeyMouseMiddle}, Kind: keyboard.Release},
			want:  mouseInput{Flags: mouseeventfMiddleUp},
			sent:  1,
		},
		{
			name:  "back press",
			event: keyboard.Event{Key: keys.Key{VirtualKeyCode: keys.VirtualKeyMouseBack}, Kind: keyboard.Press},
			want:  mouseInput{Flags: mouseeventfXDown, MouseData: xbutton1},
			sent:  1,
		},
		{
			name:  "back release",
			event: keyboard.Event{Key: keys.Key{VirtualKeyCode: keys.VirtualKeyMouseBack}, Kind: keyboard.Release},
			want:  mouseInput{Flags: mouseeventfXUp, MouseData: xbutton1},
			sent:  1,
		},
		{
			name:  "forward press",
			event: keyboard.Event{Key: keys.Key{VirtualKeyCode: keys.VirtualKeyMouseForward}, Kind: keyboard.Press},
			want:  mouseInput{Flags: mouseeventfXDown, MouseData: xbutton2},
			sent:  1,
		},
		{
			name:  "forward release failure",
			event: keyboard.Event{Key: keys.Key{VirtualKeyCode: keys.VirtualKeyMouseForward}, Kind: keyboard.Release},
			want:  mouseInput{Flags: mouseeventfXUp, MouseData: xbutton2},
			sent:  0,
		},
		{
			name:    "wheel up default delta",
			event:   keyboard.Event{Key: keys.Key{Wheel: keys.WheelUp}, Kind: keyboard.Press},
			want:    mouseInput{Flags: mouseeventfWheel, MouseData: uint32(config.DefaultWheelDelta)},
			sent:    1,
			level:   logging.Debug,
			wantLog: "send key=wheelup (down)",
		},
		{
			name:    "wheel down custom delta trace",
			event:   keyboard.Event{Key: keys.Key{Wheel: keys.WheelDown}, Kind: keyboard.Press, Delta: 60},
			want:    mouseInput{Flags: mouseeventfWheel, MouseData: negDelta(60)},
			sent:    1,
			level:   logging.Trace,
			wantLog: "output key=wheeldown (down delta=60) sent",
		},
		{
			name:  "wheel left custom delta",
			event: keyboard.Event{Key: keys.Key{Wheel: keys.WheelLeft}, Kind: keyboard.Press, Delta: 360},
			want:  mouseInput{Flags: mouseeventfHWheel, MouseData: negDelta(360)},
			sent:  1,
		},
		{
			name:  "wheel right default delta",
			event: keyboard.Event{Key: keys.Key{Wheel: keys.WheelRight}, Kind: keyboard.Press},
			want:  mouseInput{Flags: mouseeventfHWheel, MouseData: uint32(config.DefaultWheelDelta)},
			sent:  1,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var log bytes.Buffer
			calls := 0
			stubProcedure(t, &procSendInput, func(count uintptr, actual *mouseEventInput, size uintptr) uintptr {
				calls++
				want := tc.want
				want.ExtraInfo = injectionMarker
				if count != 1 || size != wantSize || actual.Type != inputMouse || actual.Mi != want {
					t.Errorf("unexpected SendInput arguments: count=%d size=%d input=%+v", count, size, actual)
				}
				return tc.sent
			})
			opts := logging.Options{Level: tc.level}
			if tc.wantLog != "" {
				opts.Output = &log
			}
			if err := (output{logOptions: opts}).Send(tc.event); (err != nil) != (tc.sent == 0) || calls != 1 {
				t.Fatalf("Send returned %v after %d calls", err, calls)
			}
			if tc.wantLog != "" && !strings.Contains(log.String(), tc.wantLog) {
				t.Errorf("log = %q, want substring %q", log.String(), tc.wantLog)
			}
		})
	}

	t.Run("wheel release is a no-op", func(t *testing.T) {
		calls := 0
		stubProcedure(t, &procSendInput, func(_ uintptr, _ *mouseEventInput, _ uintptr) uintptr {
			calls++
			return 1
		})
		ev := keyboard.Event{Key: keys.Key{Wheel: keys.WheelUp}, Kind: keyboard.Release}
		if err := (output{}).Send(ev); err != nil || calls != 0 {
			t.Fatalf("Send(wheel release) = %v after %d calls, want nil and 0 calls", err, calls)
		}
	})
}

func TestHandleMouseHookEvent(t *testing.T) {
	stubSwapButton(t, 0)
	const (
		wmMouseMove = 0x0200
		unknownXBtn = 0x0003
	)
	back := keys.Key{VirtualKeyCode: keys.VirtualKeyMouseBack}
	forward := keys.Key{VirtualKeyCode: keys.VirtualKeyMouseForward}
	a := keys.Key{ScanCode: keys.A}
	b := keys.Key{ScanCode: keys.B}

	cfg := config.NewConfig("", config.NewLayer(nil, nil, config.Remaps{
		keys.NewChord(back):    config.NewKeyBinding(a),
		keys.NewChord(forward): config.NewKeyBinding(b),
		keys.NewChord(keys.Key{VirtualKeyCode: keys.VirtualKeyMouseLeft}):   config.NewKeyBinding(keys.Key{VirtualKeyCode: keys.VirtualKeyMouseRight}),
		keys.NewChord(keys.Key{VirtualKeyCode: keys.VirtualKeyMouseMiddle}): config.NewKeyBinding(keys.Key{ScanCode: keys.C}),
	}, nil, nil), nil)

	t.Run("buttons trace and passthrough", func(t *testing.T) {
		var log bytes.Buffer
		var forwards int
		var sent []keyboard.Event
		stubProcedure(t, &procCallNextHookEx, func(_, _, _ uintptr, _ *mouseHook) uintptr {
			forwards++
			return forwardResult
		})
		stubProcedure(t, &procSendInput, func(_ uintptr, in *input, _ uintptr) uintptr {
			if in.Type == inputMouse {
				mi := (*mouseEventInput)(unsafe.Pointer(in)).Mi
				if mi.Flags == mouseeventfRightDown {
					sent = append(sent, keyboard.Event{Key: keys.Key{VirtualKeyCode: keys.VirtualKeyMouseRight}, Kind: keyboard.Press})
				} else {
					sent = append(sent, keyboard.Event{Key: keys.Key{VirtualKeyCode: keys.VirtualKeyMouseRight}, Kind: keyboard.Release})
				}
				return 1
			}
			kind := keyboard.Press
			if in.Ki.Flags&keyeventfKeyUp != 0 {
				kind = keyboard.Release
			}
			sent = append(sent, keyboard.Event{Key: keys.Key{ScanCode: in.Ki.ScanCode}, Kind: kind})
			if in.Ki.ScanCode == keys.B {
				return 0
			}
			return 1
		})

		out := output{logOptions: logging.Options{Output: &log, Level: logging.Trace}}
		sim := keyboard.NewSimulatedKeyboard(cfg, out)
		timer := &hookTimer{threadID: threadID}
		fg := &foregroundWatcher{simulated: sim, timer: timer}
		stubNoForeground(t)

		steps := []struct {
			code, msg uintptr
			ev        mouseHook
			want      uintptr
		}{
			{0xffffffff, wmLButtonDown, mouseHook{}, forwardResult},
			{0, wmLButtonDown, mouseHook{ExtraInfo: injectionMarker}, forwardResult},
			{0, wmMouseMove, mouseHook{}, forwardResult},
			{0, wmXButtonDown, mouseHook{MouseData: unknownXBtn << 16}, forwardResult},
			{0, wmRButtonDown, mouseHook{}, forwardResult},
			{0, wmRButtonUp, mouseHook{}, forwardResult},
			{0, wmLButtonDown, mouseHook{}, 1},
			{0, wmLButtonUp, mouseHook{}, 1},
			{0, wmMButtonDown, mouseHook{}, 1},
			{0, wmMButtonUp, mouseHook{}, 1},
			{0, wmXButtonDown, mouseHook{MouseData: xbutton1 << 16}, 1},
			{0, wmXButtonUp, mouseHook{MouseData: xbutton1 << 16}, 1},
			{0, wmXButtonDown, mouseHook{MouseData: xbutton2 << 16}, forwardResult},
		}

		for i, step := range steps {
			got := handleMouseHookEvent(sim, new(wheelNotches), timer, fg, out.logOptions, step.code, step.msg, &step.ev)
			if got != step.want {
				t.Errorf("step %d: got %d, want %d", i, got, step.want)
			}
		}
		if forwards != 7 {
			t.Errorf("forwards = %d, want 7", forwards)
		}
		if !strings.Contains(log.String(), "input key=mouseright (down)") ||
			!strings.Contains(log.String(), "output key=mouseright (down) passed through") ||
			!strings.Contains(log.String(), "SendInput failed for key=mouseforward:") {
			t.Errorf("unexpected trace log:\n%s", log.String())
		}
		wantSent := []keyboard.Event{
			{Key: keys.Key{VirtualKeyCode: keys.VirtualKeyMouseRight}, Kind: keyboard.Press},
			{Key: keys.Key{VirtualKeyCode: keys.VirtualKeyMouseRight}, Kind: keyboard.Release},
			{Key: keys.Key{ScanCode: keys.C}, Kind: keyboard.Press},
			{Key: keys.Key{ScanCode: keys.C}, Kind: keyboard.Release},
			{Key: a, Kind: keyboard.Press},
			{Key: a, Kind: keyboard.Release},
			{Key: b, Kind: keyboard.Press},
		}
		if !slices.Equal(sent, wantSent) {
			t.Errorf("sent = %v, want %v", sent, wantSent)
		}
	})

	t.Run("debug remap log", func(t *testing.T) {
		var log bytes.Buffer
		stubProcedure(t, &procSendInput, func(_ uintptr, _ *input, _ uintptr) uintptr { return 1 })
		opts := logging.Options{Output: &log, Level: logging.Debug}
		sim := keyboard.NewSimulatedKeyboard(cfg, output{logOptions: opts})
		timer := &hookTimer{threadID: threadID}
		ev := mouseHook{MouseData: xbutton1 << 16}
		if got := handleMouseHookEvent(sim, new(wheelNotches), timer, nil, opts, 0, wmXButtonDown, &ev); got != 1 {
			t.Fatalf("got %d, want 1", got)
		}
		if !strings.Contains(log.String(), "remap key=mouseback (down)") {
			t.Errorf("log = %q, want remap log", log.String())
		}
	})
}

func TestHandleMouseWheelHookEvent(t *testing.T) {
	wheelUp := keys.Key{Wheel: keys.WheelUp}
	wheelDown := keys.Key{Wheel: keys.WheelDown}
	wheelLeft := keys.Key{Wheel: keys.WheelLeft}
	keyA := keys.Key{ScanCode: keys.A}
	keyB := keys.Key{ScanCode: keys.B}

	cfg := config.NewConfig("", config.NewLayer(nil, nil, config.Remaps{
		keys.NewChord(wheelUp):   config.NewKeyBinding(keyA),
		keys.NewChord(wheelDown): config.NewKeyBinding(keyB),
		keys.NewChord(wheelLeft): config.NewInlineActionBinding(config.NewWheelAction(wheelUp, 60)),
	}, nil, nil), nil)

	var forwards int
	var sent []keyboard.Event
	stubProcedure(t, &procCallNextHookEx, func(_, _, _ uintptr, _ *mouseHook) uintptr {
		forwards++
		return forwardResult
	})
	stubProcedure(t, &procSendInput, func(_ uintptr, in *input, _ uintptr) uintptr {
		if in.Type == inputMouse {
			mi := (*mouseEventInput)(unsafe.Pointer(in)).Mi
			sent = append(sent, keyboard.Event{Key: wheelUp, Kind: keyboard.Press, Delta: int32(mi.MouseData)})
			return 1
		}
		kind := keyboard.Press
		if in.Ki.Flags&keyeventfKeyUp != 0 {
			kind = keyboard.Release
		}
		sent = append(sent, keyboard.Event{Key: keys.Key{ScanCode: in.Ki.ScanCode}, Kind: kind})
		return 1
	})

	sim := keyboard.NewSimulatedKeyboard(cfg, output{})
	timer := &hookTimer{threadID: threadID}

	neg120 := int16(-120)
	neg30 := int16(-30)
	steps := []struct {
		msg       uintptr
		mouseData uint32
		want      uintptr
	}{
		{wmMouseWheel, 0, forwardResult},
		{wmMouseHWheel, 0, forwardResult},
		{wmMouseHWheel, uint32(120) << 16, forwardResult}, // wheelright passthrough
		{wmMouseWheel, uint32(30) << 16, 1},               // wheelup (+30 sub-notch) -> a
		{wmMouseWheel, uint32(uint16(neg120)) << 16, 1},   // wheeldown (-120) -> b
		{wmMouseHWheel, uint32(uint16(neg30)) << 16, 1},   // wheelleft (-30) -> wheelup delta=60
	}
	for i, step := range steps {
		ev := mouseHook{MouseData: step.mouseData}
		if got := handleMouseHookEvent(sim, new(wheelNotches), timer, nil, logging.Options{}, 0, step.msg, &ev); got != step.want {
			t.Errorf("step %d: got %d, want %d", i, got, step.want)
		}
	}
	if forwards != 3 {
		t.Errorf("forwards = %d, want 3", forwards)
	}
	wantSent := []keyboard.Event{
		{Key: keyA, Kind: keyboard.Press},
		{Key: keyA, Kind: keyboard.Release},
		{Key: keyB, Kind: keyboard.Press},
		{Key: keyB, Kind: keyboard.Release},
		{Key: wheelUp, Kind: keyboard.Press, Delta: 60},
	}
	if !slices.Equal(sent, wantSent) {
		t.Errorf("sent = %v, want %v", sent, wantSent)
	}
}

func TestHandleHighResolutionWheel(t *testing.T) {
	keyA := keys.Key{ScanCode: keys.A}
	cfg := config.NewConfig("", config.NewLayer(nil, nil, config.Remaps{
		keys.NewChord(keys.Key{Wheel: keys.WheelUp}): config.NewKeyBinding(keyA),
	}, nil), nil)
	presses := 0
	stubProcedure(t, &procCallNextHookEx, func(_, _, _ uintptr, _ *mouseHook) uintptr { return forwardResult })
	stubProcedure(t, &procSendInput, func(_ uintptr, in *input, _ uintptr) uintptr {
		if in.Ki.Flags&keyeventfKeyUp == 0 {
			presses++
		}
		return 1
	})

	sim := keyboard.NewSimulatedKeyboard(cfg, output{})
	timer := &hookTimer{threadID: threadID}
	wheel := new(wheelNotches)
	steps := []struct {
		delta       int16
		wantPresses int
		want        uintptr
	}{
		{30, 1, 1}, // A notch fires when it starts.
		{30, 0, 1},
		{60, 0, 1},
		{30, 1, 1},              // The next notch starts.
		{120, 1, 1},             // Covers the remaining 90 and starts another notch.
		{240, 2, 1},             // One message can contain several notches.
		{-30, 0, forwardResult}, // Unmapped partial notches all pass through.
		{-30, 0, forwardResult},
		{30, 1, 1}, // Changing direction starts a new notch.
	}
	for i, step := range steps {
		presses = 0
		ev := mouseHook{MouseData: uint32(uint16(step.delta)) << 16}
		got := handleMouseHookEvent(sim, wheel, timer, nil, logging.Options{}, 0, wmMouseWheel, &ev)
		if got != step.want || presses != step.wantPresses {
			t.Errorf("step %d (delta %d): got %d with %d presses, want %d with %d", i, step.delta, got, presses, step.want, step.wantPresses)
		}
	}
}

func TestWheelNotchEndsWhenBindingChanges(t *testing.T) {
	ctrl := keys.Key{ScanCode: keys.LeftCtrl}
	wheelUp := keys.Key{Wheel: keys.WheelUp}
	cfg := config.NewConfig("", config.NewLayer(nil, nil, config.Remaps{
		keys.NewChord(wheelUp, keys.ModCtrl): config.NewKeyBinding(keys.Key{ScanCode: keys.A}),
	}, nil), nil)
	stubProcedure(t, &procCallNextHookEx, func(_, _, _ uintptr, _ *mouseHook) uintptr { return forwardResult })
	stubProcedure(t, &procSendInput, func(_ uintptr, _ *input, _ uintptr) uintptr { return 1 })

	for _, tc := range []struct {
		name   string
		change func(*keyboard.SimulatedKeyboard) error
	}{
		{"modifier release", func(k *keyboard.SimulatedKeyboard) error {
			_, err := k.Handle(keyboard.Event{Key: ctrl, Kind: keyboard.Release}, time.Now())
			return err
		}},
		{"pause", func(k *keyboard.SimulatedKeyboard) error {
			k.SetPaused(true)
			return nil
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sim := keyboard.NewSimulatedKeyboard(cfg, output{})
			wheel := new(wheelNotches)
			scroll := func(want uintptr) {
				t.Helper()
				ev := mouseHook{MouseData: 30 << 16}
				if got := handleMouseHookEvent(sim, wheel, &hookTimer{threadID: threadID}, nil, logging.Options{}, 0, wmMouseWheel, &ev); got != want {
					t.Errorf("got %d, want %d", got, want)
				}
			}
			if _, err := sim.Handle(keyboard.Event{Key: ctrl, Kind: keyboard.Press}, time.Now()); err != nil {
				t.Fatal(err)
			}
			scroll(1)
			scroll(1)
			if err := tc.change(sim); err != nil {
				t.Fatal(err)
			}
			scroll(forwardResult)
			scroll(forwardResult)
		})
	}
}

func TestMouseHookReinstallStartsNewWheelNotch(t *testing.T) {
	cfg := config.NewConfig("", config.NewLayer(nil, nil, config.Remaps{
		keys.NewChord(keys.Key{Wheel: keys.WheelUp}): config.NewKeyBinding(keys.Key{ScanCode: keys.A}),
	}, nil), nil)
	presses := 0
	stubProcedure(t, &procSetWindowsHookExW, func(_, _, _, _ uintptr) uintptr { return 1 })
	stubProcedure(t, &procUnhookWindowsHookEx, func(_ uintptr) uintptr { return 1 })
	stubProcedure(t, &procSendInput, func(_ uintptr, in *input, _ uintptr) uintptr {
		if in.Ki.Flags&keyeventfKeyUp == 0 {
			presses++
		}
		return 1
	})

	var foreground *foregroundWatcher
	sim := keyboard.NewSimulatedKeyboard(cfg, output{})
	manager := newMouseHookManager(sim, &hookTimer{threadID: threadID}, &foreground, logging.Options{})
	for i := range 2 {
		manager.want.Store(true)
		if err := manager.sync(); err != nil {
			t.Fatal(err)
		}
		ev := mouseHook{MouseData: 30 << 16}
		if got := manager.handle(0, wmMouseWheel, &ev); got != 1 || presses != i+1 {
			t.Errorf("install %d: got %d with %d total presses, want 1 with %d", i, got, presses, i+1)
		}
		manager.want.Store(false)
		if err := manager.sync(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestMouseHookRetriesFailedInstall(t *testing.T) {
	stderr, err := os.Create(filepath.Join(t.TempDir(), "stderr"))
	if err != nil {
		t.Fatal(err)
	}
	original := os.Stderr
	os.Stderr = stderr
	t.Cleanup(func() {
		os.Stderr = original
		_ = stderr.Close()
	})

	failures := 2
	stubProcedure(t, &procSetWindowsHookExW, func(_, _, _, _ uintptr) uintptr {
		if failures > 0 {
			failures--
			return 0
		}
		return 1
	})
	stubProcedure(t, &procUnhookWindowsHookEx, func(_ uintptr) uintptr { return 1 })
	posted := make(chan struct{}, 1)
	stubProcedure(t, &procPostThreadMessageW, func(_, msg, _, _ uintptr) uintptr {
		if msg == wmSyncMouseHook {
			posted <- struct{}{}
		}
		return 1
	})

	var foreground *foregroundWatcher
	sim := keyboard.NewSimulatedKeyboard(config.NewConfig("", config.Layer{}, nil), output{})
	manager := newMouseHookManager(sim, &hookTimer{threadID: threadID}, &foreground, logging.Options{})
	manager.retryInterval = time.Millisecond
	manager.want.Store(true)
	manager.syncOrRetry()
	for manager.hook == 0 {
		select {
		case <-posted:
			manager.syncOrRetry()
		case <-time.After(5 * time.Second):
			t.Fatal("failed install was not retried")
		}
	}
	if manager.retryTimer != nil {
		t.Error("retry timer remains after a successful install")
	}
	manager.stop()

	// Stopping cancels a pending retry.
	failures = 1
	manager.retryInterval = time.Hour
	manager.syncOrRetry()
	manager.stop()
	if manager.retryTimer != nil {
		t.Error("retry timer remains after stop")
	}

	got, err := os.ReadFile(stderr.Name())
	if err != nil {
		t.Fatal(err)
	}
	// Each run of failures is reported once.
	if count := strings.Count(string(got), "mouse remapping is unavailable"); count != 2 {
		t.Errorf("reported %d failures, want 2:\n%s", count, got)
	}
}

func TestUsesMouseInput(t *testing.T) {
	mouseLeft := keys.Key{VirtualKeyCode: keys.VirtualKeyMouseLeft}
	keyA := keys.Key{ScanCode: keys.A}
	keyB := keys.Key{ScanCode: keys.B}

	tests := []struct {
		name string
		cfg  config.Config
		want bool
	}{
		{
			name: "empty",
			cfg:  config.NewConfig("", config.Layer{}, nil),
			want: false,
		},
		{
			name: "output only",
			cfg: config.NewConfig("", config.NewLayer(
				config.Actions{"click": config.NewSendKeysAction(keys.NewChord(mouseLeft))},
				config.Bindings{keyA: config.NewKeyBinding(mouseLeft)},
				config.Remaps{keys.NewChord(keyB): config.NewKeyBinding(mouseLeft)},
				nil,
			), nil),
			want: false,
		},
		{
			name: "global definition",
			cfg: config.NewConfig("", config.NewLayer(nil, config.Bindings{
				mouseLeft: config.NewKeyBinding(keyA),
			}, nil, nil), nil),
			want: true,
		},
		{
			name: "layer shifted definition condition",
			cfg: config.NewConfig("base", config.Layer{}, map[string]config.Layer{
				"base": {
					ShiftedDefinitions: config.ShiftedDefinitions{
						keys.NewChord(mouseLeft): {keyA: config.NewKeyBinding(keyB)},
					},
				},
			}),
			want: true,
		},
		{
			name: "layer shifted definition binding",
			cfg: config.NewConfig("base", config.Layer{}, map[string]config.Layer{
				"base": {
					ShiftedDefinitions: config.ShiftedDefinitions{
						keys.NewChord(keyA): {mouseLeft: config.NewKeyBinding(keyB)},
					},
				},
			}),
			want: true,
		},
		{
			name: "layer remap",
			cfg: config.NewConfig("base", config.Layer{}, map[string]config.Layer{
				"base": config.NewLayer(nil, nil, config.Remaps{
					keys.NewChord(mouseLeft): config.NewKeyBinding(keyA),
				}, nil),
			}),
			want: true,
		},
		{
			name: "global tap",
			cfg: config.NewConfig("", config.NewLayer(nil, nil, nil, config.Taps{
				config.NewTapBinding([]keys.Chord{keys.NewChord(mouseLeft), keys.NewChord(mouseLeft)}, config.NewKeyBinding(keyA), time.Millisecond),
			}), nil),
			want: true,
		},
		{
			name: "layer tap-dance",
			cfg: config.NewConfig("base", config.Layer{}, map[string]config.Layer{
				"base": config.NewLayer(nil, nil, nil, nil, config.TapDances{
					config.NewTapDanceBinding([]keys.Chord{keys.NewChord(mouseLeft)}, []config.Binding{config.NewKeyBinding(keyA)}, time.Millisecond),
				}),
			}),
			want: true,
		},
		{
			name: "wheel remap",
			cfg: config.NewConfig("", config.NewLayer(nil, nil, config.Remaps{
				keys.NewChord(keys.Key{Wheel: keys.WheelUp}): config.NewKeyBinding(keyA),
			}, nil), nil),
			want: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := usesMouseInput(tc.cfg); got != tc.want {
				t.Errorf("usesMouseInput = %t, want %t", got, tc.want)
			}
		})
	}
}

func TestRunMouseHookLifecycle(t *testing.T) {
	t.Run("initial install failure", testRunMouseHookInitialInstallFailure)
	t.Run("initial install, dynamic uninstall, reinstall, and sync failure", testRunMouseHookDynamicReload)
}

func testRunMouseHookInitialInstallFailure(t *testing.T) {
	const kbHookID = 101
	mouseBack := keys.Key{VirtualKeyCode: keys.VirtualKeyMouseBack}
	keyA := keys.Key{ScanCode: keys.A}
	mouseCfg := config.NewConfig("", config.NewLayer(nil, nil, config.Remaps{
		keys.NewChord(mouseBack): config.NewKeyBinding(keyA),
	}, nil), nil)

	stubNoForeground(t)
	stubProcedure(t, &procGetCurrentThreadID, func() uintptr { return threadID })
	stubProcedure(t, &procPeekMessageW, func(_ *message, _, _, _, _ uintptr) uintptr { return 0 })
	stubProcedure(t, &procUnhookWindowsHookEx, func(_ uintptr) uintptr { return 1 })
	stubProcedure(t, &procSetWindowsHookExW, func(kind, _, _, _ uintptr) uintptr {
		if kind == whMouseLL {
			return 0
		}
		return kbHookID
	})

	err := run(context.Background(), mouseCfg, nil, logging.Options{}, nil)
	if err == nil || !strings.Contains(err.Error(), "install low-level mouse hook") {
		t.Fatalf("run returned %v, want install low-level mouse hook error", err)
	}
}

func callMouseBack(t *testing.T, callback, msg uintptr) {
	t.Helper()
	ev := mouseHook{MouseData: xbutton1 << 16}
	if got, _, _ := syscall.SyscallN(callback, 0, msg, uintptr(unsafe.Pointer(&ev))); got != 1 {
		t.Errorf("mouseCallback returned %d, want 1", got)
	}
}

func checkMouseUninstalls(t *testing.T, got, want int) {
	t.Helper()
	if got != want {
		t.Errorf("mouseUninstalls = %d, want %d", got, want)
	}
}

func testRunMouseHookDynamicReload(t *testing.T) {
	const (
		kbHookID    = 101
		mouseHookID = 102
	)
	mouseBack := keys.Key{VirtualKeyCode: keys.VirtualKeyMouseBack}
	keyA := keys.Key{ScanCode: keys.A}
	keyB := keys.Key{ScanCode: keys.B}

	mouseCfg := config.NewConfig("", config.NewLayer(nil, nil, config.Remaps{
		keys.NewChord(mouseBack): config.NewKeyBinding(keyA),
	}, nil), nil)
	kbOnlyCfg := config.NewConfig("", config.NewLayer(nil, nil, config.Remaps{
		keys.NewChord(keyA): config.NewKeyBinding(keyB),
	}, nil), nil)

	var log bytes.Buffer
	var mouseCallback uintptr
	var mouseInstalls, mouseUninstalls int
	var sent []keyboard.Event
	failNextMouseInstall := false
	updates := make(chan config.Config)
	syncPosted := make(chan struct{}, 4)
	quit := make(chan struct{}, 1)

	stubNoForeground(t)
	stubProcedure(t, &procGetCurrentThreadID, func() uintptr { return threadID })
	stubProcedure(t, &procPeekMessageW, func(_ *message, _, _, _, _ uintptr) uintptr { return 0 })
	stubProcedure(t, &procSetWindowsHookExW, func(kind, address, _, _ uintptr) uintptr {
		if kind == whKeyboardLL {
			return kbHookID
		}
		if kind == whMouseLL {
			mouseInstalls++
			mouseCallback = address
			if failNextMouseInstall {
				return 0
			}
			return mouseHookID
		}
		t.Errorf("unexpected hook kind %d", kind)
		return 0
	})
	stubProcedure(t, &procUnhookWindowsHookEx, func(handle uintptr) uintptr {
		if handle == mouseHookID {
			mouseUninstalls++
		}
		return 1
	})
	stubProcedure(t, &procPostThreadMessageW, func(thread, msg, _, _ uintptr) uintptr {
		if thread != threadID {
			return 1
		}
		switch msg {
		case wmSyncMouseHook:
			syncPosted <- struct{}{}
		case wmQuit:
			quit <- struct{}{}
		}
		return 1
	})
	stubProcedure(t, &procSendInput, func(_ uintptr, in *input, _ uintptr) uintptr {
		kind := keyboard.Press
		if in.Ki.Flags&keyeventfKeyUp != 0 {
			kind = keyboard.Release
		}
		sent = append(sent, keyboard.Event{Key: keys.Key{ScanCode: in.Ki.ScanCode}, Kind: kind})
		return 1
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	step := 0
	stubProcedure(t, &procGetMessageW, func(msg *message, _, _, _ uintptr) uintptr {
		step++
		switch step {
		case 1:
			// Exercise the installed mouse hook callback while active.
			callMouseBack(t, mouseCallback, wmXButtonDown)
			// Reload to keyboard-only config while the button is held -> keep mouse hook.
			updates <- kbOnlyCfg
			<-syncPosted
			msg.Message = wmSyncMouseHook
			return 1
		case 2:
			checkMouseUninstalls(t, mouseUninstalls, 0)
			// Releasing the button sends the held output and requests the uninstall.
			callMouseBack(t, mouseCallback, wmXButtonUp)
			if len(syncPosted) != 1 {
				t.Fatalf("release posted %d mouse hook syncs, want 1", len(syncPosted))
			}
			<-syncPosted
			msg.Message = wmSyncMouseHook
			return 1
		case 3:
			checkMouseUninstalls(t, mouseUninstalls, 1)
			// Syncing an unchanged config keeps the hook uninstalled.
			updates <- kbOnlyCfg
			<-syncPosted
			msg.Message = wmSyncMouseHook
			return 1
		case 4:
			checkMouseUninstalls(t, mouseUninstalls, 1)
			updates <- mouseCfg
			<-syncPosted
			msg.Message = wmSyncMouseHook
			return 1
		case 5:
			// Reload back to keyboard-only and fail on subsequent reinstall to cover the install failure.
			updates <- kbOnlyCfg
			<-syncPosted
			msg.Message = wmSyncMouseHook
			return 1
		case 6:
			failNextMouseInstall = true
			updates <- mouseCfg
			<-syncPosted
			msg.Message = wmSyncMouseHook
			return 1
		case 7:
			// A later sync installs the hook after the failure.
			failNextMouseInstall = false
			updates <- mouseCfg
			<-syncPosted
			msg.Message = wmSyncMouseHook
			return 1
		default:
			cancel()
			<-quit
			return 0
		}
	})

	if err := run(ctx, mouseCfg, updates, logging.Options{Output: &log}, nil); err != nil {
		t.Fatalf("run returned %v", err)
	}
	wantSent := []keyboard.Event{{Key: keyA, Kind: keyboard.Press}, {Key: keyA, Kind: keyboard.Release}}
	if !slices.Equal(sent, wantSent) {
		t.Errorf("sent = %v, want %v", sent, wantSent)
	}
	if mouseInstalls != 4 || mouseUninstalls != 3 {
		t.Errorf("mouseInstalls=%d mouseUninstalls=%d, want 4 and 3", mouseInstalls, mouseUninstalls)
	}
	logText := log.String()
	for _, want := range []string{
		"mouse hook installed",
		"mouse hook stopped",
	} {
		if !strings.Contains(logText, want) {
			t.Errorf("missing %q in log:\n%s", want, logText)
		}
	}
}
