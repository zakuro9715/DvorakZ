//go:build windows

package windows

import (
	"slices"
	"testing"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/keyboard"
	"github.com/zakuro9715/DvorakZ/keys"
)

func TestTrayCommands(t *testing.T) {
	a := keys.Key{ScanCode: keys.A}
	b := keys.Key{ScanCode: keys.B}
	cfg := config.NewConfig("", config.NewLayer(nil, nil, config.Remaps{
		keys.NewChord(a): config.NewKeyBinding(b),
	}), nil)
	simulated := keyboard.NewSimulatedKeyboard(cfg, new(recordingOutput))
	tray := &tray{keyboard: simulated}

	checkKey := func(want keyboard.Disposition) {
		t.Helper()
		got, err := simulated.Handle(keyboard.Event{Key: a, Kind: keyboard.Press})
		if got != want || err != nil {
			t.Fatalf("press = (%v, %v), want (%v, nil)", got, err, want)
		}
		if _, err := simulated.Handle(keyboard.Event{Key: a, Kind: keyboard.Release}); err != nil {
			t.Fatal(err)
		}
	}

	tray.selectCommand(trayActive)
	checkKey(keyboard.Consume)

	tray.selectCommand(trayPause)
	checkKey(keyboard.PassThrough)

	tray.selectCommand(trayResume)
	checkKey(keyboard.Consume)

	tray.selectCommand(0)
	tray.selectCommand(trayExit)
	tray.selectCommand(trayExit)
	select {
	case <-simulated.ExitRequested():
	default:
		t.Fatal("tray exit did not request shutdown")
	}
}

func TestTrayWindowLifecycle(t *testing.T) {
	const window = 101
	const taskbarCreated = 0xc001
	tray := &tray{taskbarCreated: taskbarCreated, data: notifyIconData{window: window}, menuOpen: true}
	trayWindows.Store(window, tray)
	t.Cleanup(func() { trayWindows.Delete(window) })

	var operations []uintptr
	stubProcedure(t, &notifyIcon, func(operation uintptr, data *notifyIconData) uintptr {
		operations = append(operations, operation)
		if data.window != window {
			t.Errorf("notification icon window = %d, want %d", data.window, window)
		}
		return 1
	})
	ended := false
	stubProcedure(t, &endMenu, func() uintptr {
		ended = true
		return 1
	})
	destroyed := false
	stubProcedure(t, &destroyWindow, func(handle uintptr) uintptr {
		destroyed = handle == window
		return 1
	})

	trayWindowProc(window, taskbarCreated, 0, 0)
	trayWindowProc(window, wmTrayStop, 0, 0)
	trayWindowProc(window, taskbarCreated, 0, 0)
	tray.close()

	if !ended || !destroyed || !tray.stopping {
		t.Fatalf("menu ended = %t, window destroyed = %t, stopping = %t", ended, destroyed, tray.stopping)
	}
	if !slices.Equal(operations, []uintptr{nimAdd, nimDelete}) {
		t.Errorf("notification operations = %v, want add then delete", operations)
	}
}
