package tray

import (
	"bytes"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/keyboard"
	"github.com/zakuro9715/DvorakZ/keys"
)

func TestTrayMenu(t *testing.T) {
	pauseKey := keys.Key{ScanCode: keys.P}
	resumeKey := keys.Key{ScanCode: keys.R}
	cfg := config.NewConfig("", config.NewLayer(nil, nil, config.Remaps{
		keys.NewChord(pauseKey):  config.NewInlineActionBinding(config.NewPauseAction()),
		keys.NewChord(resumeKey): config.NewInlineActionBinding(config.NewResumeAction()),
	}, nil, nil), nil)
	simulated := keyboard.NewSimulatedKeyboard(cfg, nil)
	pause := make(chan struct{}, 1)
	resume := make(chan struct{}, 1)
	exit := make(chan struct{}, 1)
	states := make(chan bool, 3)
	stopped := make(chan struct{})
	stop := start(simulated, func(ready, done func()) {
		ready()
		<-stopped
		done()
	}, func() {
		close(stopped)
	}, func() menu {
		return menu{
			pause:  pause,
			resume: resume,
			exit:   exit,
			update: func() { states <- simulated.State().Paused },
		}
	})
	t.Cleanup(stop)

	checkPaused := func(want bool) {
		t.Helper()
		select {
		case got := <-states:
			if got != want {
				t.Fatalf("paused = %t, want %t", got, want)
			}
		case <-time.After(time.Second):
			t.Fatal("menu state was not updated")
		}
	}

	checkPaused(false)
	pause <- struct{}{}
	checkPaused(true)
	resume <- struct{}{}
	checkPaused(false)
	for _, key := range []keys.Key{pauseKey, resumeKey} {
		got, err := simulated.Handle(keyboard.Event{Key: key, Kind: keyboard.Press}, time.Time{})
		if got != keyboard.Consume || err != nil {
			t.Fatalf("configured control %v: disposition = %v, error = %v", key, got, err)
		}
		checkPaused(key == pauseKey)
	}
	exit <- struct{}{}
	waitForQuit(t, stopped)

	select {
	case <-simulated.ExitRequested():
	default:
		t.Fatal("Exit did not request keyboard shutdown")
	}
}

func TestTrayStopsOnKeyboardExit(t *testing.T) {
	simulated := keyboard.NewSimulatedKeyboard(config.Config{}, nil)
	stopped := make(chan struct{})
	stop := start(simulated, func(ready, done func()) {
		ready()
		<-stopped
		done()
	}, func() {
		close(stopped)
	}, func() menu {
		return menu{update: func() {}}
	})
	t.Cleanup(stop)

	simulated.RequestExit()
	waitForQuit(t, stopped)
}

func TestTrayStop(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		simulated := keyboard.NewSimulatedKeyboard(config.Config{}, nil)
		stopped := make(chan struct{})
		stop := start(simulated, func(ready, done func()) {
			ready()
			<-stopped
			done()
		}, func() {
			close(stopped)
		}, func() menu {
			return menu{update: func() {}}
		})

		synctest.Wait()
		stop()
		stop()
		select {
		case <-simulated.ExitRequested():
			t.Fatal("stopping the tray requested keyboard shutdown")
		default:
		}
	})
}

func TestTrayLoopReturnsAfterReady(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		simulated := keyboard.NewSimulatedKeyboard(config.Config{}, nil)
		returnFromLoop := make(chan struct{})
		stop := start(simulated, func(ready, _ func()) {
			ready()
			<-returnFromLoop
		}, func() {
			t.Error("quit called after the tray loop returned")
		}, func() menu {
			return menu{update: func() {}}
		})

		synctest.Wait()
		close(returnFromLoop)
		synctest.Wait()
		stop()
	})
}

func TestTrayStopBeforeReady(t *testing.T) {
	for _, eventuallyReady := range []bool{false, true} {
		name := "registration fails"
		if eventuallyReady {
			name = "registration completes after stop"
		}
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				simulated := keyboard.NewSimulatedKeyboard(config.Config{}, nil)
				finishRegistration := make(chan struct{})
				stopped := make(chan struct{})
				stop := start(simulated, func(ready, _ func()) {
					<-finishRegistration
					if eventuallyReady {
						ready()
						<-stopped
					}
				}, func() {
					close(stopped)
				}, func() menu {
					return menu{update: func() {}}
				})

				stop()
				select {
				case <-stopped:
					t.Error("quit called before tray registration completed")
				default:
				}
				close(finishRegistration)
				if eventuallyReady {
					waitForQuit(t, stopped)
				}
			})
		})
	}
}

func waitForQuit(t *testing.T, stopped <-chan struct{}) {
	t.Helper()
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("tray did not quit")
	}
}

type testMenuItem struct {
	title    string
	checked  bool
	visible  bool
	disabled bool
}

func (item *testMenuItem) SetTitle(title string) { item.title = title }
func (item *testMenuItem) Check()                { item.checked = true }
func (item *testMenuItem) Uncheck()              { item.checked = false }
func (item *testMenuItem) Show()                 { item.visible = true }
func (item *testMenuItem) Hide()                 { item.visible = false }

func (item *testMenuItem) Disable() { item.disabled = true }

func TestUpdateTrayState(t *testing.T) {
	simulated := keyboard.NewSimulatedKeyboard(config.Config{}, nil)
	var status, pause, resume testMenuItem

	for _, state := range []struct {
		title  string
		paused bool
	}{
		{title: "Running"},
		{title: "Paused", paused: true},
		{title: "Running"},
	} {
		t.Run(state.title, func(t *testing.T) {
			simulated.SetPaused(state.paused)
			updateTrayState(simulated, &status, &pause, &resume)
			if status.title != state.title || status.checked == state.paused {
				t.Errorf("status = (%q, checked=%t), want (%q, checked=%t)",
					status.title, status.checked, state.title, !state.paused)
			}
			if pause.visible == state.paused || resume.visible != state.paused {
				t.Errorf("visibility = (pause=%t, resume=%t), want (pause=%t, resume=%t)",
					pause.visible, resume.visible, !state.paused, state.paused)
			}
		})
	}
}

func TestStartTrayRegistersMenu(t *testing.T) {
	simulated := keyboard.NewSimulatedKeyboard(config.Config{}, nil)
	stopped := make(chan struct{})
	registered := make(chan struct{})
	var icon []byte
	var tooltip string
	type registration struct {
		title, tooltip string
	}
	var registrations []registration
	var items []*testMenuItem
	stop := startTray(simulated, func(ready, done func()) {
		ready()
		close(registered)
		<-stopped
		done()
	}, func() { close(stopped) }, func(data []byte) {
		icon = data
	}, func(text string) {
		tooltip = text
	}, func(title, tooltip string) (trayItem, <-chan struct{}) {
		item := &testMenuItem{title: title}
		items = append(items, item)
		registrations = append(registrations, registration{title, tooltip})
		return item, make(chan struct{})
	})
	t.Cleanup(stop)
	<-registered

	if len(icon) == 0 || !bytes.Equal(icon, trayIcon) {
		t.Error("tray did not register the embedded icon")
	}
	if tooltip != "DvorakZ" {
		t.Errorf("tooltip = %q, want DvorakZ", tooltip)
	}
	want := []registration{
		{"Paused", "Remapping state"},
		{"Pause", "Pause remapping"},
		{"Resume", "Resume remapping"},
		{"Exit", "Exit DvorakZ"},
	}
	if !slices.Equal(registrations, want) {
		t.Fatalf("registrations = %v, want %v", registrations, want)
	}
	if status := items[0]; !status.disabled || !status.checked || status.title != "Running" {
		t.Errorf("initial status = %+v, want disabled and checked Running item", status)
	}
	if !items[1].visible || items[2].visible {
		t.Error("initial menu should show Pause and hide Resume")
	}
}
