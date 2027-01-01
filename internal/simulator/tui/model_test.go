package tui

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/zakuro9715/DvorakZ/config/formats"
	"github.com/zakuro9715/DvorakZ/internal/simulator"
	"github.com/zakuro9715/DvorakZ/internal/simulator/internal/simtest"
	"github.com/zakuro9715/DvorakZ/internal/simulator/ui"
	"github.com/zakuro9715/DvorakZ/keyboard"
)

func updateModel(m model, msg tea.Msg) (model, tea.Cmd) {
	next, cmd := m.Update(msg)
	return next.(model), cmd
}

func mustNewModel(t *testing.T, customPath, customSource string) model {
	t.Helper()
	m, err := newModel(customPath, customSource, formats.Auto)
	require.NoError(t, err)
	return m
}

func keyPress(code rune, mods ...tea.KeyMod) tea.KeyPressMsg {
	var mod tea.KeyMod
	for _, item := range mods {
		mod |= item
	}
	return tea.KeyPressMsg{Code: code, Mod: mod}
}

func keyRelease(code rune) tea.KeyReleaseMsg {
	return tea.KeyReleaseMsg{Code: code}
}

func TestKeymapConversions(t *testing.T) {
	tests := []struct {
		name      string
		key       tea.Key
		wantName  string
		wantShift bool
		wantOK    bool
	}{
		{name: "base code", key: tea.Key{Code: 'x', BaseCode: 'q'}, wantName: "q", wantOK: true},
		{name: "special escape", key: tea.Key{Code: tea.KeyEscape}, wantName: "esc", wantOK: true},
		{name: "uppercase", key: tea.Key{Code: 'A'}, wantName: "a", wantShift: true, wantOK: true},
		{name: "digit", key: tea.Key{Code: '5'}, wantName: "5", wantOK: true},
		{name: "quote", key: tea.Key{Code: '\''}, wantName: "quote", wantOK: true},
		{name: "grave", key: tea.Key{Code: '`'}, wantName: "grv", wantOK: true},
		{name: "space rune", key: tea.Key{Code: ' '}, wantName: "space", wantOK: true},
		{name: "punctuation", key: tea.Key{Code: '/'}, wantName: "/", wantOK: true},
		{name: "shifted symbol", key: tea.Key{Code: '!'}, wantName: "1", wantShift: true, wantOK: true},
		{name: "unknown rune", key: tea.Key{Code: 'あ'}, wantOK: false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			name, shift, ok := teaKeyToName(tc.key, ui.KeyboardLayout{})
			assert.Equal(t, tc.wantOK, ok)
			assert.Equal(t, tc.wantName, name)
			assert.Equal(t, tc.wantShift, shift)
		})
	}

	steps := teaKeyToTapSteps(tea.Key{
		Code: 'a',
		Mod:  tea.ModCtrl | tea.ModAlt | tea.ModShift | tea.ModSuper,
	}, ui.KeyboardLayout{})
	assert.Equal(t, []keyStep{
		{keyName: "ctrl", kind: keyboard.Press},
		{keyName: "alt", kind: keyboard.Press},
		{keyName: "shift", kind: keyboard.Press},
		{keyName: "lmet", kind: keyboard.Press},
		{keyName: "a", kind: keyboard.Press},
		{keyName: "a", kind: keyboard.Release},
		{keyName: "lmet", kind: keyboard.Release},
		{keyName: "shift", kind: keyboard.Release},
		{keyName: "alt", kind: keyboard.Release},
		{keyName: "ctrl", kind: keyboard.Release},
	}, steps)

	modSteps := teaKeyToTapSteps(tea.Key{Code: tea.KeyLeftCtrl, Mod: tea.ModCtrl}, ui.KeyboardLayout{})
	assert.Equal(t, []keyStep{
		{keyName: "ctrl", kind: keyboard.Press},
		{keyName: "ctrl", kind: keyboard.Release},
	}, modSteps)

	assert.Nil(t, teaKeyToTapSteps(tea.Key{Code: 'あ'}, ui.KeyboardLayout{}))
}

func TestTextBuffer(t *testing.T) {
	var buf ui.TextBuffer
	layout, err := ui.LookupKeyboardLayout("us")
	require.NoError(t, err)
	out := map[string]bool{}

	buf.ApplyOutputKey("a", out, layout)
	buf.ApplyOutputKey("caps", out, layout)
	buf.ApplyOutputKey("b", out, layout)
	assert.Equal(t, "aB", buf.Text())

	out["shift"] = true
	buf.ApplyOutputKey("c", out, layout)
	buf.ApplyOutputKey("1", out, layout)
	buf.ApplyOutputKey("quote", out, layout)
	assert.Equal(t, "aBc!\"", buf.Text())
	delete(out, "shift")

	buf.ApplyOutputKey("caps", out, layout)
	buf.ApplyOutputKey("kp7", out, layout)
	buf.ApplyOutputKey("kp-", out, layout)
	buf.ApplyOutputKey("space", out, layout)
	buf.ApplyOutputKey("tab", out, layout)
	buf.ApplyOutputKey("enter", out, layout)
	buf.ApplyOutputKey("d", out, layout)
	assert.Equal(t, "aBc!\"7-   \nd", buf.Text())

	buf.ApplyOutputKey("left", out, layout)
	buf.ApplyOutputKey("home", out, layout)
	buf.ApplyOutputKey("right", out, layout)
	buf.ApplyOutputKey("end", out, layout)
	buf.ApplyOutputKey("bspc", out, layout)
	buf.ApplyOutputKey("home", out, layout)
	buf.ApplyOutputKey("del", out, layout)
	assert.Equal(t, "aBc!\"7-   \n", buf.Text())

	// Non-text modifier suppresses character insertion.
	out["ctrl"] = true
	buf.ApplyOutputKey("z", out, layout)
	delete(out, "ctrl")
	assert.Equal(t, "aBc!\"7-   \n", buf.Text())

	// Unknown key name is ignored.
	buf.ApplyOutputKey("f1", out, layout)
	assert.Equal(t, "aBc!\"7-   \n", buf.Text())

	// Boundary checks for cursor at 0 and end.
	buf.Clear()
	buf.ApplyOutputKey("left", out, layout)
	buf.ApplyOutputKey("bspc", out, layout)
	buf.ApplyOutputKey("right", out, layout)
	buf.ApplyOutputKey("del", out, layout)
	assert.Empty(t, buf.Text())
}

func TestModelNormalAndCaptureModes(t *testing.T) {
	emptyModel := mustNewModel(t, "", "")
	assert.Empty(t, emptyModel.state.Layers)
	assert.Contains(t, emptyModel.View().Content, "Config: (none)")

	m := mustNewModel(t, "test.toml", "[global.remaps]\ns = 'o'\nd = 'e'\ncaps = 'ctrl'\n")
	assert.Nil(t, m.Init())
	m, _ = updateModel(m, tea.WindowSizeMsg{Width: 120, Height: 48})

	view := m.View()
	assert.True(t, view.AltScreen)
	assert.Contains(t, view.Content, "DvorakZ Simulator")
	assert.Contains(t, view.Content, "Config: test.toml")
	assert.Equal(t, 48, lipgloss.Height(view.Content))

	// Keyboard is rendered above Event Log, and Capture input box is pinned below Event Log.
	kbIdx := strings.Index(view.Content, "Click: press/release")
	logIdx := strings.Index(view.Content, "Event Log")
	capIdx := strings.Index(view.Content, "Output Text Preview & Keyboard Capture")
	require.Positive(t, kbIdx)
	require.Greater(t, logIdx, kbIdx)
	require.Greater(t, capIdx, logIdx)

	// Narrow width and compact height also render cleanly.
	m, _ = updateModel(m, tea.WindowSizeMsg{Width: 58, Height: 28})
	assert.NotEmpty(t, m.View().Content)
	m, _ = updateModel(m, tea.WindowSizeMsg{Width: 84, Height: 40})
	assert.NotEmpty(t, m.View().Content)
	m, _ = updateModel(m, tea.WindowSizeMsg{Width: 120, Height: 48})

	// Key input works immediately without selecting any box (fallback mode tap sequence).
	// Physical 's' maps to 'o' in test config and schedules a flash highlight.
	var flashCmd tea.Cmd
	m, flashCmd = updateModel(m, keyPress('s'))
	assert.Equal(t, "o", m.textBuf.Text())
	require.NotNil(t, flashCmd)
	assert.Positive(t, m.flashPhysical["s"])
	assert.Positive(t, m.flashOutput["o"])
	assert.NotEmpty(t, m.View().Content)

	// Older flash expiration keeps newer flashes; matching expiration clears them.
	m, _ = updateModel(m, keyFlashExpireMsg{seq: m.flashSeq - 1})
	assert.Positive(t, m.flashOutput["o"])
	m, _ = updateModel(m, keyFlashExpireMsg{seq: m.flashSeq})
	assert.Empty(t, m.flashPhysical)
	assert.Empty(t, m.flashOutput)

	// Helper handles nil held map cleanly.
	assert.Equal(t, map[string]bool{"a": true}, mergePressed(nil, map[string]uint64{"a": 1}))

	// Release outside enhanced mode is ignored.
	m, _ = updateModel(m, keyRelease('s'))

	// Enable enhanced keyboard mode.
	m, _ = updateModel(m, tea.KeyboardEnhancementsMsg{Flags: ansi.KittyReportEventTypes | ansi.KittyReportAllKeysAsEscapeCodes})
	assert.True(t, m.reportsAllKeys)

	m, _ = updateModel(m, keyPress('d'))
	assert.True(t, m.physicalPressed["d"])
	assert.Equal(t, "oe", m.textBuf.Text())

	// Enhanced release works when not latched, ignored when latched.
	m.latchedKeys["f"] = true
	m, _ = updateModel(m, keyRelease('f'))
	delete(m.latchedKeys, "f")
	m, _ = updateModel(m, keyPress('f'))
	m, _ = updateModel(m, keyRelease('f'))
	assert.False(t, m.physicalPressed["f"])

	// Ctrl+Q and Ctrl+C quit the simulator.
	_, quitCmd := updateModel(m, keyPress('q', tea.ModCtrl))
	require.NotNil(t, quitCmd)
	assert.IsType(t, tea.QuitMsg{}, quitCmd())

	_, quitCmd = updateModel(m, keyPress('c', tea.ModCtrl))
	require.NotNil(t, quitCmd)
	assert.IsType(t, tea.QuitMsg{}, quitCmd())
}

func TestModelInvalidInitialConfig(t *testing.T) {
	_, err := newModel("bad.toml", "[global]\nunknown = true\n", formats.Auto)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "bad.toml")
}

func TestModelConfigFileSwitcher(t *testing.T) {
	dir := t.TempDir()
	badPath := filepath.Join(dir, "01-bad.toml")
	goodPath := filepath.Join(dir, "02-good.toml")
	initPath := filepath.Join(dir, "03-init.toml")
	require.NoError(t, os.WriteFile(badPath, []byte("[global]\nunknown = true\n"), 0o600))
	require.NoError(t, os.WriteFile(goodPath, []byte("[global.remaps]\na = 'z'\n"), 0o600))
	require.NoError(t, os.WriteFile(initPath, []byte("[global.remaps]\n"), 0o600))

	m := mustNewModel(t, initPath, "[global.remaps]\n")
	m, _ = updateModel(m, tea.WindowSizeMsg{Width: 120, Height: 48})

	// Open picker via Ctrl+O.
	m, _ = updateModel(m, keyPress('o', tea.ModCtrl))
	assert.Equal(t, dialogPicker, m.dialog)
	assert.Contains(t, m.View().Content, "Select Configuration (.toml, .dvk, .dvorakz)")

	// Selecting 01-bad.toml (first alphabetically) displays error and keeps picker open.
	m, _ = updateModel(m, keyPress(tea.KeyEnter))
	assert.Equal(t, dialogPicker, m.dialog)
	assert.Contains(t, m.pickerErr, "01-bad.toml")
	assert.Contains(t, m.View().Content, "01-bad.toml")

	// Move down to 02-good.toml and select it.
	m, _ = updateModel(m, keyPress(tea.KeyDown))
	m, _ = updateModel(m, keyPress(tea.KeyEnter))
	assert.NotEqual(t, dialogPicker, m.dialog)
	assert.Equal(t, goodPath, m.configPath)
	assert.Equal(t, "z", m.bindings["a"].Label)

	// Open and close via Config button click, Esc, and Ctrl+O.
	_, regions := m.renderLayout()
	m, _ = updateModel(m, tea.MouseClickMsg{X: regions.buttons[btnConfig].x1 + 1, Y: regions.buttons[btnConfig].y1, Button: tea.MouseLeft})
	assert.Equal(t, dialogPicker, m.dialog)
	_, regions = m.renderLayout()
	m, _ = updateModel(m, tea.MouseClickMsg{X: regions.buttons[btnConfig].x1 + 1, Y: regions.buttons[btnConfig].y1, Button: tea.MouseLeft})
	assert.NotEqual(t, dialogPicker, m.dialog)

	m, _ = updateModel(m, keyPress('o', tea.ModCtrl))
	assert.Equal(t, dialogPicker, m.dialog)
	m, _ = updateModel(m, keyPress(tea.KeyEscape))
	assert.NotEqual(t, dialogPicker, m.dialog)

	// Other picker events: WindowSizeMsg, MouseMotionMsg, flash msgs, missing file error, Ctrl+C quit.
	m, _ = updateModel(m, keyPress('o', tea.ModCtrl))
	m, _ = updateModel(m, tea.WindowSizeMsg{Width: 100, Height: 40})
	m, _ = updateModel(m, tea.KeyboardEnhancementsMsg{})
	m, _ = updateModel(m, asyncUpdateMsg{})
	m, _ = updateModel(m, keyFlashExpireMsg{})
	m, _ = updateModel(m, buttonFlashExpireMsg{})
	m, _ = updateModel(m, tea.MouseMotionMsg{X: 1, Y: 1})
	_, err := m.loadConfigFile(filepath.Join(dir, "missing.toml"))
	require.Error(t, err)

	_, quitCmd := updateModel(m, keyPress('c', tea.ModCtrl))
	require.NotNil(t, quitCmd)
	assert.IsType(t, tea.QuitMsg{}, quitCmd())
}

func TestModelMouseAndVirtualKeyboard(t *testing.T) {
	m := mustNewModel(t, "test.toml", "[global.remaps]\ncaps = 'ctrl'\n")
	m, _ = updateModel(m, tea.WindowSizeMsg{Width: 120, Height: 48})
	// Click outside interactive targets is a safe no-op.
	m, _ = updateModel(m, tea.MouseClickMsg{X: 0, Y: 0, Button: tea.MouseLeft})

	// Click virtual keyboard key 'a' (left press & release) and 'caps' (right latch & unlatch).
	_, regions := m.renderLayout()
	var aBox, capsBox keyHitbox
	for _, hb := range regions.keyHitboxes {
		if hb.keyName == "a" {
			aBox = hb
		}
		if hb.keyName == "caps" {
			capsBox = hb
		}
	}
	require.NotEmpty(t, aBox.keyName)
	require.NotEmpty(t, capsBox.keyName)

	m, _ = updateModel(m, tea.MouseClickMsg{
		X:      regions.keyboardX + aBox.x1 + 1,
		Y:      regions.keyboardY + aBox.y1 + 1,
		Button: tea.MouseLeft,
	})
	assert.True(t, m.physicalPressed["a"])
	m, _ = updateModel(m, tea.MouseReleaseMsg{Button: tea.MouseLeft})
	assert.False(t, m.physicalPressed["a"])
	assert.Equal(t, "a", m.textBuf.Text())

	// Releasing when nothing held is a no-op.
	m, _ = updateModel(m, tea.MouseReleaseMsg{Button: tea.MouseLeft})

	// Right-click latches caps; left-click unlatches it.
	m, _ = updateModel(m, tea.MouseClickMsg{
		X:      regions.keyboardX + capsBox.x1 + 1,
		Y:      regions.keyboardY + capsBox.y1 + 1,
		Button: tea.MouseRight,
	})
	assert.True(t, m.latchedKeys["caps"])
	assert.True(t, m.physicalPressed["caps"])

	m, _ = updateModel(m, tea.MouseClickMsg{
		X:      regions.keyboardX + capsBox.x1 + 1,
		Y:      regions.keyboardY + capsBox.y1 + 1,
		Button: tea.MouseLeft,
	})
	assert.False(t, m.latchedKeys["caps"])
	assert.False(t, m.physicalPressed["caps"])

	// Clear text, filter log, clear log, release all, reset, hover/flash, mouse wheel, quit button.
	clickAt := func(r rectRegion, btn tea.MouseButton) tea.Cmd {
		var cmd tea.Cmd
		m, cmd = updateModel(m, tea.MouseClickMsg{X: r.x1 + 1, Y: r.y1, Button: btn})
		return cmd
	}
	_, regions = m.renderLayout()
	assert.NotNil(t, clickAt(regions.buttons[btnClearText], tea.MouseLeft))
	assert.Empty(t, m.textBuf.Text())

	assert.NotNil(t, clickAt(regions.buttons[btnLogFilter], tea.MouseLeft))
	assert.Equal(t, logFilterOutput, m.logFilter)
	_, regions = m.renderLayout()
	assert.NotNil(t, clickAt(regions.buttons[btnClearLog], tea.MouseLeft))
	assert.Empty(t, m.events)

	m, _ = updateModel(m, tea.MouseWheelMsg{X: regions.logPanel.x1 + 1, Y: regions.logPanel.y1 + 1, Button: tea.MouseWheelUp})

	_, regions = m.renderLayout()
	// Hover over Reset button and verify hover state clears when moving outside.
	m, _ = updateModel(m, tea.MouseMotionMsg{X: regions.buttons[btnReset].x1 + 1, Y: regions.buttons[btnReset].y1})
	assert.Equal(t, btnReset, m.hoveredBtn)
	assert.NotEmpty(t, m.View().Content)
	m, _ = updateModel(m, tea.MouseMotionMsg{X: 0, Y: 0})
	assert.Equal(t, btnNone, m.hoveredBtn)

	assert.NotNil(t, clickAt(regions.buttons[btnReleaseAll], tea.MouseLeft))
	assert.Equal(t, btnReleaseAll, m.activeBtn)

	resetCmd := clickAt(regions.buttons[btnReset], tea.MouseLeft)
	require.NotNil(t, resetCmd)
	assert.Equal(t, btnReset, m.activeBtn)
	assert.NotEmpty(t, m.View().Content)

	// Stale button flash expiration keeps activeBtn; matching expiration clears it.
	m, _ = updateModel(m, buttonFlashExpireMsg{seq: m.btnFlashSeq - 1})
	assert.Equal(t, btnReset, m.activeBtn)
	m, _ = updateModel(m, buttonFlashExpireMsg{seq: m.btnFlashSeq})
	assert.Equal(t, btnNone, m.activeBtn)

	_, quitCmd := updateModel(m, tea.MouseClickMsg{X: regions.buttons[btnQuit].x1 + 1, Y: regions.buttons[btnQuit].y1, Button: tea.MouseLeft})
	require.NotNil(t, quitCmd)
	assert.IsType(t, tea.QuitMsg{}, quitCmd())
}

func TestModelLogCapAndExitedState(t *testing.T) {
	m := mustNewModel(t, "", "")
	m.latchedKeys["caps"] = true

	// Build > 300 events to verify trimming.
	events := make([]simulator.LogEvent, ui.MaxLogEntries+6)
	for i := range ui.MaxLogEntries + 5 {
		events[i] = simulator.LogEvent{
			Seq:    uint64(i + 1),
			Source: simulator.SourceSynthetic,
			Key:    "a",
			Kind:   "press",
		}
	}
	events[ui.MaxLogEntries+5] = simulator.LogEvent{
		Seq:     999,
		Source:  simulator.SourceControl,
		Kind:    "error",
		Message: "boom",
		Repeat:  true,
	}

	_ = m.applyUpdate(simulator.Update{
		State: simulator.StateSnapshot{
			DefaultLayer:    "base",
			BaseLayer:       "base",
			ActiveLayer:     "nav",
			ToggledLayers:   []string{"nav"},
			ActiveModifiers: []string{"ctrl"},
			Paused:          true,
			Exited:          true,
		},
		Events: events,
	})

	assert.Len(t, m.events, ui.MaxLogEntries)
	assert.Empty(t, m.latchedKeys)
	rendered := m.View().Content
	assert.Contains(t, rendered, "PAUSED")
	assert.Contains(t, rendered, "EXITED")
	assert.Contains(t, rendered, "Toggled: nav")
	assert.Contains(t, rendered, "Mods: ctrl")

	// Unknown sendKey is ignored safely.
	m.sendKey("nonexistent-key", keyboard.Press)

	// Truncate helper edge cases.
	assert.Empty(t, truncateCell("abc", 0))
	assert.Equal(t, "a", truncateCell("abc", 1))
	assert.Equal(t, "a…", truncateCell("abc", 2))

	// Cover keyCapStyle variants (both physical+output, layer, action) and capsLock badge.
	m.physicalPressed["a"] = true
	m.outputPressed["a"] = true
	m.bindings["b"] = simulator.BindingInfo{Kind: "layer-toggle", Label: "nav"}
	m.bindings["c"] = simulator.BindingInfo{Kind: "action", Label: "act"}
	m.textBuf.ApplyOutputKey(ui.KeyCaps, nil, m.keyboardLayout)
	assert.NotEmpty(t, m.View().Content)

	// Mouse wheel outside log panel is a no-op.
	m, _ = updateModel(m, tea.MouseWheelMsg{X: 0, Y: 0, Button: tea.MouseWheelDown})

	// Extra keymap branches: rune digit, kp0, shifted non-mapped symbol.
	assert.Equal(t, "0", func() string {
		s, ok := ui.ResolvePrintableChar("kp0", false, false)
		assert.True(t, ok)
		return s
	}())
	_, ok := ui.ResolvePrintableChar("quote", true, false)
	assert.True(t, ok)
}

func TestResolveEditorCommand(t *testing.T) {
	noEnv := func(string) string { return "" }
	noBin := func(string) (string, error) { return "", errors.New("not found") }

	name, args := ui.ResolveEditorCommand(func(k string) string {
		if k == "VISUAL" {
			return "code --wait"
		}
		return "vim"
	}, noBin)
	assert.Equal(t, "code", name)
	assert.Equal(t, []string{"--wait"}, args)

	name, args = ui.ResolveEditorCommand(func(k string) string {
		if k == "EDITOR" {
			return "nvim -u NONE"
		}
		return ""
	}, noBin)
	assert.Equal(t, "nvim", name)
	assert.Equal(t, []string{"-u", "NONE"}, args)

	if runtime.GOOS != "windows" {
		name, args = ui.ResolveEditorCommand(noEnv, func(candidate string) (string, error) {
			if candidate == "nano" {
				return "/usr/bin/nano", nil
			}
			return "", errors.New("not found")
		})
		assert.Equal(t, "nano", name)
		assert.Nil(t, args)

		name, args = ui.ResolveEditorCommand(noEnv, noBin)
		assert.Equal(t, "vi", name)
		assert.Nil(t, args)
	}

	t.Setenv("VISUAL", "custom-ed --flag")
	cmd := ui.DefaultEditorCmd("/tmp/sample.toml")
	assert.Equal(t, []string{"custom-ed", "--flag", "/tmp/sample.toml"}, cmd.Args)
}

func TestModelEditAndSaveConfig(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "test.toml")
	initialSrc := "[global.remaps]\ns = 'o'\n"
	require.NoError(t, os.WriteFile(cfgPath, []byte(initialSrc), 0o600))

	m := mustNewModel(t, cfgPath, initialSrc)
	defer m.cleanupTempFile()
	m, _ = updateModel(m, tea.WindowSizeMsg{Width: 120, Height: 48})

	var editedPath string
	m.editorCmd = func(path string) *exec.Cmd {
		editedPath = path
		return exec.Command("true")
	}

	// Open picker briefly to verify clicking Open Editor closes picker and creates temp file.
	m, _ = updateModel(m, keyPress('o', tea.ModCtrl))
	assert.Equal(t, dialogPicker, m.dialog)
	_, regions := m.renderLayout()
	var editCmd tea.Cmd
	m, editCmd = updateModel(m, tea.MouseClickMsg{
		X:      regions.buttons[btnExtEditConfig].x1 + 1,
		Y:      regions.buttons[btnExtEditConfig].y1,
		Button: tea.MouseLeft,
	})
	assert.NotEqual(t, dialogPicker, m.dialog)
	require.NotNil(t, editCmd)
	require.NotEmpty(t, editedPath)
	assert.NotEqual(t, cfgPath, editedPath)

	tempBytes, err := os.ReadFile(editedPath)
	require.NoError(t, err)
	assert.Equal(t, initialSrc, string(tempBytes))

	// Invalid TOML from the external editor reopens in the TUI editor with the error.
	invalidSrc := "[global]\nunknown = true\n"
	require.NoError(t, os.WriteFile(editedPath, []byte(invalidSrc), 0o600))
	m, _ = updateModel(m, editorFinishedMsg{})
	assert.Equal(t, dialogEditor, m.dialog)
	assert.Equal(t, invalidSrc, m.editorArea.Value())
	assert.Contains(t, m.editorErr, "unknown")
	assert.False(t, m.canSaveDraft())
	assert.Equal(t, "o", m.bindings["s"].Label)
	assert.Contains(t, m.View().Content, "unknown")

	// Quitting with rejected edits asks for confirmation.
	quitModel, quitCmd := updateModel(m, keyPress('q', tea.ModCtrl))
	assert.Nil(t, quitCmd)
	assert.True(t, quitModel.quitConfirmOpen)

	// Re-opening Open Editor reuses the existing temp file and writes valid remaps.
	m, editCmd = updateModel(m, tea.MouseClickMsg{
		X:      regions.buttons[btnExtEditConfig].x1 + 1,
		Y:      regions.buttons[btnExtEditConfig].y1,
		Button: tea.MouseLeft,
	})
	require.NotNil(t, editCmd)
	assert.Equal(t, editedPath, m.tempConfigPath)

	updatedSrc := "[global.remaps]\ns = 'u'\n"
	require.NoError(t, os.WriteFile(editedPath, []byte(updatedSrc), 0o600))
	m, _ = updateModel(m, editorFinishedMsg{})
	assert.Empty(t, m.configErr)
	assert.True(t, m.draftDirty)
	assert.True(t, m.canSaveDraft())
	assert.Equal(t, "u", m.bindings["s"].Label)

	// Original file on disk is still unchanged before Save.
	diskBefore, err := os.ReadFile(cfgPath)
	require.NoError(t, err)
	assert.Equal(t, initialSrc, string(diskBefore))

	// View shows dirty marker and Save button; click Save to overwrite original file.
	rendered := m.View().Content
	assert.Contains(t, rendered, cfgPath+" *")
	assert.Contains(t, rendered, "Save")

	_, regions = m.renderLayout()
	var saveCmd tea.Cmd
	m, saveCmd = updateModel(m, tea.MouseClickMsg{
		X:      regions.buttons[btnSaveConfig].x1 + 1,
		Y:      regions.buttons[btnSaveConfig].y1,
		Button: tea.MouseLeft,
	})
	require.NotNil(t, saveCmd)
	assert.False(t, m.draftDirty)
	assert.Empty(t, m.tempConfigPath)
	assert.Contains(t, m.statusNotice, "Saved: "+cfgPath)
	assert.Contains(t, m.View().Content, "Saved: "+cfgPath)

	_, err = os.Stat(editedPath)
	require.ErrorIs(t, err, os.ErrNotExist)

	diskAfter, err := os.ReadFile(cfgPath)
	require.NoError(t, err)
	assert.Equal(t, updatedSrc, string(diskAfter))

	// Notice expiration hides notice unless seq is stale.
	m, _ = updateModel(m, noticeExpireMsg{seq: m.noticeSeq - 1})
	assert.NotEmpty(t, m.statusNotice)
	m, _ = updateModel(m, noticeExpireMsg{seq: m.noticeSeq})
	assert.Empty(t, m.statusNotice)
}

func TestModelEditEdgeCases(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "cfg.toml")
	otherPath := filepath.Join(dir, "other.toml")
	initialSrc := "[global.remaps]\na = 'b'\n"
	require.NoError(t, os.WriteFile(cfgPath, []byte(initialSrc), 0o600))
	require.NoError(t, os.WriteFile(otherPath, []byte("[global.remaps]\na = 'c'\n"), 0o600))

	m := mustNewModel(t, cfgPath, initialSrc)
	defer m.cleanupTempFile()
	m.editorCmd = func(string) *exec.Cmd { return exec.Command("true") }

	// Editor failure records error cleanly.
	m, _ = updateModel(m, editorFinishedMsg{err: errors.New("exit 1")})
	assert.Contains(t, m.configErr, "Editor failed")

	// Missing temp file while finishing is a no-op; unreadable temp path surfaces error.
	m.handleEditorFinished(editorFinishedMsg{})
	m.tempConfigPath = filepath.Join(dir, "missing-temp.toml")
	m.handleEditorFinished(editorFinishedMsg{})
	assert.Contains(t, m.configErr, "Read temp config")
	m.tempConfigPath = ""

	// Edit -> dirty draft -> revert back to savedSource cleans up temp file and restores remapping.
	require.NotNil(t, m.openConfigEditor())
	require.NoError(t, os.WriteFile(m.tempConfigPath, []byte("[global.remaps]\na = 'x'\n"), 0o600))
	m.handleEditorFinished(editorFinishedMsg{})
	assert.True(t, m.draftDirty)
	assert.Equal(t, "x", m.bindings["a"].Label)

	require.NoError(t, os.WriteFile(m.tempConfigPath, []byte(initialSrc), 0o600))
	m.handleEditorFinished(editorFinishedMsg{})
	assert.False(t, m.draftDirty)
	assert.Empty(t, m.tempConfigPath)
	assert.Equal(t, "b", m.bindings["a"].Label)

	// Recreate temp file if removed externally, and clean it up on loadConfigFile.
	require.NotNil(t, m.openConfigEditor())
	m.handleEditorFinished(editorFinishedMsg{})
	firstTemp := m.tempConfigPath
	require.NoError(t, os.Remove(firstTemp))
	require.NotNil(t, m.openConfigEditor())
	assert.NotEqual(t, firstTemp, m.tempConfigPath)
	recreatedTemp := m.tempConfigPath
	m.handleEditorFinished(editorFinishedMsg{})
	_, err := m.loadConfigFile(otherPath)
	require.NoError(t, err)
	assert.Empty(t, m.tempConfigPath)
	_, err = os.Stat(recreatedTemp)
	require.ErrorIs(t, err, os.ErrNotExist)

	// Save failure (target is a directory) surfaces write error.
	m.configPath = dir
	m.draftDirty = true
	m.configErr = ""
	assert.Nil(t, m.saveDraft())
	assert.Contains(t, m.configErr, "Save config")

	// Empty configPath cannot save draft directly even when dirty.
	noPath := mustNewModel(t, "", "")
	defer noPath.cleanupTempFile()
	noPath.editorCmd = func(string) *exec.Cmd { return exec.Command("true") }
	require.NotNil(t, noPath.openConfigEditor())
	require.NoError(t, os.WriteFile(noPath.tempConfigPath, []byte("global { remaps { a: q } }\n"), 0o600))
	noPath.handleEditorFinished(editorFinishedMsg{})
	assert.True(t, noPath.draftDirty)
	assert.False(t, noPath.canSaveDraft())
	assert.Nil(t, noPath.saveDraft())

	// Notice duration sanity check.
	assert.Positive(t, noticeDuration)
	assert.NotNil(t, m.showNotice("ok"))
	assert.Equal(t, "ok", m.statusNotice)
}

func TestModelTUIEditor(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "tui.toml")
	initialSrc := "[global.remaps]\na = 'b'\n"
	require.NoError(t, os.WriteFile(cfgPath, []byte(initialSrc), 0o600))

	m := mustNewModel(t, cfgPath, initialSrc)
	defer m.cleanupTempFile()
	m, _ = updateModel(m, tea.WindowSizeMsg{Width: 120, Height: 48})

	var extEditedPath string
	m.editorCmd = func(path string) *exec.Cmd {
		extEditedPath = path
		return exec.Command("true")
	}

	// Click Edit button to open in-TUI editor with current config text.
	_, regions := m.renderLayout()
	m, _ = updateModel(m, tea.MouseClickMsg{
		X:      regions.buttons[btnEditConfig].x1 + 1,
		Y:      regions.buttons[btnEditConfig].y1,
		Button: tea.MouseLeft,
	})
	assert.Equal(t, dialogEditor, m.dialog)
	assert.Equal(t, initialSrc, m.editorArea.Value())
	assert.Contains(t, m.View().Content, "Edit Configuration (TOML)")

	// Clicking Edit again keeps the TUI editor open; Esc closes it.
	_, regions = m.renderLayout()
	m, _ = updateModel(m, tea.MouseClickMsg{
		X:      regions.buttons[btnEditConfig].x1 + 1,
		Y:      regions.buttons[btnEditConfig].y1,
		Button: tea.MouseLeft,
	})
	assert.Equal(t, dialogEditor, m.dialog)
	m, _ = updateModel(m, keyPress(tea.KeyEscape))
	assert.NotEqual(t, dialogEditor, m.dialog)

	// Open TUI editor, type text into textarea, resize window, and Cancel discards edits.
	m, _ = updateModel(m, tea.MouseClickMsg{
		X:      regions.buttons[btnEditConfig].x1 + 1,
		Y:      regions.buttons[btnEditConfig].y1,
		Button: tea.MouseLeft,
	})
	m, _ = updateModel(m, tea.WindowSizeMsg{Width: 110, Height: 44})
	m, _ = updateModel(m, tea.KeyPressMsg{Code: 'x', Text: "x"})
	assert.NotEqual(t, initialSrc, m.editorArea.Value())
	// Non-key messages inside editor mode pass through updateEditor.
	m, _ = updateModel(m, tea.MouseReleaseMsg{Button: tea.MouseLeft})

	_, regions = m.renderLayout()
	m, _ = updateModel(m, tea.MouseClickMsg{
		X:      regions.buttons[btnEditorCancel].x1 + 1,
		Y:      regions.buttons[btnEditorCancel].y1,
		Button: tea.MouseLeft,
	})
	assert.NotEqual(t, dialogEditor, m.dialog)
	assert.Equal(t, "b", m.bindings["a"].Label)

	// Invalid TOML via Ctrl+S shows editorErr, keeps editor open, preserves active remapping.
	_, regions = m.renderLayout()
	m, _ = updateModel(m, tea.MouseClickMsg{
		X:      regions.buttons[btnEditConfig].x1 + 1,
		Y:      regions.buttons[btnEditConfig].y1,
		Button: tea.MouseLeft,
	})
	m.editorArea.SetValue("[global]\nunknown = true\n")
	m, _ = updateModel(m, keyPress('s', tea.ModCtrl))
	assert.Equal(t, dialogEditor, m.dialog)
	assert.Contains(t, m.editorErr, "unknown")
	assert.Contains(t, m.View().Content, "unknown")
	assert.Equal(t, "b", m.bindings["a"].Label)

	// Valid TOML via Apply button closes editor, reloads remapping, marks draftDirty, keeps disk untouched.
	updatedSrc := "[global.remaps]\na = 'y'\n"
	m.editorArea.SetValue(updatedSrc)
	_, regions = m.renderLayout()
	m, _ = updateModel(m, tea.MouseClickMsg{
		X:      regions.buttons[btnEditorApply].x1 + 1,
		Y:      regions.buttons[btnEditorApply].y1,
		Button: tea.MouseLeft,
	})
	assert.NotEqual(t, dialogEditor, m.dialog)
	assert.Empty(t, m.editorErr)
	assert.True(t, m.draftDirty)
	assert.Equal(t, "y", m.bindings["a"].Label)

	diskBefore, err := os.ReadFile(cfgPath)
	require.NoError(t, err)
	assert.Equal(t, initialSrc, string(diskBefore))

	// Clicking Open Editor while TUI editor is open closes TUI editor and syncs textarea value to temp file.
	_, regions = m.renderLayout()
	m, _ = updateModel(m, tea.MouseClickMsg{
		X:      regions.buttons[btnEditConfig].x1 + 1,
		Y:      regions.buttons[btnEditConfig].y1,
		Button: tea.MouseLeft,
	})
	tuiDraft := "[global.remaps]\na = 'z'\n"
	m.editorArea.SetValue(tuiDraft)
	_, regions = m.renderLayout()
	var extCmd tea.Cmd
	m, extCmd = updateModel(m, tea.MouseClickMsg{
		X:      regions.buttons[btnExtEditConfig].x1 + 1,
		Y:      regions.buttons[btnExtEditConfig].y1,
		Button: tea.MouseLeft,
	})
	assert.NotEqual(t, dialogEditor, m.dialog)
	require.NotNil(t, extCmd)
	tempBytes, err := os.ReadFile(extEditedPath)
	require.NoError(t, err)
	assert.Equal(t, tuiDraft, string(tempBytes))

	// Apply external edit and save to overwrite original file.
	m, _ = updateModel(m, editorFinishedMsg{})
	assert.Equal(t, "z", m.bindings["a"].Label)
	_, regions = m.renderLayout()
	m, _ = updateModel(m, tea.MouseClickMsg{
		X:      regions.buttons[btnSaveConfig].x1 + 1,
		Y:      regions.buttons[btnSaveConfig].y1,
		Button: tea.MouseLeft,
	})
	assert.False(t, m.draftDirty)
	diskAfter, err := os.ReadFile(cfgPath)
	require.NoError(t, err)
	assert.Equal(t, tuiDraft, string(diskAfter))

	// Clicking Config closes TUI editor if open; Ctrl+Q quits from TUI editor.
	_, regions = m.renderLayout()
	m, _ = updateModel(m, tea.MouseClickMsg{
		X:      regions.buttons[btnEditConfig].x1 + 1,
		Y:      regions.buttons[btnEditConfig].y1,
		Button: tea.MouseLeft,
	})
	assert.Equal(t, dialogEditor, m.dialog)
	_, regions = m.renderLayout()
	m, _ = updateModel(m, tea.MouseClickMsg{
		X:      regions.buttons[btnConfig].x1 + 1,
		Y:      regions.buttons[btnConfig].y1,
		Button: tea.MouseLeft,
	})
	assert.NotEqual(t, dialogEditor, m.dialog)
	assert.Equal(t, dialogPicker, m.dialog)

	m.dialog = dialogNone
	m, _ = updateModel(m, tea.MouseClickMsg{
		X:      regions.buttons[btnEditConfig].x1 + 1,
		Y:      regions.buttons[btnEditConfig].y1,
		Button: tea.MouseLeft,
	})
	_, quitCmd := updateModel(m, keyPress('q', tea.ModCtrl))
	require.NotNil(t, quitCmd)
	assert.IsType(t, tea.QuitMsg{}, quitCmd())
}

func TestModelQuitConfirm(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "quit.toml")
	initialSrc := "[global.remaps]\na = 'b'\n"
	updatedSrc := "[global.remaps]\na = 'z'\n"
	require.NoError(t, os.WriteFile(cfgPath, []byte(initialSrc), 0o600))

	m := mustNewModel(t, cfgPath, initialSrc)
	defer m.cleanupTempFile()
	m, _ = updateModel(m, tea.WindowSizeMsg{Width: 120, Height: 48})

	// Apply draft changes without saving.
	_, ok, errMsg := m.applyEditedConfig(updatedSrc)
	require.True(t, ok)
	require.Empty(t, errMsg)
	assert.True(t, m.draftDirty)

	// Ctrl+Q shows warning instead of quitting immediately.
	var cmd tea.Cmd
	m, cmd = updateModel(m, keyPress('q', tea.ModCtrl))
	assert.Nil(t, cmd)
	assert.True(t, m.quitConfirmOpen)
	rendered := m.View().Content
	assert.Contains(t, rendered, "WARNING")
	assert.Contains(t, rendered, "Unsaved Configuration Changes")
	assert.Contains(t, rendered, "Save & Quit")
	assert.Contains(t, rendered, "Discard & Quit")
	assert.Equal(t, btnQuitSave, m.quitFocus)

	// Tab and Shift+Tab cycle focus through Save & Quit -> Discard & Quit -> Cancel.
	m, _ = updateModel(m, keyPress(tea.KeyTab))
	assert.Equal(t, btnQuitDiscard, m.quitFocus)
	m, _ = updateModel(m, keyPress(tea.KeyTab))
	assert.Equal(t, btnQuitCancel, m.quitFocus)
	m, _ = updateModel(m, keyPress(tea.KeyTab))
	assert.Equal(t, btnQuitSave, m.quitFocus)
	m, _ = updateModel(m, keyPress(tea.KeyTab, tea.ModShift))
	assert.Equal(t, btnQuitCancel, m.quitFocus)

	// Enter activates focused Cancel; re-open, Tab to Discard, Enter quits.
	m, cmd = updateModel(m, keyPress(tea.KeyEnter))
	assert.Nil(t, cmd)
	assert.False(t, m.quitConfirmOpen)

	m, _ = updateModel(m, keyPress('q', tea.ModCtrl))
	assert.Equal(t, btnQuitSave, m.quitFocus)
	m, _ = updateModel(m, keyPress(tea.KeyTab))
	_, enterDiscardCmd := updateModel(m, keyPress(tea.KeyEnter))
	require.NotNil(t, enterDiscardCmd)
	assert.IsType(t, tea.QuitMsg{}, enterDiscardCmd())
	m.quitConfirmOpen = true

	// Hover rendering and unknown quitFocus fallback.
	m.hoveredBtn = btnQuitDiscard
	assert.NotEmpty(t, m.View().Content)
	m.hoveredBtn = btnNone
	m.quitFocus = btnNone
	assert.Nil(t, m.activateQuitFocus())
	m.moveQuitFocus(1)
	assert.Equal(t, btnQuitSave, m.quitFocus)

	// Unknown key and non-key msg in quit confirm keep dialog open.
	m, _ = updateModel(m, tea.MouseReleaseMsg{Button: tea.MouseLeft})
	m, _ = updateModel(m, keyPress('x'))
	assert.True(t, m.quitConfirmOpen)

	// Cancel button closes warning; Quit button re-opens it; Esc / n also cancel.
	_, regions := m.renderLayout()
	m, _ = updateModel(m, tea.MouseClickMsg{
		X:      regions.buttons[btnQuitCancel].x1 + 1,
		Y:      regions.buttons[btnQuitCancel].y1,
		Button: tea.MouseLeft,
	})
	assert.False(t, m.quitConfirmOpen)

	_, regions = m.renderLayout()
	m, cmd = updateModel(m, tea.MouseClickMsg{
		X:      regions.buttons[btnQuit].x1 + 1,
		Y:      regions.buttons[btnQuit].y1,
		Button: tea.MouseLeft,
	})
	assert.Nil(t, cmd)
	assert.True(t, m.quitConfirmOpen)

	m, _ = updateModel(m, keyPress(tea.KeyEscape))
	assert.False(t, m.quitConfirmOpen)

	// Discard & Quit button and d / Ctrl+Q confirm keys return tea.Quit without touching disk.
	m, _ = updateModel(m, keyPress('q', tea.ModCtrl))
	assert.True(t, m.quitConfirmOpen)
	_, regions = m.renderLayout()
	_, discardCmd := updateModel(m, tea.MouseClickMsg{
		X:      regions.buttons[btnQuitDiscard].x1 + 1,
		Y:      regions.buttons[btnQuitDiscard].y1,
		Button: tea.MouseLeft,
	})
	require.NotNil(t, discardCmd)
	assert.IsType(t, tea.QuitMsg{}, discardCmd())

	diskBefore, err := os.ReadFile(cfgPath)
	require.NoError(t, err)
	assert.Equal(t, initialSrc, string(diskBefore))

	_, keyDiscardCmd := updateModel(m, keyPress('d'))
	require.NotNil(t, keyDiscardCmd)
	assert.IsType(t, tea.QuitMsg{}, keyDiscardCmd())

	_, ctrlQDiscardCmd := updateModel(m, keyPress('q', tea.ModCtrl))
	require.NotNil(t, ctrlQDiscardCmd)
	assert.IsType(t, tea.QuitMsg{}, ctrlQDiscardCmd())

	// Save & Quit button overwrites disk and returns tea.Quit.
	_, regions = m.renderLayout()
	var saveQuitCmd tea.Cmd
	_, saveQuitCmd = updateModel(m, tea.MouseClickMsg{
		X:      regions.buttons[btnQuitSave].x1 + 1,
		Y:      regions.buttons[btnQuitSave].y1,
		Button: tea.MouseLeft,
	})
	require.NotNil(t, saveQuitCmd)
	assert.IsType(t, tea.QuitMsg{}, saveQuitCmd())
	diskSaved, err := os.ReadFile(cfgPath)
	require.NoError(t, err)
	assert.Equal(t, updatedSrc, string(diskSaved))

	// Reset disk and test unsaved edits inside open TUI editor.
	require.NoError(t, os.WriteFile(cfgPath, []byte(initialSrc), 0o600))
	edModel := mustNewModel(t, cfgPath, initialSrc)
	defer edModel.cleanupTempFile()
	edModel, _ = updateModel(edModel, tea.WindowSizeMsg{Width: 120, Height: 48})
	_ = edModel.openTUIEditor()
	edModel.editorArea.SetValue("[global]\nunknown = true\n")

	edModel, cmd = updateModel(edModel, keyPress('q', tea.ModCtrl))
	assert.Nil(t, cmd)
	assert.True(t, edModel.quitConfirmOpen)

	// Invalid TOML on Save & Quit returns to TUI editor showing editorErr.
	edModel, cmd = updateModel(edModel, keyPress('s'))
	assert.Nil(t, cmd)
	assert.False(t, edModel.quitConfirmOpen)
	assert.Equal(t, dialogEditor, edModel.dialog)
	assert.Contains(t, edModel.editorErr, "unknown")

	// Valid TOML on Save & Quit applies, saves to disk, and quits.
	tuiFinal := "[global.remaps]\na = 'y'\n"
	edModel.editorArea.SetValue(tuiFinal)
	edModel, _ = updateModel(edModel, keyPress('q', tea.ModCtrl))
	assert.True(t, edModel.quitConfirmOpen)
	edModel, cmd = updateModel(edModel, keyPress('y'))
	require.NotNil(t, cmd)
	assert.IsType(t, tea.QuitMsg{}, cmd())
	diskFromEditor, err := os.ReadFile(cfgPath)
	require.NoError(t, err)
	assert.Equal(t, tuiFinal, string(diskFromEditor))

	// Editing back to savedSource inside TUI editor and pressing Save & Quit quits cleanly.
	revertModel := mustNewModel(t, cfgPath, tuiFinal)
	defer revertModel.cleanupTempFile()
	_ = revertModel.openTUIEditor()
	revertModel.draftDirty = true
	revertModel.editorArea.SetValue(tuiFinal)
	revertModel.quitConfirmOpen = true
	cmd = revertModel.saveAndContinue()
	require.NotNil(t, cmd)
	assert.IsType(t, tea.QuitMsg{}, cmd())

	// Save write error during Save & Quit returns to main UI with configErr.
	dirPath := filepath.Join(dir, "directory.toml")
	require.NoError(t, os.Mkdir(dirPath, 0o700))
	errModel := mustNewModel(t, dirPath, initialSrc)
	defer errModel.cleanupTempFile()
	errModel.draftDirty = true
	errModel.quitConfirmOpen = true
	assert.Nil(t, errModel.saveAndContinue())
	assert.False(t, errModel.quitConfirmOpen)
	assert.Contains(t, errModel.configErr, "Save config")

	// Dirty draft without configPath hides Save & Quit and allows Discard & Quit.
	noPath := mustNewModel(t, "", "")
	defer noPath.cleanupTempFile()
	noPath, _ = updateModel(noPath, tea.WindowSizeMsg{Width: 120, Height: 48})
	_, ok, _ = noPath.applyEditedConfig("global { remaps { a: q } }\n")
	require.True(t, ok)
	noPath, cmd = updateModel(noPath, keyPress('q', tea.ModCtrl))
	assert.Nil(t, cmd)
	assert.True(t, noPath.quitConfirmOpen)
	assert.Equal(t, btnQuitDiscard, noPath.quitFocus)
	noPath, _ = updateModel(noPath, keyPress(tea.KeyTab))
	assert.Equal(t, btnQuitCancel, noPath.quitFocus)
	noPath, _ = updateModel(noPath, keyPress(tea.KeyTab))
	assert.Equal(t, btnQuitDiscard, noPath.quitFocus)
	assert.Nil(t, noPath.saveAndContinue())
	noPath, cmd = updateModel(noPath, keyPress('y'))
	assert.Nil(t, cmd)
	assert.True(t, noPath.quitConfirmOpen)
	noPathView := noPath.View().Content
	assert.NotContains(t, noPathView, "Save & Quit")
	assert.Contains(t, noPathView, "Discard & Quit")
}

func TestModelTUIEditorMouseCursor(t *testing.T) {
	initialSrc := "[global.remaps]\na = '1'\nb = '2'\nc = '3'\nd = '4'\ne = '5'\n"
	m := mustNewModel(t, "mouse.toml", initialSrc)
	m, _ = updateModel(m, tea.WindowSizeMsg{Width: 120, Height: 48})
	_ = m.openTUIEditor()
	m.editorArea.MoveToBegin()

	_, regions := m.renderLayout()
	require.Positive(t, regions.editorArea.x2-regions.editorArea.x1)
	require.Positive(t, regions.editorArea.y2-regions.editorArea.y1)

	// Left-click inside textarea moves cursor to the clicked line/column without selecting.
	clickX := regions.editorArea.x1 + 8
	clickY := regions.editorArea.y1 + 1
	m, _ = updateModel(m, tea.MouseClickMsg{X: clickX, Y: clickY, Button: tea.MouseLeft})
	m, _ = updateModel(m, tea.MouseReleaseMsg{Button: tea.MouseLeft})
	assert.Equal(t, 1, m.editorArea.Line())
	assert.Positive(t, m.editorArea.Column())
	assert.False(t, m.editorArea.HasSelection())

	// Dragging with MouseMotionMsg selects text across lines.
	m, _ = updateModel(m, tea.MouseClickMsg{X: regions.editorArea.x1 + 5, Y: regions.editorArea.y1, Button: tea.MouseLeft})
	m, _ = updateModel(m, tea.MouseMotionMsg{X: regions.editorArea.x1 + 10, Y: regions.editorArea.y1 + 1})
	m, _ = updateModel(m, tea.MouseReleaseMsg{Button: tea.MouseLeft})
	assert.True(t, m.editorArea.HasSelection())
	assert.NotEmpty(t, m.editorArea.SelectedText())

	// Wheel down and up move cursor vertically.
	m.editorArea.MoveToBegin()
	m, _ = updateModel(m, tea.MouseWheelMsg{X: clickX, Y: clickY, Button: tea.MouseWheelDown})
	assert.Equal(t, 3, m.editorArea.Line())
	m, _ = updateModel(m, tea.MouseWheelMsg{X: clickX, Y: clickY, Button: tea.MouseWheelUp})
	assert.Equal(t, 0, m.editorArea.Line())
}

func TestModelConfigPickerMouse(t *testing.T) {
	dir := t.TempDir()
	subDir := filepath.Join(dir, "01-sub")
	require.NoError(t, os.MkdirAll(subDir, 0o755))
	badPath := filepath.Join(dir, "02-bad.toml")
	goodPath := filepath.Join(dir, "03-good.toml")
	initPath := filepath.Join(dir, "04-init.toml")
	subPath := filepath.Join(subDir, "sub.toml")
	require.NoError(t, os.WriteFile(badPath, []byte("[global]\nunknown = true\n"), 0o600))
	require.NoError(t, os.WriteFile(goodPath, []byte("[global.remaps]\na = 'y'\n"), 0o600))
	require.NoError(t, os.WriteFile(initPath, []byte("[global.remaps]\n"), 0o600))
	require.NoError(t, os.WriteFile(subPath, []byte("[global.remaps]\na = 's'\n"), 0o600))

	m := mustNewModel(t, initPath, "[global.remaps]\n")
	m, _ = updateModel(m, tea.WindowSizeMsg{Width: 120, Height: 48})

	m, _ = updateModel(m, keyPress('o', tea.ModCtrl))
	_, regions := m.renderLayout()

	// Blank row click below the 4 entries is a safe no-op.
	var cmd tea.Cmd
	m, cmd = updateModel(m, tea.MouseClickMsg{
		X:      regions.pickerList.x1 + 1,
		Y:      regions.pickerList.y1 + 5,
		Button: tea.MouseLeft,
	})
	assert.Nil(t, cmd)
	assert.Equal(t, dialogPicker, m.dialog)

	// Clicking row 0 (01-sub) opens the subdirectory.
	m, _ = updateModel(m, tea.MouseClickMsg{
		X:      regions.pickerList.x1 + 1,
		Y:      regions.pickerList.y1,
		Button: tea.MouseLeft,
	})
	assert.Equal(t, subDir, m.picker.Dir())

	// Clicking '..' returns to parent directory.
	_, regions = m.renderLayout()
	m, cmd = updateModel(m, tea.MouseClickMsg{
		X:      regions.buttons[btnPickerParent].x1 + 1,
		Y:      regions.buttons[btnPickerParent].y1,
		Button: tea.MouseLeft,
	})
	require.NotNil(t, cmd)
	assert.Equal(t, dir, m.picker.Dir())

	// Mouse hover moves highlight onto the hovered row and ignores blank rows.
	m, _ = updateModel(m, tea.MouseMotionMsg{X: regions.pickerList.x1 + 1, Y: regions.pickerList.y1 + 2})
	assert.Equal(t, goodPath, m.picker.HighlightedPath())
	m, _ = updateModel(m, tea.MouseMotionMsg{X: regions.pickerList.x1 + 1, Y: regions.pickerList.y1 + 5})
	assert.Equal(t, goodPath, m.picker.HighlightedPath())
	m, _ = updateModel(m, tea.MouseMotionMsg{X: regions.pickerList.x1 + 1, Y: regions.pickerList.y1})
	assert.Equal(t, subDir, m.picker.HighlightedPath())

	// Mouse wheel moves highlight down and up.
	m, _ = updateModel(m, tea.MouseWheelMsg{X: regions.pickerList.x1 + 1, Y: regions.pickerList.y1, Button: tea.MouseWheelDown})
	m, _ = updateModel(m, tea.MouseWheelMsg{X: regions.pickerList.x1 + 1, Y: regions.pickerList.y1, Button: tea.MouseWheelDown})
	assert.Equal(t, goodPath, m.picker.HighlightedPath())
	m, _ = updateModel(m, tea.MouseWheelMsg{X: regions.pickerList.x1 + 1, Y: regions.pickerList.y1, Button: tea.MouseWheelUp})
	assert.Equal(t, badPath, m.picker.HighlightedPath())
	m, _ = updateModel(m, tea.MouseWheelMsg{X: regions.pickerList.x1 + 1, Y: regions.pickerList.y1, Button: tea.MouseWheelLeft})

	// Move highlight down to row 2 (03-good.toml), then click row 1 (02-bad.toml) moving cursor up to verify invalid error.
	m, _ = updateModel(m, tea.MouseWheelMsg{X: regions.pickerList.x1 + 1, Y: regions.pickerList.y1, Button: tea.MouseWheelDown})
	assert.Equal(t, goodPath, m.picker.HighlightedPath())
	m, _ = updateModel(m, tea.MouseClickMsg{
		X:      regions.pickerList.x1 + 1,
		Y:      regions.pickerList.y1 + 1,
		Button: tea.MouseLeft,
	})
	assert.Equal(t, dialogPicker, m.dialog)
	assert.Contains(t, m.pickerErr, "02-bad.toml")

	// Clicking row 2 (03-good.toml) selects and loads it.
	_, regions = m.renderLayout()
	m, _ = updateModel(m, tea.MouseClickMsg{
		X:      regions.pickerList.x1 + 1,
		Y:      regions.pickerList.y1 + 2,
		Button: tea.MouseLeft,
	})
	assert.NotEqual(t, dialogPicker, m.dialog)
	assert.Equal(t, goodPath, m.configPath)
	assert.Equal(t, "y", m.bindings["a"].Label)

	// Re-open picker and click Cancel button to close.
	m, _ = updateModel(m, keyPress('o', tea.ModCtrl))
	assert.Equal(t, dialogPicker, m.dialog)
	_, regions = m.renderLayout()
	m, _ = updateModel(m, tea.MouseClickMsg{
		X:      regions.buttons[btnPickerCancel].x1 + 1,
		Y:      regions.buttons[btnPickerCancel].y1,
		Button: tea.MouseLeft,
	})
	assert.NotEqual(t, dialogPicker, m.dialog)
}

func TestModelSaveAs(t *testing.T) {
	dir := t.TempDir()

	// Starting without --config: edit config, click Save As (pre-filled "config.dvk"), save to nested path via Enter.
	noPath := mustNewModel(t, "", "")
	defer noPath.cleanupTempFile()
	noPath, _ = updateModel(noPath, tea.WindowSizeMsg{Width: 120, Height: 48})
	draftSrc := "global { remaps { a: q } }\n"
	_, ok, errMsg := noPath.applyEditedConfig(draftSrc)
	require.True(t, ok)
	require.Empty(t, errMsg)

	_, regions := noPath.renderLayout()
	noPath, _ = updateModel(noPath, tea.MouseClickMsg{
		X:      regions.buttons[btnSaveAsConfig].x1 + 1,
		Y:      regions.buttons[btnSaveAsConfig].y1,
		Button: tea.MouseLeft,
	})
	assert.Equal(t, dialogSaveAs, noPath.dialog)
	assert.Equal(t, "config.dvk", noPath.saveAsInput.Value())
	assert.Contains(t, noPath.View().Content, "Save Configuration As")

	// Resize, non-key msg, and typing pass through updateSaveAs cleanly.
	noPath, _ = updateModel(noPath, tea.WindowSizeMsg{Width: 110, Height: 44})
	noPath, _ = updateModel(noPath, tea.MouseReleaseMsg{Button: tea.MouseLeft})
	noPath, _ = updateModel(noPath, tea.KeyPressMsg{Code: 'x', Text: "x"})
	assert.Equal(t, "config.dvkx", noPath.saveAsInput.Value())

	nestedPath := filepath.Join(dir, "nested", "new.dvk")
	noPath.saveAsInput.SetValue(nestedPath)
	var saveCmd tea.Cmd
	noPath, saveCmd = updateModel(noPath, keyPress(tea.KeyEnter))
	require.NotNil(t, saveCmd)
	assert.NotEqual(t, dialogSaveAs, noPath.dialog)
	assert.False(t, noPath.draftDirty)
	assert.Equal(t, nestedPath, noPath.configPath)
	assert.Contains(t, noPath.statusNotice, "Saved: "+nestedPath)
	written, err := os.ReadFile(nestedPath)
	require.NoError(t, err)
	assert.Equal(t, draftSrc, string(written))

	// Existing configPath: Save As pre-fills existing path, and Save button writes to a new file leaving original intact.
	origPath := filepath.Join(dir, "orig.toml")
	altPath := filepath.Join(dir, "alt.toml")
	origSrc := "[global.remaps]\na = 'b'\n"
	altSrc := "[global.remaps]\na = 'w'\n"
	require.NoError(t, os.WriteFile(origPath, []byte(origSrc), 0o600))

	m := mustNewModel(t, origPath, origSrc)
	defer m.cleanupTempFile()
	m, _ = updateModel(m, tea.WindowSizeMsg{Width: 120, Height: 48})
	_, ok, _ = m.applyEditedConfig(altSrc)
	require.True(t, ok)

	_, regions = m.renderLayout()
	m, _ = updateModel(m, tea.MouseClickMsg{
		X:      regions.buttons[btnSaveAsConfig].x1 + 1,
		Y:      regions.buttons[btnSaveAsConfig].y1,
		Button: tea.MouseLeft,
	})
	assert.Equal(t, dialogSaveAs, m.dialog)
	assert.Equal(t, origPath, m.saveAsInput.Value())

	// Empty path and directory path show inline error and keep Save As panel open.
	m.saveAsInput.SetValue("   ")
	m, _ = updateModel(m, keyPress(tea.KeyEnter))
	assert.Equal(t, dialogSaveAs, m.dialog)
	assert.Contains(t, m.saveAsErr, "empty")
	assert.Contains(t, m.View().Content, "empty")

	m.saveAsInput.SetValue(dir)
	_, regions = m.renderLayout()
	m, _ = updateModel(m, tea.MouseClickMsg{
		X:      regions.buttons[btnSaveAsConfirm].x1 + 1,
		Y:      regions.buttons[btnSaveAsConfirm].y1,
		Button: tea.MouseLeft,
	})
	assert.Equal(t, dialogSaveAs, m.dialog)
	assert.Contains(t, m.saveAsErr, "Save config")

	// Valid new path via Save button writes altPath and leaves origPath untouched.
	m.saveAsInput.SetValue(altPath)
	_, regions = m.renderLayout()
	m, saveCmd = updateModel(m, tea.MouseClickMsg{
		X:      regions.buttons[btnSaveAsConfirm].x1 + 1,
		Y:      regions.buttons[btnSaveAsConfirm].y1,
		Button: tea.MouseLeft,
	})
	require.NotNil(t, saveCmd)
	assert.NotEqual(t, dialogSaveAs, m.dialog)
	assert.Equal(t, altPath, m.configPath)
	altBytes, err := os.ReadFile(altPath)
	require.NoError(t, err)
	assert.Equal(t, altSrc, string(altBytes))
	origBytes, err := os.ReadFile(origPath)
	require.NoError(t, err)
	assert.Equal(t, origSrc, string(origBytes))

	// Esc, Cancel button, toggling Save As button, and Ctrl+Q inside Save As.
	_, regions = m.renderLayout()
	m, _ = updateModel(m, tea.MouseClickMsg{X: regions.buttons[btnSaveAsConfig].x1 + 1, Y: regions.buttons[btnSaveAsConfig].y1, Button: tea.MouseLeft})
	assert.Equal(t, dialogSaveAs, m.dialog)
	m, _ = updateModel(m, keyPress(tea.KeyEscape))
	assert.NotEqual(t, dialogSaveAs, m.dialog)

	m, _ = updateModel(m, tea.MouseClickMsg{X: regions.buttons[btnSaveAsConfig].x1 + 1, Y: regions.buttons[btnSaveAsConfig].y1, Button: tea.MouseLeft})
	_, regions = m.renderLayout()
	m, _ = updateModel(m, tea.MouseClickMsg{X: regions.buttons[btnSaveAsCancel].x1 + 1, Y: regions.buttons[btnSaveAsCancel].y1, Button: tea.MouseLeft})
	assert.NotEqual(t, dialogSaveAs, m.dialog)

	m, _ = updateModel(m, tea.MouseClickMsg{X: regions.buttons[btnSaveAsConfig].x1 + 1, Y: regions.buttons[btnSaveAsConfig].y1, Button: tea.MouseLeft})
	assert.Equal(t, dialogSaveAs, m.dialog)
	m, _ = updateModel(m, tea.MouseClickMsg{X: regions.buttons[btnSaveAsConfig].x1 + 1, Y: regions.buttons[btnSaveAsConfig].y1, Button: tea.MouseLeft})
	assert.NotEqual(t, dialogSaveAs, m.dialog)

	// Clicking Save As while TUI editor has invalid TOML stays in TUI editor showing editorErr.
	_ = m.openTUIEditor()
	m.editorArea.SetValue("[global]\nunknown = true\n")
	_, regions = m.renderLayout()
	m, _ = updateModel(m, tea.MouseClickMsg{X: regions.buttons[btnSaveAsConfig].x1 + 1, Y: regions.buttons[btnSaveAsConfig].y1, Button: tea.MouseLeft})
	assert.NotEqual(t, dialogSaveAs, m.dialog)
	assert.Equal(t, dialogEditor, m.dialog)
	assert.Contains(t, m.editorErr, "unknown")

	// Close editor, open Save As, and verify Ctrl+Q quits cleanly when not dirty.
	m.closeTUIEditor()
	m, _ = updateModel(m, tea.MouseClickMsg{X: regions.buttons[btnSaveAsConfig].x1 + 1, Y: regions.buttons[btnSaveAsConfig].y1, Button: tea.MouseLeft})
	_, quitCmd := updateModel(m, keyPress('q', tea.ModCtrl))
	require.NotNil(t, quitCmd)
	assert.IsType(t, tea.QuitMsg{}, quitCmd())
}

func TestModelWrappedButtonRows(t *testing.T) {
	dir := t.TempDir()
	longPath := filepath.Join(dir, "very-long-configuration-name.toml")
	initialSrc := "[global.remaps]\na = 'b'\n"
	require.NoError(t, os.WriteFile(longPath, []byte(initialSrc), 0o600))

	m := mustNewModel(t, longPath, initialSrc)
	defer m.cleanupTempFile()
	_, ok, errMsg := m.applyEditedConfig("[global.remaps]\na = 'c'\n")
	require.True(t, ok)
	require.Empty(t, errMsg)
	m.textBuf.ApplyOutputKey(ui.KeyCaps, nil, m.keyboardLayout)
	m.textBuf.Insert("hello")

	// Narrow terminal width wraps status bar, header, capture, and log buttons within bounds.
	m, _ = updateModel(m, tea.WindowSizeMsg{Width: 44, Height: 48})
	_, regions := m.renderLayout()
	assert.Greater(t, regions.buttons[btnSaveAsConfig].y1, regions.buttons[btnConfig].y1)
	assert.LessOrEqual(t, regions.buttons[btnSaveConfig].x2, 44)
	assert.LessOrEqual(t, regions.buttons[btnQuit].x2, 44)
	assert.Greater(t, regions.buttons[btnLogFilter].y1, regions.logPanel.y1+1)
	assert.LessOrEqual(t, regions.buttons[btnClearLog].x2, 42)
	assert.Positive(t, regions.buttons[btnClearText].x1)

	// Wrapped Clear buttons work at narrow width.
	m, _ = updateModel(m, tea.MouseClickMsg{X: regions.buttons[btnClearText].x1 + 1, Y: regions.buttons[btnClearText].y1, Button: tea.MouseLeft})
	assert.Empty(t, m.textBuf.Text())
	_, regions = m.renderLayout()
	m, _ = updateModel(m, tea.MouseClickMsg{X: regions.buttons[btnClearLog].x1 + 1, Y: regions.buttons[btnClearLog].y1, Button: tea.MouseLeft})
	assert.Empty(t, m.events)

	// Clicking wrapped Save As, Edit, and Quit buttons hits intended targets.
	_, regions = m.renderLayout()
	m, _ = updateModel(m, tea.MouseClickMsg{X: regions.buttons[btnSaveAsConfig].x1 + 1, Y: regions.buttons[btnSaveAsConfig].y1, Button: tea.MouseLeft})
	assert.Equal(t, dialogSaveAs, m.dialog)
	m.closeSaveAs()

	_, regions = m.renderLayout()
	m, _ = updateModel(m, tea.MouseClickMsg{X: regions.buttons[btnEditConfig].x1 + 1, Y: regions.buttons[btnEditConfig].y1, Button: tea.MouseLeft})
	assert.Equal(t, dialogEditor, m.dialog)
	_, regions = m.renderLayout()
	assert.LessOrEqual(t, regions.buttons[btnEditorCancel].x2, 42)
	m, _ = updateModel(m, tea.MouseClickMsg{X: regions.buttons[btnEditorCancel].x1 + 1, Y: regions.buttons[btnEditorCancel].y1, Button: tea.MouseLeft})
	assert.NotEqual(t, dialogEditor, m.dialog)

	// Picker header wraps cleanly at width 34; log Clear also wraps below Filter.
	m, _ = updateModel(m, tea.WindowSizeMsg{Width: 34, Height: 60})
	_, regions = m.renderLayout()
	assert.Greater(t, regions.buttons[btnClearLog].y1, regions.buttons[btnLogFilter].y1)
	m.openConfigPicker()
	_, regions = m.renderLayout()
	assert.Greater(t, regions.buttons[btnPickerCancel].y1, regions.buttons[btnPickerParent].y1-1)
	m, _ = updateModel(m, tea.MouseClickMsg{X: regions.buttons[btnPickerCancel].x1 + 1, Y: regions.buttons[btnPickerCancel].y1, Button: tea.MouseLeft})
	assert.NotEqual(t, dialogPicker, m.dialog)

	// Quit confirm dialog wraps buttons cleanly at width 28 and Cancel works.
	m, _ = updateModel(m, tea.WindowSizeMsg{Width: 28, Height: 40})
	_, regions = m.renderLayout()
	m, _ = updateModel(m, tea.MouseClickMsg{X: regions.buttons[btnQuit].x1 + 1, Y: regions.buttons[btnQuit].y1, Button: tea.MouseLeft})
	assert.True(t, m.quitConfirmOpen)
	_, regions = m.renderLayout()
	assert.Greater(t, regions.buttons[btnQuitCancel].y1, regions.buttons[btnQuitSave].y1)
	m, _ = updateModel(m, tea.MouseClickMsg{X: regions.buttons[btnQuitCancel].x1 + 1, Y: regions.buttons[btnQuitCancel].y1, Button: tea.MouseLeft})
	assert.False(t, m.quitConfirmOpen)
}

func TestDisplayConfigPath(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)

	assert.Equal(t, "(none)", ui.DisplayConfigPath(""))
	assert.Equal(t, "local.toml", ui.DisplayConfigPath("local.toml"))

	subCfg := filepath.Join(dir, "sub", "a.toml")
	require.NoError(t, os.MkdirAll(filepath.Dir(subCfg), 0o755))
	require.NoError(t, os.WriteFile(subCfg, []byte("[global.remaps]\n"), 0o600))
	assert.Equal(t, filepath.Join("sub", "a.toml"), ui.DisplayConfigPath(subCfg))

	deepSub := filepath.Join(dir, "a", "b", "c", "d", "e", "f")
	require.NoError(t, os.MkdirAll(deepSub, 0o755))
	t.Chdir(deepSub)
	shortOutside := "/x.toml"
	assert.Equal(t, shortOutside, ui.DisplayConfigPath(shortOutside))

	t.Chdir(dir)
	m := mustNewModel(t, subCfg, "[global.remaps]\n")
	m, _ = updateModel(m, tea.WindowSizeMsg{Width: 120, Height: 48})
	assert.Contains(t, m.View().Content, "Config: "+filepath.Join("sub", "a.toml"))
}

func TestModelTUIEditorPreservesSourceFormat(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "crlf.toml")
	source := "[global.remaps]\r\n\ta = 'b'\r\n"
	require.NoError(t, os.WriteFile(cfgPath, []byte(source), 0o600))

	m := mustNewModel(t, cfgPath, source)
	defer m.cleanupTempFile()

	// Opening and applying without edits leaves the source untouched.
	_ = m.openTUIEditor()
	assert.Equal(t, "[global.remaps]\n    a = 'b'\n", m.editorArea.Value())
	assert.False(t, m.hasUnsavedChanges())
	m.applyTUIEditor()
	assert.NotEqual(t, dialogEditor, m.dialog)
	assert.False(t, m.draftDirty)
	assert.Equal(t, source, m.configSource)

	// The external editor receives edits with the original line endings.
	_ = m.openTUIEditor()
	m.editorArea.SetValue("[global.remaps]\na = 'c'\n")
	assert.True(t, m.hasUnsavedChanges())
	m.editorCmd = func(string) *exec.Cmd { return exec.Command("true") }
	require.NotNil(t, m.openConfigEditor())
	edited := "[global.remaps]\r\na = 'c'\r\n"
	temp, err := os.ReadFile(m.tempConfigPath)
	require.NoError(t, err)
	assert.Equal(t, edited, string(temp))
	m.handleEditorFinished(editorFinishedMsg{})

	// Edits keep the original line endings when applied and saved.
	_ = m.openTUIEditor()
	m.editorArea.SetValue("[global.remaps]\na = 'd'\n")
	m.applyTUIEditor()
	require.Empty(t, m.editorErr)
	require.NotNil(t, m.saveDraft())
	saved, err := os.ReadFile(cfgPath)
	require.NoError(t, err)
	assert.Equal(t, "[global.remaps]\r\na = 'd'\r\n", string(saved))
}

func TestModelOpenConfigConfirm(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "open.toml")
	source := "[global.remaps]\na = 'b'\n"
	draft := "[global.remaps]\na = 'c'\n"
	require.NoError(t, os.WriteFile(cfgPath, []byte(source), 0o600))

	m := mustNewModel(t, cfgPath, source)
	defer m.cleanupTempFile()
	m, _ = updateModel(m, tea.WindowSizeMsg{Width: 120, Height: 48})
	click := func(m model, region func(uiRegions) rectRegion) (model, tea.Cmd) {
		_, regions := m.renderLayout()
		r := region(regions)
		return updateModel(m, tea.MouseClickMsg{X: r.x1 + 1, Y: r.y1, Button: tea.MouseLeft})
	}
	configBtn := func(r uiRegions) rectRegion { return r.buttons[btnConfig] }

	// Edit and Config keep text typed in the TUI editor.
	_ = m.openTUIEditor()
	m.editorArea.SetValue(draft)
	m, _ = click(m, func(r uiRegions) rectRegion { return r.buttons[btnEditConfig] })
	assert.Equal(t, dialogEditor, m.dialog)
	m, _ = click(m, configBtn)
	assert.True(t, m.quitConfirmOpen)
	assert.NotEqual(t, dialogPicker, m.dialog)
	rendered := m.View().Content
	assert.Contains(t, rendered, "Save & Open")
	assert.Contains(t, rendered, "Discard & Open")
	m, _ = updateModel(m, keyPress(tea.KeyEscape))
	assert.Equal(t, dialogEditor, m.dialog)
	assert.Equal(t, draft, m.editorArea.Value())

	// Ctrl+Q in the open prompt switches to the quit prompt.
	m, _ = click(m, configBtn)
	m, cmd := updateModel(m, keyPress('q', tea.ModCtrl))
	assert.Nil(t, cmd)
	assert.True(t, m.quitConfirmOpen)
	assert.Contains(t, m.View().Content, "Discard & Quit")
	m, _ = updateModel(m, keyPress(tea.KeyEscape))

	// Discard closes the editor and opens the picker.
	discarded, _ := click(m, configBtn)
	discarded, _ = click(discarded, func(r uiRegions) rectRegion { return r.buttons[btnQuitDiscard] })
	assert.False(t, discarded.quitConfirmOpen)
	assert.NotEqual(t, dialogEditor, discarded.dialog)
	assert.Equal(t, dialogPicker, discarded.dialog)

	// An applied draft survives discarding until another file is loaded.
	m.applyTUIEditor()
	discarded, _ = updateModel(m, keyPress('o', tea.ModCtrl))
	assert.True(t, discarded.quitConfirmOpen)
	discarded, _ = updateModel(discarded, keyPress('d'))
	assert.Equal(t, dialogPicker, discarded.dialog)
	assert.True(t, discarded.draftDirty)

	// Save writes the draft before opening the picker.
	m, _ = updateModel(m, keyPress('o', tea.ModCtrl))
	m, _ = updateModel(m, keyPress(tea.KeyEnter))
	assert.False(t, m.quitConfirmOpen)
	assert.Equal(t, dialogPicker, m.dialog)
	assert.False(t, m.draftDirty)
	saved, err := os.ReadFile(cfgPath)
	require.NoError(t, err)
	assert.Equal(t, draft, string(saved))
}

func TestModelSaveAsExistingFile(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "current.toml")
	otherPath := filepath.Join(dir, "other.toml")
	source := "[global.remaps]\na = 'b'\n"
	other := "[global.remaps]\na = 'c'\n"
	require.NoError(t, os.WriteFile(cfgPath, []byte(source), 0o600))
	require.NoError(t, os.WriteFile(otherPath, []byte(other), 0o600))

	m := mustNewModel(t, cfgPath, source)
	m, _ = updateModel(m, tea.WindowSizeMsg{Width: 120, Height: 48})

	// Saving to the current file needs no confirmation.
	_ = m.openSaveAs()
	m.saveAsInput.SetValue(cfgPath)
	m, _ = updateModel(m, keyPress(tea.KeyEnter))
	assert.NotEqual(t, dialogSaveAs, m.dialog)

	// The first save to another existing file only warns.
	_ = m.openSaveAs()
	m.saveAsInput.SetValue(otherPath)
	m, _ = updateModel(m, keyPress(tea.KeyEnter))
	assert.Equal(t, dialogSaveAs, m.dialog)
	assert.Contains(t, m.saveAsErr, "already exists")
	assert.Contains(t, m.View().Content, "Overwrite")
	disk, err := os.ReadFile(otherPath)
	require.NoError(t, err)
	assert.Equal(t, other, string(disk))

	// Moving the cursor keeps the warning; editing the path resets it.
	m, _ = updateModel(m, keyPress(tea.KeyLeft))
	assert.NotEmpty(t, m.overwritePath)
	m, _ = updateModel(m, keyPress(tea.KeyBackspace))
	assert.Empty(t, m.overwritePath)
	assert.Empty(t, m.saveAsErr)
	assert.NotContains(t, m.View().Content, "Overwrite")

	// Saving the same path twice overwrites it.
	m.saveAsInput.SetValue(otherPath)
	m, _ = updateModel(m, keyPress(tea.KeyEnter))
	assert.Equal(t, dialogSaveAs, m.dialog)
	m, _ = updateModel(m, keyPress(tea.KeyEnter))
	assert.NotEqual(t, dialogSaveAs, m.dialog)
	assert.Equal(t, otherPath, m.configPath)
	disk, err = os.ReadFile(otherPath)
	require.NoError(t, err)
	assert.Equal(t, source, string(disk))
}

func TestModelKeyboardEnhancements(t *testing.T) {
	m := mustNewModel(t, "", "")
	m, _ = updateModel(m, tea.WindowSizeMsg{Width: 120, Height: 48})

	// Without standalone modifier events, modifiers come from the key itself.
	m, _ = updateModel(m, tea.KeyboardEnhancementsMsg{Flags: ansi.KittyReportEventTypes})
	assert.False(t, m.reportsAllKeys)
	m, _ = updateModel(m, keyPress('a', tea.ModShift))
	assert.Equal(t, "A", m.textBuf.Text())
	assert.Empty(t, m.physicalPressed)

	// With them, each modifier is tracked from its own press and release.
	m, _ = updateModel(m, tea.KeyboardEnhancementsMsg{Flags: ansi.KittyReportEventTypes | ansi.KittyReportAllKeysAsEscapeCodes})
	assert.True(t, m.reportsAllKeys)
	m, _ = updateModel(m, keyPress(tea.KeyLeftShift, tea.ModShift))
	m, _ = updateModel(m, keyPress('b', tea.ModShift))
	assert.Equal(t, "AB", m.textBuf.Text())
	assert.Len(t, m.physicalPressed, 2)
	m, _ = updateModel(m, tea.KeyReleaseMsg{Code: 'b', Mod: tea.ModShift})
	m, _ = updateModel(m, tea.KeyReleaseMsg{Code: tea.KeyLeftShift})
	assert.Empty(t, m.physicalPressed)

	// Dialogs request plain text input.
	assert.True(t, m.View().KeyboardEnhancements.ReportAllKeysAsEscapeCodes)
	_ = m.openTUIEditor()
	assert.False(t, m.View().KeyboardEnhancements.ReportAllKeysAsEscapeCodes)
}

func TestModelReleasesHeldKeysForDialogs(t *testing.T) {
	m := mustNewModel(t, "", "")
	defer m.cleanupTempFile()
	m, _ = updateModel(m, tea.WindowSizeMsg{Width: 120, Height: 48})
	m, _ = updateModel(m, tea.KeyboardEnhancementsMsg{Flags: ansi.KittyReportEventTypes | ansi.KittyReportAllKeysAsEscapeCodes})
	latched := map[string]bool{"b": true}
	hold := func() {
		m, _ = updateModel(m, keyPress(tea.KeyLeftCtrl, tea.ModCtrl))
		_ = m.pressVirtualKey("a")
		require.Len(t, m.physicalPressed, 3)
	}
	_ = m.toggleLatch("b")

	// Opening a dialog releases held keys but keeps latched ones.
	hold()
	m, _ = updateModel(m, keyPress('o', tea.ModCtrl))
	assert.Equal(t, dialogPicker, m.dialog)
	assert.Equal(t, latched, m.physicalPressed)
	assert.Empty(t, m.mouseHeld)
	m, _ = updateModel(m, keyPress(tea.KeyEscape))
	assert.Equal(t, latched, m.physicalPressed)

	// So does launching a terminal editor.
	hold()
	m.editorCmd = func(string) *exec.Cmd { return &exec.Cmd{Path: "vim"} }
	require.NotNil(t, m.openConfigEditor())
	assert.Equal(t, latched, m.physicalPressed)
}

func TestModelTypingKeepsLatchedKeys(t *testing.T) {
	m := mustNewModel(t, "", "")
	m, _ = updateModel(m, tea.WindowSizeMsg{Width: 120, Height: 48})
	_ = m.toggleLatch("shift")
	latched := map[string]bool{"shift": true}

	m, _ = updateModel(m, keyPress('a', tea.ModShift))
	assert.Equal(t, latched, m.latchedKeys)
	assert.Equal(t, latched, m.physicalPressed)

	// The latched modifier still applies to later keys.
	m, _ = updateModel(m, keyPress('b'))
	assert.Equal(t, "AB", m.textBuf.Text())
}

func TestModelTypingKeepsMouseHeldKeys(t *testing.T) {
	m := mustNewModel(t, "", "")
	m, _ = updateModel(m, tea.WindowSizeMsg{Width: 120, Height: 48})
	_ = m.pressVirtualKey("shift")
	held := map[string]bool{"shift": true}

	m, _ = updateModel(m, keyPress('a', tea.ModShift))
	assert.Equal(t, held, m.mouseHeld)
	assert.Equal(t, held, m.physicalPressed)

	// The mouse-held modifier still applies to later keys.
	m, _ = updateModel(m, keyPress('b'))
	assert.Equal(t, "AB", m.textBuf.Text())
}

func TestModelLayoutFitsTerminal(t *testing.T) {
	for _, tt := range []struct {
		width, height, keyHeight int
		showsLog                 bool
	}{
		{80, 24, 1, false},
		{120, 30, 1, true},
		{120, 42, 3, true},
		{120, 50, 4, true},
	} {
		t.Run(fmt.Sprintf("%dx%d", tt.width, tt.height), func(t *testing.T) {
			m := mustNewModel(t, "", "")
			m, _ = updateModel(m, tea.WindowSizeMsg{Width: tt.width, Height: tt.height})
			for _, text := range []string{"", "1\n2\n3\n4\nlast"} {
				m.textBuf.Insert(text)
				content, regions := m.renderLayout()
				assert.LessOrEqual(t, lipgloss.Height(content), tt.height)
				assert.Contains(t, content, text[strings.LastIndex(text, "\n")+1:])
				assert.Equal(t, tt.showsLog, regions.logPanel != rectRegion{})
				assert.Equal(t, tt.keyHeight, m.planLayout().keyHeight)
				key := regions.keyHitboxes[0]
				assert.Equal(t, tt.keyHeight, key.y2-key.y1)
			}
		})
	}
}

func TestModelVisiblePreview(t *testing.T) {
	m := mustNewModel(t, "", "")
	m.textBuf.Insert("a\nb\nc\nd\ne")
	assert.Equal(t, "c\nd\ne ", ansi.Strip(m.visiblePreview(10, 3)))

	// The rows follow the caret when it moves up, and long lines wrap.
	for range len("a\nb\nc\nd\ne") {
		m.textBuf.ApplyOutputKey(ui.KeyLeft, nil, m.keyboardLayout)
	}
	assert.Equal(t, " a\nb\nc", ansi.Strip(m.visiblePreview(10, 3)))
	m.textBuf.Clear()
	m.textBuf.Insert("abcdefgh")
	assert.Equal(t, "efgh\n ", ansi.Strip(m.visiblePreview(4, 2)))
}

func TestModelSaveAsResolvesIncludes(t *testing.T) {
	dir := t.TempDir()
	write := func(name, source string) string {
		path := filepath.Join(dir, name)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
		require.NoError(t, os.WriteFile(path, []byte(source), 0o600))
		return path
	}
	write("x.toml", "[global.remaps]\na = 'b'\n")
	write("other/x.toml", "[global.remaps]\na = 'c'\n")
	source := "include = ['x.toml']\n"
	cfgPath := write("main.toml", source)

	m := mustNewModel(t, cfgPath, source)
	m, _ = updateModel(m, tea.WindowSizeMsg{Width: 120, Height: 48})
	saveAs := func(path string) {
		_ = m.openSaveAs()
		m.saveAsInput.SetValue(path)
		m, _ = updateModel(m, keyPress(tea.KeyEnter))
	}

	// A missing include is reported before anything is written.
	saveAs(filepath.Join(dir, "missing", "main.toml"))
	assert.Equal(t, dialogSaveAs, m.dialog)
	assert.Contains(t, m.saveAsErr, "does not exist")
	assert.NoDirExists(t, filepath.Join(dir, "missing"))
	assert.Equal(t, cfgPath, m.configPath)

	// A failed write keeps the live session's bindings even if the original include was removed.
	origInc := filepath.Join(dir, "x.toml")
	require.NoError(t, os.Remove(origInc))
	require.NoError(t, os.Mkdir(filepath.Join(dir, "other", "folder"), 0o700))
	saveAs(filepath.Join(dir, "other", "folder"))
	assert.Equal(t, dialogSaveAs, m.dialog)
	assert.Contains(t, m.saveAsErr, "Save config")
	assert.Equal(t, cfgPath, m.configPath)
	assert.Equal(t, "b", m.bindings["a"].Label)

	// Saving next to another include applies that include.
	saveAs(filepath.Join(dir, "other", "main.toml"))
	assert.NotEqual(t, dialogSaveAs, m.dialog)
	assert.Equal(t, "c", m.bindings["a"].Label)
	assert.FileExists(t, filepath.Join(dir, "other", "main.toml"))

	// A file cannot be used as the parent directory.
	require.Error(t, ui.WriteConfigFile(filepath.Join(cfgPath, "child.toml"), source))
}

func TestModelSaveRetryAfterFailure(t *testing.T) {
	// A directory at the config path makes the first save fail.
	cfgPath := filepath.Join(t.TempDir(), "config.toml")
	require.NoError(t, os.Mkdir(cfgPath, 0o700))
	draft := "[global.remaps]\na = 'b'\n"

	m := mustNewModel(t, cfgPath, "")
	m, _ = updateModel(m, tea.WindowSizeMsg{Width: 120, Height: 48})
	_, ok, _ := m.applyEditedConfig(draft)
	require.True(t, ok)
	assert.Nil(t, m.saveDraft())
	assert.Contains(t, m.configErr, "Save config")

	// Save stays available, both as a button and when quitting.
	_, regions := m.renderLayout()
	assert.NotEqual(t, rectRegion{}, regions.buttons[btnSaveConfig])
	assert.True(t, m.canSaveOnQuit())

	require.NoError(t, os.Remove(cfgPath))
	m, _ = updateModel(m, tea.MouseClickMsg{X: regions.buttons[btnSaveConfig].x1 + 1, Y: regions.buttons[btnSaveConfig].y1, Button: tea.MouseLeft})
	assert.Empty(t, m.configErr)
	assert.False(t, m.draftDirty)
	saved, err := os.ReadFile(cfgPath)
	require.NoError(t, err)
	assert.Equal(t, draft, string(saved))
}

func TestModelLongTextKeepsClickTargets(t *testing.T) {
	dir := filepath.Join(t.TempDir(), strings.Repeat("d", 80))
	require.NoError(t, os.Mkdir(dir, 0o700))
	for _, name := range []string{strings.Repeat("a", 90) + ".toml", "b.toml", "c.toml"} {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), nil, 0o600))
	}
	cfgPath := filepath.Join(dir, "c.toml")
	m := mustNewModel(t, cfgPath, "")
	m, _ = updateModel(m, tea.WindowSizeMsg{Width: 80, Height: 40})
	click := func(label string, startY int) {
		content, _ := m.renderLayout()
		for y, line := range strings.Split(ansi.Strip(content), "\n") {
			if x := strings.Index(line, label); y >= startY && x >= 0 {
				x = ansi.StringWidth(line[:x])
				m, _ = updateModel(m, tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
				return
			}
		}
		t.Fatalf("%q is not on screen", label)
	}

	// Long directories and file names do not shift the rows below them.
	m.openConfigPicker()
	_, regions := m.renderLayout()
	click("b.toml", regions.pickerList.y1)
	assert.Equal(t, filepath.Join(dir, "b.toml"), m.configPath)

	// Neither does a long Save As error.
	_ = m.openSaveAs()
	m.saveAsErr = strings.Repeat("error ", 30)
	click("Cancel", 0)
	assert.NotEqual(t, dialogSaveAs, m.dialog)
}

func TestModelPickerParentFromRelativePath(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	work := filepath.Join(root, "work")
	require.NoError(t, os.MkdirAll(filepath.Join(work, "sub"), 0o700))
	t.Chdir(work)

	for _, tt := range []struct{ configPath, dir string }{
		{"config.toml", work},
		{filepath.Join("sub", "config.toml"), filepath.Join(work, "sub")},
		{filepath.Join("..", "config.toml"), root},
	} {
		m := mustNewModel(t, tt.configPath, "")
		m, _ = updateModel(m, tea.WindowSizeMsg{Width: 120, Height: 48})
		m.openConfigPicker()
		assert.Equal(t, tt.dir, m.picker.Dir())
		m, _ = updateModel(m, keyPress(tea.KeyBackspace))
		assert.Equal(t, filepath.Dir(tt.dir), m.picker.Dir())
	}
}

func TestModelLogFollowsHeight(t *testing.T) {
	m := mustNewModel(t, "", "")
	m, _ = updateModel(m, tea.WindowSizeMsg{Width: 120, Height: 55})
	for range 20 {
		m, _ = updateModel(m, keyPress('a'))
	}
	newest := func() string { return fmt.Sprintf("#%d ", m.events[len(m.events)-1].Seq) }

	// The newest event stays visible when the preview or the window takes rows.
	rows := m.logView.Height()
	for range 4 {
		m, _ = updateModel(m, keyPress(tea.KeyEnter))
		assert.Contains(t, ansi.Strip(m.View().Content), newest())
	}
	assert.Less(t, m.logView.Height(), rows)
	m, _ = updateModel(m, tea.WindowSizeMsg{Width: 120, Height: 30})
	assert.Contains(t, ansi.Strip(m.View().Content), newest())

	// A log scrolled up keeps its position.
	m.logView.SetYOffset(3)
	m, _ = updateModel(m, tea.WindowSizeMsg{Width: 120, Height: 55})
	assert.Equal(t, 3, m.logView.YOffset())
}

func TestModelDelayedOutputOrder(t *testing.T) {
	const source = "global {\n  actions { late: (1ms, send-keys x, send-keys caps) }\n  remaps { f1: @late }\n}\n"
	// The timer fires, but its message has not been handled yet.
	newFired := func() model {
		now := time.Unix(0, 0)
		var fire func()
		notified := 0
		m := mustNewModel(t, "", source)
		m.session = simulator.NewSession(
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
			simulator.WithOnUpdate(func() { notified++ }),
		)
		_ = m.applyUpdate(m.session.SetPreviewKeys(ui.AllPreviewKeys()))
		res := m.session.LoadConfigWithPath(m.configPath, source)
		require.True(t, res.OK, res.Error)
		_ = m.applyUpdate(*res.Update)

		m, _ = updateModel(m, keyPress(tea.KeyF1))
		require.NotNil(t, fire)
		fire()
		require.Equal(t, 1, notified)
		assert.Empty(t, m.textBuf.Text())
		return m
	}

	m, _ := updateModel(newFired(), asyncUpdateMsg{})
	assert.Equal(t, "x", m.textBuf.Text())
	assert.True(t, m.textBuf.CapsLock())

	// Input handled first still comes after the delayed output.
	m, _ = updateModel(newFired(), keyPress('b'))
	m, _ = updateModel(m, asyncUpdateMsg{})
	assert.Equal(t, "xB", m.textBuf.Text())
	assert.True(t, slices.IsSortedFunc(m.events, func(a, b simulator.LogEvent) int {
		return cmp.Compare(a.Seq, b.Seq)
	}))

	// A reset drops the output from before it.
	m = newFired()
	m.resetAfterConfigLoad()
	m, _ = updateModel(m, asyncUpdateMsg{})
	assert.Empty(t, m.textBuf.Text())
	assert.Empty(t, m.events)
}

func TestModelReleaseExpiresFlash(t *testing.T) {
	// Releasing "a" presses the suppressed Shift again, which flashes it.
	newHeld := func() model {
		m := mustNewModel(t, "", "global { remaps { S-a: b } }\n")
		m, _ = updateModel(m, tea.WindowSizeMsg{Width: 120, Height: 48})
		m, _ = updateModel(m, tea.KeyboardEnhancementsMsg{Flags: ansi.KittyReportEventTypes | ansi.KittyReportAllKeysAsEscapeCodes})
		_ = m.toggleLatch("shift")
		return m
	}
	assertExpires := func(m model, cmd tea.Cmd) {
		assert.Contains(t, m.flashOutput, "shift")
		require.NotNil(t, cmd)
		m, _ = updateModel(m, cmd())
		assert.Empty(t, m.flashOutput)
	}

	m := newHeld()
	m, _ = updateModel(m, keyPress('a', tea.ModShift))
	m, cmd := updateModel(m, keyRelease('a'))
	assertExpires(m, cmd)

	m = newHeld()
	_ = m.pressVirtualKey("a")
	m, cmd = updateModel(m, tea.MouseReleaseMsg{Button: tea.MouseLeft})
	assertExpires(m, cmd)
}

func TestResolveEditorCommandWithSpaces(t *testing.T) {
	installed := `C:\Program Files\Vim\gvim.exe`
	lookPath := func(name string) (string, error) {
		if name == installed {
			return name, nil
		}
		return "", exec.ErrNotFound
	}
	for _, tt := range []struct {
		value string
		want  []string
	}{
		{installed, []string{installed}},
		{`"C:\Program Files\VS Code\bin\code.cmd" --wait`, []string{`C:\Program Files\VS Code\bin\code.cmd`, "--wait"}},
		{`'/opt/my editor/edit'  -c "it's fine"`, []string{"/opt/my editor/edit", "-c", "it's fine"}},
	} {
		name, args := ui.ResolveEditorCommand(func(string) string { return tt.value }, lookPath)
		assert.Equal(t, tt.want, append([]string{name}, args...))
	}

	// A value without a command is skipped.
	name, _ := ui.ResolveEditorCommand(func(key string) string {
		return map[string]string{"VISUAL": `""`, "EDITOR": "nano"}[key]
	}, lookPath)
	assert.Equal(t, "nano", name)
}

func TestModelEditorFailureKeepsEdits(t *testing.T) {
	source := "[global.remaps]\na = 'b'\n"
	draft := "[global.remaps]\na = 'c'\n"
	m := mustNewModel(t, filepath.Join(t.TempDir(), "config.toml"), source)
	defer m.cleanupTempFile()
	m, _ = updateModel(m, tea.WindowSizeMsg{Width: 120, Height: 48})
	m.editorCmd = func(string) *exec.Cmd { return exec.Command("true") }
	failed := editorFinishedMsg{err: errors.New("exit 1")}

	// Without edits there is nothing to reopen.
	require.NotNil(t, m.openConfigEditor())
	m, _ = updateModel(m, failed)
	assert.NotEqual(t, dialogEditor, m.dialog)
	assert.Contains(t, m.configErr, "Editor failed")

	// Unapplied edits come back in the TUI editor and still guard quitting.
	_ = m.openTUIEditor()
	m.editorArea.SetValue(draft)
	require.NotNil(t, m.openConfigEditor())
	assert.NotEqual(t, dialogEditor, m.dialog)
	m, _ = updateModel(m, failed)
	assert.Equal(t, dialogEditor, m.dialog)
	assert.Equal(t, draft, m.editorArea.Value())
	assert.Contains(t, m.View().Content, "Editor failed")
	m, cmd := updateModel(m, keyPress('q', tea.ModCtrl))
	assert.Nil(t, cmd)
	assert.True(t, m.quitConfirmOpen)
}

func TestModelSaveAppliesOpenEditor(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "config.toml")
	m := mustNewModel(t, cfgPath, "")
	defer m.cleanupTempFile()
	m, _ = updateModel(m, tea.WindowSizeMsg{Width: 120, Height: 48})
	_, ok, _ := m.applyEditedConfig("[global.remaps]\na = 'b'\n")
	require.True(t, ok)
	clickSave := func() {
		_, regions := m.renderLayout()
		m, _ = updateModel(m, tea.MouseClickMsg{X: regions.buttons[btnSaveConfig].x1 + 1, Y: regions.buttons[btnSaveConfig].y1, Button: tea.MouseLeft})
	}

	// Invalid text is not saved and stays in the editor.
	_ = m.openTUIEditor()
	m.editorArea.SetValue("[global]\nunknown = true\n")
	clickSave()
	assert.Equal(t, dialogEditor, m.dialog)
	assert.Contains(t, m.editorErr, "unknown")
	assert.NoFileExists(t, cfgPath)

	// Valid text is applied and saved instead of the earlier draft.
	latest := "[global.remaps]\na = 'c'\n"
	m.editorArea.SetValue(latest)
	clickSave()
	assert.NotEqual(t, dialogEditor, m.dialog)
	saved, err := os.ReadFile(cfgPath)
	require.NoError(t, err)
	assert.Equal(t, latest, string(saved))
}

func TestModelEditorReturnsBeforeEditing(t *testing.T) {
	source := "[global.remaps]\na = 'b'\n"
	m := mustNewModel(t, filepath.Join(t.TempDir(), "config.toml"), source)
	defer m.cleanupTempFile()
	m, _ = updateModel(m, tea.WindowSizeMsg{Width: 120, Height: 48})
	m.editorCmd = func(string) *exec.Cmd { return exec.Command("true") }

	// The hint outlives the timer of an earlier notice.
	_ = m.showNotice("earlier")
	earlier := noticeExpireMsg{seq: m.noticeSeq}
	require.NotNil(t, m.openConfigEditor())
	tempPath := m.tempConfigPath
	m, _ = updateModel(m, editorFinishedMsg{})
	m, _ = updateModel(m, earlier)
	assert.Contains(t, m.View().Content, "code --wait")
	assert.False(t, m.draftDirty)

	// Changes saved later are picked up from the same file.
	require.NoError(t, os.WriteFile(tempPath, []byte("[global.remaps]\na = 'c'\n"), 0o600))
	require.NotNil(t, m.openConfigEditor())
	assert.Equal(t, tempPath, m.tempConfigPath)
	assert.Empty(t, m.statusNotice)
	m, _ = updateModel(m, editorFinishedMsg{})
	assert.True(t, m.draftDirty)
	assert.Equal(t, "c", m.bindings["a"].Label)
}

func TestModelSaveWarnsAboutDiskChanges(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "config.toml")
	write := func(source string) {
		require.NoError(t, os.WriteFile(cfgPath, []byte(source), 0o600))
	}
	assertDisk := func(want string) {
		t.Helper()
		data, err := os.ReadFile(cfgPath)
		require.NoError(t, err)
		assert.Equal(t, want, string(data))
	}
	write("# v1\n")
	m := mustNewModel(t, cfgPath, "# v1\n")
	m, _ = updateModel(m, tea.WindowSizeMsg{Width: 120, Height: 48})
	edit := func(source string) {
		_, ok, _ := m.applyEditedConfig(source)
		require.True(t, ok)
	}

	// Each new version on disk is reported once before it is overwritten.
	edit("# mine\n")
	for _, theirs := range []string{"# theirs\n", "# theirs 2\n"} {
		write(theirs)
		assert.Nil(t, m.saveDraft())
		assert.Contains(t, m.configErr, "changed on disk")
		assertDisk(theirs)
	}
	assert.NotNil(t, m.saveDraft())
	assertDisk("# mine\n")

	// Save & Quit stays open for the warning, then saves and quits.
	edit("# mine 2\n")
	write("# theirs\n")
	m, _ = updateModel(m, keyPress('q', tea.ModCtrl))
	m, cmd := updateModel(m, keyPress('s'))
	assert.Nil(t, cmd)
	assert.False(t, m.quitConfirmOpen)
	assertDisk("# theirs\n")
	m, _ = updateModel(m, keyPress('q', tea.ModCtrl))
	m, cmd = updateModel(m, keyPress('s'))
	require.NotNil(t, cmd)
	assert.IsType(t, tea.QuitMsg{}, cmd())
	assertDisk("# mine 2\n")
	m.quitConfirmOpen = false

	// Save As to the current file warns too.
	write("# theirs\n")
	_ = m.openSaveAs()
	m.saveAsInput.SetValue(cfgPath)
	m, _ = updateModel(m, keyPress(tea.KeyEnter))
	assert.Contains(t, m.saveAsErr, "changed on disk")
	m, _ = updateModel(m, keyPress(tea.KeyEnter))
	assert.NotEqual(t, dialogSaveAs, m.dialog)

	// A deleted file is simply written again.
	edit("# mine 3\n")
	require.NoError(t, os.Remove(cfgPath))
	assert.NotNil(t, m.saveDraft())
	assertDisk("# mine 3\n")

	// Truncating the file to empty still warns once before overwriting.
	edit("# mine 4\n")
	write("")
	assert.Nil(t, m.saveDraft())
	assert.Contains(t, m.configErr, "changed on disk")
	assertDisk("")
	assert.NotNil(t, m.saveDraft())
	assertDisk("# mine 4\n")
}

func TestModelSaveAsExpandsHome(t *testing.T) {
	home, work := t.TempDir(), t.TempDir()
	t.Chdir(work)
	homeEnv := "HOME"
	if runtime.GOOS == "windows" {
		homeEnv = "USERPROFILE"
	}
	t.Setenv(homeEnv, home)
	existing := filepath.Join(home, "existing.dvk")
	require.NoError(t, os.WriteFile(existing, []byte("// theirs\n"), 0o600))

	m := mustNewModel(t, "", "")
	saveAs := func(path string) {
		_ = m.openSaveAs()
		m.saveAsInput.SetValue(path)
		_ = m.confirmSaveAs()
	}
	saveAs("~/new.dvk")
	assert.NotEqual(t, dialogSaveAs, m.dialog)
	assert.FileExists(t, filepath.Join(home, "new.dvk"))
	assert.NoDirExists(t, filepath.Join(work, "~"))

	// Existing files in the home directory still need confirmation.
	saveAs("~/existing.dvk")
	assert.Contains(t, m.saveAsErr, "already exists")

	// "~" is only special as the whole first directory name.
	saveAs("~backup.dvk")
	assert.FileExists(t, filepath.Join(work, "~backup.dvk"))

	t.Setenv(homeEnv, "")
	saveAs("~/lost.dvk")
	assert.Equal(t, dialogSaveAs, m.dialog)
	assert.Contains(t, m.saveAsErr, "Save config")
	assert.NoDirExists(t, filepath.Join(work, "~"))
}

func TestModelRevertReportsLoadError(t *testing.T) {
	dir := t.TempDir()
	included := filepath.Join(dir, "included.toml")
	require.NoError(t, os.WriteFile(included, []byte("[global.remaps]\na = 'b'\n"), 0o600))
	source := "include = ['included.toml']\n"
	m := mustNewModel(t, filepath.Join(dir, "config.toml"), source)
	_, ok, _ := m.applyEditedConfig("[global.remaps]\na = 'c'\n")
	require.True(t, ok)

	// Going back to the saved text fails while its include is missing.
	require.NoError(t, os.Remove(included))
	_ = m.openTUIEditor()
	m.editorArea.SetValue(source)
	m.applyTUIEditor()
	assert.Equal(t, dialogEditor, m.dialog)
	assert.Contains(t, m.editorErr, "does not exist")
	assert.True(t, m.draftDirty)
	assert.Equal(t, "c", m.bindings["a"].Label)

	// It works again once the include is back.
	require.NoError(t, os.WriteFile(included, []byte("[global.remaps]\na = 'b'\n"), 0o600))
	m.applyTUIEditor()
	assert.NotEqual(t, dialogEditor, m.dialog)
	assert.False(t, m.draftDirty)
	assert.Equal(t, "b", m.bindings["a"].Label)
}

func TestModelDialogsFitTerminal(t *testing.T) {
	dir := filepath.Join(t.TempDir(), strings.Repeat("nested-", 16))
	require.NoError(t, os.Mkdir(dir, 0o700))
	invalid := "[global]\nunknown = true\n"
	for i := range 80 {
		require.NoError(t, os.WriteFile(filepath.Join(dir, fmt.Sprintf("%02d.toml", i)), []byte(invalid), 0o600))
	}
	for _, size := range [][2]int{{80, 24}, {120, 30}, {120, 40}, {120, 60}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			m := mustNewModel(t, filepath.Join(dir, "config.toml"), "")
			m, _ = updateModel(m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			assertFits := func(want string) {
				t.Helper()
				content, _ := m.renderLayout()
				assert.Equal(t, size[1], lipgloss.Height(content))
				assert.Contains(t, ansi.Strip(content), want)
			}

			// The error of a file selected at the bottom keeps that file visible.
			m.openConfigPicker()
			for range 79 {
				m, _ = updateModel(m, keyPress(tea.KeyDown))
			}
			assertFits("79.toml")
			m, _ = updateModel(m, keyPress(tea.KeyEnter))
			assert.Contains(t, m.pickerErr, "unknown")
			assertFits("unknown")
			assertFits("79.toml")

			// Rows can still be clicked below the error.
			_, regions := m.renderLayout()
			m, _ = updateModel(m, tea.MouseMotionMsg{X: regions.pickerList.x1, Y: regions.pickerList.y1})
			content, _ := m.renderLayout()
			row := ansi.Strip(strings.Split(content, "\n")[regions.pickerList.y1])
			assert.Contains(t, row, filepath.Base(m.picker.HighlightedPath()))
			m, _ = updateModel(m, keyPress(tea.KeyEscape))

			_ = m.openTUIEditor()
			m.editorArea.SetValue(invalid)
			assertFits("unknown = true")
			m, _ = updateModel(m, keyPress('s', tea.ModCtrl))
			assert.NotEmpty(t, m.editorErr)
			assertFits("unsupported")
			assertFits("unknown = true")
		})
	}
}

func TestModelExternalEditorKeepsSimulatorActive(t *testing.T) {
	source := "[global.remaps]\na = 'b'\n"
	m := mustNewModel(t, filepath.Join(t.TempDir(), "config.toml"), source)
	defer m.cleanupTempFile()

	testBinary, err := os.Executable()
	require.NoError(t, err)
	binary, err := os.ReadFile(testBinary)
	require.NoError(t, err)
	guiEditor := filepath.Join(t.TempDir(), "code.exe")
	require.NoError(t, os.WriteFile(guiEditor, binary, 0o700))
	m.editorCmd = func(string) *exec.Cmd {
		return exec.CommandContext(t.Context(), guiEditor, "-test.run=^$")
	}
	launch := m.openConfigEditor()
	require.NotNil(t, launch)
	assert.True(t, m.externalEditorRunning)

	m, _ = updateModel(m, keyPress('a'))
	assert.Equal(t, "b", m.textBuf.Text())
	require.NotNil(t, m.openConfigEditor())
	assert.Equal(t, editorRunningNotice, m.statusNotice)
	require.NotNil(t, m.openTUIEditor())
	assert.NotEqual(t, dialogEditor, m.dialog)
	require.NotNil(t, m.requestConfigPicker())
	assert.NotEqual(t, dialogPicker, m.dialog)
	require.NotNil(t, m.openSaveAs())
	assert.NotEqual(t, dialogSaveAs, m.dialog)
	require.NotNil(t, m.saveDraft())
	require.NotNil(t, m.saveAndContinue())

	draft := "[global.remaps]\na = 'c'\n"
	require.NoError(t, os.WriteFile(m.tempConfigPath, []byte(draft), 0o600))
	msg, ok := launch().(editorFinishedMsg)
	require.True(t, ok)
	require.NoError(t, msg.err)
	m, _ = updateModel(m, msg)
	assert.False(t, m.externalEditorRunning)
	assert.Equal(t, "c", m.bindings["a"].Label)

	m.editorCmd = func(string) *exec.Cmd {
		return &exec.Cmd{Path: "vim"}
	}
	require.NotNil(t, m.openConfigEditor())
	assert.False(t, m.externalEditorRunning)
}

func TestIsGUIEditor(t *testing.T) {
	for _, path := range []string{"code", "/usr/bin/code", "Code.cmd", "notepad.exe", "notepad++.exe"} {
		assert.True(t, ui.IsGUIEditor(&exec.Cmd{Path: path}), path)
	}
	// Unknown editors and wrappers get the terminal.
	for _, path := range []string{"vim", "vim.basic", "mg", "emacs", "env", "code-wrapper"} {
		assert.False(t, ui.IsGUIEditor(&exec.Cmd{Path: path}), path)
	}
}

func TestModelReleasesHeldKeysOnBlur(t *testing.T) {
	m := mustNewModel(t, "", "")
	m, _ = updateModel(m, tea.WindowSizeMsg{Width: 120, Height: 48})
	m, _ = updateModel(m, tea.KeyboardEnhancementsMsg{Flags: ansi.KittyReportEventTypes | ansi.KittyReportAllKeysAsEscapeCodes})
	assert.True(t, m.View().ReportFocus)
	_ = m.toggleLatch("b")

	// The release of Alt+Tab goes to the other window.
	m, _ = updateModel(m, keyPress(tea.KeyLeftAlt, tea.ModAlt))
	assert.True(t, m.physicalPressed["alt"])
	m, _ = updateModel(m, tea.BlurMsg{})
	assert.Equal(t, map[string]bool{"b": true}, m.physicalPressed)
	m, _ = updateModel(m, tea.FocusMsg{})
	m, _ = updateModel(m, keyPress('a'))
	assert.Equal(t, "ba", m.textBuf.Text())
}

func TestModelKeyboardLayout(t *testing.T) {
	const source = "global {\n  remaps {\n    quote: -\n    ;: s\n    1: b\n    y: c\n    q: d\n  }\n}\n"
	for _, tc := range []struct {
		name   string
		key    tea.Key
		layout string
		want   string
	}{
		{name: "US colon", key: tea.Key{Code: ':'}, want: "S"},
		{name: "JIS colon", key: tea.Key{Code: ':'}, layout: "jis", want: "-"},
		{name: "JIS colon with base code", key: tea.Key{Code: ':', BaseCode: ';'}, layout: "jis", want: "-"},
		{name: "JIS shifted colon", key: tea.Key{Code: '*'}, layout: "jis", want: "="},
		{name: "JIS semicolon", key: tea.Key{Code: ';'}, layout: "jis", want: "s"},
		{name: "JIS letter", key: tea.Key{Code: 'a'}, layout: "jis", want: "a"},
		{name: "German Z", key: tea.Key{Code: 'z'}, layout: "de", want: "c"},
		{name: "German shifted Z", key: tea.Key{Code: 'Z'}, layout: "de", want: "C"},
		{name: "French ampersand", key: tea.Key{Code: '&'}, layout: "fr", want: "b"},
		{name: "French shifted digit", key: tea.Key{Code: '1'}, layout: "fr", want: "B"},
		{name: "French A", key: tea.Key{Code: 'a'}, layout: "fr", want: "d"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := mustNewModel(t, "", source)
			if tc.layout != "" {
				layout, err := ui.LookupKeyboardLayout(tc.layout)
				require.NoError(t, err)
				m.keyboardLayout = layout
			}
			m, _ = updateModel(m, tea.KeyPressMsg(tc.key))
			assert.Equal(t, tc.want, m.textBuf.Text())
		})
	}
}

func TestModelUsesPhysicalKeyPosition(t *testing.T) {
	m := mustNewModel(t, "", "")
	m, _ = updateModel(m, tea.WindowSizeMsg{Width: 120, Height: 48})
	m, _ = updateModel(m, tea.KeyboardEnhancementsMsg{Flags: ansi.KittyReportEventTypes | ansi.KittyReportAllKeysAsEscapeCodes | ansi.KittyReportAlternateKeys})
	assert.True(t, m.View().KeyboardEnhancements.ReportAlternateKeys)

	// AZERTY "&" and "é", and JIS "@", sit on US "1", "2", and "[".
	for _, key := range []tea.KeyPressMsg{{Code: '&', BaseCode: '1'}, {Code: 'é', BaseCode: '2'}, {Code: '@', BaseCode: '['}} {
		m, _ = updateModel(m, key)
	}
	assert.Equal(t, map[string]bool{"1": true, "2": true, "[": true}, m.physicalPressed)

	// Shortcuts follow the key label: AZERTY Ctrl+A sits on US "q".
	m, cmd := updateModel(m, tea.KeyPressMsg{Code: 'a', BaseCode: 'q', Mod: tea.ModCtrl})
	assert.True(t, m.physicalPressed["q"])
	if cmd != nil {
		assert.NotEqual(t, tea.QuitMsg{}, cmd())
	}

	_ = m.openTUIEditor()
	assert.False(t, m.View().KeyboardEnhancements.ReportAlternateKeys)
}

func TestNumpadWithoutNumLock(t *testing.T) {
	var layout ui.KeyboardLayout
	for code, want := range map[rune]string{
		tea.KeyKpInsert: "kp0",
		tea.KeyKpEnd:    "kp1",
		tea.KeyKpDown:   "kp2",
		tea.KeyKpPgDown: "kp3",
		tea.KeyKpLeft:   "kp4",
		tea.KeyKpBegin:  "kp5",
		tea.KeyKpRight:  "kp6",
		tea.KeyKpHome:   "kp7",
		tea.KeyKpUp:     "kp8",
		tea.KeyKpPgUp:   "kp9",
		tea.KeyKpDelete: "kp.",
	} {
		name, _, ok := teaKeyToName(tea.Key{Code: code}, layout)
		assert.True(t, ok)
		assert.Equal(t, want, name)
	}
}

func TestModelQuitWhileEditorRuns(t *testing.T) {
	m := mustNewModel(t, filepath.Join(t.TempDir(), "config.toml"), "")
	defer m.cleanupTempFile()
	m, _ = updateModel(m, tea.WindowSizeMsg{Width: 120, Height: 48})
	m.editorCmd = func(string) *exec.Cmd { return &exec.Cmd{Path: "code"} }
	_ = m.openTUIEditor()
	m.editorArea.SetValue("[global.remaps]\na = 'b'\n")
	require.NotNil(t, m.openConfigEditor())
	require.True(t, m.externalEditorRunning)

	// Quitting asks first, without offering to save text the editor still holds.
	m, cmd := updateModel(m, keyPress('q', tea.ModCtrl))
	assert.Nil(t, cmd)
	assert.True(t, m.quitConfirmOpen)
	rendered := m.View().Content
	assert.Contains(t, rendered, "external editor is still open")
	assert.NotContains(t, rendered, "Save & Quit")
	_, cmd = updateModel(m, keyPress('d'))
	require.NotNil(t, cmd)
	assert.IsType(t, tea.QuitMsg{}, cmd())

	// Once the editor closes, its changes can be saved from the same prompt.
	m, _ = updateModel(m, editorFinishedMsg{})
	assert.True(t, m.quitConfirmOpen)
	assert.Contains(t, m.View().Content, "Save & Quit")
}

func TestModelPickerReturnsToParent(t *testing.T) {
	// The long name wraps the directory line, which resizes the list.
	root := t.TempDir()
	child := filepath.Join(root, "25-"+strings.Repeat("d", 60))
	for i := range 40 {
		require.NoError(t, os.WriteFile(filepath.Join(root, fmt.Sprintf("%02d.toml", i)), nil, 0o600))
	}
	for i := range 30 {
		require.NoError(t, os.Mkdir(filepath.Join(root, fmt.Sprintf("%02d-dir", i)), 0o700))
	}
	require.NoError(t, os.Mkdir(child, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(child, "x.toml"), nil, 0o600))

	m := mustNewModel(t, filepath.Join(root, "config.toml"), "")
	m, _ = updateModel(m, tea.WindowSizeMsg{Width: 80, Height: 24})
	m.openConfigPicker()
	for range 100 {
		if m.picker.HighlightedPath() == child {
			break
		}
		m, _ = updateModel(m, keyPress(tea.KeyDown))
	}
	require.Equal(t, child, m.picker.HighlightedPath())

	m, _ = updateModel(m, keyPress(tea.KeyEnter))
	assert.Equal(t, filepath.Join(child, "x.toml"), m.picker.HighlightedPath())

	// Going back must not hang while the parent is loading, and shows the old selection.
	m, _ = updateModel(m, keyPress(tea.KeyBackspace))
	assert.Equal(t, child, m.picker.HighlightedPath())
	assert.GreaterOrEqual(t, m.picker.CursorRow(), 0)
	content, _ := m.renderLayout()
	assert.Equal(t, 24, lipgloss.Height(content))
}

func TestWriteConfigFileReplacesSafely(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target.toml")
	require.NoError(t, os.WriteFile(target, []byte("old"), 0o600))
	assertTarget := func(want string) {
		t.Helper()
		data, err := os.ReadFile(target)
		require.NoError(t, err)
		assert.Equal(t, want, string(data))
		leftovers, err := filepath.Glob(filepath.Join(dir, ".*.tmp"))
		require.NoError(t, err)
		assert.Empty(t, leftovers)
	}

	require.NoError(t, ui.WriteConfigFile(target, "new"))
	assertTarget("new")

	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("needs Unix permissions and symlinks")
	}
	info, err := os.Stat(target)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())

	// A symlink keeps pointing to the replaced file.
	link := filepath.Join(dir, "link.toml")
	require.NoError(t, os.Symlink("target.toml", link))
	require.NoError(t, ui.WriteConfigFile(link, "linked"))
	assertTarget("linked")
	destination, err := os.Readlink(link)
	require.NoError(t, err)
	assert.Equal(t, "target.toml", destination)

	// Failed saves keep the old content.
	require.NoError(t, os.Chmod(target, 0o400))
	require.Error(t, ui.WriteConfigFile(target, "read-only file"))
	assertTarget("linked")
	require.NoError(t, os.Chmod(target, 0o600))
	require.NoError(t, os.Chmod(dir, 0o500))       //nolint:gosec // directories need the execute bit
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) }) //nolint:gosec // directories need the execute bit
	require.Error(t, ui.WriteConfigFile(target, "read-only directory"))
	assertTarget("linked")
}

func TestModelCancelDropsRejectedEdit(t *testing.T) {
	source := "[global.remaps]\na = 'b'\n"
	configBtn := func(r uiRegions) rectRegion { return r.buttons[btnConfig] }
	cancelBtn := func(r uiRegions) rectRegion { return r.buttons[btnEditorCancel] }
	click := func(m model, region func(uiRegions) rectRegion) model {
		_, regions := m.renderLayout()
		r := region(regions)
		m, _ = updateModel(m, tea.MouseClickMsg{X: r.x1 + 1, Y: r.y1, Button: tea.MouseLeft})
		return m
	}
	for name, cancel := range map[string]func(model) model{
		"escape": func(m model) model {
			m, _ = updateModel(m, keyPress(tea.KeyEscape))
			return m
		},
		"button": func(m model) model { return click(m, cancelBtn) },
		"discard and open": func(m model) model {
			m, _ = updateModel(click(m, configBtn), keyPress('d'))
			m, _ = updateModel(m, keyPress(tea.KeyEscape))
			return m
		},
	} {
		t.Run(name, func(t *testing.T) {
			m := mustNewModel(t, filepath.Join(t.TempDir(), "config.toml"), source)
			defer m.cleanupTempFile()
			m, _ = updateModel(m, tea.WindowSizeMsg{Width: 120, Height: 48})
			m.editorCmd = func(string) *exec.Cmd { return exec.Command("true") }
			require.NotNil(t, m.openConfigEditor())
			tempPath := m.tempConfigPath
			require.NoError(t, os.WriteFile(tempPath, []byte("bad =\n"), 0o600))
			m, _ = updateModel(m, editorFinishedMsg{})
			require.Equal(t, "bad =\n", m.editorArea.Value())

			m = cancel(m)
			assert.NotEqual(t, dialogEditor, m.dialog)
			assert.NoFileExists(t, tempPath)
			_ = m.openTUIEditor()
			assert.Equal(t, source, m.editorArea.Value())
		})
	}
}

func TestModelTUIEditorKeepsTabsOfUneditedLines(t *testing.T) {
	source := "global {\r\n  remaps {\r\n    a:\tb\r\n    c:\td\r\n  }\r\n}\r\n"
	m := mustNewModel(t, "", source)
	_ = m.openTUIEditor()
	m.editorArea.SetValue("// new\n" + strings.Replace(m.editorArea.Value(), "d", "e", 1))
	m.applyTUIEditor()
	require.Empty(t, m.editorErr)
	assert.Equal(t, "// new\r\nglobal {\r\n  remaps {\r\n    a:\tb\r\n    c:    e\r\n  }\r\n}\r\n", m.configSource)
}

func TestRestoreLines(t *testing.T) {
	for _, tt := range []struct{ name, edited, displayed, original, want string }{
		{"moved", "b\n    a", "    a\nb", "\ta\nb", "b\n\ta"},
		{"copied", "    a\n    a", "    a", "\ta", "\ta\n\ta"},
		{"tabs and spaces", "    a\n    a\nb", "    a\n    a", "\ta\n    a", "\ta\n    a\nb"},
		{"different line count", "    a\nb", "    a\nb\n", "\ta", "    a\nb"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, restoreLines(tt.edited, tt.displayed, tt.original))
		})
	}
}

func TestModelApplyReloadsIncludes(t *testing.T) {
	dir := t.TempDir()
	writeInclude := func(source string) {
		t.Helper()
		require.NoError(t, os.WriteFile(filepath.Join(dir, "i.toml"), []byte(source), 0o600))
	}
	writeInclude("[global.remaps]\na = 'b'\n")
	m := mustNewModel(t, filepath.Join(dir, "config.toml"), "include = ['i.toml']\n")
	defer m.cleanupTempFile()

	writeInclude("[global.remaps]\na = 'c'\n")
	_ = m.openTUIEditor()
	m.applyTUIEditor()
	assert.NotEqual(t, dialogEditor, m.dialog)
	assert.False(t, m.hasUnsavedChanges())
	assert.Equal(t, "c", m.bindings["a"].Label)

	// A broken include is reported and the last working mapping stays.
	writeInclude("bad =")
	_ = m.openTUIEditor()
	m.applyTUIEditor()
	assert.Equal(t, dialogEditor, m.dialog)
	assert.NotEmpty(t, m.editorErr)
	assert.Equal(t, "c", m.bindings["a"].Label)
}

func TestModelPickerUnreadableDirectory(t *testing.T) {
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("needs Unix permissions")
	}
	chmod := func(path string, mode os.FileMode) {
		t.Helper()
		require.NoError(t, os.Chmod(path, mode))
	}
	root := filepath.Join(t.TempDir(), "root")
	child, locked := filepath.Join(root, "child"), filepath.Join(root, "locked")
	require.NoError(t, os.MkdirAll(child, 0o700))
	require.NoError(t, os.Mkdir(locked, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(child, "x.toml"), nil, 0o600))
	chmod(locked, 0)
	t.Cleanup(func() {
		_ = os.Chmod(root, 0o700)   //nolint:gosec // directories need the execute bit
		_ = os.Chmod(locked, 0o700) //nolint:gosec // directories need the execute bit
	})

	open := func(dir string) model {
		m := mustNewModel(t, filepath.Join(dir, "config.toml"), "")
		m, _ = updateModel(m, tea.WindowSizeMsg{Width: 120, Height: 40})
		m.openConfigPicker()
		return m
	}
	press := func(m model, code rune) model {
		m, _ = updateModel(m, keyPress(code))
		return m
	}

	// Entering by key or click stays on the locked directory's row.
	m := press(open(root), tea.KeyDown)
	require.Equal(t, locked, m.picker.HighlightedPath())
	m = press(m, tea.KeyEnter)
	assert.Equal(t, locked, m.picker.HighlightedPath())
	assert.Contains(t, m.View().Content, "permission denied")
	m.pickerErr = ""
	m.handlePickerClick(1)
	assert.Equal(t, locked, m.picker.HighlightedPath())
	assert.NotEmpty(t, m.pickerErr)

	// A readable directory clears the error.
	m = press(press(m, tea.KeyUp), tea.KeyEnter)
	assert.Equal(t, filepath.Join(child, "x.toml"), m.picker.HighlightedPath())
	assert.Empty(t, m.pickerErr)

	// The execute bit alone lets the child open but not list its parent.
	chmod(root, 0o100)
	m = press(m, tea.KeyBackspace)
	assert.Equal(t, filepath.Join(child, "x.toml"), m.picker.HighlightedPath())
	assert.NotEmpty(t, m.pickerErr)
	chmod(root, 0o700)
	m = press(m, tea.KeyBackspace)
	assert.Equal(t, child, m.picker.HighlightedPath())
	assert.Empty(t, m.pickerErr)

	// Starting in a locked directory shows the error and can go up.
	m = open(locked)
	assert.Empty(t, m.picker.HighlightedPath())
	assert.NotEmpty(t, m.pickerErr)
	m = press(m, tea.KeyBackspace)
	assert.Equal(t, root, m.picker.Dir())
	assert.Empty(t, m.pickerErr)
}

func TestModelIgnoresReleaseWithoutPress(t *testing.T) {
	m := mustNewModel(t, "", "")
	defer m.cleanupTempFile()
	m, _ = updateModel(m, tea.WindowSizeMsg{Width: 120, Height: 48})
	m, _ = updateModel(m, tea.KeyboardEnhancementsMsg{Flags: ansi.KittyReportEventTypes | ansi.KittyReportAllKeysAsEscapeCodes})

	// The editor takes the press that closes it.
	_ = m.openTUIEditor()
	m, _ = updateModel(m, keyPress(tea.KeyEscape))
	require.NotEqual(t, dialogEditor, m.dialog)
	m, _ = updateModel(m, keyRelease(tea.KeyEscape))
	assert.Empty(t, m.events)

	m, _ = updateModel(m, keyPress('a'))
	m, _ = updateModel(m, keyRelease('a'))
	assert.Empty(t, m.physicalPressed)
	count := len(m.events)
	m, _ = updateModel(m, keyRelease('a'))
	assert.Len(t, m.events, count)
}

func TestModelCapsLockTogglesOncePerPress(t *testing.T) {
	for name, tt := range map[string]struct {
		source string
		key    rune
	}{
		"physical": {"", tea.KeyCapsLock},
		"remapped": {"global { remaps { a: caps } }\n", 'a'},
	} {
		t.Run(name, func(t *testing.T) {
			m := mustNewModel(t, "", tt.source)
			m, _ = updateModel(m, tea.KeyboardEnhancementsMsg{Flags: ansi.KittyReportEventTypes | ansi.KittyReportAllKeysAsEscapeCodes})
			for _, want := range []bool{true, false} {
				m, _ = updateModel(m, keyPress(tt.key))
				m, _ = updateModel(m, tea.KeyPressMsg{Code: tt.key, IsRepeat: true})
				m, _ = updateModel(m, keyRelease(tt.key))
				assert.Equal(t, want, m.textBuf.CapsLock())
			}
		})
	}
}

func TestModelOutputKeyboardLayout(t *testing.T) {
	const source = "global { remaps { f1: quote, f2: 1, f3: y, f4: 0 } }\n"
	for _, tc := range []struct {
		name   string
		layout string
		key    rune
		mod    tea.KeyMod
		caps   bool
		want   string
	}{
		{name: "US quote", layout: "us", key: tea.KeyF1, want: "'"},
		{name: "JIS quote", layout: "jis", key: tea.KeyF1, want: ":"},
		{name: "JIS shifted quote", layout: "jis", key: tea.KeyF1, mod: tea.ModShift, want: "*"},
		{name: "JIS shifted zero", layout: "jis", key: tea.KeyF4, mod: tea.ModShift},
		{name: "German quote", layout: "de", key: tea.KeyF1, want: "ä"},
		{name: "German caps quote", layout: "de", key: tea.KeyF1, caps: true, want: "Ä"},
		{name: "German shifted caps quote", layout: "de", key: tea.KeyF1, mod: tea.ModShift, caps: true, want: "ä"},
		{name: "German Y position", layout: "de", key: tea.KeyF3, want: "z"},
		{name: "French one", layout: "fr", key: tea.KeyF2, want: "&"},
		{name: "French shifted one", layout: "fr", key: tea.KeyF2, mod: tea.ModShift, want: "1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := mustNewModel(t, "", source)
			layout, err := ui.LookupKeyboardLayout(tc.layout)
			require.NoError(t, err)
			m.keyboardLayout = layout
			if tc.caps {
				m.textBuf.ApplyOutputKey(ui.KeyCaps, nil, m.keyboardLayout)
			}
			m, _ = updateModel(m, keyPress(tc.key, tc.mod))
			assert.Equal(t, tc.want, m.textBuf.Text())
		})
	}
}

func TestTextBufferEditsMultibyteOutput(t *testing.T) {
	layout, err := ui.LookupKeyboardLayout("fr")
	require.NoError(t, err)
	var buf ui.TextBuffer
	buf.ApplyOutputKey("2", nil, layout)
	buf.ApplyOutputKey("7", nil, layout)
	buf.ApplyOutputKey("9", nil, layout)
	assert.Equal(t, "éèç", buf.Text())

	buf.ApplyOutputKey(ui.KeyLeft, nil, layout)
	assert.Equal(t, len("éè"), buf.Cursor())
	buf.ApplyOutputKey(ui.KeyBspc, nil, layout)
	assert.Equal(t, "éç", buf.Text())
	buf.ApplyOutputKey(ui.KeyRight, nil, layout)
	assert.Equal(t, len("éç"), buf.Cursor())
	buf.ApplyOutputKey(ui.KeyLeft, nil, layout)
	buf.ApplyOutputKey(ui.KeyDel, nil, layout)
	assert.Equal(t, "é", buf.Text())
	assert.Equal(t, len("é"), buf.Cursor())
}

func TestModelUnicodeOutput(t *testing.T) {
	for _, text := range []string{"é", "e\u0301", "😀", "1️⃣", "👨\u200d👩\u200d👧"} {
		t.Run(text, func(t *testing.T) {
			m := mustNewModel(t, "", fmt.Sprintf("global { remaps { a: unicode %q } }\n", "x"+text))
			m, _ = updateModel(m, keyPress('a'))
			assert.Equal(t, "x"+text, m.textBuf.Text())
			event := m.events[slices.IndexFunc(m.events, func(ev simulator.LogEvent) bool { return ev.Text != "" })]
			assert.Contains(t, m.formatLogEvent(event), "x"+text+" text")

			edit := func(keyName string) { m.textBuf.ApplyOutputKey(keyName, nil, m.keyboardLayout) }
			edit(ui.KeyLeft)
			assert.Equal(t, 1, m.textBuf.Cursor())
			edit(ui.KeyRight)
			assert.Equal(t, len("x"+text), m.textBuf.Cursor())
			edit(ui.KeyLeft)
			edit(ui.KeyDel)
			assert.Equal(t, "x", m.textBuf.Text())
			m.textBuf.Insert(text)
			edit(ui.KeyBspc)
			assert.Equal(t, "x", m.textBuf.Text())
			assert.Equal(t, 1, m.textBuf.Cursor())
		})
	}
}

func TestModelPreviewShowsTypedCharacters(t *testing.T) {
	for _, name := range []string{"us", "jis", "de", "fr"} {
		t.Run(name, func(t *testing.T) {
			m := mustNewModel(t, "", "")
			layout, err := ui.LookupKeyboardLayout(name)
			require.NoError(t, err)
			m.keyboardLayout = layout
			for _, char := range layout.InputRunes() {
				m.textBuf.Clear()
				m, _ = updateModel(m, keyPress(char))
				assert.Equal(t, string(char), m.textBuf.Text())
			}
		})
	}
}

func TestModelKeyboardFitsWidth(t *testing.T) {
	m := mustNewModel(t, "", "")
	for width := 30; width <= 130; width++ {
		m, _ = updateModel(m, tea.WindowSizeMsg{Width: width, Height: 40})
		content, regions := m.renderLayout()
		assert.LessOrEqual(t, lipgloss.Height(content), 40, "width %d", width)
		if width < minKeyboardCols+panelFrameCols {
			assert.Empty(t, regions.keyHitboxes)
			assert.Contains(t, content, "Widen")
			continue
		}
		require.NotEmpty(t, regions.keyHitboxes)
		lines := strings.Split(ansi.Strip(content), "\n")
		for _, hitbox := range regions.keyHitboxes {
			if len(hitbox.keyName) != 1 || hitbox.keyName < "a" || hitbox.keyName > "z" {
				continue
			}
			var drawn strings.Builder
			for y := hitbox.y1; y < hitbox.y2; y++ {
				drawn.WriteString(ansi.Cut(lines[regions.keyboardY+y], regions.keyboardX+hitbox.x1, regions.keyboardX+hitbox.x2))
			}
			assert.Contains(t, drawn.String(), strings.ToUpper(hitbox.keyName), "width %d", width)
		}
	}
}

func TestConfigPickerUnit(t *testing.T) {
	root := t.TempDir()
	emptyDir := filepath.Join(root, "01-empty")
	subDir := filepath.Join(root, "02-sub")
	require.NoError(t, os.MkdirAll(emptyDir, 0o700))
	require.NoError(t, os.MkdirAll(subDir, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(root, ".hidden.toml"), nil, 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(root, "03-notes.txt"), nil, 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(root, "04-cfg.toml"), []byte("[global.remaps]\na='b'\n"), 0o600))
	linkDir := filepath.Join(root, "05-link")
	if err := os.Symlink(subDir, linkDir); err != nil {
		t.Logf("skip symlink check: %v", err)
	}

	p, err := ui.NewConfigPicker(filepath.Join(root, "missing.toml"))
	require.NoError(t, err)
	p.SetHeight(2)
	// Hidden files are skipped; entries are sorted: 01-empty, 02-sub, 03-notes.txt, 04-cfg.toml (, 05-link).
	for _, entry := range p.Entries() {
		assert.False(t, strings.HasPrefix(entry.Name, "."))
	}

	// Render with selected disabled file and selected/unselected dirs and toml files.
	p.MoveToBottom()
	rendered := renderPickerView(p, 40, newUIStyles())
	assert.NotEmpty(t, rendered)

	p.SetHeight(2)
	assert.GreaterOrEqual(t, p.CursorRow(), 0)

	// Non-.toml file cannot be selected, and l on .toml does not select it.
	p.MoveToTop()
	p.Move(2) // 03-notes.txt
	assert.Contains(t, renderPickerView(p, 40, newUIStyles()), "03-notes.txt")
	selected, err := p.OpenSelected(true)
	require.NoError(t, err)
	assert.Empty(t, selected)

	p.Move(1) // 04-cfg.toml
	selected, err = p.OpenSelected(false)
	require.NoError(t, err)
	assert.Empty(t, selected)

	// Symlink directory can be opened if symlink creation succeeded.
	if len(p.Entries()) == 5 {
		p.Move(1) // 05-link
		assert.True(t, p.Entries()[p.Selected()].IsDir)
	}

	// Empty directory renders placeholder and ignores movement/openSelected.
	p.MoveToTop() // 01-empty
	_, err = p.OpenSelected(true)
	require.NoError(t, err)
	assert.Equal(t, emptyDir, p.Dir())
	assert.Equal(t, -1, p.CursorRow())
	assert.Contains(t, ansi.Strip(renderPickerView(p, 40, newUIStyles())), "No files found.")
	p.Move(1)
	selected, err = p.OpenSelected(true)
	require.NoError(t, err)
	assert.Empty(t, selected)

	// Exercise keyboard shortcuts G, g, pgdown, pgup, l, h in model.
	m := mustNewModel(t, filepath.Join(root, "04-cfg.toml"), "")
	m, _ = updateModel(m, tea.WindowSizeMsg{Width: 100, Height: 30})
	m.openConfigPicker()
	m.picker.SetHeight(2)
	m, _ = updateModel(m, keyPress('G'))
	assert.Equal(t, len(m.picker.Entries())-1, m.picker.Selected())
	m, _ = updateModel(m, keyPress('g'))
	assert.Equal(t, 0, m.picker.Selected())
	m, _ = updateModel(m, keyPress(tea.KeyPgDown))
	assert.Positive(t, m.picker.Selected())
	m, _ = updateModel(m, keyPress(tea.KeyPgUp))
	assert.Equal(t, 0, m.picker.Selected())
	m, _ = updateModel(m, keyPress('l'))
	assert.Equal(t, emptyDir, m.picker.Dir())
	m, _ = updateModel(m, keyPress('h'))
	assert.Equal(t, root, m.picker.Dir())
}

func TestModelImportsLateEditorSave(t *testing.T) {
	const saved, late = "[global.remaps]\na = 'b'\n", "[global.remaps]\na = 'c'\n"
	// The editor command has returned, but its window is still open.
	newModel := func(t *testing.T) (model, func(string)) {
		t.Helper()
		m := mustNewModel(t, filepath.Join(t.TempDir(), "config.toml"), saved)
		m, _ = updateModel(m, tea.WindowSizeMsg{Width: 120, Height: 48})
		m.editorCmd = func(string) *exec.Cmd { return &exec.Cmd{Path: "code"} }
		require.NotNil(t, m.openConfigEditor())
		m, _ = updateModel(m, editorFinishedMsg{})
		path := m.tempConfigPath
		t.Cleanup(func() { _ = os.Remove(path) })
		return m, func(source string) {
			t.Helper()
			require.NoError(t, os.WriteFile(path, []byte(source), 0o600))
		}
	}
	assertSaved := func(t *testing.T, m model, want string) {
		t.Helper()
		data, err := os.ReadFile(m.configPath)
		require.NoError(t, err)
		assert.Equal(t, want, string(data))
	}

	for name, key := range map[string]rune{"quit": 'q', "open": 'o'} {
		t.Run(name, func(t *testing.T) {
			m, editorSaves := newModel(t)
			editorSaves(late)
			m, _ = updateModel(m, keyPress(key, tea.ModCtrl))
			assert.True(t, m.quitConfirmOpen)
			assert.Equal(t, late, m.configSource)
			m, _ = updateModel(m, keyPress('s'))
			assertSaved(t, m, late)
		})
	}

	t.Run("save", func(t *testing.T) {
		m, editorSaves := newModel(t)
		_, ok, _ := m.applyEditedConfig("[global.remaps]\na = 'd'\n")
		require.True(t, ok)
		editorSaves(late)
		require.NotNil(t, m.saveDraft())
		assertSaved(t, m, late)
	})

	t.Run("save as", func(t *testing.T) {
		m, editorSaves := newModel(t)
		editorSaves(late)
		require.NotNil(t, m.openSaveAs())
		assert.Equal(t, late, m.configSource)

		// The window can also save while the path is being entered.
		editorSaves("bad =")
		m.saveAsInput.SetValue(m.configPath)
		_ = m.confirmSaveAs()
		assert.Equal(t, dialogEditor, m.dialog)
		assert.NoFileExists(t, m.configPath)
		editorSaves(late)
		m.closeTUIEditor()
		require.NotNil(t, m.openSaveAs())
		m.saveAsInput.SetValue(m.configPath)
		require.NotNil(t, m.confirmSaveAs())
		assertSaved(t, m, late)
	})

	t.Run("while confirming", func(t *testing.T) {
		m, editorSaves := newModel(t)
		editorSaves(late)
		m, _ = updateModel(m, keyPress('q', tea.ModCtrl))
		editorSaves("bad =")
		m, _ = updateModel(m, keyPress('s'))
		assert.False(t, m.quitConfirmOpen)
		assert.Equal(t, dialogEditor, m.dialog)
		assert.NoFileExists(t, m.configPath)
	})

	for name, action := range map[string]func(*model) tea.Cmd{
		"invalid quit": (*model).requestQuit, "invalid save": (*model).saveDraft, "invalid save as": (*model).openSaveAs,
	} {
		t.Run(name, func(t *testing.T) {
			m, editorSaves := newModel(t)
			editorSaves("bad =")
			_ = action(&m)
			assert.Equal(t, dialogEditor, m.dialog)
			assert.Equal(t, "bad =", m.editorArea.Value())
			assert.NotEmpty(t, m.editorErr)
			assert.True(t, m.hasUnsavedChanges())
		})
	}
}

func TestModelVirtualKeysAfterExit(t *testing.T) {
	m := mustNewModel(t, "", "global { remaps { f1: exit } }\n")
	m, _ = updateModel(m, tea.WindowSizeMsg{Width: 120, Height: 48})
	_ = m.toggleLatch("s")
	m, _ = updateModel(m, keyPress(tea.KeyF1))
	require.True(t, m.state.Exited)
	assert.Empty(t, m.latchedKeys)
	assert.Empty(t, m.physicalPressed)

	_, regions := m.renderLayout()
	index := slices.IndexFunc(regions.keyHitboxes, func(h keyHitbox) bool { return h.keyName == "a" })
	require.GreaterOrEqual(t, index, 0)
	hitbox := regions.keyHitboxes[index]
	x, y := regions.keyboardX+hitbox.x1, regions.keyboardY+hitbox.y1
	m, _ = updateModel(m, tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	assert.True(t, m.physicalPressed["a"])
	m, _ = updateModel(m, tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft})
	assert.Empty(t, m.physicalPressed)

	for _, latched := range []bool{true, false} {
		m, _ = updateModel(m, tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseRight})
		assert.Equal(t, latched, m.latchedKeys["a"])
		assert.Equal(t, latched, m.physicalPressed["a"])
	}
}

func TestVirtualKeyboardWideLabels(t *testing.T) {
	const source = "global { remaps { caps: layer-toggle 日本語, a: layer-toggle 日本語 } }\n日本語 {}\n"
	plain, wide := mustNewModel(t, "", ""), mustNewModel(t, "", source)
	require.Contains(t, wide.bindings["caps"].Label, "日本語")
	for _, width := range []int{48, 62, 80, 96, 120} {
		for _, keyHeight := range []int{1, 3, 4} {
			size := func(m model) (int, int) {
				return lipgloss.Size(renderVirtualKeyboard(keyboardRenderParams{
					bindings: m.bindings, styles: m.styles, availWidth: width, keyHeight: keyHeight,
				}).content)
			}
			wantCols, wantRows := size(plain)
			cols, rows := size(wide)
			assert.Equal(t, []int{wantCols, wantRows}, []int{cols, rows}, "width %d, key height %d", width, keyHeight)
		}
	}
}

func TestTruncateCell(t *testing.T) {
	for _, tt := range []struct {
		text string
		cols int
		want string
	}{
		{"abc", 3, "abc"},
		{"abcd", 3, "ab…"},
		{"⇅ 日本語", 7, "⇅ 日本…"},
		{"⇅ 日本語", 6, "⇅ 日…"},
		{"abc", 1, "a"},
		{"日本", 1, ""},
		{"abc", 0, ""},
	} {
		assert.Equal(t, tt.want, truncateCell(tt.text, tt.cols))
	}
}

func TestModelLongLogLinesFit(t *testing.T) {
	for _, width := range []int{46, 60, 80, 120} {
		m := mustNewModel(t, "", "")
		m, _ = updateModel(m, tea.WindowSizeMsg{Width: width, Height: 48})
		want, _ := m.renderLayout()
		_ = m.applyUpdate(simulator.Update{Events: []simulator.LogEvent{
			{Seq: 1, Source: simulator.SourceControl, Kind: "error", Message: strings.Repeat("x", 2*width)},
		}})
		m.fitLogView()
		content, _ := m.renderLayout()
		assert.Contains(t, content, "xxx")
		assert.Equal(t, lipgloss.Height(want), lipgloss.Height(content), "width %d", width)
		assert.LessOrEqual(t, lipgloss.Height(content), 48, "width %d", width)
	}
}

func TestModelLatchedKeyStyle(t *testing.T) {
	// "a" is output as is, while "s" outputs another key.
	m := mustNewModel(t, "", "global { remaps { s: x } }\n")
	styleOf := func(m model, keyName string) lipgloss.Style {
		return keyCapStyle(keyName, "", keyboardRenderParams{
			physicalPressed: m.physicalPressed,
			outputPressed:   m.outputPressed,
			latchedKeys:     m.latchedKeys,
			styles:          m.styles,
		})
	}
	_ = m.toggleLatch("a")
	_ = m.toggleLatch("s")
	assert.Equal(t, m.styles.keyLatchedOutput, styleOf(m, "a"))
	assert.Equal(t, m.styles.keyLatched, styleOf(m, "s"))
	for _, height := range []int{40, 24} {
		m, _ = updateModel(m, tea.WindowSizeMsg{Width: 120, Height: height})
		assert.Contains(t, ansi.Strip(m.View().Content), "║", "height %d", height)
	}

	_ = m.toggleLatch("a")
	_ = m.toggleLatch("s")
	assert.Equal(t, m.styles.keyDefault, styleOf(m, "a"))
	assert.NotContains(t, ansi.Strip(m.View().Content), "║")
}

func TestKeyReleaseWhileModalOpen(t *testing.T) {
	m := mustNewModel(t, "", "")
	m, _ = updateModel(m, tea.WindowSizeMsg{Width: 120, Height: 48})
	m, _ = updateModel(m, tea.KeyboardEnhancementsMsg{Flags: ansi.KittyReportEventTypes | ansi.KittyReportAllKeysAsEscapeCodes})

	m, _ = updateModel(m, keyPress('a'))
	require.True(t, m.physicalPressed["a"])

	_ = m.openTUIEditor()
	require.Equal(t, dialogEditor, m.dialog)

	// Releasing a key pressed in the modal does nothing.
	m, _ = updateModel(m, keyRelease('b'))
	assert.True(t, m.physicalPressed["a"])

	// Releasing a key that was held before opening the modal releases it.
	m, _ = updateModel(m, keyRelease('a'))
	assert.False(t, m.physicalPressed["a"])
}

func TestModelSavePreservesPathSpaces(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	spaced := " config.toml"
	plain := "config.toml"
	require.NoError(t, os.WriteFile(spaced, []byte("# spaced\n"), 0o600))
	require.NoError(t, os.WriteFile(plain, []byte("# plain\n"), 0o600))

	m := mustNewModel(t, spaced, "# spaced\n")
	_, ok, _ := m.applyEditedConfig("# updated\n")
	require.True(t, ok)

	require.NotNil(t, m.saveDraft())
	assert.Empty(t, m.configErr)
	spacedData, err := os.ReadFile(spaced)
	require.NoError(t, err)
	assert.Equal(t, "# updated\n", string(spacedData))
	plainData, err := os.ReadFile(plain)
	require.NoError(t, err)
	assert.Equal(t, "# plain\n", string(plainData))
}

func TestModelReleaseAllPropagatesFlashExpire(t *testing.T) {
	const source = "global {\n  actions { late: (1ms, send-keys x) }\n  remaps { f1: @late }\n}\n"
	now := time.Unix(0, 0)
	var fire func()
	m := mustNewModel(t, "", source)
	m.session = simulator.NewSession(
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
	)
	_ = m.applyUpdate(m.session.SetPreviewKeys(ui.AllPreviewKeys()))
	res := m.session.LoadConfigWithPath(m.configPath, source)
	require.True(t, res.OK, res.Error)
	_ = m.applyUpdate(*res.Update)

	m, _ = updateModel(m, keyPress(tea.KeyF1))
	require.NotNil(t, fire)
	fire()
	assert.Empty(t, m.flashOutput)

	cmd := m.releaseAllKeys()
	assert.Contains(t, m.flashOutput, "x")
	require.NotNil(t, cmd)
	m, _ = updateModel(m, cmd())
	assert.Empty(t, m.flashOutput)
}

func TestModelCoverageBranches(t *testing.T) {
	// Keymap helpers: space rune and keyEnd before newline.
	keyName, shifted, ok := ui.RuneToKeyName(' ')
	assert.True(t, ok)
	assert.False(t, shifted)
	assert.Equal(t, ui.KeySpace, keyName)

	var tb ui.TextBuffer
	tb.Insert("ab\ncd")
	tb.ApplyOutputKey(ui.KeyHome, map[string]bool{}, ui.USKeyboardLayout())
	tb.ApplyOutputKey(ui.KeyLeft, map[string]bool{}, ui.USKeyboardLayout())
	tb.ApplyOutputKey(ui.KeyHome, map[string]bool{}, ui.USKeyboardLayout())
	tb.ApplyOutputKey(ui.KeyEnd, map[string]bool{}, ui.USKeyboardLayout())
	assert.Equal(t, 2, tb.Cursor())

	m := mustNewModel(t, "", "global { remaps {} }\n")
	m, _ = updateModel(m, tea.WindowSizeMsg{Width: 120, Height: 48})

	// Modal unhandled/forwarded messages and unmapped enhanced keys.
	m.openConfigPicker()
	m, cmd := updateModel(m, tea.PasteMsg{Content: "ignored"})
	assert.Nil(t, cmd)
	m.closePicker()

	_ = m.openTUIEditor()
	m, _ = updateModel(m, tea.PasteMsg{Content: "# pasted"})
	assert.Contains(t, m.editorArea.Value(), "# pasted")
	m.cancelTUIEditor()

	m, _ = updateModel(m, tea.KeyboardEnhancementsMsg{Flags: ansi.KittyReportEventTypes | ansi.KittyReportAllKeysAsEscapeCodes})
	m, cmd = updateModel(m, tea.KeyPressMsg{Code: '日', Text: "日"})
	assert.Nil(t, cmd)

	// Virtual key click, double press, toggleLatch on held key, log filter toggle, recordPressFlash, buttonNone.
	assert.Nil(t, m.handleVirtualKeyClick("a", tea.MouseMiddle))
	_ = m.pressVirtualKey("a")
	assert.Nil(t, m.pressVirtualKey("a"))
	assert.Nil(t, m.toggleLatch("a"))
	assert.True(t, m.latchedKeys["a"])

	m.toggleLogFilter()
	assert.Equal(t, logFilterOutput, m.logFilter)
	m.toggleLogFilter()
	assert.Equal(t, logFilterAll, m.logFilter)

	assert.False(t, m.recordPressFlash(simulator.LogEvent{Source: simulator.SourceControl, Kind: "press", Key: "a"}))
	assert.False(t, m.recordPressFlash(simulator.LogEvent{Source: simulator.EventSource("other"), Kind: "press", Key: "a"}))

	handled, cmd := m.handleButtonClick(-1, -1, uiRegions{})
	assert.False(t, handled)
	assert.Nil(t, cmd)

	m.hoveredBtn = btnQuitDiscard
	m.quitFocus = btnQuitCancel
	m.activeBtn = btnNone
	assert.Equal(t, m.styles.buttonHover, m.quitButtonStyle(btnQuitDiscard))

	// Picker view with directory selected and selectable .toml entry unselected.
	dir := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(dir, "01-sub"), 0o700))
	cfgPath := filepath.Join(dir, "02-cfg.toml")
	require.NoError(t, os.WriteFile(cfgPath, []byte("[global.remaps]\n"), 0o600))
	p, err := ui.NewConfigPicker(filepath.Join(dir, "01-sub"))
	require.NoError(t, err)
	p.SetHeight(4)
	assert.Contains(t, ansi.Strip(renderPickerView(p, 40, newUIStyles())), "02-cfg.toml")

	// Editor: reloadSourceAt error, saveAndContinue opening picker without changes, defaultEditorCmd, missing TMPDIR.
	m = mustNewModel(t, cfgPath, "[global.remaps]\n")
	m.configSource = "[global]\nunknown = true\n"
	_, reloadErr := m.reloadSourceAt(cfgPath, formats.Auto)
	require.Error(t, reloadErr)

	m = mustNewModel(t, cfgPath, "[global.remaps]\n")
	m.confirmAction = confirmOpenConfig
	_ = m.openTUIEditor()
	assert.Nil(t, m.saveAndContinue())
	assert.Equal(t, dialogPicker, m.dialog)
	m.closePicker()

	t.Setenv("EDITOR", "vi")
	m.editorCmd = nil
	assert.NotNil(t, m.openConfigEditor())
	m.cleanupTempFile()

	if runtime.GOOS != "windows" {
		t.Setenv("TMPDIR", filepath.Join(t.TempDir(), "missing"))
		assert.Nil(t, m.openConfigEditor())
		assert.NotEmpty(t, m.configErr)
	}
}

func TestModelTimedMessages(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := mustNewModel(t, "", "")

		m, _ = updateModel(m, m.showNotice("saved")())
		assert.Empty(t, m.statusNotice)

		m, _ = updateModel(m, m.flashButton(btnClearLog)())
		assert.Equal(t, btnNone, m.activeBtn)
	})
}

func TestModelExternalEditorWriteFailure(t *testing.T) {
	m := mustNewModel(t, "", "")
	_ = m.openTUIEditor()
	// A directory cannot be written as a file.
	m.tempConfigPath = t.TempDir()
	assert.Nil(t, m.openConfigEditor())
	assert.NotEmpty(t, m.configErr)
	assert.Equal(t, dialogEditor, m.dialog)
}

func TestConfigPickerShowsUnselectableFile(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "01-config.toml"), nil, 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "02-notes.txt"), nil, 0o600))
	p, err := ui.NewConfigPicker(filepath.Join(dir, "01-config.toml"))
	require.NoError(t, err)
	p.SetHeight(2)
	assert.Equal(t, "> 01-config.toml\n  02-notes.txt", ansi.Strip(renderPickerView(p, 40, newUIStyles())))
}

type tuiParityDriver struct {
	m model
}

func (d *tuiParityDriver) PressKey(keyName string) {
	d.m.sendKey(keyName, keyboard.Press)
}

func (d *tuiParityDriver) ReleaseKey(keyName string) {
	if !d.m.latchedKeys[keyName] && d.m.physicalPressed[keyName] {
		d.m.sendKey(keyName, keyboard.Release)
	}
}

func (d *tuiParityDriver) PressVirtualKey(keyName string) {
	d.m.pressVirtualKey(keyName)
}

func (d *tuiParityDriver) ReleaseVirtualKey(string) {
	d.m.releaseMouseHeld()
}

func (d *tuiParityDriver) ToggleLatch(keyName string) {
	d.m.toggleLatch(keyName)
}

func (d *tuiParityDriver) ReleaseAll()      { d.m.releaseAllKeys() }
func (d *tuiParityDriver) Reset()           { d.m.resetEngine() }
func (d *tuiParityDriver) ClearText()       { d.m.clearTextBuffer() }
func (d *tuiParityDriver) ClearLog()        { d.m.clearLog() }
func (d *tuiParityDriver) ToggleLogFilter() { d.m.toggleLogFilter() }

func (d *tuiParityDriver) Snapshot() simtest.Snapshot {
	return simtest.Snapshot{
		State:           d.m.state,
		Text:            d.m.textBuf.Text(),
		Cursor:          d.m.textBuf.Cursor(),
		CapsLock:        d.m.textBuf.CapsLock(),
		PhysicalPressed: simtest.SortedKeys(d.m.physicalPressed),
		OutputPressed:   simtest.SortedKeys(d.m.outputPressed),
		LatchedKeys:     simtest.SortedKeys(d.m.latchedKeys),
		Events:          slices.Clone(d.m.events),
		FilteredEvents:  slices.Clone(ui.FilterLogEvents(d.m.events, d.m.logFilter == logFilterOutput)),
	}
}

func TestParityWithReference(t *testing.T) {
	simtest.RunParitySuite(t, func(t *testing.T, cfg simtest.Config) simtest.Driver {
		t.Helper()
		layout, err := ui.LookupKeyboardLayout(cfg.LayoutName)
		require.NoError(t, err)
		m, err := newModel(cfg.Path, cfg.Source, cfg.Format)
		require.NoError(t, err)
		m.keyboardLayout = layout
		return &tuiParityDriver{m: m}
	})
}
