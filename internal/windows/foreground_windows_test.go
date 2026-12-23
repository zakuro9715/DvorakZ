//go:build windows

package windows

import (
	"bytes"
	"context"
	"errors"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/keyboard"
	"github.com/zakuro9715/DvorakZ/keys"
)

const (
	foregroundHookID = 43
	ownWindow        = 51
	unknownWindow    = 52
)

// stubNoForeground isolates run from the windows of the test machine.
func stubNoForeground(t *testing.T) {
	t.Helper()
	stubProcedure(t, &procSetWinEventHook, func(_, _, _, _, _, _, _ uintptr) uintptr { return foregroundHookID })
	stubProcedure(t, &procUnhookWinEvent, func(_ uintptr) uintptr { return 1 })
	stubProcedure(t, &procGetForegroundWindow, func() uintptr { return 0 })
}

func stubWindowProcess(t *testing.T) {
	t.Helper()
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
	stop, err := watchForeground(simulated, &hookTimer{threadID: threadID}, &log)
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
	if !strings.Contains(log.String(), "identify focused application") {
		t.Errorf("missing identification failure in log:\n%s", log.String())
	}
	stop()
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
	stop, err := watchForeground(simulated, &hookTimer{threadID: threadID}, &log)
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	if !strings.Contains(log.String(), "apply focused application: send failed") {
		t.Errorf("missing flush failure in log:\n%s", log.String())
	}
}

func TestForegroundPathErrors(t *testing.T) {
	t.Run("open process", func(t *testing.T) {
		// Process ID 0 is the idle process, which cannot be opened.
		stubProcedure(t, &procGetWindowThreadProcessID, func(_ uintptr, _ *uint32) uintptr { return threadID })
		if path, err := foregroundPath(ownWindow); path != "" || err == nil || !strings.Contains(err.Error(), "open process 0") {
			t.Errorf("foregroundPath = (%q, %v), want open process error", path, err)
		}
	})
	t.Run("query path", func(t *testing.T) {
		stubWindowProcess(t)
		stubProcedure(t, &procQueryFullProcessImageNameW, func(_, _, _, _ uintptr) uintptr { return 0 })
		if path, err := foregroundPath(ownWindow); path != "" || err == nil || !strings.Contains(err.Error(), "get executable path") {
			t.Errorf("foregroundPath = (%q, %v), want query error", path, err)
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
