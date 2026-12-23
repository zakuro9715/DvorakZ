//go:build windows

package windows

import (
	"bytes"
	"context"
	"errors"
	"os"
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
	ownWindow        = 51
	unknownWindow    = 52
	frameWindow      = 53
	coreWindow       = 54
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
	cfg.Apps = []config.App{{Exe: exe, Layer: "own"}}
	return cfg
}

func TestWatchForeground(t *testing.T) {
	var callback, unhooked uintptr
	stubProcedure(t, &procSetWinEventHook, func(first, last, module, address, process, thread, flags uintptr) uintptr {
		if first != eventSystemForeground || last != eventSystemForeground || module != 0 || process != 0 || thread != 0 || flags != wineventOutOfContext {
			t.Error("unexpected foreground hook registration arguments")
		}
		callback = address
		return foregroundHookID
	})
	stubProcedure(t, &procUnhookWinEvent, func(hook uintptr) uintptr {
		unhooked = hook
		return 1
	})
	stubProcedure(t, &procGetForegroundWindow, func() uintptr { return ownWindow })
	stubWindowProcess(t)

	var log bytes.Buffer
	simulated := keyboard.NewSimulatedKeyboard(applicationConfig(t), new(recordingOutput))
	watcher, err := watchForeground(simulated, &hookTimer{threadID: threadID}, &log)
	if err != nil {
		t.Fatal(err)
	}
	if got := simulated.State().ActiveLayer; got != "own" {
		t.Errorf("initial layer = %q, want own", got)
	}
	for _, tc := range []struct {
		window uintptr
		want   string
	}{{0, "base"}, {ownWindow, "own"}, {unknownWindow, "base"}} {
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
	watcher.stop()
	if unhooked != foregroundHookID {
		t.Errorf("unhooked %d, want %d", unhooked, foregroundHookID)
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
	watcher, err := watchForeground(simulated, &hookTimer{threadID: threadID}, &log)
	if err != nil {
		t.Fatal(err)
	}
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

func TestRunReportsForegroundHookFailure(t *testing.T) {
	unhooked := false
	stubProcedure(t, &procSetWindowsHookExW, func(_, _, _, _ uintptr) uintptr { return hookID })
	stubProcedure(t, &procUnhookWindowsHookEx, func(_ uintptr) uintptr {
		unhooked = true
		return 1
	})
	stubProcedure(t, &procSetWinEventHook, func(_, _, _, _, _, _, _ uintptr) uintptr { return 0 })

	err := run(context.Background(), config.Config{}, nil, nil, nil)
	if err == nil || !strings.Contains(err.Error(), "install foreground event hook") || !unhooked {
		t.Errorf("run = %v, unhooked = %t, want foreground hook error and true", err, unhooked)
	}
}

// stubFrameHost makes frameWindow a UWP frame that contains coreWindow while attached is set.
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
		if parent != frameWindow || after != 0 || syscall.UTF16ToString(unsafe.Slice(class, 27)) != "Windows.UI.Core.CoreWindow" || title != 0 {
			t.Error("unexpected child window search arguments")
		}
		if *attached {
			return coreWindow
		}
		return 0
	})
}

func frameHostConfig() config.Config {
	cfg := config.NewConfig("base", config.Layer{}, map[string]config.Layer{"base": {}, "host": {}, "calculator": {}})
	cfg.Apps = []config.App{
		{Exe: "ApplicationFrameHost.exe", Layer: "host"},
		{Exe: "CalculatorApp.exe", Layer: "calculator"},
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
	if want := []string{"host", "calculator"}; !slices.Equal(layers, want) {
		t.Errorf("layers = %v, want %v", layers, want)
	}
}

func TestForegroundRetryStops(t *testing.T) {
	stubNoForeground(t)
	attached := false
	stubFrameHost(t, &attached)
	stubProcedure(t, &procPostThreadMessageW, func(_, _, _, _ uintptr) uintptr { return 1 })
	simulated := keyboard.NewSimulatedKeyboard(frameHostConfig(), new(recordingOutput))
	watcher, err := watchForeground(simulated, &hookTimer{threadID: threadID}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer watcher.stop()

	watcher.focus(frameWindow)
	for range maxForegroundRetries {
		if watcher.retryTimer == nil {
			t.Fatal("retry stopped before the limit")
		}
		watcher.retry()
	}
	if watcher.retryTimer != nil {
		t.Error("retry continued past the limit")
	}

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

func TestWatchForegroundMatchesWindowClass(t *testing.T) {
	stubNoForeground(t)
	stubProcedure(t, &procGetForegroundWindow, func() uintptr { return ownWindow })
	stubWindowProcess(t)
	cfg := config.NewConfig("base", config.Layer{}, map[string]config.Layer{"base": {}, "class": {}})
	cfg.Apps = []config.App{{Class: "test", Layer: "class"}}
	simulated := keyboard.NewSimulatedKeyboard(cfg, new(recordingOutput))
	watcher, err := watchForeground(simulated, &hookTimer{threadID: threadID}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer watcher.stop()
	if got := simulated.State().ActiveLayer; got != "class" {
		t.Errorf("layer = %q, want class", got)
	}
}
