// Package simtest provides shared parity tests across simulator frontends.
package simtest

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/zakuro9715/DvorakZ/config/formats"
	"github.com/zakuro9715/DvorakZ/internal/simulator"
	"github.com/zakuro9715/DvorakZ/internal/simulator/ui"
	"github.com/zakuro9715/DvorakZ/keyboard"
)

// Config describes the initial simulator configuration for a parity test scenario.
type Config struct {
	Path       string
	Source     string
	Format     formats.Format
	LayoutName string
}

// Snapshot captures the observable frontend state compared by parity tests.
type Snapshot struct {
	State           simulator.StateSnapshot
	Text            string
	Cursor          int
	CapsLock        bool
	PhysicalPressed []string
	OutputPressed   []string
	LatchedKeys     []string
	Events          []simulator.LogEvent
	FilteredEvents  []simulator.LogEvent
}

// Driver abstracts a simulator frontend for shared parity scenarios.
type Driver interface {
	PressKey(keyName string)
	ReleaseKey(keyName string)
	PressVirtualKey(keyName string)
	ReleaseVirtualKey(keyName string)
	ToggleLatch(keyName string)
	ReleaseAll()
	Reset()
	ClearText()
	ClearLog()
	ToggleLogFilter()
	Snapshot() Snapshot
}

// SortedKeys returns the sorted list of keys present with value true in set.
func SortedKeys(set map[string]bool) []string {
	var out []string
	for k, v := range set {
		if v {
			out = append(out, k)
		}
	}
	slices.Sort(out)
	return out
}

type referenceDriver struct {
	t               *testing.T
	session         *simulator.Session
	layout          ui.KeyboardLayout
	state           simulator.StateSnapshot
	physicalPressed map[string]bool
	outputPressed   map[string]bool
	latchedKeys     map[string]bool
	mouseHeld       map[string]bool
	hardwareHeld    map[string]bool
	textBuf         ui.TextBuffer
	events          []simulator.LogEvent
	logOutputOnly   bool
}

func newReferenceDriver(t *testing.T, cfg Config) *referenceDriver {
	t.Helper()
	layout, err := ui.LookupKeyboardLayout(cfg.LayoutName)
	require.NoError(t, err)

	sess := simulator.NewSession()
	update := sess.SetPreviewKeys(ui.AllPreviewKeys())
	d := &referenceDriver{
		t:               t,
		session:         sess,
		layout:          layout,
		physicalPressed: make(map[string]bool),
		outputPressed:   make(map[string]bool),
		latchedKeys:     make(map[string]bool),
		mouseHeld:       make(map[string]bool),
		hardwareHeld:    make(map[string]bool),
	}
	d.applyUpdate(update)
	if cfg.Path != "" || cfg.Source != "" {
		res := sess.LoadConfigAs(cfg.Path, cfg.Format, cfg.Source)
		require.True(t, res.OK, res.Error)
		d.applyUpdate(*res.Update)
	}
	return d
}

func (d *referenceDriver) applyUpdate(update simulator.Update) {
	prevOutput := d.outputPressed
	justExited := update.State.Exited && !d.state.Exited
	d.state = update.State
	d.physicalPressed = sliceToSet(update.PhysicalPressed)
	d.outputPressed = sliceToSet(update.OutputPressed)
	if justExited {
		clear(d.latchedKeys)
		clear(d.mouseHeld)
	}
	d.textBuf.ApplyUpdate(prevOutput, update.Events, d.layout)
	d.events = ui.AppendLogEvents(d.events, update.Events)
}

func (d *referenceDriver) sendKey(keyName string, kind keyboard.EventKind) {
	update, err := d.session.HandleKey(keyName, kind)
	require.NoError(d.t, err)
	d.applyUpdate(update)
}

func (d *referenceDriver) PressKey(keyName string) {
	d.hardwareHeld[keyName] = true
	d.sendKey(keyName, keyboard.Press)
}

func (d *referenceDriver) ReleaseKey(keyName string) {
	delete(d.hardwareHeld, keyName)
	if !d.latchedKeys[keyName] && !d.mouseHeld[keyName] && d.physicalPressed[keyName] {
		d.sendKey(keyName, keyboard.Release)
	}
}

func (d *referenceDriver) PressVirtualKey(keyName string) {
	if d.latchedKeys[keyName] {
		d.ToggleLatch(keyName)
		return
	}
	if !d.mouseHeld[keyName] {
		d.mouseHeld[keyName] = true
		d.sendKey(keyName, keyboard.Press)
	}
}

func (d *referenceDriver) ReleaseVirtualKey(keyName string) {
	if !d.mouseHeld[keyName] {
		return
	}
	delete(d.mouseHeld, keyName)
	if !d.latchedKeys[keyName] && !d.hardwareHeld[keyName] {
		d.sendKey(keyName, keyboard.Release)
	}
}

func (d *referenceDriver) ToggleLatch(keyName string) {
	if d.latchedKeys[keyName] {
		delete(d.latchedKeys, keyName)
		if !d.hardwareHeld[keyName] && !d.mouseHeld[keyName] {
			d.sendKey(keyName, keyboard.Release)
		}
		return
	}
	d.latchedKeys[keyName] = true
	if !d.physicalPressed[keyName] {
		d.sendKey(keyName, keyboard.Press)
	}
}

func (d *referenceDriver) ReleaseAll() {
	clear(d.latchedKeys)
	clear(d.mouseHeld)
	clear(d.hardwareHeld)
	d.applyUpdate(d.session.ReleaseAll())
}

func (d *referenceDriver) Reset() {
	clear(d.latchedKeys)
	clear(d.mouseHeld)
	clear(d.hardwareHeld)
	d.applyUpdate(d.session.Reset())
}

func (d *referenceDriver) ClearText() {
	d.textBuf.Clear()
}

func (d *referenceDriver) ClearLog() {
	d.events = nil
}

func (d *referenceDriver) ToggleLogFilter() {
	d.logOutputOnly = !d.logOutputOnly
}

func (d *referenceDriver) Snapshot() Snapshot {
	return Snapshot{
		State:           d.state,
		Text:            d.textBuf.Text(),
		Cursor:          d.textBuf.Cursor(),
		CapsLock:        d.textBuf.CapsLock(),
		PhysicalPressed: SortedKeys(d.physicalPressed),
		OutputPressed:   SortedKeys(d.outputPressed),
		LatchedKeys:     SortedKeys(d.latchedKeys),
		Events:          slices.Clone(d.events),
		FilteredEvents:  slices.Clone(ui.FilterLogEvents(d.events, d.logOutputOnly)),
	}
}

func sliceToSet(items []string) map[string]bool {
	set := make(map[string]bool, len(items))
	for _, item := range items {
		set[item] = true
	}
	return set
}

// RunParitySuite runs shared simulator scenarios against newDriver and asserts
// state parity with the reference simulator implementation.
func RunParitySuite(t *testing.T, newDriver func(t *testing.T, cfg Config) Driver) {
	t.Helper()

	runScenario := func(t *testing.T, cfg Config, step func(d Driver)) {
		t.Helper()
		ref := newReferenceDriver(t, cfg)
		got := newDriver(t, cfg)
		assert.Equal(t, ref.Snapshot(), got.Snapshot())

		step(ref)
		step(got)
		assert.Equal(t, ref.Snapshot(), got.Snapshot())
	}

	tap := func(d Driver, keyName string) {
		d.PressKey(keyName)
		d.ReleaseKey(keyName)
	}

	t.Run("remap passthrough and text editing", func(t *testing.T) {
		cfg := Config{
			Path:   "remap.dvk",
			Format: formats.DVK,
			Source: `
default: base
global {
  remaps { a: b }
}
base {}
`,
			LayoutName: "us",
		}
		runScenario(t, cfg, func(d Driver) {
			tap(d, "a")
			tap(d, "c")
			d.PressKey("shift")
			tap(d, "a")
			d.ReleaseKey("shift")
			tap(d, "space")
			tap(d, "tab")
			tap(d, "enter")
			tap(d, "d")
			tap(d, "left")
			tap(d, "home")
			tap(d, "right")
			tap(d, "end")
			tap(d, "bspc")
			tap(d, "home")
			tap(d, "del")
			assert.Equal(t, "bcB   \n", d.Snapshot().Text)
		})
		runScenario(t, cfg, func(d Driver) {
			tap(d, "a")
			d.ClearText()
			assert.Empty(t, d.Snapshot().Text)
		})
	})

	t.Run("layers virtual keys and latch", func(t *testing.T) {
		cfg := Config{
			Path:   "layers.toml",
			Format: formats.TOML,
			Source: `
default = "base"
[global.remaps]
caps = { layer-toggle = "nav" }
f1 = { layer-switch = "nav" }
f2 = { layer-switch = "base" }
[base]
[nav.remaps]
j = "x"
`,
			LayoutName: "us",
		}
		runScenario(t, cfg, func(d Driver) {
			d.ToggleLatch("caps")
			d.PressVirtualKey("j")
			d.ReleaseVirtualKey("j")
			d.PressVirtualKey("caps") // clicking latched key unlatches it

			tap(d, "f1")
			tap(d, "j")
			tap(d, "f2")

			d.PressVirtualKey("shift")
			tap(d, "a")
			d.ReleaseVirtualKey("shift")
			d.ReleaseVirtualKey("shift") // stray release is a no-op
			assert.Equal(t, "xxA", d.Snapshot().Text)
		})
	})

	t.Run("caps repeat and modifier suppression", func(t *testing.T) {
		cfg := Config{LayoutName: "us"}
		runScenario(t, cfg, func(d Driver) {
			d.PressKey("caps")
			d.PressKey("caps")
			d.ReleaseKey("caps")
			tap(d, "a")
			d.PressKey("ctrl")
			tap(d, "c")
			d.ReleaseKey("ctrl")
			assert.True(t, d.Snapshot().CapsLock)
			assert.Equal(t, "A", d.Snapshot().Text)
		})
	})

	for _, layoutName := range []string{"jis", "de", "fr"} {
		t.Run("layout "+layoutName, func(t *testing.T) {
			cfg := Config{LayoutName: layoutName}
			runScenario(t, cfg, func(d Driver) {
				for _, k := range []string{"quote", "[", "]", ";", "=", "y", "z", "q", "a", "m"} {
					tap(d, k)
				}
				d.PressKey("shift")
				for _, k := range []string{"2", "6", "quote"} {
					tap(d, k)
				}
				d.ReleaseKey("shift")
			})
		})
	}

	t.Run("exit reset and release all", func(t *testing.T) {
		cfg := Config{
			Path:       "control.dvk",
			Format:     formats.DVK,
			Source:     "global { remaps { a: b, f1: exit } }\n",
			LayoutName: "us",
		}
		runScenario(t, cfg, func(d Driver) {
			d.ToggleLatch("shift")
			d.PressKey("a")
			d.PressKey("f1")
			assert.True(t, d.Snapshot().State.Exited)
			assert.Empty(t, d.Snapshot().LatchedKeys)

			d.Reset()
			tap(d, "a")

			d.ToggleLatch("shift")
			d.PressVirtualKey("a")
			d.ReleaseAll()
			assert.Empty(t, d.Snapshot().LatchedKeys)
			assert.Empty(t, d.Snapshot().PhysicalPressed)
			assert.Empty(t, d.Snapshot().OutputPressed)
		})
	})

	t.Run("log filter clear and cap", func(t *testing.T) {
		cfg := Config{
			Path:       "log.dvk",
			Format:     formats.DVK,
			Source:     "global { remaps { a: b } }\n",
			LayoutName: "us",
		}
		runScenario(t, cfg, func(d Driver) {
			tap(d, "a")
			tap(d, "c")
			d.ToggleLogFilter()
			assert.Len(t, d.Snapshot().FilteredEvents, 4)

			d.ToggleLogFilter()
			d.ClearLog()
			assert.Empty(t, d.Snapshot().Events)

			for range ui.MaxLogEntries/2 + 10 {
				tap(d, "a")
			}
			assert.Len(t, d.Snapshot().Events, ui.MaxLogEntries)
		})
	})
}
