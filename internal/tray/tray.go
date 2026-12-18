// Package tray provides the notification area controls for DvorakZ.
package tray

import (
	_ "embed"
	"sync"

	"github.com/getlantern/systray"
	"github.com/zakuro9715/DvorakZ/keyboard"
)

//go:embed keyboard.ico
var trayIcon []byte

// Start runs the notification area icon and menu.
func Start(simulated *keyboard.SimulatedKeyboard) func() {
	ready := make(chan struct{})
	done := make(chan struct{})
	var pause, resume, exit, status *systray.MenuItem
	var once sync.Once

	go systray.Run(func() {
		systray.SetIcon(trayIcon)
		systray.SetTooltip("DvorakZ")
		status = systray.AddMenuItem("Paused", "Remapping state")
		status.Disable()
		pause = systray.AddMenuItem("Pause", "Pause remapping")
		resume = systray.AddMenuItem("Resume", "Resume remapping")
		exit = systray.AddMenuItem("Exit", "Exit DvorakZ")
		updateTrayState(simulated, status, pause, resume)
		close(ready)
	}, func() {
		close(done)
	})
	<-ready
	go func() {
		for {
			select {
			case <-pause.ClickedCh:
				simulated.SetPaused(true)
				updateTrayState(simulated, status, pause, resume)
			case <-resume.ClickedCh:
				simulated.SetPaused(false)
				updateTrayState(simulated, status, pause, resume)
			case <-exit.ClickedCh:
				simulated.RequestExit()
				systray.Quit()
			case <-simulated.ExitRequested():
				systray.Quit()
				return
			case <-done:
				return
			}
		}
	}()
	return func() {
		once.Do(systray.Quit)
		<-done
	}
}

func updateTrayState(simulated *keyboard.SimulatedKeyboard, status, pause, resume *systray.MenuItem) {
	if simulated.Paused() {
		status.SetTitle("Paused")
		status.Uncheck()
		pause.Hide()
		resume.Show()
		return
	}
	status.SetTitle("Running")
	status.Check()
	pause.Show()
	resume.Hide()
}
