//go:build windows

package windows

import (
	"bytes"
	"context"
	"errors"
	"os"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/keyboard"
	"github.com/zakuro9715/DvorakZ/keys"
)

const (
	foregroundHookID = 43
	titleHookID      = 44
	ownWindow        = 51
	unknownWindow    = 52
	frameWindow      = 53
	coreWindow       = 54
	otherFrameWindow = 55
)

// stubNoForeground isolates run from the windows of the test machine.
func stubNoForeground(t *testing.T) {
	t.Helper()
	stubProcedure(t, &procSetWinEventHook, func(_, _, _, _, _, _, _ uintptr) uintptr { return foregroundHookID })
	stubProcedure(t, &procUnhookWinEvent, func(_ uintptr) uintptr { return 1 })
	stubProcedure(t, &procGetForegroundWindow, func() uintptr { return 0 })
}

func stubWindowClass(t *testing.T) {
	t.Helper()
	stubProcedure(t, &procGetClassNameW, func(window uintptr, buffer *uint16, size uintptr) uintptr {
		if window == unknownWindow {
			return 0
		}
		return uintptr(copy(unsafe.Slice(buffer, size), []uint16{'T', 'e', 's', 't'}))
	})
}

func stubWindowProcess(t *testing.T) {
	t.Helper()
	stubWindowClass(t)
	stubProcedure(t, &procGetWindowThreadProcessID, func(window uintptr, processID *uint32) uintptr {
		if window != ownWindow {
			return 0
		}
		*processID = uint32(os.Getpid())
		return threadID
	})
}

func applicationConfig(t *testing.T) config.Config {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.NewConfig("base", config.Layer{}, map[string]config.Layer{"base": {}, "own": {}})
	cfg.Apps = []config.App{{Any: []config.Conditions{{Exe: config.Condition{Pattern: exe, IgnoreCase: true}}}, Layer: "own"}}
	return cfg
}

func TestWatchForeground(t *testing.T) {
	var callback uintptr
	hooks := make(map[uintptr]bool)
	stubProcedure(t, &procSetWinEventHook, func(first, last, module, address, process, thread, flags uintptr) uintptr {
		if first == eventObjectNameChange {
			if last != first || module != 0 || address == 0 || process != uintptr(os.Getpid()) || thread != threadID || flags != wineventOutOfContext {
				t.Error("unexpected title hook registration arguments")
			}
			hooks[titleHookID] = true
			return titleHookID
		}
		if first != eventSystemForeground || last != eventSystemForeground || module != 0 || process != 0 || thread != 0 || flags != wineventOutOfContext {
			t.Error("unexpected foreground hook registration arguments")
		}
		callback = address
		hooks[foregroundHookID] = true
		return foregroundHookID
	})
	stubProcedure(t, &procUnhookWinEvent, func(hook uintptr) uintptr {
		if !hooks[hook] {
			t.Errorf("unhooked inactive hook %d", hook)
		}
		delete(hooks, hook)
		return 1
	})
	currentWindow := uintptr(ownWindow)
	stubProcedure(t, &procGetForegroundWindow, func() uintptr { return currentWindow })
	stubWindowProcess(t)

	var log bytes.Buffer
	simulated := keyboard.NewSimulatedKeyboard(applicationConfig(t), new(recordingOutput))
	watcher := watchForeground(simulated, &hookTimer{threadID: threadID}, &log)
	if got := simulated.State().ActiveLayer; got != "own" {
		t.Errorf("initial layer = %q, want own", got)
	}
	for _, tc := range []struct {
		window uintptr
		want   string
	}{{0, "own"}, {unknownWindow, "base"}, {0, "base"}, {ownWindow, "own"}} {
		currentWindow = tc.window
		_, _, _ = syscall.SyscallN(callback, foregroundHookID, eventSystemForeground, tc.window, 0, 0, 0, 0)
		if got := simulated.State().ActiveLayer; got != tc.want {
			t.Errorf("layer for window %d = %q, want %q", tc.window, got, tc.want)
		}
	}
	for _, line := range []string{"identify focused application", "identify focused window", `class="Test"`} {
		if !strings.Contains(log.String(), line) {
			t.Errorf("missing %q in log:\n%s", line, log.String())
		}
	}
	// The foreground can change before its WinEvent reaches the hook thread.
	currentWindow = unknownWindow
	watcher.syncWindow()
	if got := simulated.State().ActiveLayer; got != "base" {
		t.Errorf("layer after foreground changed without an event = %q, want base", got)
	}
	currentWindow = ownWindow
	watcher.syncWindow()
	if got := simulated.State().ActiveLayer; got != "own" {
		t.Errorf("layer after foreground returned without an event = %q, want own", got)
	}
	watcher.stop()
	if len(hooks) != 0 {
		t.Errorf("hooks left after stop: %v", hooks)
	}
}

func TestForegroundEventBeforeFocus(t *testing.T) {
	stubNoForeground(t)
	stubWindowProcess(t)
	stubProcedure(t, &procPostThreadMessageW, func(_, _, _, _ uintptr) uintptr { return 1 })
	var callback uintptr
	stubProcedure(t, &procSetWinEventHook, func(first, _, _, address, _, _, _ uintptr) uintptr {
		if first == eventSystemForeground {
			callback = address
		}
		return foregroundHookID
	})
	currentWindow := uintptr(unknownWindow)
	stubProcedure(t, &procGetForegroundWindow, func() uintptr { return currentWindow })
	simulated := keyboard.NewSimulatedKeyboard(applicationConfig(t), new(recordingOutput))
	watcher := watchForeground(simulated, &hookTimer{threadID: threadID}, nil)
	defer watcher.stop()

	_, _, _ = syscall.SyscallN(callback, foregroundHookID, eventSystemForeground, ownWindow, 0, 0, 0, 0)
	for range 2 {
		if watcher.retryTimer == nil {
			t.Fatal("no retry while the window of the event does not have the focus")
		}
		watcher.retry()
		if got := simulated.State().ActiveLayer; got != "base" {
			t.Errorf("layer before the focus change = %q, want base", got)
		}
	}
	currentWindow = ownWindow
	watcher.retry()
	if got := simulated.State().ActiveLayer; got != "own" {
		t.Errorf("layer after the focus change = %q, want own", got)
	}

	// Another window gets the focus between the event and the focus change.
	currentWindow = unknownWindow
	for _, window := range []uintptr{ownWindow, unknownWindow} {
		_, _, _ = syscall.SyscallN(callback, foregroundHookID, eventSystemForeground, window, 0, 0, 0, 0)
	}
	if got := simulated.State().ActiveLayer; got != "base" {
		t.Errorf("layer of the window in between = %q, want base", got)
	}
	currentWindow = ownWindow
	watcher.retry()
	if got := simulated.State().ActiveLayer; got != "own" {
		t.Errorf("layer after the delayed focus change = %q, want own", got)
	}
	for range maxForegroundRetries {
		watcher.retry()
	}
	if watcher.retryTimer != nil {
		t.Error("retry continued past the limit")
	}
}

func TestForegroundKeepsManualLayer(t *testing.T) {
	stubNoForeground(t)
	stubWindowProcess(t)
	var callback uintptr
	stubProcedure(t, &procSetWinEventHook, func(first, _, _, address, _, _, _ uintptr) uintptr {
		if first == eventSystemForeground {
			callback = address
		}
		return foregroundHookID
	})
	currentWindow := uintptr(unknownWindow)
	stubProcedure(t, &procGetForegroundWindow, func() uintptr { return currentWindow })

	cfg := applicationConfig(t)
	cfg.Layers["manual"] = config.Layer{}
	a := keys.Key{ScanCode: keys.A}
	cfg.Global.Remaps = config.Remaps{keys.NewChord(a): config.NewInlineActionBinding(config.Action{Kind: config.LayerSwitchAction, Layer: "manual"})}
	simulated := keyboard.NewSimulatedKeyboard(cfg, new(recordingOutput))
	watcher := watchForeground(simulated, &hookTimer{threadID: threadID}, new(bytes.Buffer))
	defer watcher.stop()

	currentWindow = ownWindow
	watcher.syncWindow()
	if _, err := simulated.Handle(keyboard.Event{Key: a, Kind: keyboard.Press}, time.Now()); err != nil {
		t.Fatal(err)
	}
	// No window has the focus for a moment while another one is activated.
	currentWindow = 0
	watcher.syncWindow()
	currentWindow = ownWindow
	watcher.syncWindow()
	if got := simulated.State().ActiveLayer; got != "manual" {
		t.Errorf("layer after a moment without focus = %q, want manual", got)
	}
	for _, window := range []uintptr{unknownWindow, ownWindow} {
		_, _, _ = syscall.SyscallN(callback, foregroundHookID, eventSystemForeground, window, 0, 0, 0, 0)
		if got := simulated.State().ActiveLayer; got != "manual" {
			t.Errorf("layer after late event for window %d = %q, want manual", window, got)
		}
	}
}

func TestTaskSwitcherKeepsManualLayer(t *testing.T) {
	for _, class := range []string{"XamlExplorerHostIslandWindow", "MultitaskingViewFrame", "ForegroundStaging"} {
		t.Run(class, func(t *testing.T) {
			stubNoForeground(t)
			stubWindowProcess(t)
			const switcherWindow = 55
			stubProcedure(t, &procGetClassNameW, func(window uintptr, buffer *uint16, size uintptr) uintptr {
				name := "Test"
				if window == switcherWindow {
					name = class
				}
				encoded, err := syscall.UTF16FromString(name)
				if err != nil {
					t.Error(err)
				}
				return uintptr(copy(unsafe.Slice(buffer, size), encoded) - 1)
			})
			currentWindow := uintptr(ownWindow)
			stubProcedure(t, &procGetForegroundWindow, func() uintptr { return currentWindow })

			cfg := applicationConfig(t)
			cfg.Layers["manual"] = config.Layer{}
			a := keys.Key{ScanCode: keys.A}
			cfg.Global.Remaps = config.Remaps{keys.NewChord(a): config.NewInlineActionBinding(config.Action{Kind: config.LayerSwitchAction, Layer: "manual"})}
			simulated := keyboard.NewSimulatedKeyboard(cfg, new(recordingOutput))
			watcher := watchForeground(simulated, &hookTimer{threadID: threadID}, nil)
			defer watcher.stop()
			if _, err := simulated.Handle(keyboard.Event{Key: a, Kind: keyboard.Press}, time.Now()); err != nil {
				t.Fatal(err)
			}

			for _, tc := range []struct {
				window uintptr
				want   string
			}{
				{switcherWindow, "manual"},
				{ownWindow, "manual"},
				{switcherWindow, "manual"},
				{unknownWindow, "manual"},
				{ownWindow, "own"},
			} {
				currentWindow = tc.window
				watcher.syncWindow()
				if got := simulated.State().ActiveLayer; got != tc.want {
					t.Errorf("layer for window %d = %q, want %q", tc.window, got, tc.want)
				}
			}
		})
	}
}

type failingOutput struct{}

func (failingOutput) Send(keyboard.Event) error { return errors.New("send failed") }

func TestWatchForegroundLogsFlushError(t *testing.T) {
	stubNoForeground(t)
	stubProcedure(t, &procGetForegroundWindow, func() uintptr { return ownWindow })
	stubWindowProcess(t)

	a := keys.Key{ScanCode: keys.A}
	chord := keys.NewChord(a)
	cfg := applicationConfig(t)
	cfg.Layers["base"] = config.Layer{
		Remaps: config.Remaps{chord: config.NewKeyBinding(keys.Key{ScanCode: keys.B})},
		Taps: config.Taps{config.NewTapBinding(
			[]keys.Chord{keys.NewChord(keys.Key{ScanCode: keys.B}), keys.NewChord(keys.Key{ScanCode: keys.B})},
			config.NewKeyBinding(keys.Key{ScanCode: keys.C}), time.Hour,
		)},
	}
	simulated := keyboard.NewSimulatedKeyboard(cfg, failingOutput{})
	if _, err := simulated.Handle(keyboard.Event{Key: a, Kind: keyboard.Press}, time.Now()); err != nil {
		t.Fatal(err)
	}
	var log bytes.Buffer
	watcher := watchForeground(simulated, &hookTimer{threadID: threadID}, &log)
	defer watcher.stop()
	if !strings.Contains(log.String(), "apply focused application: send failed") {
		t.Errorf("missing flush failure in log:\n%s", log.String())
	}
}

func TestProcessPathErrors(t *testing.T) {
	t.Run("open process", func(t *testing.T) {
		// Process ID 0 is the idle process, which cannot be opened.
		stubProcedure(t, &procGetWindowThreadProcessID, func(_ uintptr, _ *uint32) uintptr { return threadID })
		if path, err := processPath(ownWindow); path != "" || err == nil || !strings.Contains(err.Error(), "open process 0") {
			t.Errorf("processPath = (%q, %v), want open process error", path, err)
		}
	})
	t.Run("query path", func(t *testing.T) {
		stubWindowProcess(t)
		stubProcedure(t, &procQueryFullProcessImageNameW, func(_, _, _, _ uintptr) uintptr { return 0 })
		if path, err := processPath(ownWindow); path != "" || err == nil || !strings.Contains(err.Error(), "get executable path") {
			t.Errorf("processPath = (%q, %v), want query error", path, err)
		}
	})
}

func TestRunFollowsFocusWithoutForegroundHook(t *testing.T) {
	stubNoForeground(t)
	stubWindowProcess(t)
	currentWindow := uintptr(unknownWindow)
	stubProcedure(t, &procGetForegroundWindow, func() uintptr { return currentWindow })
	stubProcedure(t, &procSetWinEventHook, func(_, _, _, _, _, _, _ uintptr) uintptr { return 0 })
	stubProcedure(t, &procUnhookWinEvent, func(hook uintptr) uintptr {
		t.Errorf("unhooked inactive hook %d", hook)
		return 0
	})
	var onKey uintptr
	stubProcedure(t, &procSetWindowsHookExW, func(_, callback, _, _ uintptr) uintptr {
		onKey = callback
		return hookID
	})
	stubProcedure(t, &procUnhookWindowsHookEx, func(_ uintptr) uintptr { return 1 })
	stubProcedure(t, &procCallNextHookEx, func(_, _, _, _ uintptr) uintptr { return 0 })

	var simulated *keyboard.SimulatedKeyboard
	var layers []string
	stubProcedure(t, &procGetMessageW, func(_ *message, _, _, _ uintptr) uintptr {
		layers = append(layers, simulated.State().ActiveLayer)
		// A key press reads the focused window, so it does not need the event.
		currentWindow = ownWindow
		_, _, _ = syscall.SyscallN(onKey, 0, 0, uintptr(unsafe.Pointer(&keyboardHook{ScanCode: keys.C})))
		layers = append(layers, simulated.State().ActiveLayer)
		return 0
	})
	var log bytes.Buffer
	err := run(context.Background(), applicationConfig(t), nil, &log, func(k *keyboard.SimulatedKeyboard) func() {
		simulated = k
		return func() {}
	})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"base", "own"}; !slices.Equal(layers, want) {
		t.Errorf("layers = %v, want %v", layers, want)
	}
	if !strings.Contains(log.String(), "install foreground event hook") {
		t.Errorf("missing hook failure in log:\n%s", log.String())
	}
}

// stubFrameHost makes frameWindow and otherFrameWindow UWP frames that contain coreWindow while attached is set.
func stubFrameHost(t *testing.T, attached *bool) {
	t.Helper()
	stubWindowClass(t)
	var queried uintptr
	stubProcedure(t, &procGetWindowThreadProcessID, func(window uintptr, processID *uint32) uintptr {
		queried = window
		*processID = uint32(os.Getpid())
		return threadID
	})
	stubProcedure(t, &procQueryFullProcessImageNameW, func(_, _ uintptr, buffer *uint16, size *uint32) uintptr {
		path := `C:\Windows\System32\ApplicationFrameHost.exe`
		if queried == coreWindow {
			path = `C:\Program Files\WindowsApps\Calculator_1.0\CalculatorApp.exe`
		}
		encoded, err := syscall.UTF16FromString(path)
		if err != nil {
			t.Error(err)
		}
		*size = uint32(copy(unsafe.Slice(buffer, *size), encoded) - 1)
		return 1
	})
	stubProcedure(t, &procFindWindowExW, func(parent, after uintptr, class *uint16, title uintptr) uintptr {
		if parent != frameWindow && parent != otherFrameWindow || after != 0 || syscall.UTF16ToString(unsafe.Slice(class, 27)) != "Windows.UI.Core.CoreWindow" || title != 0 {
			t.Error("unexpected child window search arguments")
		}
		if *attached {
			return coreWindow
		}
		return 0
	})
}

func frameHostConfig() config.Config {
	cfg := config.NewConfig("base", config.Layer{}, map[string]config.Layer{"base": {}, "other": {}, "calculator": {}})
	cfg.Apps = []config.App{
		{Not: []config.Conditions{{Exe: config.Condition{Pattern: "CalculatorApp.exe", IgnoreCase: true}}}, Layer: "other"},
		{Any: []config.Conditions{{Exe: config.Condition{Pattern: "CalculatorApp.exe", IgnoreCase: true}}}, Layer: "calculator"},
	}
	return cfg
}

func TestRunRetriesUntilFramedApplicationIsAttached(t *testing.T) {
	stubNoForeground(t)
	attached := false
	stubFrameHost(t, &attached)
	stubProcedure(t, &procGetForegroundWindow, func() uintptr { return frameWindow })
	stubProcedure(t, &procGetCurrentThreadID, func() uintptr { return threadID })
	stubProcedure(t, &procSetWindowsHookExW, func(_, _, _, _ uintptr) uintptr { return hookID })
	stubProcedure(t, &procUnhookWindowsHookEx, func(_ uintptr) uintptr { return 1 })
	posted := make(chan struct{}, 1)
	stubProcedure(t, &procPostThreadMessageW, func(thread, msg, _, _ uintptr) uintptr {
		if thread == threadID && msg == wmForegroundRetry {
			posted <- struct{}{}
		}
		return 1
	})

	var simulated *keyboard.SimulatedKeyboard
	var layers []string
	stubProcedure(t, &procGetMessageW, func(msg *message, _, _, _ uintptr) uintptr {
		layers = append(layers, simulated.State().ActiveLayer)
		if len(layers) > 1 {
			return 0
		}
		select {
		case <-posted:
		case <-time.After(3 * time.Second):
			t.Error("timed out waiting for wmForegroundRetry")
		}
		attached = true
		msg.Message = wmForegroundRetry
		return 1
	})
	if err := run(context.Background(), frameHostConfig(), nil, nil, func(k *keyboard.SimulatedKeyboard) func() {
		simulated = k
		return func() {}
	}); err != nil {
		t.Fatal(err)
	}
	if want := []string{"base", "calculator"}; !slices.Equal(layers, want) {
		t.Errorf("layers = %v, want %v", layers, want)
	}
}

func TestStartingFramedApplicationKeepsManualLayer(t *testing.T) {
	stubNoForeground(t)
	attached := true
	stubFrameHost(t, &attached)
	currentWindow := uintptr(frameWindow)
	stubProcedure(t, &procGetForegroundWindow, func() uintptr { return currentWindow })
	stubProcedure(t, &procPostThreadMessageW, func(_, _, _, _ uintptr) uintptr { return 1 })
	cfg := frameHostConfig()
	cfg.Apps = []config.App{{Not: []config.Conditions{{Exe: config.Condition{Pattern: "game.exe"}}}, Layer: "other"}}
	a := keys.Key{ScanCode: keys.A}
	cfg.Global.Remaps = config.Remaps{keys.NewChord(a): config.NewInlineActionBinding(config.Action{Kind: config.LayerSwitchAction, Layer: "calculator"})}
	simulated := keyboard.NewSimulatedKeyboard(cfg, new(recordingOutput))
	watcher := watchForeground(simulated, &hookTimer{threadID: threadID}, nil)
	defer watcher.stop()

	watcher.focus(frameWindow)
	if _, err := simulated.Handle(keyboard.Event{Key: a, Kind: keyboard.Press}, time.Now()); err != nil {
		t.Fatal(err)
	}
	attached = false
	watcher.focus(frameWindow)
	attached = true
	watcher.retry()
	if got := simulated.State().ActiveLayer; got != "calculator" {
		t.Errorf("layer = %q, want the manual layer calculator", got)
	}

	// The application closes before it has started.
	attached = false
	watcher.focus(frameWindow)
	stubProcedure(t, &procGetWindowThreadProcessID, func(_ uintptr, _ *uint32) uintptr { return 0 })
	stubProcedure(t, &procGetClassNameW, func(_ uintptr, _ *uint16, _ uintptr) uintptr { return 0 })
	currentWindow = 0
	watcher.retry()
	attached = true
	stubFrameHost(t, &attached)
	watcher.focus(frameWindow)
	if got := simulated.State().ActiveLayer; got != "calculator" {
		t.Errorf("layer after the application closed = %q, want the manual layer calculator", got)
	}
}

func TestForegroundRetryStops(t *testing.T) {
	stubNoForeground(t)
	foreground := uintptr(frameWindow)
	stubProcedure(t, &procGetForegroundWindow, func() uintptr { return foreground })
	attached := false
	stubFrameHost(t, &attached)
	stubProcedure(t, &procPostThreadMessageW, func(_, _, _, _ uintptr) uintptr { return 1 })
	simulated := keyboard.NewSimulatedKeyboard(frameHostConfig(), new(recordingOutput))
	watcher := watchForeground(simulated, &hookTimer{threadID: threadID}, nil)
	defer watcher.stop()

	foreground = 0
	watcher.retry()
	if watcher.retryTimer == nil || watcher.retries != maxForegroundRetries-1 {
		t.Fatal("temporary loss of focus did not reschedule the retry")
	}
	foreground = frameWindow
	attached = true
	watcher.retry()
	if got := simulated.State().ActiveLayer; got != "calculator" {
		t.Errorf("layer after focus returned = %q, want calculator", got)
	}

	attached = false
	watcher.focus(frameWindow)
	for range maxForegroundRetries {
		timer := watcher.retryTimer
		if timer == nil {
			t.Fatal("retry stopped before the limit")
		}
		watcher.syncWindow()
		if watcher.retryTimer != timer {
			t.Fatal("key event rescheduled a pending retry")
		}
		watcher.retry()
	}
	if watcher.retryTimer != nil {
		t.Error("retry continued past the limit")
	}
	// A key press looks up an application that took longer to start.
	attached = true
	watcher.syncWindow()
	if got := simulated.State().ActiveLayer; got != "calculator" {
		t.Errorf("layer after a slow start = %q, want calculator", got)
	}

	attached = false
	watcher.focus(frameWindow)
	attached = true
	watcher.focus(frameWindow)
	if watcher.retryTimer != nil || watcher.retries != 0 {
		t.Error("retry continued after the application was found")
	}
	// A message posted before the timer stopped must not change the layer.
	attached = false
	watcher.retry()
	if got := simulated.State().ActiveLayer; got != "calculator" {
		t.Errorf("layer = %q, want calculator", got)
	}
}

func TestForegroundRetriesUnidentifiedFramedApplication(t *testing.T) {
	stubNoForeground(t)
	currentWindow := uintptr(frameWindow)
	stubProcedure(t, &procGetForegroundWindow, func() uintptr { return currentWindow })
	stubProcedure(t, &procPostThreadMessageW, func(_, _, _, _ uintptr) uintptr { return 1 })
	attached := true
	stubFrameHost(t, &attached)
	processOf := procGetWindowThreadProcessID
	failing := true
	stubProcedure(t, &procGetWindowThreadProcessID, func(window uintptr, processID *uint32) uintptr {
		if failing && window == coreWindow {
			return 0
		}
		thread, _, _ := syscall.SyscallN(processOf.Addr(), window, uintptr(unsafe.Pointer(processID)))
		return thread
	})
	cfg := frameHostConfig()
	cfg.Layers["manual"] = config.Layer{}
	a := keys.Key{ScanCode: keys.A}
	cfg.Global.Remaps = config.Remaps{keys.NewChord(a): config.NewInlineActionBinding(config.Action{Kind: config.LayerSwitchAction, Layer: "manual"})}
	simulated := keyboard.NewSimulatedKeyboard(cfg, new(recordingOutput))
	watcher := watchForeground(simulated, &hookTimer{threadID: threadID}, nil)
	defer watcher.stop()
	expectLayer := func(when, want string) {
		t.Helper()
		if got := simulated.State().ActiveLayer; got != want {
			t.Errorf("layer %s = %q, want %q", when, got, want)
		}
	}

	expectLayer("before identification", "base")
	failing = false
	watcher.retry()
	expectLayer("after identification", "calculator")

	if _, err := simulated.Handle(keyboard.Event{Key: a, Kind: keyboard.Press}, time.Now()); err != nil {
		t.Fatal(err)
	}
	failing = true
	watcher.focus(frameWindow)
	failing = false
	watcher.retry()
	expectLayer("after a temporary failure", "manual")

	failing = true
	currentWindow = otherFrameWindow
	watcher.focus(currentWindow)
	for range maxForegroundRetries {
		watcher.retry()
	}
	if watcher.retryTimer != nil {
		t.Error("retry continued past the limit")
	}
	// The application became unknown at the limit, so its entry is selected again.
	failing = false
	watcher.syncWindow()
	expectLayer("after a late identification", "calculator")
}

func TestFrameWithoutApplicationBecomesUnknown(t *testing.T) {
	stubNoForeground(t)
	currentWindow := uintptr(frameWindow)
	stubProcedure(t, &procGetForegroundWindow, func() uintptr { return currentWindow })
	stubProcedure(t, &procPostThreadMessageW, func(_, _, _, _ uintptr) uintptr { return 1 })
	attached := true
	stubFrameHost(t, &attached)
	cfg := frameHostConfig()
	cfg.Layers["manual"] = config.Layer{}
	a := keys.Key{ScanCode: keys.A}
	cfg.Global.Remaps = config.Remaps{keys.NewChord(a): config.NewInlineActionBinding(config.Action{Kind: config.LayerSwitchAction, Layer: "manual"})}
	simulated := keyboard.NewSimulatedKeyboard(cfg, new(recordingOutput))
	watcher := watchForeground(simulated, &hookTimer{threadID: threadID}, nil)
	defer watcher.stop()
	expectLayer := func(when, want string) {
		t.Helper()
		if got := simulated.State().ActiveLayer; got != want {
			t.Errorf("layer %s = %q, want %q", when, got, want)
		}
	}
	if _, err := simulated.Handle(keyboard.Event{Key: a, Kind: keyboard.Press}, time.Now()); err != nil {
		t.Fatal(err)
	}

	// The window of the application is detached for a moment while its title changes.
	attached = false
	watcher.update()
	attached = true
	watcher.syncWindow()
	expectLayer("after a short detachment", "manual")

	attached = false
	currentWindow = otherFrameWindow
	watcher.focus(currentWindow)
	for range maxForegroundRetries {
		watcher.retry()
	}
	attached = true
	currentWindow = frameWindow
	watcher.syncWindow()
	expectLayer("after returning from a frame without an application", "calculator")

	attached = false
	currentWindow = otherFrameWindow
	watcher.focus(currentWindow)
	for _, kind := range []keyboard.EventKind{keyboard.Release, keyboard.Press} {
		if _, err := simulated.Handle(keyboard.Event{Key: a, Kind: kind}, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	for range maxForegroundRetries {
		watcher.retry()
	}
	attached = true
	watcher.syncWindow()
	expectLayer("after a switch during a slow start", "manual")
}

func TestForegroundEventKeepsUnidentifiedApplication(t *testing.T) {
	stubNoForeground(t)
	currentWindow := uintptr(frameWindow)
	stubProcedure(t, &procGetForegroundWindow, func() uintptr { return currentWindow })
	stubProcedure(t, &procPostThreadMessageW, func(_, _, _, _ uintptr) uintptr { return 1 })
	var callback uintptr
	stubProcedure(t, &procSetWinEventHook, func(first, _, _, address, _, _, _ uintptr) uintptr {
		if first == eventSystemForeground {
			callback = address
		}
		return foregroundHookID
	})
	attached := true
	stubFrameHost(t, &attached)
	stubProcedure(t, &procGetWindowThreadProcessID, func(window uintptr, processID *uint32) uintptr {
		if window == coreWindow {
			return 0
		}
		*processID = uint32(os.Getpid())
		return threadID
	})
	cfg := frameHostConfig()
	cfg.Apps = []config.App{{Any: []config.Conditions{{Class: config.Condition{Pattern: "Test"}}}, Layer: "other"}}
	cfg.Layers["manual"] = config.Layer{}
	a := keys.Key{ScanCode: keys.A}
	cfg.Global.Remaps = config.Remaps{keys.NewChord(a): config.NewInlineActionBinding(config.Action{Kind: config.LayerSwitchAction, Layer: "manual"})}
	simulated := keyboard.NewSimulatedKeyboard(cfg, new(recordingOutput))
	watcher := watchForeground(simulated, &hookTimer{threadID: threadID}, nil)
	defer watcher.stop()
	for range maxForegroundRetries {
		watcher.retry()
	}
	if _, err := simulated.Handle(keyboard.Event{Key: a, Kind: keyboard.Press}, time.Now()); err != nil {
		t.Fatal(err)
	}

	// A late event of another window does not start the identification again.
	_, _, _ = syscall.SyscallN(callback, foregroundHookID, eventSystemForeground, ownWindow, 0, 0, 0, 0)
	if watcher.retryTimer == nil {
		t.Error("no retry for the window of the event")
	}
	watcher.retry()
	if watcher.retries != 0 {
		t.Errorf("identification has %d retries after a late event, want 0", watcher.retries)
	}
	if got := simulated.State().ActiveLayer; got != "manual" {
		t.Errorf("layer after a late event = %q, want manual", got)
	}
	for range maxForegroundRetries {
		watcher.retry()
	}
	if watcher.retryTimer != nil {
		t.Error("retry for the window of the event continued past the limit")
	}
}

func TestWatchForegroundMatchesWindowClass(t *testing.T) {
	stubNoForeground(t)
	stubProcedure(t, &procGetForegroundWindow, func() uintptr { return ownWindow })
	stubWindowProcess(t)
	cfg := config.NewConfig("base", config.Layer{}, map[string]config.Layer{"base": {}, "class": {}})
	cfg.Apps = []config.App{{Any: []config.Conditions{{Class: config.Condition{Pattern: "test", IgnoreCase: true}}}, Layer: "class"}}
	simulated := keyboard.NewSimulatedKeyboard(cfg, new(recordingOutput))
	watcher := watchForeground(simulated, &hookTimer{threadID: threadID}, nil)
	defer watcher.stop()
	if got := simulated.State().ActiveLayer; got != "class" {
		t.Errorf("layer = %q, want class", got)
	}
}

func TestWatchForegroundLogsTitleHookFailure(t *testing.T) {
	stubNoForeground(t)
	stubProcedure(t, &procGetForegroundWindow, func() uintptr { return ownWindow })
	stubProcedure(t, &procSetWinEventHook, func(event, _, _, _, _, _, _ uintptr) uintptr {
		if event == eventObjectNameChange {
			return 0
		}
		return foregroundHookID
	})
	stubWindowProcess(t)
	var log bytes.Buffer
	simulated := keyboard.NewSimulatedKeyboard(applicationConfig(t), new(recordingOutput))
	watcher := watchForeground(simulated, &hookTimer{threadID: threadID}, &log)
	defer watcher.stop()
	if got := simulated.State().ActiveLayer; got != "own" || !strings.Contains(log.String(), "install title event hook") {
		t.Errorf("layer = %q, want own; log:\n%s", got, log.String())
	}
}

// This test uses real title events from a hidden window of the test process.
func TestTitleEventIgnoresClosedWindow(t *testing.T) {
	stubNoForeground(t)
	stubWindowProcess(t)
	currentWindow := uintptr(ownWindow)
	stubProcedure(t, &procGetForegroundWindow, func() uintptr { return currentWindow })
	var onTitle uintptr
	stubProcedure(t, &procSetWinEventHook, func(first, _, _, address, _, _, _ uintptr) uintptr {
		if first == eventObjectNameChange {
			onTitle = address
		}
		return titleHookID
	})
	cfg := applicationConfig(t)
	cfg.Layers["manual"] = config.Layer{}
	a := keys.Key{ScanCode: keys.A}
	cfg.Global.Remaps = config.Remaps{keys.NewChord(a): config.NewInlineActionBinding(config.Action{Kind: config.LayerSwitchAction, Layer: "manual"})}
	simulated := keyboard.NewSimulatedKeyboard(cfg, new(recordingOutput))
	watcher := watchForeground(simulated, &hookTimer{threadID: threadID}, nil)
	defer watcher.stop()
	if _, err := simulated.Handle(keyboard.Event{Key: a, Kind: keyboard.Press}, time.Now()); err != nil {
		t.Fatal(err)
	}

	// The window closes before its last title event arrives.
	currentWindow = 0
	stubProcedure(t, &procGetWindowThreadProcessID, func(_ uintptr, _ *uint32) uintptr { return 0 })
	stubProcedure(t, &procGetClassNameW, func(_ uintptr, _ *uint16, _ uintptr) uintptr { return 0 })
	_, _, _ = syscall.SyscallN(onTitle, titleHookID, eventObjectNameChange, ownWindow, 0, 0, 0, 0)

	stubWindowProcess(t)
	currentWindow = ownWindow
	watcher.focus(ownWindow)
	if got := simulated.State().ActiveLayer; got != "manual" {
		t.Errorf("layer after the window closed = %q, want manual", got)
	}
}

func TestHookUsesNewTitleBeforeTitleEvent(t *testing.T) {
	stubNoForeground(t)
	stubProcedure(t, &procGetForegroundWindow, func() uintptr { return ownWindow })
	stubWindowProcess(t)
	title := "Mail"
	stubProcedure(t, &procInternalGetWindowText, func(_ uintptr, buffer *uint16, size uintptr) uintptr {
		encoded, err := syscall.UTF16FromString(title)
		if err != nil {
			t.Error(err)
		}
		return uintptr(copy(unsafe.Slice(buffer, size), encoded) - 1)
	})
	a := keys.Key{ScanCode: keys.A}
	b := keys.Key{ScanCode: keys.B}
	cfg := config.NewConfig("base", config.Layer{}, map[string]config.Layer{
		"base":   {},
		"github": {Remaps: config.Remaps{keys.NewChord(a): config.NewKeyBinding(b)}},
	})
	cfg.Apps = []config.App{{Any: []config.Conditions{{Title: config.Condition{Pattern: "GitHub", Regex: true}}}, Layer: "github"}}
	output := new(recordingOutput)
	simulated := keyboard.NewSimulatedKeyboard(cfg, output)
	timer := &hookTimer{threadID: threadID}
	watcher := watchForeground(simulated, timer, nil)
	defer watcher.stop()

	title = "GitHub"
	stubProcedure(t, &procCallNextHookEx, func(_, _, _, _ uintptr) uintptr {
		t.Error("key passed through before the title was synchronized")
		return 0
	})
	if got := handleHookEvent(simulated, timer, watcher, nil, 0, 0, &keyboardHook{ScanCode: keys.A}); got != 1 {
		t.Errorf("hook returned %d, want 1", got)
	}
	if got := simulated.State().ActiveLayer; got != "github" {
		t.Errorf("layer = %q, want github", got)
	}
	if want := []keyboard.Event{{Key: b, Kind: keyboard.Press}}; !slices.Equal(output.events, want) {
		t.Errorf("output = %v, want %v", output.events, want)
	}
}

func TestWatchForegroundFollowsConsoleTitle(t *testing.T) {
	stubNoForeground(t)
	stubProcedure(t, &procGetForegroundWindow, func() uintptr { return ownWindow })
	stubWindowProcess(t)
	stubProcedure(t, &procGetClassNameW, func(_ uintptr, buffer *uint16, size uintptr) uintptr {
		class, err := syscall.UTF16FromString("ConsoleWindowClass")
		if err != nil {
			t.Error(err)
		}
		return uintptr(copy(unsafe.Slice(buffer, size), class) - 1)
	})
	// Windows rejects the thread that it reports for console windows.
	stubProcedure(t, &procSetWinEventHook, func(first, _, _, _, process, thread, _ uintptr) uintptr {
		if first == eventObjectNameChange && (process != 0 || thread != 0) {
			return 0
		}
		return titleHookID
	})
	watcher := watchForeground(keyboard.NewSimulatedKeyboard(config.Config{}, nil), &hookTimer{threadID: threadID}, nil)
	defer watcher.stop()
	if watcher.titleHook == 0 {
		t.Error("title hook is not installed for a console window")
	}
}

func TestWatchForegroundFollowsTitle(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	text := func(value string) *uint16 {
		encoded, err := syscall.UTF16PtrFromString(value)
		if err != nil {
			t.Fatal(err)
		}
		return encoded
	}
	// "#32770" is the dialog class. Unlike STATIC and EDIT, it raises title events.
	window, _, err := user32.NewProc("CreateWindowExW").Call(0, uintptr(unsafe.Pointer(text("#32770"))), uintptr(unsafe.Pointer(text("Inbox"))), 0, 0, 0, 0, 0, 0, 0, 0, 0)
	if window == 0 {
		t.Fatalf("create window: %v", err)
	}
	defer func() { _, _, _ = user32.NewProc("DestroyWindow").Call(window) }()
	stubProcedure(t, &procGetForegroundWindow, func() uintptr { return window })

	cfg := config.NewConfig("base", config.Layer{}, map[string]config.Layer{"base": {}, "issues": {}})
	cfg.Apps = []config.App{{Any: []config.Conditions{{Title: config.Condition{Pattern: `^Issue #\d+`, Regex: true}}}, Layer: "issues"}}
	simulated := keyboard.NewSimulatedKeyboard(cfg, new(recordingOutput))
	watcher := watchForeground(simulated, &hookTimer{threadID: threadID}, nil)
	defer watcher.stop()

	if got := simulated.State().ActiveLayer; got != "base" {
		t.Errorf("initial layer = %q, want base", got)
	}
	for _, tc := range []struct{ title, want string }{{"Issue #12", "issues"}, {"Inbox", "base"}} {
		if ok, _, err := user32.NewProc("SetWindowTextW").Call(window, uintptr(unsafe.Pointer(text(tc.title)))); ok == 0 {
			t.Fatalf("set title: %v", err)
		}
		deadline := time.Now().Add(3 * time.Second)
		for simulated.State().ActiveLayer != tc.want && time.Now().Before(deadline) {
			var msg message
			const removeMessage = 1
			_, _, _ = syscall.SyscallN(procPeekMessageW.Addr(), uintptr(unsafe.Pointer(&msg)), 0, 0, 0, removeMessage)
			time.Sleep(time.Millisecond)
		}
		if got := simulated.State().ActiveLayer; got != tc.want {
			t.Errorf("layer for title %q = %q, want %q", tc.title, got, tc.want)
		}
	}
}
