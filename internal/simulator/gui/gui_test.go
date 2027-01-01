package gui

import (
	"context"
	"errors"
	"image"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"gioui.org/app"
	"gioui.org/f32"
	"gioui.org/io/event"
	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/io/system"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/zakuro9715/DvorakZ/config/formats"
	"github.com/zakuro9715/DvorakZ/internal/simulator"
	"github.com/zakuro9715/DvorakZ/internal/simulator/internal/simtest"
	"github.com/zakuro9715/DvorakZ/internal/simulator/ui"
	"github.com/zakuro9715/DvorakZ/keyboard"
)

type testHarness struct {
	state  *guiState
	router input.Router
	ops    op.Ops
	now    time.Time
	size   image.Point
}

func newTestHarness(t *testing.T, cfg runConfig) *testHarness {
	t.Helper()
	s, err := newState(cfg, nil)
	require.NoError(t, err)
	t.Cleanup(s.closeSession)
	return &testHarness{
		state: s,
		now:   time.Unix(100, 0),
		size:  image.Pt(1100, 760),
	}
}

func (h *testHarness) frame() {
	h.ops.Reset()
	gtx := layout.Context{
		Ops:         &h.ops,
		Now:         h.now,
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Exact(h.size),
		Source:      h.router.Source(),
	}
	h.state.layout(gtx)
	h.router.Frame(&h.ops)
}

func (h *testHarness) sendEvents(evs ...event.Event) {
	h.router.Queue(evs...)
	h.frame()
}

func TestGioKeyToName(t *testing.T) {
	us, err := ui.LookupKeyboardLayout("us")
	require.NoError(t, err)
	jis, err := ui.LookupKeyboardLayout("jis")
	require.NoError(t, err)
	fr, err := ui.LookupKeyboardLayout("fr")
	require.NoError(t, err)

	tests := []struct {
		name   string
		ev     key.Event
		layout ui.KeyboardLayout
		want   string
		ok     bool
	}{
		{name: "escape", ev: key.Event{Name: key.NameEscape}, layout: us, want: ui.KeyEsc, ok: true},
		{name: "return", ev: key.Event{Name: key.NameReturn}, layout: us, want: ui.KeyEnter, ok: true},
		{name: "tab", ev: key.Event{Name: key.NameTab}, layout: us, want: ui.KeyTab, ok: true},
		{name: "ctrl", ev: key.Event{Name: key.NameCtrl}, layout: us, want: ui.KeyCtrl, ok: true},
		{name: "f1", ev: key.Event{Name: key.NameF1}, layout: us, want: "f1", ok: true},
		{name: "letter lower without shift", ev: key.Event{Name: "A"}, layout: us, want: "a", ok: true},
		{name: "letter upper with shift", ev: key.Event{Name: "A", Modifiers: key.ModShift}, layout: us, want: "a", ok: true},
		{name: "jis colon", ev: key.Event{Name: ":"}, layout: jis, want: ui.KeyQuote, ok: true},
		{name: "fr q position", ev: key.Event{Name: "A"}, layout: fr, want: "q", ok: true},
		{name: "shifted symbol", ev: key.Event{Name: "!", Modifiers: key.ModShift}, layout: us, want: "1", ok: true},
		{name: "unknown multi-rune", ev: key.Event{Name: "UnknownKey"}, layout: us, ok: false},
		{name: "unknown non-ascii", ev: key.Event{Name: "あ"}, layout: us, ok: false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := gioKeyToName(tc.ev, tc.layout)
			assert.Equal(t, tc.ok, ok)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestMainLayoutCaptureAndVirtualKeyboard(t *testing.T) {
	cfg := runConfig{
		customPath: "remaps.toml",
		customSource: `
default = "base"
[global.remaps]
s = "o"
caps = "ctrl"
f1 = { layer-toggle = "nav" }
f2 = { send-keys = "x" }
[base]
[nav.remaps]
j = "down"
`,
	}
	h := newTestHarness(t, cfg)
	h.frame()

	// Send physical key press and release through Gio input.Router.
	h.sendEvents(key.Event{Name: "S", State: key.Press})
	assert.True(t, h.state.physicalPressed["s"])
	assert.True(t, h.state.outputPressed["o"])
	assert.Equal(t, "o", h.state.textBuf.Text())

	h.sendEvents(key.Event{Name: "S", State: key.Release})
	assert.False(t, h.state.physicalPressed["s"])
	assert.False(t, h.state.outputPressed["o"])

	// Unknown key and stray release are ignored.
	h.sendEvents(key.Event{Name: "あ", State: key.Press})
	h.sendEvents(key.Event{Name: "S", State: key.Release})

	// Toggle layer & modifier badge rendering, plus narrow layout without nav cluster.
	h.sendEvents(key.Event{Name: key.NameF1, State: key.Press})
	assert.Contains(t, h.state.state.ToggledLayers, "nav")
	h.sendEvents(key.Event{Name: key.NameShift, State: key.Press})
	assert.Contains(t, h.state.state.ActiveModifiers, "shift")
	h.size = image.Pt(600, 500)
	h.frame()
	h.size = image.Pt(1100, 760)
	h.frame()
	h.sendEvents(key.Event{Name: key.NameShift, State: key.Release}, key.Event{Name: key.NameF1, State: key.Release})

	// Flash expiry removes timed flashes cleanly.
	h.now = h.now.Add(keyFlashDuration + time.Millisecond)
	h.frame()
	assert.Empty(t, h.state.flashPhysical)
	assert.Empty(t, h.state.flashOutput)

	// Virtual keyboard pointer interactions: primary press/release, secondary latch/unlatch.
	// Render keycaps directly in isolated frames so pointer hitboxes are deterministic at (20, 20).
	var keyRouter input.Router
	var keyOps op.Ops
	renderKey := func(spec ui.KeySpec, evs ...event.Event) {
		if len(evs) > 0 {
			keyRouter.Queue(evs...)
		}
		keyOps.Reset()
		gtx := layout.Context{
			Ops:         &keyOps,
			Now:         h.now,
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(60, 48)),
			Source:      keyRouter.Source(),
		}
		h.state.layoutKeyCap(gtx, spec, image.Pt(60, 48))
		keyRouter.Frame(&keyOps)
	}
	sSpec := ui.KeySpec{KeyName: "s", Label: "S", Width: 1}
	capsSpec := ui.KeySpec{KeyName: ui.KeyCaps, Label: "Caps", Width: 1.75}
	renderKey(sSpec)
	renderKey(sSpec, pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: f32.Pt(20, 20)})
	assert.True(t, h.state.mouseHeld["s"])
	renderKey(sSpec, pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: f32.Pt(20, 20)})
	assert.False(t, h.state.mouseHeld["s"])

	renderKey(capsSpec)
	renderKey(capsSpec, pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonSecondary, Position: f32.Pt(20, 20)})
	assert.True(t, h.state.latchedKeys[ui.KeyCaps])
	assert.True(t, h.state.physicalPressed[ui.KeyCaps])
	renderKey(capsSpec, pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: f32.Pt(20, 20)})
	assert.False(t, h.state.latchedKeys[ui.KeyCaps])

	// Release held keys keeps latched keys.
	h.state.toggleLatch("b", h.now)
	h.state.pressVirtualKey("a", h.now)
	h.state.releaseHeldKeys(h.now)
	assert.True(t, h.state.latchedKeys["b"])
	assert.False(t, h.state.physicalPressed["a"])

	// Toolbar buttons: Release All, Reset, Log Filter, Clear Log, Clear Text.
	h.state.btnReleaseAll.Click()
	h.frame()
	assert.Empty(t, h.state.latchedKeys)

	h.state.btnLogFilter.Click()
	h.frame()
	assert.True(t, h.state.logOutputOnly)
	h.state.btnLogFilter.Click()
	h.frame()
	assert.False(t, h.state.logOutputOnly)

	h.state.btnClearLog.Click()
	h.frame()
	assert.Empty(t, h.state.events)

	h.state.btnClearText.Click()
	h.frame()
	assert.Empty(t, h.state.textBuf.Text())

	h.state.btnReset.Click()
	h.frame()
	assert.Empty(t, h.state.state.ToggledLayers)
}

func TestPausedExitedAndAsyncUpdate(t *testing.T) {
	source := `
[global.actions]
late = ["1ms", { send-keys = "x" }]
[global.remaps]
f1 = "@late"
f2 = "pause"
f3 = "exit"
`
	h := newTestHarness(t, runConfig{})
	now := time.Unix(0, 0)
	var fire func()
	notified := 0
	h.state.session = simulator.NewSession(
		simulator.WithClock(
			func() time.Time { return now },
			func(delay time.Duration, fn func()) func() {
				fire = func() {
					now = now.Add(delay)
					fn()
				}
				return func() {}
			},
		),
		simulator.WithOnUpdate(func() {
			h.state.asyncPending.Store(true)
			notified++
		}),
	)
	_ = h.state.session.SetPreviewKeys(ui.AllPreviewKeys())
	res := h.state.session.LoadConfigWithPath("async.toml", source)
	require.True(t, res.OK, res.Error)
	h.state.applyUpdate(*res.Update, h.now)
	h.frame()

	h.sendEvents(key.Event{Name: key.NameF1, State: key.Press})
	require.NotNil(t, fire)
	fire()
	assert.Equal(t, 1, notified)
	h.frame()
	assert.Equal(t, "x", h.state.textBuf.Text())

	// Pause and Exit badges.
	h.sendEvents(key.Event{Name: key.NameF2, State: key.Press}, key.Event{Name: key.NameF2, State: key.Release})
	assert.True(t, h.state.state.Paused)
	h.frame()

	h.state.toggleLatch("a", h.now)
	h.sendEvents(key.Event{Name: key.NameF3, State: key.Press})
	assert.True(t, h.state.state.Exited)
	assert.Empty(t, h.state.latchedKeys)
	h.frame()

	// Log capping above ui.MaxLogEntries.
	h.state.resetEngine(h.now)
	for range ui.MaxLogEntries + 10 {
		h.state.sendKey("a", 0, h.now)
		h.state.sendKey("a", 1, h.now)
	}
	assert.Len(t, h.state.events, ui.MaxLogEntries)
}

func TestConfigPickerFlow(t *testing.T) {
	dir := t.TempDir()
	subDir := filepath.Join(dir, "01-sub")
	emptyDir := filepath.Join(dir, "02-empty")
	require.NoError(t, os.MkdirAll(subDir, 0o700))
	require.NoError(t, os.MkdirAll(emptyDir, 0o700))
	badPath := filepath.Join(dir, "03-bad.toml")
	goodPath := filepath.Join(dir, "04-good.toml")
	notePath := filepath.Join(dir, "05-note.txt")
	require.NoError(t, os.WriteFile(badPath, []byte("[global]\nunknown = true\n"), 0o600))
	require.NoError(t, os.WriteFile(goodPath, []byte("[global.remaps]\na = 'z'\n"), 0o600))
	require.NoError(t, os.WriteFile(notePath, []byte("ignore"), 0o600))

	h := newTestHarness(t, runConfig{customPath: goodPath, customSource: "[global.remaps]\na = 'b'\n"})
	h.frame()

	// Open via Ctrl+O.
	h.sendEvents(key.Event{Name: "O", Modifiers: key.ModCtrl, State: key.Press})
	assert.Equal(t, dialogPicker, h.state.dialog)
	h.frame()

	// Click 01-sub directory, then '..' back.
	subIdx := indexOfEntry(h.state.picker.Entries(), "01-sub")
	require.GreaterOrEqual(t, subIdx, 0)
	h.state.pickerItems[subIdx].click.Click()
	h.frame()
	assert.Equal(t, subDir, h.state.picker.Dir())
	assert.Empty(t, h.state.picker.Entries())

	h.state.btnPickerParent.Click()
	h.frame()
	assert.Equal(t, dir, h.state.picker.Dir())

	// Click 03-bad.toml -> error displayed, picker remains open.
	badIdx := indexOfEntry(h.state.picker.Entries(), "03-bad.toml")
	require.GreaterOrEqual(t, badIdx, 0)
	h.state.pickerItems[badIdx].click.Click()
	h.frame()
	assert.Contains(t, h.state.pickerErr, "03-bad.toml")
	assert.Equal(t, dialogPicker, h.state.dialog)

	// Click 04-good.toml -> loaded and picker closed.
	goodIdx := indexOfEntry(h.state.picker.Entries(), "04-good.toml")
	require.GreaterOrEqual(t, goodIdx, 0)
	h.state.pickerItems[goodIdx].click.Click()
	h.frame()
	assert.Equal(t, dialogNone, h.state.dialog)
	assert.Equal(t, "z", h.state.bindings["a"].Label)

	// Re-open via Config button and close with Escape and button.
	h.state.btnConfig.Click()
	h.frame()
	assert.Equal(t, dialogPicker, h.state.dialog)
	h.state.btnConfig.Click()
	h.frame()
	assert.Equal(t, dialogNone, h.state.dialog)

	h.state.btnConfig.Click()
	h.frame()
	h.sendEvents(key.Event{Name: key.NameEscape, State: key.Press})
	assert.Equal(t, dialogNone, h.state.dialog)

	h.state.btnConfig.Click()
	h.frame()
	h.state.btnPickerCancel.Click()
	h.frame()
	assert.Equal(t, dialogNone, h.state.dialog)
}

func TestInlineAndExternalEditorAndSaveFlows(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.toml")
	initial := "[global.remaps]\na = 'b'\n"
	require.NoError(t, os.WriteFile(cfgPath, []byte(initial), 0o600))

	h := newTestHarness(t, runConfig{customPath: cfgPath, customSource: initial})
	h.frame()

	// Open inline editor, test invalid config, cancel, reopen, apply valid config, then Save.
	h.state.btnEdit.Click()
	h.frame()
	assert.Equal(t, dialogEditor, h.state.dialog)

	h.state.editorWidget.SetText("[global]\nunknown = true\n")
	h.state.btnEditorApply.Click()
	h.frame()
	assert.NotEmpty(t, h.state.editorErr)
	assert.Equal(t, dialogEditor, h.state.dialog)

	h.state.btnEditorCancel.Click()
	h.frame()
	assert.Equal(t, dialogNone, h.state.dialog)

	h.state.btnEdit.Click()
	h.frame()
	edited := "[global.remaps]\na = 'c'\n"
	h.state.editorWidget.SetText(edited)
	h.sendEvents(key.Event{Name: "S", Modifiers: key.ModCtrl, State: key.Press})
	assert.Equal(t, dialogNone, h.state.dialog)
	assert.True(t, h.state.draftDirty)
	assert.Equal(t, "c", h.state.bindings["a"].Label)

	// Disk change check before Save: first click warns, second click overwrites.
	require.NoError(t, os.WriteFile(cfgPath, []byte("[global.remaps]\na = 'd'\n"), 0o600))
	h.state.btnSave.Click()
	h.frame()
	assert.Contains(t, h.state.configErr, "changed on disk")
	assert.True(t, h.state.draftDirty)

	h.state.btnSave.Click()
	h.frame()
	assert.Empty(t, h.state.configErr)
	assert.False(t, h.state.draftDirty)
	assert.Contains(t, h.state.statusNotice, "Saved:")

	// Notice expires after noticeDuration.
	h.now = h.now.Add(noticeDuration + time.Millisecond)
	h.frame()
	assert.Empty(t, h.state.statusNotice)

	// External editor flow: success, invalid reopen, late edit import.
	h.state.editorCmd = successfulEditorCmd
	h.state.btnOpenEditor.Click()
	h.frame()
	assert.True(t, h.state.externalEditorRunning)
	// While external editor runs, toolbar opens show notice.
	h.state.openInlineEditor(h.now)
	assert.Equal(t, editorRunningNotice, h.state.statusNotice)
	h.state.openExternalEditor(h.now)
	h.state.requestConfigPicker(h.now)
	h.state.saveDraft(h.now)
	h.state.openSaveAs(h.now)
	h.state.saveAndContinue(h.now)

	// Wait for external editor goroutine to finish, then handle unchanged temp file.
	require.Eventually(t, func() bool {
		h.state.extMu.Lock()
		done := h.state.extResult != nil
		h.state.extMu.Unlock()
		return done
	}, 2*time.Second, 10*time.Millisecond)
	h.frame()
	assert.False(t, h.state.externalEditorRunning)
	assert.Equal(t, noEditorChangesNotice, h.state.statusNotice)

	// Simulate late edit saved to temp file and imported via Save Draft.
	require.NotEmpty(t, h.state.tempConfigPath)
	require.NoError(t, os.WriteFile(h.state.tempConfigPath, []byte("[global.remaps]\na = 'e'\n"), 0o600))
	h.state.saveDraft(h.now)
	assert.False(t, h.state.draftDirty)
	assert.Equal(t, "e", h.state.bindings["a"].Label)

	// Simulate external editor failing with edited invalid content -> reopens inline editor.
	_, err := h.state.ensureTempConfigFile()
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(h.state.tempConfigPath, []byte("[global]\nbad = 1\n"), 0o600))
	h.state.handleEditorFinished(errors.New("exit 1"), h.now)
	assert.Equal(t, dialogEditor, h.state.dialog)
	assert.Contains(t, h.state.editorErr, "Editor failed")
	h.state.cancelInlineEditor()
}

func TestSaveAsAndQuitConfirmFlows(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "main.toml")
	existing := filepath.Join(dir, "other.toml")
	require.NoError(t, os.WriteFile(cfgPath, []byte("[global.remaps]\na = 'b'\n"), 0o600))
	require.NoError(t, os.WriteFile(existing, []byte("[global.remaps]\na = 'x'\n"), 0o600))

	h := newTestHarness(t, runConfig{customPath: cfgPath, customSource: "[global.remaps]\na = 'b'\n"})
	h.frame()

	// Save As -> format mismatch, overwrite warning + overwrite, cancel.
	h.state.btnSaveAs.Click()
	h.frame()
	assert.Equal(t, dialogSaveAs, h.state.dialog)

	h.state.saveAsWidget.SetText(filepath.Join(dir, "wrong.dvk"))
	h.state.btnSaveAsOK.Click()
	h.frame()
	assert.Contains(t, h.state.saveAsErr, "cannot save TOML text as a DVK file")

	h.state.saveAsWidget.SetText(existing)
	h.state.btnSaveAsOK.Click()
	h.frame()
	assert.Contains(t, h.state.saveAsErr, "already exists")

	h.state.btnSaveAsOK.Click()
	h.frame()
	assert.Equal(t, dialogNone, h.state.dialog)
	assert.Equal(t, existing, h.state.configPath)

	// Open Save As and close with Cancel.
	h.state.btnSaveAs.Click()
	h.frame()
	h.state.btnSaveAsCancel.Click()
	h.frame()
	assert.Equal(t, dialogNone, h.state.dialog)

	// Unsaved changes quit confirmation: Cancel, Save & Quit, Discard & Open.
	ok, msg := h.state.applyEditedConfig("[global.remaps]\na = 'y'\n", h.now)
	require.True(t, ok, msg)
	h.sendEvents(key.Event{Name: "Q", Modifiers: key.ModCtrl, State: key.Press})
	assert.True(t, h.state.quitConfirmOpen)
	h.frame()

	h.state.btnQuitCancel.Click()
	h.frame()
	assert.False(t, h.state.quitConfirmOpen)

	// Confirm Open Config -> Discard -> opens picker.
	h.state.requestConfigPicker(h.now)
	assert.True(t, h.state.quitConfirmOpen)
	h.frame()
	h.state.btnQuitDiscard.Click()
	h.frame()
	assert.Equal(t, dialogPicker, h.state.dialog)
	h.state.closePicker()

	// Confirm Quit -> Save & Quit -> sets quitRequested and writes file.
	ok, msg = h.state.applyEditedConfig("[global.remaps]\na = 'w'\n", h.now)
	require.True(t, ok, msg)
	h.state.btnQuit.Click()
	h.frame()
	assert.True(t, h.state.quitConfirmOpen)
	h.state.btnQuitSave.Click()
	h.frame()
	assert.True(t, h.state.quitRequested)
	saved, err := os.ReadFile(existing)
	require.NoError(t, err)
	assert.Equal(t, "[global.remaps]\na = 'w'\n", string(saved))
}

func successfulEditorCmd(string) (*exec.Cmd, error) {
	if runtime.GOOS == "windows" {
		return exec.Command("cmd", "/c", "exit", "0"), nil
	}
	return exec.Command("true"), nil
}

// runWindowSteps runs the window loop with one event from each step, then destroys the window.
func runWindowSteps(t *testing.T, s *guiState, steps ...func() event.Event) (invalidated int, performed []system.Action) {
	t.Helper()
	drv := windowDriver{
		nextEvent: func() event.Event {
			if len(steps) == 0 {
				return app.DestroyEvent{}
			}
			step := steps[0]
			steps = steps[1:]
			return step()
		},
		invalidate: func() { invalidated++ },
		perform:    func(a system.Action) { performed = append(performed, a) },
	}
	require.NoError(t, runWindowLoop(t.Context(), drv, s))
	return invalidated, performed
}

func closingEvent() event.Event { return &app.ClosingEvent{} } //nolint:ireturn // window loop step

func frameEvent() event.Event { //nolint:ireturn // window loop step
	return app.FrameEvent{
		Now:    time.Now(),
		Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Size:   image.Pt(900, 640),
		Frame:  func(*op.Ops) {},
	}
}

func TestRunWindowLoopFocusLoss(t *testing.T) {
	s, err := newState(runConfig{}, nil)
	require.NoError(t, err)
	s.sendKey("a", keyboard.Press, time.Now())
	require.True(t, s.physicalPressed["a"])

	invalidated, _ := runWindowSteps(t, s, func() event.Event {
		return app.ConfigEvent{Config: app.Config{Focused: false}}
	})
	assert.False(t, s.physicalPressed["a"])
	assert.Equal(t, 1, invalidated)
}

func TestRunWindowLoopContextCancel(t *testing.T) {
	s, err := newState(runConfig{}, nil)
	require.NoError(t, err)
	ok, msg := s.applyEditedConfig("global { remaps { a: b } }\n", time.Now())
	require.True(t, ok, msg)
	ctx, cancel := context.WithCancel(t.Context())
	performed := make(chan system.Action, 1)
	invalidated := 0
	step := 0
	drv := windowDriver{
		nextEvent: func() event.Event {
			step++
			if step == 1 {
				cancel()
				assert.Equal(t, system.ActionClose, <-performed)
				return closingEvent()
			}
			return app.DestroyEvent{}
		},
		invalidate: func() { invalidated++ },
		perform:    func(a system.Action) { performed <- a },
	}
	require.NoError(t, runWindowLoop(ctx, drv, s))
	assert.False(t, s.quitConfirmOpen)
	assert.Zero(t, invalidated)
}

func TestRunWindowLoopClosing(t *testing.T) {
	const edited = "global { remaps { a: b } }\n"

	t.Run("no changes", func(t *testing.T) {
		s, err := newState(runConfig{}, nil)
		require.NoError(t, err)
		invalidated, _ := runWindowSteps(t, s, closingEvent)
		assert.True(t, s.quitRequested)
		assert.Zero(t, invalidated)
	})

	t.Run("discard", func(t *testing.T) {
		s, err := newState(runConfig{}, nil)
		require.NoError(t, err)
		ok, msg := s.applyEditedConfig(edited, time.Now())
		require.True(t, ok, msg)
		invalidated, performed := runWindowSteps(t, s,
			closingEvent,
			func() event.Event {
				assert.True(t, s.quitConfirmOpen)
				assert.False(t, s.quitRequested)
				s.btnQuitDiscard.Click()
				return frameEvent()
			},
			closingEvent,
		)
		assert.Equal(t, []system.Action{system.ActionClose}, performed)
		assert.Equal(t, 1, invalidated, "only the first close is aborted")
		assert.False(t, s.quitConfirmOpen)
	})

	t.Run("late external edit", func(t *testing.T) {
		s, err := newState(runConfig{}, nil)
		require.NoError(t, err)
		tempPath, err := s.ensureTempConfigFile()
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(tempPath, []byte(edited), 0o600))
		invalidated, _ := runWindowSteps(t, s, closingEvent)
		assert.Equal(t, 1, invalidated)
		assert.True(t, s.quitConfirmOpen)
		assert.Equal(t, edited, s.configSource)
	})

	t.Run("late invalid external edit", func(t *testing.T) {
		s, err := newState(runConfig{}, nil)
		require.NoError(t, err)
		tempPath, err := s.ensureTempConfigFile()
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(tempPath, []byte("[global]\nbad = 1\n"), 0o600))
		invalidated, _ := runWindowSteps(t, s, closingEvent)
		assert.Equal(t, 1, invalidated)
		assert.False(t, s.quitRequested)
		assert.Equal(t, dialogEditor, s.dialog)
	})
}

func TestGUIEditorCmd(t *testing.T) {
	t.Setenv("VISUAL", "code --wait")
	cmd, err := guiEditorCmd("config.toml")
	require.NoError(t, err)
	assert.Equal(t, []string{"code", "--wait", "config.toml"}, cmd.Args)

	t.Setenv("VISUAL", "vim")
	t.Setenv("TERMINAL", "alacritty")
	cmd, err = guiEditorCmd("config.toml")
	require.NoError(t, err)
	wantTerminalCmd := []string{"alacritty", "-e", "vim", "config.toml"}
	if runtime.GOOS == "windows" {
		wantTerminalCmd = []string{"cmd", "/c", "start", "/wait", "", "vim", "config.toml"}
	}
	assert.Equal(t, wantTerminalCmd, cmd.Args)

	noLookPath := func(string) (string, error) { return "", errors.New("not found") }

	cmd, err = wrapTerminalEditor("windows", func(string) string { return "" }, noLookPath, []string{"vim", "config.toml"})
	require.NoError(t, err)
	assert.Equal(t, []string{"cmd", "/c", "start", "/wait", "", "vim", "config.toml"}, cmd.Args)

	cmd, err = wrapTerminalEditor("linux", func(string) string { return "gnome-terminal" }, noLookPath, []string{"vim", "config.toml"})
	require.NoError(t, err)
	assert.Equal(t, []string{"gnome-terminal", "--wait", "--", "vim", "config.toml"}, cmd.Args)

	cmd, err = wrapTerminalEditor("linux", func(string) string { return "my-term" }, noLookPath, []string{"vim", "config.toml"})
	require.NoError(t, err)
	assert.Equal(t, []string{"my-term", "-e", "vim", "config.toml"}, cmd.Args)

	cmd, err = wrapTerminalEditor("linux", func(string) string { return "wezterm start --" }, noLookPath, []string{"vim", "config.toml"})
	require.NoError(t, err)
	assert.Equal(t, []string{"wezterm", "start", "--", "vim", "config.toml"}, cmd.Args)

	cmd, err = wrapTerminalEditor("linux", func(string) string { return "" }, func(name string) (string, error) {
		if name == "kitty" {
			return "/usr/bin/kitty", nil
		}
		return "", errors.New("not found")
	}, []string{"vim", "config.toml"})
	require.NoError(t, err)
	assert.Equal(t, []string{"/usr/bin/kitty", "-e", "vim", "config.toml"}, cmd.Args)

	_, err = wrapTerminalEditor("linux", func(string) string { return "" }, noLookPath, []string{"vim", "config.toml"})
	require.ErrorContains(t, err, "no terminal emulator found for vim")

	h := newTestHarness(t, runConfig{})
	h.state.editorCmd = func(string) (*exec.Cmd, error) {
		return nil, errors.New("no terminal emulator found")
	}
	h.state.openInlineEditor(h.now)
	h.state.editorWidget.SetText("# draft")
	h.state.openExternalEditor(h.now)
	assert.False(t, h.state.externalEditorRunning)
	assert.Contains(t, h.state.configErr, "no terminal emulator found")
	assert.Equal(t, dialogEditor, h.state.dialog)
	assert.Equal(t, "# draft", h.state.editorWidget.Text())
}

func TestShortcutsRequireOnlyCtrl(t *testing.T) {
	for _, extra := range []key.Modifiers{key.ModAlt, key.ModShift, key.ModSuper} {
		h := newTestHarness(t, runConfig{})
		h.frame()
		h.sendEvents(
			key.Event{Name: "Q", Modifiers: key.ModCtrl | extra, State: key.Press},
			key.Event{Name: "O", Modifiers: key.ModCtrl | extra, State: key.Press},
		)
		assert.False(t, h.state.quitRequested)
		assert.Equal(t, dialogNone, h.state.dialog)
		assert.True(t, h.state.physicalPressed["q"])
		assert.True(t, h.state.physicalPressed["o"])
	}
}

func TestKeyboardRowsAlignWhenScaled(t *testing.T) {
	h := newTestHarness(t, runConfig{})
	for _, scale := range []float32{1, 1.5, 2} {
		gtx := layout.Context{
			Ops:         &h.ops,
			Metric:      unit.Metric{PxPerDp: scale, PxPerSp: scale},
			Constraints: layout.Constraints{Max: image.Pt(4000, 4000)},
		}
		const unitPx = 60.0
		gap := gtx.Dp(2)
		for _, row := range ui.MainKeyboardRows() {
			dims := h.state.layoutKeyboardRow(gtx, row, unitPx, 50, gap)
			assert.Equal(t, int(math.Round(rowUnits(row)*unitPx))-gap, dims.Size.X)
		}
	}
}

func TestPreviewKeepsCaretVisible(t *testing.T) {
	h := newTestHarness(t, runConfig{})
	layoutPreview := func() int {
		h.ops.Reset()
		return h.state.layoutPreview(layout.Context{
			Ops:         &h.ops,
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Constraints{Max: image.Pt(400, 400)},
		}).Size.Y
	}
	tap := func(name string) {
		h.state.sendKey(name, keyboard.Press, h.now)
		h.state.sendKey(name, keyboard.Release, h.now)
	}

	heights := make([]int, 0, previewRows+2)
	heights = append(heights, layoutPreview())
	for range previewRows + 1 {
		tap(ui.KeyEnter)
		heights = append(heights, layoutPreview())
	}
	assert.Less(t, heights[0], heights[previewRows-1])
	assert.Equal(t, heights[previewRows-1], heights[previewRows])
	assert.Equal(t, heights[previewRows-1], heights[previewRows+1])

	h.ops.Reset()
	tightHeight := h.state.layoutPreview(layout.Context{
		Ops:         &h.ops,
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Constraints{Max: image.Pt(400, 30)},
	}).Size.Y
	assert.Equal(t, 30, tightHeight)
}

func TestPreviewViewport(t *testing.T) {
	for _, tc := range []struct {
		name                   string
		text, caret, limit     int
		wantHeight, wantOffset int
	}{
		{name: "fits", text: 30, caret: 20, limit: 40, wantHeight: 30},
		{name: "caret at end", text: 60, caret: 60, limit: 40, wantHeight: 40, wantOffset: 20},
		{name: "caret in the middle", text: 80, caret: 50, limit: 40, wantHeight: 40, wantOffset: 10},
		{name: "caret at start", text: 80, caret: 10, limit: 40, wantHeight: 40},
	} {
		t.Run(tc.name, func(t *testing.T) {
			height, offset := previewViewport(tc.text, tc.caret, tc.limit)
			assert.Equal(t, tc.wantHeight, height)
			assert.Equal(t, tc.wantOffset, offset)
		})
	}
}

func TestGuiRemainingBranches(t *testing.T) {
	// Default config name when customPath is empty and customSource is non-empty.
	h := newTestHarness(t, runConfig{
		customSource: "global { remaps { a: noop, b: unicode é, caps: caps } }\n",
	})
	h.frame()
	assert.Equal(t, "config.dvk", h.state.configPath)

	// Unicode, repeat, passthrough, caps lock, and latched+output keycap colors.
	h.sendEvents(
		key.Event{Name: "B", State: key.Press},
		key.Event{Name: "B", State: key.Press},
		key.Event{Name: "B", State: key.Release},
		key.Event{Name: "X", State: key.Press},
		key.Event{Name: "X", State: key.Release},
	)
	h.state.toggleLatch("z", h.now)
	h.state.textBuf.ApplyOutputKey(ui.KeyCaps, nil, h.state.keyboardLayout)
	h.frame()
	assert.Contains(t, h.state.textBuf.Text(), "é")
	assert.True(t, h.state.textBuf.CapsLock())

	// Unknown key, empty Bindings update, pointer.Cancel, and layoutModal(dialogNone).
	h.state.sendKey("no-such-key", 0, h.now)
	h.state.applyUpdate(simulator.Update{}, h.now)
	_ = h.state.layoutModal(layout.Context{})

	var keyRouter input.Router
	var keyOps op.Ops
	renderKey := func(evs ...event.Event) {
		if len(evs) > 0 {
			keyRouter.Queue(evs...)
		}
		keyOps.Reset()
		gtx := layout.Context{
			Ops:         &keyOps,
			Now:         h.now,
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(60, 48)),
			Source:      keyRouter.Source(),
		}
		h.state.layoutKeyCap(gtx, ui.KeySpec{KeyName: "x", Label: "X"}, image.Pt(60, 48))
		keyRouter.Frame(&keyOps)
	}
	renderKey()
	renderKey(pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: f32.Pt(20, 20)})
	renderKey(pointer.Event{Kind: pointer.Cancel, Source: pointer.Mouse, Position: f32.Pt(20, 20)})
	assert.False(t, h.state.mouseHeld["x"])

	// Empty configPath currentFormat, saveToPath errors, checkSaveFormat unsupported extension.
	hEmpty := newTestHarness(t, runConfig{})
	assert.Equal(t, "DVK", ui.FormatLabel(hEmpty.state.currentFormat()))
	require.Error(t, hEmpty.state.saveToPath("", h.now))
	require.Error(t, hEmpty.state.saveToPath("bad.yaml", h.now))

	// Reverting edit to savedSource calls revertToSavedConfig, and fails when include is deleted.
	dir := t.TempDir()
	incPath := filepath.Join(dir, "inc.toml")
	cfgPath := filepath.Join(dir, "main.toml")
	require.NoError(t, os.WriteFile(incPath, []byte("[global.remaps]\na = 'b'\n"), 0o600))
	origSrc := "include = ['inc.toml']\n"
	require.NoError(t, os.WriteFile(cfgPath, []byte(origSrc), 0o600))

	hInc := newTestHarness(t, runConfig{customPath: cfgPath, customSource: origSrc})
	hInc.frame()
	ok, msg := hInc.state.applyEditedConfig("[global.remaps]\na = 'c'\n", h.now)
	require.True(t, ok, msg)
	ok, msg = hInc.state.applyEditedConfig(origSrc, h.now)
	require.True(t, ok, msg)
	assert.False(t, hInc.state.draftDirty)

	require.NoError(t, os.Remove(incPath))
	ok, _ = hInc.state.revertToSavedConfig(h.now)
	assert.False(t, ok)

	// Save As with missing include fails validation before writing.
	hInc.state.saveAsWidget.SetText(filepath.Join(dir, "sub", "main.toml"))
	hInc.state.confirmSaveAs(h.now)
	assert.Contains(t, hInc.state.saveAsErr, "does not exist")

	// Temp file stale path, write error, inline editor -> openExternalEditor -> late edit errors.
	tmpPath, err := hInc.state.ensureTempConfigFile()
	require.NoError(t, err)
	tmpPath2, err := hInc.state.ensureTempConfigFile()
	require.NoError(t, err)
	assert.Equal(t, tmpPath, tmpPath2)
	require.NoError(t, os.Remove(tmpPath))
	tmpPath3, err := hInc.state.ensureTempConfigFile()
	require.NoError(t, err)
	assert.FileExists(t, tmpPath3)

	// Opening inline editor reads newer temp file text; openExternalEditor writes inline editor text.
	require.NoError(t, os.WriteFile(tmpPath3, []byte("[global.remaps]\na = 'z'\n"), 0o600))
	hInc.state.openInlineEditor(h.now)
	assert.Contains(t, hInc.state.editorWidget.Text(), "a = 'z'")
	hInc.state.editorCmd = successfulEditorCmd
	hInc.state.openExternalEditor(h.now)
	require.Eventually(t, func() bool {
		hInc.state.extMu.Lock()
		done := hInc.state.extResult != nil
		hInc.state.extMu.Unlock()
		return done
	}, 2*time.Second, 10*time.Millisecond)
	hInc.frame()

	// handleEditorFinished error paths: missing tempPath, unreadable temp file, invalid config with nil err, err with unchanged file.
	hInc.state.handleEditorFinished(errors.New("boom"), h.now)
	assert.Contains(t, hInc.state.configErr, "boom")

	hInc.state.tempConfigPath = filepath.Join(dir, "missing.toml")
	hInc.state.handleEditorFinished(nil, h.now)
	assert.Contains(t, hInc.state.configErr, "Read temp config")

	badTmp, err := hInc.state.ensureTempConfigFile()
	require.NoError(t, err)
	hInc.state.handleEditorFinished(errors.New("exit 2"), h.now)
	assert.Contains(t, hInc.state.configErr, "exit 2")

	require.NoError(t, os.WriteFile(badTmp, []byte("[global]\nbad = 1\n"), 0o600))
	hInc.state.handleEditorFinished(nil, h.now)
	assert.Equal(t, dialogEditor, hInc.state.dialog)
	hInc.state.cancelInlineEditor()

	// Late invalid temp edit blocks saveDraft, openSaveAs, confirmUnsaved, saveAndContinue.
	badTmp, err = hInc.state.ensureTempConfigFile()
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(badTmp, []byte("[global]\nbad = 1\n"), 0o600))
	hInc.state.saveDraft(h.now)
	assert.Equal(t, dialogEditor, hInc.state.dialog)
	hInc.state.cancelInlineEditor()

	badTmp, err = hInc.state.ensureTempConfigFile()
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(badTmp, []byte("[global]\nbad = 1\n"), 0o600))
	hInc.state.openSaveAs(h.now)
	assert.Equal(t, dialogEditor, hInc.state.dialog)
	hInc.state.cancelInlineEditor()

	badTmp, err = hInc.state.ensureTempConfigFile()
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(badTmp, []byte("[global]\nbad = 1\n"), 0o600))
	hInc.state.requestQuit(h.now)
	assert.Equal(t, dialogEditor, hInc.state.dialog)
	hInc.state.cancelInlineEditor()

	// Save Draft & Open Save As with invalid inline editor text stay in inline editor.
	hInc.state.openInlineEditor(h.now)
	hInc.state.editorWidget.SetText("[global]\nbad = 1\n")
	hInc.state.saveDraft(h.now)
	assert.Equal(t, dialogEditor, hInc.state.dialog)
	hInc.state.openSaveAs(h.now)
	assert.Equal(t, dialogEditor, hInc.state.dialog)
	hInc.state.saveAndContinue(h.now)
	assert.Equal(t, dialogEditor, hInc.state.dialog)
	hInc.state.cancelInlineEditor()

	// Inline editor keyboard Escape & Ctrl+Q, Save As toggle & key Escape & Ctrl+Q, quit confirm Ctrl+Q & externalEditorRunning text.
	hInc.state.openInlineEditor(h.now)
	hInc.frame()
	hInc.sendEvents(key.Event{Name: key.NameEscape, State: key.Press})
	assert.Equal(t, dialogNone, hInc.state.dialog)

	hInc.state.openInlineEditor(h.now)
	hInc.state.editorWidget.SetText("[global.remaps]\na = 'd'\n")
	hInc.frame()
	hInc.sendEvents(key.Event{Name: "Q", Modifiers: key.ModCtrl, State: key.Press})
	assert.True(t, hInc.state.quitConfirmOpen)
	hInc.frame()
	hInc.sendEvents(key.Event{Name: key.NameEscape, State: key.Press})
	assert.False(t, hInc.state.quitConfirmOpen)
	hInc.state.cancelInlineEditor()

	// saveAndContinue while inline editor is open with unchanged text finishes without dirtying.
	cleanCfg := filepath.Join(dir, "clean.toml")
	cleanSrc := "[global.remaps]\na = 'b'\n"
	require.NoError(t, os.WriteFile(cleanCfg, []byte(cleanSrc), 0o600))
	hClean := newTestHarness(t, runConfig{customPath: cleanCfg, customSource: cleanSrc})
	hClean.state.openInlineEditor(h.now)
	hClean.state.confirmAction = confirmOpenConfig
	hClean.state.saveAndContinue(h.now)
	assert.Equal(t, dialogPicker, hClean.state.dialog)
	hClean.state.closePicker()

	// saveAndContinue when canSaveOnQuit is false returns early; saveDraft to a directory fails.
	hNoPath := newTestHarness(t, runConfig{})
	hNoPath.state.saveAndContinue(h.now)
	hNoPath.state.saveDraft(h.now)

	dirCfg := filepath.Join(dir, "isdir.toml")
	require.NoError(t, os.MkdirAll(dirCfg, 0o700))
	hDir := newTestHarness(t, runConfig{customPath: dirCfg, customSource: ""})
	ok, _ = hDir.state.applyEditedConfig("[global.remaps]\na = 'b'\n", h.now)
	require.True(t, ok)
	hDir.state.saveDraft(h.now)
	assert.Contains(t, hDir.state.configErr, "Save config:")
	hDir.state.saveAndContinue(h.now)
	assert.False(t, hDir.state.quitConfirmOpen)

	// Toggle Save As closed via toolbar button, and Save As Submit/Change/Ctrl+Q.
	hInc.state.btnSaveAs.Click()
	hInc.frame()
	assert.Equal(t, dialogSaveAs, hInc.state.dialog)
	hInc.state.btnSaveAs.Click()
	hInc.frame()
	assert.Equal(t, dialogNone, hInc.state.dialog)

	hInc.state.openSaveAs(h.now)
	hInc.frame()
	hInc.sendEvents(key.Event{Name: "Q", Modifiers: key.ModCtrl, State: key.Press})
	assert.True(t, hInc.state.quitConfirmOpen || !hInc.state.hasUnsavedChanges())
	hInc.state.quitConfirmOpen = false
	hInc.state.closeSaveAs()

	// Save As editor focus + typing + Enter triggers ChangeEvent and SubmitEvent.
	hInc.state.openSaveAs(h.now)
	hInc.state.saveAsWidget.SetText(filepath.Join(dir, "sub", "bad.yaml"))
	hInc.ops.Reset()
	focusGtx := layout.Context{
		Ops:         &hInc.ops,
		Now:         hInc.now,
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Exact(hInc.size),
		Source:      hInc.router.Source(),
	}
	hInc.state.layout(focusGtx)
	focusGtx.Execute(key.FocusCmd{Tag: &hInc.state.saveAsWidget})
	hInc.router.Frame(&hInc.ops)
	hInc.sendEvents(
		key.EditEvent{Text: "x"},
		key.Event{Name: key.NameReturn, State: key.Press},
	)
	hInc.state.closeSaveAs()

	// Quit confirm dialog displays externalEditorRunning message.
	hInc.state.externalEditorRunning = true
	hInc.state.quitConfirmOpen = true
	hInc.frame()
	hInc.state.externalEditorRunning = false
	hInc.state.quitConfirmOpen = false

	// Empty picker directory renders "No files found." and ignores clicking non-config file.
	emptyDir := filepath.Join(dir, "empty")
	require.NoError(t, os.MkdirAll(emptyDir, 0o700))
	hClean.state.openConfigPicker(h.now)
	emptyIdx := indexOfEntry(hClean.state.picker.Entries(), "empty")
	require.GreaterOrEqual(t, emptyIdx, 0)
	hClean.state.pickerSelect(emptyIdx, h.now)
	hClean.frame()

	// ExpandHome failure and saveToPath write error.
	homeEnv := "HOME"
	if runtime.GOOS == "windows" {
		homeEnv = "USERPROFILE"
	}
	t.Setenv(homeEnv, "")
	hInc.state.openSaveAs(h.now)
	hInc.state.saveAsWidget.SetText("~/x.toml")
	hInc.state.confirmSaveAs(h.now)
	assert.Contains(t, hInc.state.saveAsErr, "Save config:")
	hInc.state.closeSaveAs()

	// Picker errors on Unix permissions.
	if runtime.GOOS != "windows" && os.Getuid() != 0 {
		lockedParent := filepath.Join(dir, "locked-parent")
		child := filepath.Join(lockedParent, "child")
		require.NoError(t, os.MkdirAll(child, 0o700))
		require.NoError(t, os.WriteFile(filepath.Join(child, "a.toml"), []byte(""), 0o600))
		hLock := newTestHarness(t, runConfig{customPath: filepath.Join(child, "a.toml"), customSource: ""})
		hLock.state.openConfigPicker(h.now)
		require.NoError(t, os.Chmod(lockedParent, 0o000))
		t.Cleanup(func() { _ = os.Chmod(lockedParent, 0o700) })
		hLock.state.pickerGoBack()
		assert.NotEmpty(t, hLock.state.pickerErr)
		require.NoError(t, os.Chmod(lockedParent, 0o700))

		// Unreadable config file and unreadable directory in picker.
		unreadable := filepath.Join(child, "unreadable.toml")
		require.NoError(t, os.WriteFile(unreadable, []byte(""), 0o000))
		lockedSub := filepath.Join(child, "locked-sub")
		require.NoError(t, os.MkdirAll(lockedSub, 0o700))
		hLock.state.openConfigPicker(h.now)
		idx := indexOfEntry(hLock.state.picker.Entries(), "unreadable.toml")
		require.GreaterOrEqual(t, idx, 0)
		hLock.state.pickerSelect(idx, h.now)
		assert.Contains(t, hLock.state.pickerErr, "read config")

		require.NoError(t, os.Chmod(lockedSub, 0o000))
		t.Cleanup(func() { _ = os.Chmod(lockedSub, 0o700) })
		subIdx := indexOfEntry(hLock.state.picker.Entries(), "locked-sub")
		require.GreaterOrEqual(t, subIdx, 0)
		hLock.state.pickerSelect(subIdx, h.now)
		assert.NotEmpty(t, hLock.state.pickerErr)

		hLockedInit := newTestHarness(t, runConfig{customPath: filepath.Join(lockedSub, "x.toml"), customSource: ""})
		hLockedInit.state.openConfigPicker(h.now)
		assert.NotEmpty(t, hLockedInit.state.pickerErr)

		// Missing TMPDIR fails ensureTempConfigFile and openExternalEditor.
		t.Setenv("TMPDIR", filepath.Join(dir, "no-such-tmp"))
		hLock.state.tempConfigPath = ""
		hLock.state.openExternalEditor(h.now)
		assert.NotEmpty(t, hLock.state.configErr)
	}
}

func indexOfEntry(entries []ui.PickerEntry, name string) int {
	for i, e := range entries {
		if e.Name == name {
			return i
		}
	}
	return -1
}

func TestKeyCapPointerRoutingDistinctTags(t *testing.T) {
	h := newTestHarness(t, runConfig{})
	assert.NotSame(t, h.state.keyTags["a"], h.state.keyTags["s"])

	var router input.Router
	var ops op.Ops
	aSpec := ui.KeySpec{KeyName: "a", Label: "A", Width: 1}
	sSpec := ui.KeySpec{KeyName: "s", Label: "S", Width: 1}

	renderBoth := func(evs ...event.Event) {
		if len(evs) > 0 {
			router.Queue(evs...)
		}
		ops.Reset()
		gtx := layout.Context{
			Ops:         &ops,
			Now:         h.now,
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(120, 48)),
			Source:      router.Source(),
		}
		h.state.layoutKeyCap(gtx, aSpec, image.Pt(60, 48))
		stack := op.Offset(image.Pt(60, 0)).Push(&ops)
		h.state.layoutKeyCap(gtx, sSpec, image.Pt(60, 48))
		stack.Pop()
		router.Frame(&ops)
	}

	renderBoth()
	renderBoth(pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: f32.Pt(80, 20)})
	assert.False(t, h.state.mouseHeld["a"])
	assert.True(t, h.state.mouseHeld["s"])

	renderBoth(pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: f32.Pt(80, 20)})
	assert.False(t, h.state.mouseHeld["s"])
}

func TestImportTempEditReadError(t *testing.T) {
	h := newTestHarness(t, runConfig{})
	missing := filepath.Join(t.TempDir(), "missing.toml")
	h.state.tempConfigPath = missing
	assert.True(t, h.state.importTempEdit(h.now))
	assert.Empty(t, h.state.configErr)

	unreadable := t.TempDir()
	h.state.tempConfigPath = unreadable
	assert.False(t, h.state.importTempEdit(h.now))
	assert.Contains(t, h.state.configErr, "Read temp config:")
	assert.Equal(t, unreadable, h.state.tempConfigPath)
}

func TestFlashTimerScheduledAfterSameFrameRelease(t *testing.T) {
	h := newTestHarness(t, runConfig{})
	h.frame()
	_, ok := h.router.WakeupTime()
	assert.False(t, ok)

	h.sendEvents(
		key.Event{Name: "A", State: key.Press},
		key.Event{Name: "A", State: key.Release},
	)
	wakeup, ok := h.router.WakeupTime()
	assert.True(t, ok)
	assert.False(t, wakeup.IsZero())
}

func TestInlineEditorSameFrameEditAndSave(t *testing.T) {
	const initial = "global { remaps { a: b } }\n"
	h := newTestHarness(t, runConfig{customSource: initial})
	h.state.openInlineEditor(h.now)
	h.ops.Reset()
	focusGtx := layout.Context{
		Ops:         &h.ops,
		Now:         h.now,
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Exact(h.size),
		Source:      h.router.Source(),
	}
	h.state.layout(focusGtx)
	focusGtx.Execute(key.FocusCmd{Tag: &h.state.editorWidget})
	h.router.Frame(&h.ops)

	pos := len("global { remaps { a: ")
	h.sendEvents(
		key.EditEvent{Range: key.Range{Start: pos, End: pos + 1}, Text: "c"},
		key.Event{Name: "S", Modifiers: key.ModCtrl, State: key.Press},
	)
	assert.Equal(t, dialogNone, h.state.dialog)
	assert.Equal(t, "global { remaps { a: c } }\n", h.state.configSource)
	assert.Equal(t, "c", h.state.bindings["a"].Label)
}

func TestPollCaptureKeysStopsWhenModalOpens(t *testing.T) {
	h := newTestHarness(t, runConfig{})
	h.frame()
	h.sendEvents(
		key.Event{Name: "O", Modifiers: key.ModCtrl, State: key.Press},
		key.Event{Name: "A", State: key.Press},
	)
	assert.Equal(t, dialogPicker, h.state.dialog)
	assert.False(t, h.state.physicalPressed["a"])
}

func TestHardwareAndMouseKeyHoldOwnership(t *testing.T) {
	h := newTestHarness(t, runConfig{})
	h.frame()

	// Physical press, then mouse press/release keeps the physical hold active.
	h.sendEvents(key.Event{Name: "A", State: key.Press})
	h.state.pressVirtualKey("a", h.now)
	h.state.releaseMouseKey("a", h.now)
	assert.True(t, h.state.physicalPressed["a"])
	assert.True(t, h.state.hardwareHeld["a"])
	assert.False(t, h.state.mouseHeld["a"])

	h.sendEvents(key.Event{Name: "A", State: key.Release})
	assert.False(t, h.state.physicalPressed["a"])
	assert.False(t, h.state.hardwareHeld["a"])

	// Mouse press, then physical press/release keeps the mouse hold active.
	h.state.pressVirtualKey("a", h.now)
	h.sendEvents(key.Event{Name: "A", State: key.Press})
	h.sendEvents(key.Event{Name: "A", State: key.Release})
	assert.True(t, h.state.physicalPressed["a"])
	assert.True(t, h.state.mouseHeld["a"])
	assert.False(t, h.state.hardwareHeld["a"])

	h.state.releaseMouseKey("a", h.now)
	assert.False(t, h.state.physicalPressed["a"])

	// Unlatch while hardware key is held keeps the key pressed until physical release.
	h.sendEvents(key.Event{Name: "A", State: key.Press})
	h.state.toggleLatch("a", h.now)
	h.state.toggleLatch("a", h.now)
	assert.True(t, h.state.physicalPressed["a"])
	h.sendEvents(key.Event{Name: "A", State: key.Release})
	assert.False(t, h.state.physicalPressed["a"])

	// releaseHeldKeys clears hardwareHeld.
	h.sendEvents(key.Event{Name: "A", State: key.Press})
	h.state.releaseHeldKeys(h.now)
	assert.Empty(t, h.state.hardwareHeld)
	assert.False(t, h.state.physicalPressed["a"])
}

func TestRunConnectsWindowInvalidation(t *testing.T) {
	prev := runWindowFunc
	t.Cleanup(func() { runWindowFunc = prev })
	invalidated := 0
	runWindowFunc = func(_ context.Context, state *guiState, invalidateRef *func()) error {
		defer state.closeSession()
		state.invalidate()
		*invalidateRef = func() { invalidated++ }
		state.invalidate()
		return nil
	}
	require.NoError(t, run(t.Context()))
	assert.Equal(t, 1, invalidated, "updates before the window exists are ignored")
}

func TestDelayedActionInvalidatesWindow(t *testing.T) {
	invalidated := make(chan struct{}, 1)
	s, err := newState(runConfig{
		customPath:   "delay.toml",
		customSource: "[global.remaps]\na = ['1ms', { send-keys = 'x' }]\n",
	}, func() {
		select {
		case invalidated <- struct{}{}:
		default:
		}
	})
	require.NoError(t, err)
	t.Cleanup(s.closeSession)

	s.sendKey("a", keyboard.Press, time.Now())
	select {
	case <-invalidated:
	case <-time.After(5 * time.Second):
		t.Fatal("the delayed action did not invalidate the window")
	}
	assert.True(t, s.asyncPending.Load())
}

func TestModalShortcutsIgnoreKeyRelease(t *testing.T) {
	for _, dialog := range []dialogKind{dialogEditor, dialogSaveAs} {
		h := newTestHarness(t, runConfig{})
		h.state.dialog = dialog
		h.frame()
		h.sendEvents(key.Event{Name: key.NameEscape, State: key.Release})
		assert.Equal(t, dialog, h.state.dialog)
		h.sendEvents(key.Event{Name: key.NameEscape, State: key.Press})
		assert.Equal(t, dialogNone, h.state.dialog)
	}
}

func TestEditorEscapeStopsSameFrameSave(t *testing.T) {
	const initial = "global { remaps { a: b } }\n"
	h := newTestHarness(t, runConfig{customSource: initial})
	h.state.openInlineEditor(h.now)
	h.state.editorWidget.SetText("global { remaps { a: c } }\n")
	h.frame()

	h.sendEvents(
		key.Event{Name: key.NameEscape, State: key.Press},
		key.Event{Name: "S", Modifiers: key.ModCtrl, State: key.Press},
	)
	assert.Equal(t, dialogNone, h.state.dialog)
	assert.False(t, h.state.draftDirty)
	assert.Equal(t, initial, h.state.configSource)
	assert.Equal(t, "b", h.state.bindings["a"].Label)
}

func TestLateInvalidEditReturnsToEditor(t *testing.T) {
	const invalid = "[global]\nbad = 1\n"
	writeLateEdit := func(t *testing.T, s *guiState) {
		t.Helper()
		tempPath, err := s.ensureTempConfigFile()
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(tempPath, []byte(invalid), 0o600))
	}

	t.Run("save as", func(t *testing.T) {
		h := newTestHarness(t, runConfig{})
		target := filepath.Join(t.TempDir(), "new.toml")
		h.state.openSaveAs(h.now)
		h.state.saveAsWidget.SetText(target)
		writeLateEdit(t, h.state)
		h.state.confirmSaveAs(h.now)
		assert.NoFileExists(t, target)
		assert.Equal(t, dialogEditor, h.state.dialog)
		assert.Equal(t, invalid, h.state.editorWidget.Text())
	})

	t.Run("save and quit", func(t *testing.T) {
		h := newTestHarness(t, runConfig{})
		h.state.quitConfirmOpen = true
		writeLateEdit(t, h.state)
		h.state.saveAndContinue(h.now)
		assert.False(t, h.state.quitConfirmOpen)
		assert.False(t, h.state.quitRequested)
		assert.Equal(t, dialogEditor, h.state.dialog)
	})
}

func TestUnchangedOrMissingTempConfig(t *testing.T) {
	h := newTestHarness(t, runConfig{})
	h.state.handleEditorFinished(errors.New("boom"), h.now)
	assert.Equal(t, "Editor failed: boom", h.state.configErr)

	tempPath, err := h.state.ensureTempConfigFile()
	require.NoError(t, err)
	assert.True(t, h.state.importTempEdit(h.now), "unchanged")
	require.NoError(t, os.Remove(tempPath))
	assert.True(t, h.state.importTempEdit(h.now), "missing")
	assert.False(t, h.state.draftDirty)
}

func TestOpenExternalEditorKeepsDraftWhenTempIsReadOnly(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root can write read-only files")
	}
	h := newTestHarness(t, runConfig{})
	h.state.editorCmd = successfulEditorCmd
	h.state.openInlineEditor(h.now)
	h.state.editorWidget.SetText("# draft")
	tempPath, err := h.state.ensureTempConfigFile()
	require.NoError(t, err)
	require.NoError(t, os.Chmod(tempPath, 0o400))
	t.Cleanup(func() { _ = os.Chmod(tempPath, 0o600) })

	h.state.openExternalEditor(h.now)
	assert.NotEmpty(t, h.state.configErr)
	assert.False(t, h.state.externalEditorRunning)
	assert.Equal(t, dialogEditor, h.state.dialog)
	assert.Equal(t, "# draft", h.state.editorWidget.Text())
}

func TestControlAndUnknownLogEvents(t *testing.T) {
	h := newTestHarness(t, runConfig{})
	control := simulator.LogEvent{Source: simulator.SourceControl, Kind: kindPress, Key: "a", Message: "paused"}
	h.state.recordPressFlash(control, h.now.Add(time.Second))
	assert.Empty(t, h.state.flashPhysical)
	assert.Empty(t, h.state.flashOutput)

	h.state.events = []simulator.LogEvent{control}
	h.frame()

	badge, _ := logBadgeStyle("unknown")
	assert.Equal(t, "[CTRL]", badge)
}

func TestToolbarActionsRemainClickableWithLongConfigPath(t *testing.T) {
	short := newTestHarness(t, runConfig{customPath: "config.toml"})
	shortDims := short.state.layoutStatusBar(layout.Context{
		Ops:         &short.ops,
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Constraints{Max: image.Pt(900, 400)},
	})

	longPath := "/" + strings.Repeat("segment/", 25) + "config.toml"
	h := newTestHarness(t, runConfig{customPath: longPath})
	var router input.Router
	var ops op.Ops
	renderStatus := func(evs ...event.Event) (layout.Dimensions, bool) {
		if len(evs) > 0 {
			router.Queue(evs...)
		}
		ops.Reset()
		gtx := layout.Context{
			Ops:         &ops,
			Now:         h.now,
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Constraints{Max: image.Pt(900, 400)},
			Source:      router.Source(),
		}
		clicked := h.state.btnSaveAs.Clicked(gtx)
		dims := h.state.layoutStatusBar(gtx)
		router.Frame(&ops)
		return dims, clicked
	}

	dims, _ := renderStatus()
	assert.Equal(t, shortDims.Size.Y, dims.Size.Y)
	assert.Equal(t, 900, dims.Size.X)

	renderStatus(pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: f32.Pt(float32(dims.Size.X-10), 12)})
	_, clicked := renderStatus(pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: f32.Pt(float32(dims.Size.X-10), 12)})
	assert.True(t, clicked)
}

func TestGuiToggleFormat(t *testing.T) {
	// Empty config defaults to DVK and toggles to TOML and back via btnFormat.
	h := newTestHarness(t, runConfig{})
	h.frame()
	assert.Equal(t, formats.DVK, h.state.currentFormat())

	h.state.btnFormat.Click()
	h.frame()
	assert.Equal(t, formats.TOML, h.state.currentFormat())
	h.state.openSaveAs(h.now)
	assert.Equal(t, "config.toml", h.state.saveAsWidget.Text())
	h.state.closeSaveAs()

	tempPath, err := h.state.ensureTempConfigFile()
	require.NoError(t, err)
	assert.Equal(t, ".toml", filepath.Ext(tempPath))

	h.state.btnFormat.Click()
	h.frame()
	assert.Equal(t, formats.DVK, h.state.currentFormat())
	assert.NoFileExists(t, tempPath)

	// Invalid under new format sets configErr while preserving engine bindings; toggling back succeeds.
	hSrc := newTestHarness(t, runConfig{
		customSource: "global { remaps { a: b } }\n",
	})
	hSrc.frame()
	hSrc.state.btnFormat.Click()
	hSrc.frame()
	assert.Equal(t, formats.TOML, hSrc.state.currentFormat())
	assert.NotEmpty(t, hSrc.state.configErr)
	assert.Equal(t, "b", hSrc.state.bindings["a"].Label)

	hSrc.state.btnFormat.Click()
	hSrc.frame()
	assert.Equal(t, formats.DVK, hSrc.state.currentFormat())
	assert.Empty(t, hSrc.state.configErr)
	assert.Equal(t, "b", hSrc.state.bindings["a"].Label)

	// Toggling inside the inline editor updates its format without closing it.
	hSrc.state.openInlineEditor(hSrc.now)
	hSrc.state.editorErr = "previous error"
	hSrc.state.btnFormat.Click()
	hSrc.frame()
	assert.Equal(t, dialogEditor, hSrc.state.dialog)
	assert.Empty(t, hSrc.state.editorErr)
	assert.Equal(t, formats.TOML, hSrc.state.currentFormat())
	hSrc.state.editorWidget.SetText("[global.remaps]\na = 'c'\n")
	require.True(t, hSrc.state.applyInlineEditor(hSrc.now))
	assert.Equal(t, "c", hSrc.state.bindings["a"].Label)

	// External editor running blocks format toggle with notice.
	hSrc.state.externalEditorRunning = true
	hSrc.state.toggleFormat(hSrc.now)
	assert.Equal(t, editorRunningNotice, hSrc.state.statusNotice)
	assert.Equal(t, formats.TOML, hSrc.state.currentFormat())
	hSrc.state.externalEditorRunning = false

	// Invalid temp edit blocks format toggle and opens editor.
	badTmp, err := hSrc.state.ensureTempConfigFile()
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(badTmp, []byte("broken = ["), 0o600))
	hSrc.state.toggleFormat(hSrc.now)
	assert.Equal(t, dialogEditor, hSrc.state.dialog)
	assert.NotEmpty(t, hSrc.state.editorErr)
	assert.Equal(t, formats.TOML, hSrc.state.currentFormat())
	hSrc.state.cancelInlineEditor()
}

type guiParityDriver struct {
	state *guiState
	now   time.Time
}

func (d *guiParityDriver) PressKey(keyName string) {
	d.state.hardwareHeld[keyName] = true
	d.state.sendKey(keyName, keyboard.Press, d.now)
}

func (d *guiParityDriver) ReleaseKey(keyName string) {
	delete(d.state.hardwareHeld, keyName)
	if !d.state.latchedKeys[keyName] && !d.state.mouseHeld[keyName] && d.state.physicalPressed[keyName] {
		d.state.sendKey(keyName, keyboard.Release, d.now)
	}
}

func (d *guiParityDriver) PressVirtualKey(keyName string) {
	d.state.pressVirtualKey(keyName, d.now)
}

func (d *guiParityDriver) ReleaseVirtualKey(keyName string) {
	d.state.releaseMouseKey(keyName, d.now)
}

func (d *guiParityDriver) ToggleLatch(keyName string) {
	d.state.toggleLatch(keyName, d.now)
}

func (d *guiParityDriver) ReleaseAll()      { d.state.releaseAllKeys(d.now) }
func (d *guiParityDriver) Reset()           { d.state.resetEngine(d.now) }
func (d *guiParityDriver) ClearText()       { d.state.textBuf.Clear() }
func (d *guiParityDriver) ClearLog()        { d.state.clearLog() }
func (d *guiParityDriver) ToggleLogFilter() { d.state.toggleLogFilter() }

func (d *guiParityDriver) Snapshot() simtest.Snapshot {
	return simtest.Snapshot{
		State:           d.state.state,
		Text:            d.state.textBuf.Text(),
		Cursor:          d.state.textBuf.Cursor(),
		CapsLock:        d.state.textBuf.CapsLock(),
		PhysicalPressed: simtest.SortedKeys(d.state.physicalPressed),
		OutputPressed:   simtest.SortedKeys(d.state.outputPressed),
		LatchedKeys:     simtest.SortedKeys(d.state.latchedKeys),
		Events:          slices.Clone(d.state.events),
		FilteredEvents:  slices.Clone(ui.FilterLogEvents(d.state.events, d.state.logOutputOnly)),
	}
}

func TestParityWithReference(t *testing.T) {
	simtest.RunParitySuite(t, func(t *testing.T, cfg simtest.Config) simtest.Driver {
		t.Helper()
		layout, err := ui.LookupKeyboardLayout(cfg.LayoutName)
		require.NoError(t, err)
		s, err := newState(runConfig{
			customPath:     cfg.Path,
			customSource:   cfg.Source,
			configFormat:   cfg.Format,
			keyboardLayout: layout,
		}, nil)
		require.NoError(t, err)
		t.Cleanup(s.closeSession)
		return &guiParityDriver{state: s, now: time.Unix(100, 0)}
	})
}
