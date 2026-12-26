package simtui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/zakuro9715/DvorakZ/internal/simulator"
	"github.com/zakuro9715/DvorakZ/keyboard"
)

func updateModel(m model, msg tea.Msg) (model, tea.Cmd) {
	next, cmd := m.Update(msg)
	return next.(model), cmd
}

func mustNewModel(t *testing.T, customPath, customSource string) model {
	t.Helper()
	m, err := newModel(customPath, customSource)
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

func keyRelease(code rune, mods ...tea.KeyMod) tea.KeyReleaseMsg {
	var mod tea.KeyMod
	for _, item := range mods {
		mod |= item
	}
	return tea.KeyReleaseMsg{Code: code, Mod: mod}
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
			name, shift, ok := teaKeyToName(tc.key)
			assert.Equal(t, tc.wantOK, ok)
			assert.Equal(t, tc.wantName, name)
			assert.Equal(t, tc.wantShift, shift)
		})
	}

	steps := teaKeyToTapSteps(tea.Key{
		Code: 'a',
		Mod:  tea.ModCtrl | tea.ModAlt | tea.ModShift | tea.ModSuper,
	})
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

	modSteps := teaKeyToTapSteps(tea.Key{Code: tea.KeyLeftCtrl, Mod: tea.ModCtrl})
	assert.Equal(t, []keyStep{
		{keyName: "ctrl", kind: keyboard.Press},
		{keyName: "ctrl", kind: keyboard.Release},
	}, modSteps)

	assert.Nil(t, teaKeyToTapSteps(tea.Key{Code: 'あ'}))
}

func TestTextBuffer(t *testing.T) {
	var buf textBuffer
	out := map[string]bool{}

	buf.applyOutputKey("a", out)
	buf.applyOutputKey("caps", out)
	buf.applyOutputKey("b", out)
	assert.Equal(t, "aB", buf.text)

	out["shift"] = true
	buf.applyOutputKey("c", out)
	buf.applyOutputKey("1", out)
	buf.applyOutputKey("quote", out)
	assert.Equal(t, "aBc!\"", buf.text)
	delete(out, "shift")

	buf.applyOutputKey("caps", out)
	buf.applyOutputKey("kp7", out)
	buf.applyOutputKey("kp-", out)
	buf.applyOutputKey("space", out)
	buf.applyOutputKey("tab", out)
	buf.applyOutputKey("enter", out)
	buf.applyOutputKey("d", out)
	assert.Equal(t, "aBc!\"7-   \nd", buf.text)

	buf.applyOutputKey("left", out)
	buf.applyOutputKey("home", out)
	buf.applyOutputKey("right", out)
	buf.applyOutputKey("end", out)
	buf.applyOutputKey("bspc", out)
	buf.applyOutputKey("home", out)
	buf.applyOutputKey("del", out)
	assert.Equal(t, "aBc!\"7-   \n", buf.text)

	// Non-text modifier suppresses character insertion.
	out["ctrl"] = true
	buf.applyOutputKey("z", out)
	delete(out, "ctrl")
	assert.Equal(t, "aBc!\"7-   \n", buf.text)

	// Unknown key name is ignored.
	buf.applyOutputKey("f1", out)
	assert.Equal(t, "aBc!\"7-   \n", buf.text)

	// Boundary checks for cursor at 0 and end.
	buf.clear()
	buf.applyOutputKey("left", out)
	buf.applyOutputKey("bspc", out)
	buf.applyOutputKey("right", out)
	buf.applyOutputKey("del", out)
	assert.Empty(t, buf.text)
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
	assert.Equal(t, "o", m.textBuf.text)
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
	m, _ = updateModel(m, tea.KeyboardEnhancementsMsg{Flags: ansi.KittyReportEventTypes})
	assert.True(t, m.supportsEventTypes)

	m, _ = updateModel(m, keyPress('d'))
	assert.True(t, m.physicalPressed["d"])
	assert.Equal(t, "oe", m.textBuf.text)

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
	_, err := newModel("bad.toml", "[global]\nunknown = true\n")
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
	var cmd tea.Cmd
	m, cmd = updateModel(m, keyPress('o', tea.ModCtrl))
	assert.True(t, m.pickerOpen)
	require.NotNil(t, cmd)
	assert.Contains(t, m.View().Content, "Select Configuration (.toml)")

	// Feed readDirMsg from Init() command.
	m, _ = updateModel(m, cmd())

	// Selecting 01-bad.toml (first alphabetically) displays error and keeps picker open.
	m, _ = updateModel(m, keyPress(tea.KeyEnter))
	assert.True(t, m.pickerOpen)
	assert.Contains(t, m.pickerErr, "01-bad.toml")
	assert.Contains(t, m.View().Content, "01-bad.toml")

	// Move down to 02-good.toml and select it.
	m, _ = updateModel(m, keyPress(tea.KeyDown))
	m, _ = updateModel(m, keyPress(tea.KeyEnter))
	assert.False(t, m.pickerOpen)
	assert.Equal(t, goodPath, m.configPath)
	assert.Equal(t, "z", m.bindings["a"].Label)

	// Open and close via Config button click, Esc, and Ctrl+O.
	_, regions := m.renderLayout()
	m, _ = updateModel(m, tea.MouseClickMsg{X: regions.configBtn.x1 + 1, Y: regions.configBtn.y1, Button: tea.MouseLeft})
	assert.True(t, m.pickerOpen)
	_, regions = m.renderLayout()
	m, _ = updateModel(m, tea.MouseClickMsg{X: regions.configBtn.x1 + 1, Y: regions.configBtn.y1, Button: tea.MouseLeft})
	assert.False(t, m.pickerOpen)

	m, _ = updateModel(m, keyPress('o', tea.ModCtrl))
	assert.True(t, m.pickerOpen)
	m, _ = updateModel(m, keyPress(tea.KeyEscape))
	assert.False(t, m.pickerOpen)

	// Other picker events: WindowSizeMsg, MouseMotionMsg, flash msgs, missing file error, Ctrl+C quit.
	m, _ = updateModel(m, keyPress('o', tea.ModCtrl))
	m, _ = updateModel(m, tea.WindowSizeMsg{Width: 100, Height: 40})
	m, _ = updateModel(m, tea.KeyboardEnhancementsMsg{})
	m, _ = updateModel(m, asyncUpdateMsg{})
	m, _ = updateModel(m, keyFlashExpireMsg{})
	m, _ = updateModel(m, buttonFlashExpireMsg{})
	m, _ = updateModel(m, tea.MouseMotionMsg{X: 1, Y: 1})
	err := m.loadConfigFile(filepath.Join(dir, "missing.toml"))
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
	assert.Equal(t, "a", m.textBuf.text)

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
	assert.NotNil(t, clickAt(regions.clearText, tea.MouseLeft))
	assert.Empty(t, m.textBuf.text)

	assert.NotNil(t, clickAt(regions.logFilter, tea.MouseLeft))
	assert.Equal(t, logFilterOutput, m.logFilter)
	_, regions = m.renderLayout()
	assert.NotNil(t, clickAt(regions.clearLog, tea.MouseLeft))
	assert.Empty(t, m.events)

	m, _ = updateModel(m, tea.MouseWheelMsg{X: regions.logPanel.x1 + 1, Y: regions.logPanel.y1 + 1, Button: tea.MouseWheelUp})

	_, regions = m.renderLayout()
	// Hover over Reset button and verify hover state clears when moving outside.
	m, _ = updateModel(m, tea.MouseMotionMsg{X: regions.reset.x1 + 1, Y: regions.reset.y1})
	assert.Equal(t, btnReset, m.hoveredBtn)
	assert.NotEmpty(t, m.View().Content)
	m, _ = updateModel(m, tea.MouseMotionMsg{X: 0, Y: 0})
	assert.Equal(t, btnNone, m.hoveredBtn)

	assert.NotNil(t, clickAt(regions.releaseAll, tea.MouseLeft))
	assert.Equal(t, btnReleaseAll, m.activeBtn)

	resetCmd := clickAt(regions.reset, tea.MouseLeft)
	require.NotNil(t, resetCmd)
	assert.Equal(t, btnReset, m.activeBtn)
	assert.NotEmpty(t, m.View().Content)

	// Stale button flash expiration keeps activeBtn; matching expiration clears it.
	m, _ = updateModel(m, buttonFlashExpireMsg{seq: m.btnFlashSeq - 1})
	assert.Equal(t, btnReset, m.activeBtn)
	m, _ = updateModel(m, buttonFlashExpireMsg{seq: m.btnFlashSeq})
	assert.Equal(t, btnNone, m.activeBtn)

	_, quitCmd := updateModel(m, tea.MouseClickMsg{X: regions.quit.x1 + 1, Y: regions.quit.y1, Button: tea.MouseLeft})
	require.NotNil(t, quitCmd)
	assert.IsType(t, tea.QuitMsg{}, quitCmd())
}

func TestModelAsyncUpdateAndLogCapAndExitedState(t *testing.T) {
	m := mustNewModel(t, "", "")
	m.latchedKeys["caps"] = true

	// Build > 300 events to verify trimming.
	events := make([]simulator.LogEvent, maxLogEntries+6)
	for i := range maxLogEntries + 5 {
		events[i] = simulator.LogEvent{
			Seq:    uint64(i + 1),
			Source: simulator.SourceSynthetic,
			Key:    "a",
			Kind:   "press",
		}
	}
	events[maxLogEntries+5] = simulator.LogEvent{
		Seq:     999,
		Source:  simulator.SourceControl,
		Kind:    "error",
		Message: "boom",
		Repeat:  true,
	}

	m, _ = updateModel(m, asyncUpdateMsg{
		update: simulator.Update{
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
		},
	})

	assert.Len(t, m.events, maxLogEntries)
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
	m.textBuf.capsLock = true
	assert.NotEmpty(t, m.View().Content)

	// Mouse wheel outside log panel is a no-op.
	m, _ = updateModel(m, tea.MouseWheelMsg{X: 0, Y: 0, Button: tea.MouseWheelDown})

	// Extra keymap branches: rune digit, kp0, shifted non-mapped symbol.
	assert.Equal(t, "0", func() string {
		s, ok := resolvePrintableChar("kp0", false, false)
		assert.True(t, ok)
		return s
	}())
	_, ok := resolvePrintableChar("quote", true, false)
	assert.True(t, ok)
}
