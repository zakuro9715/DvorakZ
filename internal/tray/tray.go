// Package tray provides the notification area controls for DvorakZ.
package tray

import (
	_ "embed"
	"runtime"
	"sync"

	"github.com/getlantern/systray"
	"github.com/zakuro9715/DvorakZ/keyboard"
)

//go:embed keyboard.ico
var trayIcon []byte

// Start runs the notification area icon and menu.
func Start(simulated *keyboard.SimulatedKeyboard) func() {
	return startTray(simulated, systray.Run, systray.Quit, systray.SetIcon, systray.SetTooltip,
		func(title, tooltip string) (trayItem, <-chan struct{}) {
			item := systray.AddMenuItem(title, tooltip)
			return item, item.ClickedCh
		})
}

type trayItem interface {
	statusItem
	toggleItem
	Disable()
}

func startTray(simulated *keyboard.SimulatedKeyboard, run func(func(), func()), quit func(),
	setIcon func([]byte), setTooltip func(string), addItem func(string, string) (trayItem, <-chan struct{}),
) func() {
	return start(simulated, run, quit, func() menu {
		setIcon(trayIcon)
		setTooltip("DvorakZ")
		status, _ := addItem("Paused", "Remapping state")
		status.Disable()
		pause, pauseClicked := addItem("Pause", "Pause remapping")
		resume, resumeClicked := addItem("Resume", "Resume remapping")
		_, exitClicked := addItem("Exit", "Exit DvorakZ")
		return menu{
			pause:  pauseClicked,
			resume: resumeClicked,
			exit:   exitClicked,
			update: func() { updateTrayState(simulated, status, pause, resume) },
		}
	})
}

type menu struct {
	pause, resume, exit <-chan struct{}
	update              func()
}

func start(simulated *keyboard.SimulatedKeyboard, run func(func(), func()), quit func(), setup func() menu) func() {
	ready := make(chan struct{})
	done := make(chan struct{})
	stop := make(chan struct{})
	var controls menu
	var stopOnce sync.Once

	go func() {
		// Windows dispatches window messages on the thread that created the window.
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		defer close(done)
		run(func() {
			controls = setup()
			controls.update()
			close(ready)
		}, func() {})
	}()
	go func() {
		select {
		case <-ready:
		case <-done:
			return
		}
		for {
			select {
			case <-controls.pause:
				simulated.SetPaused(true)
			case <-controls.resume:
				simulated.SetPaused(false)
			case <-simulated.PauseChanged():
				controls.update()
			case <-controls.exit:
				simulated.RequestExit()
				quit()
				return
			case <-simulated.ExitRequested():
				quit()
				return
			case <-stop:
				quit()
				return
			case <-done:
				return
			}
		}
	}()
	return func() {
		stopOnce.Do(func() { close(stop) })
		// Registration can fail without ever calling the ready callback.
		select {
		case <-ready:
			<-done
		default:
		}
	}
}

type statusItem interface {
	SetTitle(string)
	Check()
	Uncheck()
}

type toggleItem interface {
	Show()
	Hide()
}

func updateTrayState(simulated *keyboard.SimulatedKeyboard, status statusItem, pause, resume toggleItem) {
	if simulated.State().Paused {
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
