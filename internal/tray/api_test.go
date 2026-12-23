//go:build windows

package tray_test

import (
	"testing"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/internal/tray"
	"github.com/zakuro9715/DvorakZ/keyboard"
)

func TestStart(t *testing.T) {
	simulated := keyboard.NewSimulatedKeyboard(config.Config{}, nil)
	stop := tray.Start(simulated)
	if stop == nil {
		t.Fatal("Start returned a nil stop function")
	}
	t.Cleanup(stop)
	simulated.RequestExit()
	stop()
}
