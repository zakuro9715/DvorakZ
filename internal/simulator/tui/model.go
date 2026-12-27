package tui

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"charm.land/bubbles/v2/filepicker"
	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/textinput"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/zakuro9715/DvorakZ/internal/simulator"
	"github.com/zakuro9715/DvorakZ/keyboard"
)

const (
	maxLogEntries     = 300
	keyFlashDuration  = 150 * time.Millisecond
	keyCtrlC          = "ctrl+c"
	keyCtrlQ          = "ctrl+q"
	defaultConfigName = "config.toml"
)

type logFilterMode int

const (
	logFilterAll logFilterMode = iota
	logFilterOutput
)

// confirmAction is what continues after the unsaved changes prompt.
type confirmAction int

const (
	confirmQuit confirmAction = iota
	confirmOpenConfig
)

// asyncUpdateMsg reports that a delayed action left events in the session.
type asyncUpdateMsg struct{}

type keyFlashExpireMsg struct {
	seq uint64
}

type buttonID int

const (
	btnNone buttonID = iota
	btnConfig
	btnPickerParent
	btnPickerCancel
	btnEditConfig
	btnExtEditConfig
	btnEditorApply
	btnEditorCancel
	btnSaveConfig
	btnSaveAsConfig
	btnSaveAsConfirm
	btnSaveAsCancel
	btnReleaseAll
	btnReset
	btnQuit
	btnQuitSave
	btnQuitDiscard
	btnQuitCancel
	btnClearText
	btnLogFilter
	btnClearLog
)

type buttonFlashExpireMsg struct {
	seq uint64
}

type rectRegion struct {
	x1, y1, x2, y2 int
}

func (r rectRegion) contains(x, y int) bool {
	return x >= r.x1 && x < r.x2 && y >= r.y1 && y < r.y2
}

func (r uiRegions) buttonAt(x, y int) buttonID {
	switch {
	case r.quit.contains(x, y):
		return btnQuit
	case r.quitSave.contains(x, y):
		return btnQuitSave
	case r.quitDiscard.contains(x, y):
		return btnQuitDiscard
	case r.quitCancel.contains(x, y):
		return btnQuitCancel
	case r.configBtn.contains(x, y):
		return btnConfig
	case r.pickerParent.contains(x, y):
		return btnPickerParent
	case r.pickerCancel.contains(x, y):
		return btnPickerCancel
	case r.editConfig.contains(x, y):
		return btnEditConfig
	case r.extEditConfig.contains(x, y):
		return btnExtEditConfig
	case r.editorApply.contains(x, y):
		return btnEditorApply
	case r.editorCancel.contains(x, y):
		return btnEditorCancel
	case r.saveConfig.contains(x, y):
		return btnSaveConfig
	case r.saveAsConfig.contains(x, y):
		return btnSaveAsConfig
	case r.saveAsConfirm.contains(x, y):
		return btnSaveAsConfirm
	case r.saveAsCancel.contains(x, y):
		return btnSaveAsCancel
	case r.releaseAll.contains(x, y):
		return btnReleaseAll
	case r.reset.contains(x, y):
		return btnReset
	case r.clearText.contains(x, y):
		return btnClearText
	case r.logFilter.contains(x, y):
		return btnLogFilter
	case r.clearLog.contains(x, y):
		return btnClearLog
	default:
		return btnNone
	}
}

type uiRegions struct {
	configBtn     rectRegion
	pickerParent  rectRegion
	pickerCancel  rectRegion
	pickerList    rectRegion
	editConfig    rectRegion
	extEditConfig rectRegion
	editorApply   rectRegion
	editorCancel  rectRegion
	editorArea    rectRegion
	saveConfig    rectRegion
	saveAsConfig  rectRegion
	saveAsConfirm rectRegion
	saveAsCancel  rectRegion
	releaseAll    rectRegion
	reset         rectRegion
	quit          rectRegion
	quitSave      rectRegion
	quitDiscard   rectRegion
	quitCancel    rectRegion
	clearText     rectRegion
	logFilter     rectRegion
	clearLog      rectRegion
	logPanel      rectRegion
	keyboardX     int
	keyboardY     int
	keyHitboxes   []keyHitbox
}

type model struct {
	session         *simulator.Session
	styles          uiStyles
	configPath      string
	configSource    string
	savedSource     string
	tempConfigPath  string
	draftDirty      bool
	configErr       string
	statusNotice    string
	noticeSeq       uint64
	editorCmd       func(string) *exec.Cmd
	editorArea      textarea.Model
	editorSource    string
	editorInitial   string
	editorOpen      bool
	editorErr       string
	quitConfirmOpen bool
	confirmAction   confirmAction
	quitFocus       buttonID
	saveAsInput     textinput.Model
	saveAsOpen      bool
	saveAsErr       string
	overwritePath   string
	overwriteSource string

	externalEditorRunning bool
	keyboardLayout        keyboardLayout

	logView viewport.Model

	state           simulator.StateSnapshot
	bindings        map[string]simulator.BindingInfo
	physicalPressed map[string]bool
	outputPressed   map[string]bool
	latchedKeys     map[string]bool
	mouseHeld       map[string]bool
	flashPhysical   map[string]uint64
	flashOutput     map[string]uint64
	flashSeq        uint64
	hoveredBtn      buttonID
	activeBtn       buttonID
	btnFlashSeq     uint64

	textBuf    textBuffer
	events     []simulator.LogEvent
	logFilter  logFilterMode
	picker     filepicker.Model
	pickerOpen bool
	pickerErr  string

	reportsAllKeys bool
	width          int
	height         int
}

func newModel(configPath, configSource string) (model, error) {
	lv := viewport.New(viewport.WithWidth(76), viewport.WithHeight(6))
	lv.MouseWheelEnabled = true

	sess := simulator.NewSession()
	update := sess.SetPreviewKeys(allPreviewKeys())

	if configPath == "" && configSource != "" {
		configPath = defaultConfigName
	}

	m := model{
		session:         sess,
		styles:          newUIStyles(),
		configPath:      configPath,
		configSource:    configSource,
		savedSource:     configSource,
		editorCmd:       defaultEditorCmd,
		logView:         lv,
		bindings:        make(map[string]simulator.BindingInfo),
		physicalPressed: make(map[string]bool),
		outputPressed:   make(map[string]bool),
		latchedKeys:     make(map[string]bool),
		mouseHeld:       make(map[string]bool),
		flashPhysical:   make(map[string]uint64),
		flashOutput:     make(map[string]uint64),
		width:           100,
		height:          40,
	}
	m.applyUpdate(update)
	if configPath != "" || configSource != "" {
		res := sess.LoadConfigWithPath(configPath, configSource)
		if !res.OK {
			return model{}, errors.New(res.Error)
		}
		if res.Update != nil {
			m.applyUpdate(*res.Update)
		}
	}
	return m, nil
}

func (m model) Init() tea.Cmd {
	return nil
}

//nolint:ireturn // implements tea.Model
func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	next, cmd := m.dispatch(msg)
	if !m.dialogOpen() && next.dialogOpen() {
		cmd = tea.Batch(cmd, next.releaseHeldKeys())
	}
	next.fitLogView()
	next.fitDialog()
	return next, cmd
}

func (m model) dispatch(msg tea.Msg) (model, tea.Cmd) {
	if m.quitConfirmOpen {
		return m.updateQuitConfirm(msg)
	}
	if m.saveAsOpen {
		return m.updateSaveAs(msg)
	}
	if m.pickerOpen {
		return m.updatePicker(msg)
	}
	if m.editorOpen {
		return m.updateEditor(msg)
	}
	if next, cmd, ok := m.handleCommonMsg(msg); ok {
		return next, cmd
	}
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		return m.handleKeyPress(msg)
	case tea.KeyReleaseMsg:
		return m.handleKeyRelease(msg)
	case tea.MouseReleaseMsg:
		return m, m.releaseMouseHeld()
	case tea.MouseWheelMsg:
		return m.handleMouseWheel(msg)
	}
	return m, nil
}

func (m model) handleCommonMsg(msg tea.Msg) (model, tea.Cmd, bool) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.handleWindowSize(msg)
		return m, nil, true
	case tea.KeyboardEnhancementsMsg:
		m.reportsAllKeys = msg.SupportsEventTypes() && msg.SupportsAllKeysAsEscapeCodes()
		return m, nil, true
	case tea.BlurMsg:
		return m, m.releaseHeldKeys(), true
	case asyncUpdateMsg:
		return m, m.applyUpdate(m.session.Drain()), true
	case keyFlashExpireMsg:
		m.expireFlash(msg.seq)
		return m, nil, true
	case buttonFlashExpireMsg:
		if msg.seq == m.btnFlashSeq {
			m.activeBtn = btnNone
		}
		return m, nil, true
	case noticeExpireMsg:
		if msg.seq == m.noticeSeq {
			m.statusNotice = ""
		}
		return m, nil, true
	case editorFinishedMsg:
		cmd := m.handleEditorFinished(msg)
		return m, cmd, true
	case tea.MouseMotionMsg:
		mouse := msg.Mouse()
		_, regions := m.renderLayout()
		m.hoveredBtn = regions.buttonAt(mouse.X, mouse.Y)
		if m.pickerOpen && !m.quitConfirmOpen && regions.pickerList.contains(mouse.X, mouse.Y) {
			m.movePickerToRow(mouse.Y - regions.pickerList.y1)
		}
		if m.editorOpen && !m.quitConfirmOpen {
			m.editorArea.ExtendSelection(mouse.X-regions.editorArea.x1, mouse.Y-regions.editorArea.y1)
		}
		return m, nil, true
	case tea.MouseClickMsg:
		next, cmd := m.handleMouseClick(msg)
		return next, cmd, true
	}
	return m, nil, false
}

func (m model) updatePicker(msg tea.Msg) (model, tea.Cmd) {
	if next, cmd, ok := m.handleCommonMsg(msg); ok {
		return next, cmd
	}
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		return m.handlePickerKeyPress(msg)
	case tea.MouseWheelMsg:
		mouse := msg.Mouse()
		if mouse.Button == tea.MouseWheelUp {
			var cmd tea.Cmd
			m.picker, cmd = m.picker.Update(tea.KeyPressMsg{Code: tea.KeyUp})
			return m, cmd
		}
		if mouse.Button == tea.MouseWheelDown {
			var cmd tea.Cmd
			m.picker, cmd = m.picker.Update(tea.KeyPressMsg{Code: tea.KeyDown})
			return m, cmd
		}
		return m, nil
	}
	var cmd tea.Cmd
	m.picker, cmd = m.picker.Update(msg)
	return m, cmd
}

func (m model) updateQuitConfirm(msg tea.Msg) (model, tea.Cmd) {
	if next, cmd, ok := m.handleCommonMsg(msg); ok {
		return next, cmd
	}
	if kp, ok := msg.(tea.KeyPressMsg); ok {
		return m.handleQuitConfirmKeyPress(kp)
	}
	return m, nil
}

func (m model) handleQuitConfirmKeyPress(msg tea.KeyPressMsg) (model, tea.Cmd) {
	switch msg.String() {
	case "tab", "right":
		m.moveQuitFocus(1)
		return m, nil
	case "shift+tab", "left":
		m.moveQuitFocus(-1)
		return m, nil
	case "enter", "space", " ":
		return m, m.activateQuitFocus()
	case "s", "S", "y", "Y":
		if m.canSaveOnQuit() {
			return m, m.saveAndContinue()
		}
	case "d", "D":
		return m, m.finishConfirm()
	case keyCtrlC, keyCtrlQ:
		if m.confirmAction == confirmQuit {
			return m, tea.Quit
		}
		return m, m.requestQuit()
	case keyEsc, "n", "N":
		m.quitConfirmOpen = false
		return m, nil
	}
	return m, nil
}

func (m model) updateSaveAs(msg tea.Msg) (model, tea.Cmd) {
	if next, cmd, ok := m.handleCommonMsg(msg); ok {
		return next, cmd
	}
	if kp, ok := msg.(tea.KeyPressMsg); ok {
		return m.handleSaveAsKeyPress(kp)
	}
	return m, m.updateSaveAsInput(msg)
}

func (m model) handleSaveAsKeyPress(msg tea.KeyPressMsg) (model, tea.Cmd) {
	switch msg.String() {
	case keyCtrlC, keyCtrlQ:
		return m, m.requestQuit()
	case keyEsc:
		m.closeSaveAs()
		return m, nil
	case "enter":
		return m, m.confirmSaveAs()
	}
	return m, m.updateSaveAsInput(msg)
}

func (m model) updateEditor(msg tea.Msg) (model, tea.Cmd) {
	if next, cmd, ok := m.handleCommonMsg(msg); ok {
		return next, cmd
	}
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		return m.handleEditorKeyPress(msg)
	case tea.MouseReleaseMsg:
		m.editorArea.EndSelection()
		return m, nil
	case tea.MouseWheelMsg:
		mouse := msg.Mouse()
		if mouse.Button == tea.MouseWheelUp {
			for range 3 {
				m.editorArea.CursorUp()
			}
			return m, nil
		}
		if mouse.Button == tea.MouseWheelDown {
			for range 3 {
				m.editorArea.CursorDown()
			}
		}
		return m, nil
	}
	var cmd tea.Cmd
	m.editorArea, cmd = m.editorArea.Update(msg)
	return m, cmd
}

func (m model) handleEditorKeyPress(msg tea.KeyPressMsg) (model, tea.Cmd) {
	switch msg.String() {
	case keyCtrlC, keyCtrlQ:
		return m, m.requestQuit()
	case keyEsc:
		m.cancelTUIEditor()
		return m, nil
	case "ctrl+s":
		m.applyTUIEditor()
		return m, nil
	}
	var cmd tea.Cmd
	m.editorArea, cmd = m.editorArea.Update(msg)
	return m, cmd
}

func (m model) handlePickerKeyPress(msg tea.KeyPressMsg) (model, tea.Cmd) {
	switch msg.String() {
	case keyCtrlC, keyCtrlQ:
		return m, m.requestQuit()
	case keyEsc, "ctrl+o":
		m.pickerOpen = false
		m.pickerErr = ""
		return m, nil
	}
	cmd := m.pressPickerKey(msg)
	if didSelect, path := m.picker.DidSelectFile(msg); didSelect {
		if err := m.loadConfigFile(path); err != nil {
			m.pickerErr = err.Error()
		} else {
			m.pickerOpen = false
			m.pickerErr = ""
		}
	}
	return m, cmd
}

// pressPickerKey passes a key to the picker, but stays in the current directory when
// the next one cannot be read. The picker itself would keep showing the old files.
func (m *model) pressPickerKey(msg tea.KeyPressMsg) tea.Cmd {
	dir := m.picker.CurrentDirectory
	if key.Matches(msg, m.picker.KeyMap.Back) {
		// Going back drops the saved selection, so check first.
		if _, err := os.ReadDir(filepath.Dir(dir)); err != nil {
			m.pickerErr = err.Error()
			return nil
		}
	}
	var cmd tea.Cmd
	m.picker, cmd = m.picker.Update(msg)
	if m.picker.CurrentDirectory == dir {
		return cmd
	}
	m.pickerErr = ""
	if key.Matches(msg, m.picker.KeyMap.Back) {
		return cmd
	}
	if _, err := os.ReadDir(m.picker.CurrentDirectory); err != nil {
		m.pickerErr = err.Error()
		m.picker, _ = m.picker.Update(tea.KeyPressMsg{Text: m.picker.KeyMap.Back.Keys()[0]})
		return nil
	}
	return cmd
}

func (m model) dialogOpen() bool {
	return m.quitConfirmOpen || m.saveAsOpen || m.pickerOpen || m.editorOpen
}

func (m model) View() tea.View {
	content, _ := m.renderLayout()
	v := tea.NewView(content)
	v.AltScreen = true
	v.MouseMode = tea.MouseModeAllMotion
	v.ReportFocus = true
	v.KeyboardEnhancements.ReportEventTypes = true
	// Standalone modifiers need escape codes, but text inputs need plain text.
	// Alternate keys include the US layout key, which identifies the physical key.
	v.KeyboardEnhancements.ReportAllKeysAsEscapeCodes = !m.dialogOpen()
	v.KeyboardEnhancements.ReportAlternateKeys = !m.dialogOpen()
	return v
}

func (m *model) handleWindowSize(msg tea.WindowSizeMsg) {
	m.width = msg.Width
	m.height = msg.Height
	innerWidth := max(msg.Width-4, 20)
	m.logView.SetWidth(innerWidth)
	if m.editorOpen {
		m.editorArea.SetWidth(max(msg.Width-6, 20))
	}
	if m.saveAsOpen {
		m.saveAsInput.SetWidth(max(msg.Width-14, 20))
	}
	m.syncLogViewportContent(false)
}

func (m model) handleKeyPress(msg tea.KeyPressMsg) (model, tea.Cmd) {
	switch msg.String() {
	case keyCtrlC, keyCtrlQ:
		return m, m.requestQuit()
	case "ctrl+o":
		return m, m.requestConfigPicker()
	}
	key := msg.Key()
	if m.reportsAllKeys {
		if keyName, _, ok := teaKeyToName(key, m.keyboardLayout); ok {
			return m, m.sendKey(keyName, keyboard.Press)
		}
		return m, nil
	}
	var cmd tea.Cmd
	for _, step := range teaKeyToTapSteps(key, m.keyboardLayout) {
		if step.kind == keyboard.Release && m.latchedKeys[step.keyName] {
			continue
		}
		if c := m.sendKey(step.keyName, step.kind); c != nil {
			cmd = c
		}
	}
	return m, cmd
}

func (m model) handleKeyRelease(msg tea.KeyReleaseMsg) (model, tea.Cmd) {
	if !m.reportsAllKeys {
		return m, nil
	}
	keyName, _, ok := teaKeyToName(msg.Key(), m.keyboardLayout)
	// A dialog may have taken the press, or the key was already released.
	if !ok || m.latchedKeys[keyName] || !m.physicalPressed[keyName] {
		return m, nil
	}
	return m, m.sendKey(keyName, keyboard.Release)
}

func (m model) handleMouseClick(msg tea.MouseClickMsg) (model, tea.Cmd) {
	mouse := msg.Mouse()
	_, regions := m.renderLayout()

	if mouse.Button == tea.MouseLeft {
		if handled, cmd := m.handleButtonClick(mouse.X, mouse.Y, regions); handled {
			return m, cmd
		}
		if m.pickerOpen && !m.quitConfirmOpen && regions.pickerList.contains(mouse.X, mouse.Y) {
			return m, m.handlePickerClick(mouse.Y - regions.pickerList.y1)
		}
		if m.editorOpen && !m.quitConfirmOpen && regions.editorArea.contains(mouse.X, mouse.Y) {
			m.editorArea.BeginSelection(mouse.X-regions.editorArea.x1, mouse.Y-regions.editorArea.y1)
			return m, nil
		}
	}

	if regions.keyboardX >= 0 && regions.keyboardY >= 0 {
		relX := mouse.X - regions.keyboardX
		relY := mouse.Y - regions.keyboardY
		for _, hb := range regions.keyHitboxes {
			if relX >= hb.x1 && relX < hb.x2 && relY >= hb.y1 && relY < hb.y2 {
				return m, m.handleVirtualKeyClick(hb.keyName, mouse.Button)
			}
		}
	}
	return m, nil
}

func (m *model) handleVirtualKeyClick(keyName string, button tea.MouseButton) tea.Cmd {
	if button == tea.MouseRight {
		delete(m.mouseHeld, keyName)
		return m.toggleLatch(keyName)
	}
	if button == tea.MouseLeft {
		return m.pressVirtualKey(keyName)
	}
	return nil
}

func (m *model) handleButtonClick(x, y int, regions uiRegions) (bool, tea.Cmd) {
	switch regions.buttonAt(x, y) {
	case btnQuit:
		return true, m.requestQuit()
	case btnQuitSave:
		return true, m.saveAndContinue()
	case btnQuitDiscard:
		return true, m.finishConfirm()
	case btnQuitCancel:
		m.quitConfirmOpen = false
		return true, m.flashButton(btnQuitCancel)
	case btnConfig:
		return true, m.toggleConfigPicker()
	case btnPickerParent:
		var cmd tea.Cmd
		cmd = m.pressPickerKey(tea.KeyPressMsg{Code: tea.KeyBackspace})
		return true, tea.Batch(cmd, m.flashButton(btnPickerParent))
	case btnPickerCancel:
		m.pickerOpen = false
		m.pickerErr = ""
		return true, m.flashButton(btnPickerCancel)
	case btnEditConfig:
		return true, m.showTUIEditor()
	case btnExtEditConfig:
		m.quitConfirmOpen = false
		m.closeSaveAs()
		m.pickerOpen = false
		m.pickerErr = ""
		return true, tea.Batch(m.openConfigEditor(), m.flashButton(btnExtEditConfig))
	case btnEditorApply:
		m.applyTUIEditor()
		return true, m.flashButton(btnEditorApply)
	case btnEditorCancel:
		m.cancelTUIEditor()
		return true, m.flashButton(btnEditorCancel)
	case btnSaveConfig:
		m.quitConfirmOpen = false
		m.closeSaveAs()
		return true, tea.Batch(m.saveDraft(), m.flashButton(btnSaveConfig))
	case btnSaveAsConfig:
		return true, m.toggleSaveAs()
	case btnSaveAsConfirm:
		return true, tea.Batch(m.confirmSaveAs(), m.flashButton(btnSaveAsConfirm))
	case btnSaveAsCancel:
		m.closeSaveAs()
		return true, m.flashButton(btnSaveAsCancel)
	case btnReleaseAll:
		m.releaseAllKeys()
		return true, m.flashButton(btnReleaseAll)
	case btnReset:
		m.resetEngine()
		return true, m.flashButton(btnReset)
	case btnClearText:
		m.clearTextBuffer()
		return true, m.flashButton(btnClearText)
	case btnLogFilter:
		m.toggleLogFilter()
		return true, m.flashButton(btnLogFilter)
	case btnClearLog:
		m.clearLog()
		return true, m.flashButton(btnClearLog)
	case btnNone:
		return false, nil
	default:
		return false, nil
	}
}

func (m *model) toggleConfigPicker() tea.Cmd {
	m.quitConfirmOpen = false
	m.closeSaveAs()
	if m.pickerOpen {
		m.pickerOpen = false
		m.pickerErr = ""
		return m.flashButton(btnConfig)
	}
	return tea.Batch(m.requestConfigPicker(), m.flashButton(btnConfig))
}

func (m *model) showTUIEditor() tea.Cmd {
	m.quitConfirmOpen = false
	m.closeSaveAs()
	if m.editorOpen {
		return m.flashButton(btnEditConfig)
	}
	return tea.Batch(m.openTUIEditor(), m.flashButton(btnEditConfig))
}

func (m *model) toggleSaveAs() tea.Cmd {
	m.quitConfirmOpen = false
	if m.saveAsOpen {
		m.closeSaveAs()
		return m.flashButton(btnSaveAsConfig)
	}
	return tea.Batch(m.openSaveAs(), m.flashButton(btnSaveAsConfig))
}

func (m *model) openConfigPicker() tea.Cmd {
	m.pickerOpen = true
	m.pickerErr = ""
	m.configErr = ""
	m.statusNotice = ""
	m.picker = newConfigPicker(m.configPath)
	if _, err := os.ReadDir(m.picker.CurrentDirectory); err != nil {
		m.pickerErr = err.Error()
	}
	m.fitDialog()
	return m.picker.Init()
}

func newConfigPicker(configPath string) filepicker.Model {
	fp := filepicker.New()
	fp.AllowedTypes = []string{".toml"}
	fp.AutoHeight = false
	fp.SetHeight(minDialogRows)
	fp.KeyMap.Back = key.NewBinding(key.WithKeys("h", "backspace", "left"))
	dir := "."
	if wd, err := os.Getwd(); err == nil {
		dir = wd
	}
	if configPath != "" {
		candidate := filepath.Dir(configPath)
		if info, err := os.Stat(candidate); err == nil && info.IsDir() {
			dir = candidate
		}
	}
	// The picker finds the parent directory from the path text alone.
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	fp.CurrentDirectory = dir
	return fp
}

func (m *model) loadConfigFile(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read config %q: %w", path, err)
	}
	source := string(data)
	res := m.session.LoadConfigWithPath(path, source)
	if !res.OK {
		return errors.New(res.Error)
	}
	m.cleanupTempFile()
	m.configPath = path
	m.configSource = source
	m.savedSource = source
	m.overwriteSource = ""
	m.draftDirty = false
	m.configErr = ""
	m.statusNotice = ""
	m.resetAfterConfigLoad()
	return nil
}

func (m *model) resetAfterConfigLoad() {
	clear(m.latchedKeys)
	clear(m.mouseHeld)
	clear(m.flashPhysical)
	clear(m.flashOutput)
	m.events = nil
	m.applyUpdate(m.session.Reset())
	m.syncLogViewportContent(false)
}

func (m *model) flashButton(id buttonID) tea.Cmd {
	m.activeBtn = id
	m.btnFlashSeq++
	seq := m.btnFlashSeq
	return tea.Tick(keyFlashDuration, func(time.Time) tea.Msg {
		return buttonFlashExpireMsg{seq: seq}
	})
}

func (m model) buttonStyle(id buttonID, primary bool) lipgloss.Style {
	if m.activeBtn == id {
		return m.styles.buttonActive
	}
	if m.hoveredBtn == id {
		return m.styles.buttonHover
	}
	if primary {
		return m.styles.buttonPrimary
	}
	return m.styles.button
}

func (m model) handleMouseWheel(msg tea.MouseWheelMsg) (model, tea.Cmd) {
	mouse := msg.Mouse()
	_, regions := m.renderLayout()
	if regions.logPanel.contains(mouse.X, mouse.Y) {
		var cmd tea.Cmd
		m.logView, cmd = m.logView.Update(msg)
		return m, cmd
	}
	return m, nil
}

func (m *model) sendKey(keyName string, kind keyboard.EventKind) tea.Cmd {
	update, err := m.session.HandleKey(keyName, kind)
	if err != nil {
		return nil
	}
	return m.applyUpdate(update)
}

func (m *model) pressVirtualKey(keyName string) tea.Cmd {
	if m.latchedKeys[keyName] {
		return m.toggleLatch(keyName)
	}
	if !m.mouseHeld[keyName] {
		m.mouseHeld[keyName] = true
		return m.sendKey(keyName, keyboard.Press)
	}
	return nil
}

// releaseHeldKeys releases every key that is not latched. Use it before handing
// input to something else, since the actual releases will not be seen.
func (m *model) releaseHeldKeys() tea.Cmd {
	clear(m.mouseHeld)
	var cmds []tea.Cmd
	for _, keyName := range slices.Sorted(maps.Keys(m.physicalPressed)) {
		if !m.latchedKeys[keyName] {
			cmds = append(cmds, m.sendKey(keyName, keyboard.Release))
		}
	}
	return tea.Batch(cmds...)
}

func (m *model) releaseMouseHeld() tea.Cmd {
	var cmds []tea.Cmd
	for keyName := range m.mouseHeld {
		delete(m.mouseHeld, keyName)
		if !m.latchedKeys[keyName] {
			cmds = append(cmds, m.sendKey(keyName, keyboard.Release))
		}
	}
	return tea.Batch(cmds...)
}

func (m *model) toggleLatch(keyName string) tea.Cmd {
	if m.latchedKeys[keyName] {
		delete(m.latchedKeys, keyName)
		return m.sendKey(keyName, keyboard.Release)
	}
	m.latchedKeys[keyName] = true
	if !m.physicalPressed[keyName] {
		return m.sendKey(keyName, keyboard.Press)
	}
	return nil
}

func (m *model) releaseAllKeys() {
	clear(m.latchedKeys)
	clear(m.mouseHeld)
	clear(m.flashPhysical)
	clear(m.flashOutput)
	m.applyUpdate(m.session.ReleaseAll())
}

func (m *model) resetEngine() {
	clear(m.latchedKeys)
	clear(m.mouseHeld)
	clear(m.flashPhysical)
	clear(m.flashOutput)
	m.applyUpdate(m.session.Reset())
}

func (m *model) clearTextBuffer() {
	m.textBuf.clear()
}

func (m *model) clearLog() {
	m.events = nil
	m.syncLogViewportContent(false)
}

func (m *model) toggleLogFilter() {
	if m.logFilter == logFilterAll {
		m.logFilter = logFilterOutput
	} else {
		m.logFilter = logFilterAll
	}
	m.syncLogViewportContent(true)
}

func (m *model) applyUpdate(update simulator.Update) tea.Cmd {
	replayOutput := maps.Clone(m.outputPressed)
	m.state = update.State
	if update.Bindings != nil {
		m.bindings = update.Bindings
	} else {
		m.bindings = make(map[string]simulator.BindingInfo)
	}
	m.physicalPressed = sliceToSet(update.PhysicalPressed)
	m.outputPressed = sliceToSet(update.OutputPressed)

	if update.State.Exited {
		clear(m.latchedKeys)
		clear(m.mouseHeld)
		clear(m.flashPhysical)
		clear(m.flashOutput)
	}

	flashed := false
	for _, ev := range update.Events {
		if m.recordPressFlash(ev) {
			flashed = true
		}
		if (ev.Source == simulator.SourceSynthetic || ev.Source == simulator.SourcePassthrough) && ev.Key != "" {
			switch ev.Kind {
			case "press":
				// Holding Caps Lock repeats the press but toggles only once.
				repeatedCaps := ev.Key == keyCaps && replayOutput[ev.Key]
				replayOutput[ev.Key] = true
				if !repeatedCaps {
					m.textBuf.applyOutputKey(ev.Key, replayOutput, m.keyboardLayout)
				}
			case "release":
				delete(replayOutput, ev.Key)
			}
		}
	}

	if len(update.Events) > 0 {
		m.events = append(m.events, update.Events...)
		if len(m.events) > maxLogEntries {
			m.events = slices.Clone(m.events[len(m.events)-maxLogEntries:])
		}
		m.syncLogViewportContent(true)
	}

	if !flashed {
		return nil
	}
	seq := m.flashSeq
	return tea.Tick(keyFlashDuration, func(time.Time) tea.Msg {
		return keyFlashExpireMsg{seq: seq}
	})
}

func (m *model) recordPressFlash(ev simulator.LogEvent) bool {
	if ev.Kind != "press" || ev.Key == "" {
		return false
	}
	switch ev.Source {
	case simulator.SourceInput:
		m.flashSeq++
		m.flashPhysical[ev.Key] = m.flashSeq
		return true
	case simulator.SourceSynthetic, simulator.SourcePassthrough:
		m.flashSeq++
		m.flashOutput[ev.Key] = m.flashSeq
		return true
	case simulator.SourceControl:
		return false
	default:
		return false
	}
}

func (m *model) expireFlash(seq uint64) {
	for k, s := range m.flashPhysical {
		if s <= seq {
			delete(m.flashPhysical, k)
		}
	}
	for k, s := range m.flashOutput {
		if s <= seq {
			delete(m.flashOutput, k)
		}
	}
}

func (m *model) syncLogViewportContent(scrollToBottom bool) {
	filtered := m.filteredEvents()
	if len(filtered) == 0 {
		m.logView.SetContent(m.styles.hint.Render("No events recorded yet."))
		return
	}
	lines := make([]string, len(filtered))
	for i, ev := range filtered {
		lines[i] = m.formatLogEvent(ev)
	}
	m.logView.SetContent(strings.Join(lines, "\n"))
	if scrollToBottom {
		m.logView.GotoBottom()
	}
}

func (m model) filteredEvents() []simulator.LogEvent {
	if m.logFilter == logFilterAll {
		return m.events
	}
	filtered := make([]simulator.LogEvent, 0, len(m.events))
	for _, ev := range m.events {
		if ev.Source != simulator.SourceInput {
			filtered = append(filtered, ev)
		}
	}
	return filtered
}

func (m model) formatLogEvent(ev simulator.LogEvent) string {
	var badge string
	switch ev.Source {
	case simulator.SourceInput:
		badge = m.styles.logIn.Render("[IN]  ")
	case simulator.SourceSynthetic:
		badge = m.styles.logOut.Render("[OUT] ")
	case simulator.SourcePassthrough:
		badge = m.styles.logPass.Render("[PASS]")
	case simulator.SourceControl:
		badge = m.styles.logCtrl.Render("[CTRL]")
	}
	parts := []string{
		m.styles.hint.Render("#" + strconv.FormatUint(ev.Seq, 10)),
		badge,
	}
	if ev.Key != "" {
		parts = append(parts, ev.Key)
	}
	parts = append(parts, ev.Kind)
	if ev.Disposition != "" {
		parts = append(parts, "("+ev.Disposition+")")
	}
	if ev.Repeat {
		parts = append(parts, m.styles.hint.Render("repeat"))
	}
	if ev.Message != "" {
		parts = append(parts, ev.Message)
	}
	return strings.Join(parts, " ")
}

func (m model) renderLayout() (string, uiRegions) {
	var regions uiRegions

	header := m.renderHeader(&regions, 0)
	statusBar := m.renderStatusBar(&regions, lipgloss.Height(header))
	if m.quitConfirmOpen {
		quitPanel := m.renderQuitConfirmPanel(&regions, lipgloss.Height(header)+lipgloss.Height(statusBar))
		verb, discardKeys := "quit", "d / Ctrl+Q"
		if m.confirmAction == confirmOpenConfig {
			verb, discardKeys = "open", "d"
		}
		saveHelp := ""
		if m.canSaveOnQuit() {
			saveHelp = "s / y: save & " + verb + "  |  "
		}
		quitHelp := "Tab / Shift+Tab: move  |  Enter: select  |  " + saveHelp + discardKeys + ": discard & " + verb + "  |  Esc / n: cancel"
		return lipgloss.JoinVertical(lipgloss.Left, header, statusBar, quitPanel, m.styles.hint.Render(quitHelp)), regions
	}
	if m.saveAsOpen {
		saveAsPanel := m.renderSaveAsPanel(&regions, lipgloss.Height(header)+lipgloss.Height(statusBar))
		saveAsHelp := m.styles.hint.Render("Enter / Save: write file  |  Esc / Cancel: close  |  Ctrl+Q / Ctrl+C: quit")
		return lipgloss.JoinVertical(lipgloss.Left, header, statusBar, saveAsPanel, saveAsHelp), regions
	}
	if m.pickerOpen {
		pickerPanel := m.renderPickerPanel(&regions, lipgloss.Height(header)+lipgloss.Height(statusBar))
		pickerHelp := m.styles.hint.Render("Click / Enter: open or select .toml  |  Wheel / Up / Down: move  |  .. / Backspace: parent dir  |  Esc / Cancel: close")
		return lipgloss.JoinVertical(lipgloss.Left, header, statusBar, pickerPanel, pickerHelp), regions
	}
	if m.editorOpen {
		editorPanel := m.renderEditorPanel(&regions, lipgloss.Height(header)+lipgloss.Height(statusBar))
		editorHelp := m.styles.hint.Render("Type to edit TOML  |  Ctrl+S / Apply: apply to simulator  |  Esc / Cancel: close  |  Ctrl+Q / Ctrl+C: quit")
		return lipgloss.JoinVertical(lipgloss.Left, header, statusBar, editorPanel, editorHelp), regions
	}

	plan := m.planLayout()
	panels := []string{header, statusBar}
	y := lipgloss.Height(header) + lipgloss.Height(statusBar)
	addPanel := func(panel string) {
		panels = append(panels, panel)
		y += lipgloss.Height(panel)
	}
	addPanel(m.renderKeyboardPanel(&regions, y, plan.keyHeight))
	if plan.logRows > 0 {
		addPanel(m.renderLogPanel(&regions, y, plan.logRows))
	}
	addPanel(m.renderCapturePanel(&regions, y, plan.previewRows))
	addPanel(m.renderHelpBar())
	return lipgloss.JoinVertical(lipgloss.Left, panels...), regions
}

const maxPreviewRows = 3

type layoutPlan struct {
	keyHeight   int
	previewRows int
	logRows     int // 0 hides the log
}

// planLayout picks the tallest keys that leave room for the log, and hides the
// log only when even the shortest keys do not fit. Key height does not depend on
// the preview text, so the keyboard does not resize while typing.
func (m model) planLayout() layoutPlan {
	var regions uiRegions
	fixed := lipgloss.Height(m.renderHeader(&regions, 0)) +
		lipgloss.Height(m.renderStatusBar(&regions, 0)) +
		lipgloss.Height(m.renderHelpBar())
	captureHeight := func(previewRows int) int {
		return lipgloss.Height(m.renderCapturePanel(&regions, 0, previewRows))
	}
	minLogHeight := lipgloss.Height(m.renderLogPanel(&regions, 0, 1))

	spare := 0
	for _, keyHeight := range []int{4, 3, 1} {
		spare = m.height - fixed - captureHeight(1) - m.keyboardPanelHeight(keyHeight)
		if spare >= minLogHeight {
			previewRows := min(1+spare-minLogHeight, maxPreviewRows)
			extraPreview := captureHeight(previewRows) - captureHeight(1)
			return layoutPlan{
				keyHeight:   keyHeight,
				previewRows: previewRows,
				logRows:     1 + spare - minLogHeight - extraPreview,
			}
		}
	}
	return layoutPlan{keyHeight: 1, previewRows: min(max(1+spare, 1), maxPreviewRows)}
}

// fitLogView matches the log viewport to its drawn height, staying at the bottom
// if it was there.
func (m *model) fitLogView() {
	rows := max(m.planLayout().logRows, 1)
	if rows == m.logView.Height() {
		return
	}
	atBottom := m.logView.AtBottom()
	m.logView.SetHeight(rows)
	if atBottom {
		m.logView.GotoBottom()
	}
}

const minDialogRows = 3

// fitDialog resizes the file list or the editor so that the open dialog fills
// the terminal, including any error above it.
func (m *model) fitDialog() {
	if m.quitConfirmOpen || m.saveAsOpen || (!m.pickerOpen && !m.editorOpen) {
		return
	}
	content, _ := m.renderLayout()
	spare := m.height - lipgloss.Height(content)
	if m.editorOpen {
		m.editorArea.SetHeight(max(m.editorArea.Height()+spare, minDialogRows))
		return
	}
	rows := max(m.picker.Height()+spare, minDialogRows)
	resized := rows != m.picker.Height()
	if resized {
		m.picker.SetHeight(rows)
	}
	if resized || m.pickerCursorRow() < 0 {
		m.revealPickerCursor()
	}
}

// revealPickerCursor scrolls the picker to its selection. Resizing the picker
// leaves its visible range unchanged, so walk down from the top again.
func (m *model) revealPickerCursor() {
	target := m.picker.HighlightedPath()
	if target == "" {
		return // The directory is empty or still loading.
	}
	press := func(binding key.Binding) {
		m.picker, _ = m.picker.Update(tea.KeyPressMsg{Text: binding.Keys()[0]})
	}
	press(m.picker.KeyMap.GoToTop)
	for previous := ""; m.picker.HighlightedPath() != target && m.picker.HighlightedPath() != previous; {
		previous = m.picker.HighlightedPath()
		press(m.picker.KeyMap.Down)
	}
}

// dialogError renders an error for the space between a dialog's header and body.
func (m model) dialogError(text string, width int) []string {
	if text == "" {
		return nil
	}
	return []string{m.styles.errorText.Width(width).Render(text)}
}

type layoutItem struct {
	rendered string
	gapAfter int
	region   *rectRegion
}

func groupWrappedLines(items []layoutItem, maxWidth int) [][]layoutItem {
	var lines [][]layoutItem
	current := make([]layoutItem, 0, len(items))
	lineWidth := 0
	for _, item := range items {
		w := lipgloss.Width(item.rendered)
		gap := 0
		if len(current) > 0 {
			gap = current[len(current)-1].gapAfter
		}
		if len(current) > 0 && lineWidth+gap+w > maxWidth {
			lines = append(lines, current)
			current = nil
			lineWidth = 0
			gap = 0
		}
		current = append(current, item)
		lineWidth += gap + w
	}
	if len(current) > 0 {
		lines = append(lines, current)
	}
	return lines
}

func renderWrappedRow(items []layoutItem, startX, startY, maxWidth int) string {
	lines := groupWrappedLines(items, maxWidth)
	renderedLines := make([]string, 0, len(lines))
	y := startY
	for _, line := range lines {
		parts := make([]string, 0, len(line)*2-1)
		for i, item := range line {
			if i > 0 {
				parts = append(parts, strings.Repeat(" ", line[i-1].gapAfter))
			}
			parts = append(parts, item.rendered)
		}
		joined := lipgloss.JoinHorizontal(lipgloss.Center, parts...)
		lineHeight := lipgloss.Height(joined)
		x := startX
		for i, item := range line {
			if i > 0 {
				x += line[i-1].gapAfter
			}
			w := lipgloss.Width(item.rendered)
			h := lipgloss.Height(item.rendered)
			if item.region != nil {
				btnY := y + (lineHeight-h)/2
				*item.region = rectRegion{x1: x, y1: btnY, x2: x + w, y2: btnY + h}
			}
			x += w
		}
		renderedLines = append(renderedLines, joined)
		y += lineHeight
	}
	return strings.Join(renderedLines, "\n")
}

func (m model) renderHeader(regions *uiRegions, startY int) string {
	title := m.styles.title.Render("DvorakZ Simulator")
	relBtn := m.buttonStyle(btnReleaseAll, false).Render("Release All")
	resetBtn := m.buttonStyle(btnReset, true).Render("Reset")
	quitBtn := m.buttonStyle(btnQuit, false).Render("Quit")

	return renderWrappedRow([]layoutItem{
		{rendered: title, gapAfter: 2},
		{rendered: relBtn, gapAfter: 1, region: &regions.releaseAll},
		{rendered: resetBtn, gapAfter: 1, region: &regions.reset},
		{rendered: quitBtn, region: &regions.quit},
	}, 0, startY, max(m.width, 20))
}

func (m model) quitButtonStyle(id buttonID) lipgloss.Style {
	if m.activeBtn == id {
		return m.styles.buttonActive
	}
	if m.quitFocus == id {
		return m.styles.buttonPrimary
	}
	if m.hoveredBtn == id {
		return m.styles.buttonHover
	}
	return m.styles.button
}

func (m model) renderQuitConfirmPanel(regions *uiRegions, startY int) string {
	title := m.styles.badgeWarn.Render("WARNING") + " " + m.styles.panelTitle.Render("Unsaved Configuration Changes")
	question, verb := "Save before quitting?", "Quit"
	if m.confirmAction == confirmOpenConfig {
		question, verb = "Save before opening another configuration?", "Open"
	}
	body := "You have unsaved configuration changes. " + question
	if m.configPath != "" {
		body = "You have unsaved changes for " + displayConfigPath(m.configPath) + ". " + question
	}

	if m.externalEditorRunning {
		body = "The external editor is still open. Quit and discard its changes?"
	}

	innerWidth := max(m.width-2, 20)
	contentWidth := max(innerWidth-4, 1)
	bodyBlock := lipgloss.NewStyle().Width(contentWidth).Render(body)

	var items []layoutItem
	if m.canSaveOnQuit() {
		items = append(items, layoutItem{
			rendered: m.quitButtonStyle(btnQuitSave).Render("Save & " + verb),
			gapAfter: 1,
			region:   &regions.quitSave,
		})
	}
	items = append(items,
		layoutItem{
			rendered: m.quitButtonStyle(btnQuitDiscard).Render("Discard & " + verb),
			gapAfter: 1,
			region:   &regions.quitDiscard,
		},
		layoutItem{
			rendered: m.quitButtonStyle(btnQuitCancel).Render("Cancel"),
			region:   &regions.quitCancel,
		},
	)

	btnY := startY + 1 + lipgloss.Height(title) + 1 + lipgloss.Height(bodyBlock) + 1
	btnRow := renderWrappedRow(items, 2, btnY, contentWidth)
	content := strings.Join([]string{title, "", bodyBlock, "", btnRow}, "\n")
	return m.styles.panelFocused.Width(innerWidth).Render(content)
}

// pickerCursorRow returns the visible row of the selection, or -1 if it is off screen.
func (m model) pickerCursorRow() int {
	return slices.IndexFunc(strings.Split(ansi.Strip(m.picker.View()), "\n"), func(line string) bool {
		return strings.HasPrefix(line, m.picker.Cursor)
	})
}

func (m *model) movePickerToRow(relY int) bool {
	lines := strings.Split(ansi.Strip(m.picker.View()), "\n")
	if relY < 0 || relY >= len(lines) || strings.TrimSpace(lines[relY]) == "" {
		return false
	}
	curRow := m.pickerCursorRow()
	if curRow < 0 {
		return false
	}
	if delta := relY - curRow; delta > 0 {
		downMsg := tea.KeyPressMsg{Code: tea.KeyDown}
		for range delta {
			m.picker, _ = m.picker.Update(downMsg)
		}
	} else if delta < 0 {
		upMsg := tea.KeyPressMsg{Code: tea.KeyUp}
		for range -delta {
			m.picker, _ = m.picker.Update(upMsg)
		}
	}
	return true
}

func (m *model) handlePickerClick(relY int) tea.Cmd {
	if !m.movePickerToRow(relY) {
		return nil
	}
	enterMsg := tea.KeyPressMsg{Code: tea.KeyEnter}
	cmd := m.pressPickerKey(enterMsg)
	if didSelect, path := m.picker.DidSelectFile(enterMsg); didSelect {
		if err := m.loadConfigFile(path); err != nil {
			m.pickerErr = err.Error()
		} else {
			m.pickerOpen = false
			m.pickerErr = ""
		}
	}
	return cmd
}

func (m model) renderPickerPanel(regions *uiRegions, startY int) string {
	title := m.styles.panelTitle.Render("Select Configuration (.toml)")
	parentBtn := m.buttonStyle(btnPickerParent, false).Render("..")
	cancelBtn := m.buttonStyle(btnPickerCancel, false).Render("Cancel")

	innerWidth := max(m.width-2, 20)
	contentWidth := max(innerWidth-4, 1)
	header := renderWrappedRow([]layoutItem{
		{rendered: title, gapAfter: 2},
		{rendered: parentBtn, gapAfter: 1, region: &regions.pickerParent},
		{rendered: cancelBtn, region: &regions.pickerCancel},
	}, 2, startY+1, contentWidth)

	dirLine := m.styles.hint.Width(contentWidth).Render("Directory: " + m.picker.CurrentDirectory)
	// Wrapped names would shift the rows below them away from their click targets.
	rows := strings.Split(strings.TrimSuffix(m.picker.View(), "\n"), "\n")
	for i, row := range rows {
		rows[i] = ansi.Truncate(row, contentWidth, "…")
	}
	pickerView := strings.Join(rows, "\n")
	above := strings.Join(append([]string{header}, append(m.dialogError(m.pickerErr, contentWidth), dirLine)...), "\n")
	listY := startY + 1 + lipgloss.Height(above)
	regions.pickerList = rectRegion{
		x1: 2,
		y1: listY,
		x2: 2 + contentWidth,
		y2: listY + lipgloss.Height(pickerView),
	}

	return m.styles.panelFocused.Width(innerWidth).Render(above + "\n" + pickerView)
}

func (m model) renderSaveAsPanel(regions *uiRegions, startY int) string {
	title := m.styles.panelTitle.Render("Save Configuration As")
	inputView := m.saveAsInput.View()
	saveLabel := "Save"
	if m.overwritePath != "" {
		saveLabel = "Overwrite"
	}
	saveBtn := m.buttonStyle(btnSaveAsConfirm, true).Render(saveLabel)
	cancelBtn := m.buttonStyle(btnSaveAsCancel, false).Render("Cancel")

	innerWidth := max(m.width-2, 20)
	contentWidth := max(innerWidth-4, 1)
	btnY := startY + 1 + lipgloss.Height(title) + 1 + lipgloss.Height(inputView) + 1
	errView := m.styles.errorText.Width(contentWidth).Render(m.saveAsErr)
	if m.saveAsErr != "" {
		btnY += lipgloss.Height(errView) + 1
	}
	btnRow := renderWrappedRow([]layoutItem{
		{rendered: saveBtn, gapAfter: 1, region: &regions.saveAsConfirm},
		{rendered: cancelBtn, region: &regions.saveAsCancel},
	}, 2, btnY, contentWidth)

	parts := []string{title, "", inputView, ""}
	if m.saveAsErr != "" {
		parts = append(parts, errView, "")
	}
	parts = append(parts, btnRow)
	content := strings.Join(parts, "\n")
	return m.styles.panelFocused.Width(innerWidth).Render(content)
}

func (m model) renderEditorPanel(regions *uiRegions, startY int) string {
	title := m.styles.panelTitle.Render("Edit Configuration (TOML)")
	applyBtn := m.buttonStyle(btnEditorApply, true).Render("Apply")
	cancelBtn := m.buttonStyle(btnEditorCancel, false).Render("Cancel")

	innerWidth := max(m.width-2, 20)
	contentWidth := max(innerWidth-4, 1)
	header := renderWrappedRow([]layoutItem{
		{rendered: title, gapAfter: 2},
		{rendered: applyBtn, gapAfter: 1, region: &regions.editorApply},
		{rendered: cancelBtn, region: &regions.editorCancel},
	}, 2, startY+1, contentWidth)

	editorView := m.editorArea.View()
	above := strings.Join(append([]string{header}, m.dialogError(m.editorErr, contentWidth)...), "\n")
	editorY := startY + 1 + lipgloss.Height(above)
	regions.editorArea = rectRegion{
		x1: 2,
		y1: editorY,
		x2: 2 + lipgloss.Width(editorView),
		y2: editorY + lipgloss.Height(editorView),
	}

	return m.styles.panelFocused.Width(innerWidth).Render(above + "\n" + editorView)
}

func displayConfigPath(path string) string {
	if path == "" {
		return "(none)"
	}
	if !filepath.IsAbs(path) {
		return path
	}
	wd, err := os.Getwd()
	if err != nil {
		return path
	}
	rel, err := filepath.Rel(wd, path)
	if err != nil || len(rel) >= len(path) {
		return path
	}
	return rel
}

func (m model) renderStatusBar(regions *uiRegions, startY int) string {
	configLabel := displayConfigPath(m.configPath)
	if m.draftDirty {
		configLabel += " *"
	}
	cfgBtn := m.buttonStyle(btnConfig, false).Render("Config: " + configLabel)
	editBtn := m.buttonStyle(btnEditConfig, false).Render("Edit")
	extEditBtn := m.buttonStyle(btnExtEditConfig, false).Render("Open Editor")
	saveAsBtn := m.buttonStyle(btnSaveAsConfig, false).Render("Save As")

	activeLayer := m.state.ActiveLayer
	if activeLayer == "" {
		activeLayer = "(default)"
	}
	baseLayer := m.state.BaseLayer
	if baseLayer == "" {
		baseLayer = "(default)"
	}

	badgeItems := []layoutItem{
		{rendered: m.styles.badge.Render("Active: " + activeLayer), gapAfter: 1},
		{rendered: m.styles.badge.Render("Base: " + baseLayer), gapAfter: 1},
	}
	if len(m.state.ToggledLayers) > 0 {
		badgeItems = append(badgeItems, layoutItem{
			rendered: m.styles.badgeGreen.Render("Toggled: " + strings.Join(m.state.ToggledLayers, " -> ")),
			gapAfter: 1,
		})
	}
	if len(m.state.ActiveModifiers) > 0 {
		badgeItems = append(badgeItems, layoutItem{
			rendered: m.styles.badgeBlue.Render("Mods: " + strings.Join(m.state.ActiveModifiers, " + ")),
			gapAfter: 1,
		})
	}
	if m.state.Paused {
		badgeItems = append(badgeItems, layoutItem{rendered: m.styles.badgeWarn.Render("PAUSED"), gapAfter: 1})
	}
	if m.state.Exited {
		badgeItems = append(badgeItems, layoutItem{rendered: m.styles.badgeErr.Render("EXITED (click Reset)"), gapAfter: 1})
	}

	btnItems := []layoutItem{
		{rendered: cfgBtn, gapAfter: 1, region: &regions.configBtn},
		{rendered: editBtn, gapAfter: 1, region: &regions.editConfig},
		{rendered: extEditBtn, gapAfter: 1, region: &regions.extEditConfig},
		{rendered: saveAsBtn, gapAfter: 1, region: &regions.saveAsConfig},
	}
	if m.canSaveDraft() {
		btnItems = append(btnItems, layoutItem{
			rendered: m.buttonStyle(btnSaveConfig, true).Render("Save"),
			region:   &regions.saveConfig,
		})
	}

	maxWidth := max(m.width, 20)
	btnRow := renderWrappedRow(btnItems, 0, startY, maxWidth)
	badgeRow := renderWrappedRow(badgeItems, 0, startY+lipgloss.Height(btnRow), maxWidth)

	lines := []string{btnRow, badgeRow}
	if m.configErr != "" {
		lines = append(lines, m.styles.errorText.Render(m.configErr))
	} else if m.statusNotice != "" {
		lines = append(lines, m.styles.badgeGreen.Render(m.statusNotice))
	}
	return strings.Join(lines, "\n")
}

// visiblePreview wraps the output text and keeps the last rows up to the caret.
func (m model) visiblePreview(width, rows int) string {
	caret := m.styles.caret.Render(" ")
	before := m.textBuf.text[:m.textBuf.cursor] + caret
	lines := strings.Split(ansi.Hardwrap(before+m.textBuf.text[m.textBuf.cursor:], width, true), "\n")
	caretRow := strings.Count(ansi.Hardwrap(before, width, true), "\n")
	end := min(max(caretRow+1, rows), len(lines))
	return strings.Join(lines[max(end-rows, 0):end], "\n")
}

func (m model) renderCapturePanel(regions *uiRegions, startY, previewRows int) string {
	title := m.styles.panelTitle.Render("Output Text Preview & Keyboard Capture")
	left := title
	if m.textBuf.capsLock {
		left = lipgloss.JoinHorizontal(lipgloss.Center, title, "  ", m.styles.tagNeutral.Render("CAPS"))
	}
	clearBtn := m.buttonStyle(btnClearText, false).Render("Clear")
	innerWidth := max(m.width-2, 20)
	contentWidth := max(innerWidth-4, 1)

	var header string
	if lipgloss.Width(left)+1+lipgloss.Width(clearBtn) <= contentWidth {
		gap := max(contentWidth-lipgloss.Width(left)-lipgloss.Width(clearBtn), 1)
		header = lipgloss.JoinHorizontal(lipgloss.Center, left, strings.Repeat(" ", gap), clearBtn)
		btnX := 2 + lipgloss.Width(left) + gap
		regions.clearText = rectRegion{
			x1: btnX,
			y1: startY + 1,
			x2: btnX + lipgloss.Width(clearBtn),
			y2: startY + 1 + lipgloss.Height(clearBtn),
		}
	} else {
		items := []layoutItem{{rendered: title, gapAfter: 2}}
		if m.textBuf.capsLock {
			items = append(items, layoutItem{rendered: m.styles.tagNeutral.Render("CAPS"), gapAfter: 1})
		}
		items = append(items, layoutItem{rendered: clearBtn, region: &regions.clearText})
		header = renderWrappedRow(items, 2, startY+1, contentWidth)
	}

	hintText := "Type keys to simulate remapping, or click / right-click keys above."

	content := strings.Join([]string{
		header,
		m.styles.hint.Render(hintText),
		m.visiblePreview(contentWidth, previewRows),
	}, "\n")

	return m.styles.panelFocused.Width(innerWidth).Render(content)
}

func (m model) keyboardPanelHeight(keyHeight int) int {
	const borderRows = 2
	if !m.keyboardFits() {
		return lipgloss.Height(m.renderKeyboardPanel(&uiRegions{}, 0, keyHeight))
	}
	height := len(mainKeyboardRows)*keyHeight + borderRows
	if keyHeight > 1 {
		contentWidth := max(m.width-6, 16)
		height += lipgloss.Height(lipgloss.NewStyle().Width(contentWidth).Render(renderKeyboardLegend(m.styles)))
	}
	return height
}

// keyboardFits reports whether the keyboard rows fit without wrapping, which would
// move the keys away from their hitboxes.
func (m model) keyboardFits() bool {
	return m.width-panelFrameCols >= minKeyboardCols
}

func (m model) renderKeyboardPanel(regions *uiRegions, startY, keyHeight int) string {
	innerWidth := max(m.width-2, 20)
	if !m.keyboardFits() {
		notice := fmt.Sprintf("Widen the terminal to %d columns to show the keyboard.", minKeyboardCols+panelFrameCols)
		return m.styles.panel.Width(innerWidth).Render(m.styles.hint.Render(notice))
	}
	kbRender := renderVirtualKeyboard(keyboardRenderParams{
		bindings:        m.bindings,
		physicalPressed: mergePressed(m.physicalPressed, m.flashPhysical),
		outputPressed:   mergePressed(m.outputPressed, m.flashOutput),
		latchedKeys:     m.latchedKeys,
		styles:          m.styles,
		availWidth:      m.width - panelFrameCols,
		keyHeight:       keyHeight,
	})
	rendered := m.styles.panel.Width(innerWidth).Render(kbRender.content)
	regions.keyboardX = 2
	regions.keyboardY = startY + 1
	regions.keyHitboxes = kbRender.hitboxes
	return rendered
}

func (m model) renderLogPanel(regions *uiRegions, startY, viewHeight int) string {
	title := m.styles.panelTitle.Render("Event Log")
	filterLabel := "Filter: All"
	if m.logFilter == logFilterOutput {
		filterLabel = "Filter: Output & Control"
	}
	filterBtn := m.buttonStyle(btnLogFilter, false).Width(28).Render(filterLabel)
	clearBtn := m.buttonStyle(btnClearLog, false).Render("Clear")
	left := lipgloss.JoinHorizontal(lipgloss.Center, title, "  ", filterBtn)
	innerWidth := max(m.width-2, 20)
	contentWidth := max(innerWidth-4, 1)

	var header string
	if lipgloss.Width(left)+1+lipgloss.Width(clearBtn) <= contentWidth {
		gap := max(contentWidth-lipgloss.Width(left)-lipgloss.Width(clearBtn), 1)
		header = lipgloss.JoinHorizontal(lipgloss.Center, left, strings.Repeat(" ", gap), clearBtn)
		btnY := startY + 1
		filterX := 2 + lipgloss.Width(title) + 2
		filterW := lipgloss.Width(filterBtn)
		btnH := lipgloss.Height(filterBtn)
		regions.logFilter = rectRegion{x1: filterX, y1: btnY, x2: filterX + filterW, y2: btnY + btnH}
		clearX := 2 + lipgloss.Width(left) + gap
		regions.clearLog = rectRegion{x1: clearX, y1: btnY, x2: clearX + lipgloss.Width(clearBtn), y2: btnY + btnH}
	} else {
		header = renderWrappedRow([]layoutItem{
			{rendered: title, gapAfter: 2},
			{rendered: filterBtn, gapAfter: 1, region: &regions.logFilter},
			{rendered: clearBtn, region: &regions.clearLog},
		}, 2, startY+1, contentWidth)
	}

	lv := m.logView
	lv.SetHeight(viewHeight)
	content := header + "\n" + lv.View()
	rendered := m.styles.panel.Width(innerWidth).Render(content)
	totalW := lipgloss.Width(rendered)
	totalH := lipgloss.Height(rendered)
	regions.logPanel = rectRegion{x1: 0, y1: startY, x2: totalW, y2: startY + totalH}
	return rendered
}

func (m model) renderHelpBar() string {
	return m.styles.hint.Render(
		"Type any key to simulate  |  Click key: press  |  Right-click key: latch  |  Ctrl+O: config  |  Ctrl+Q / Ctrl+C: quit",
	)
}

func sliceToSet(items []string) map[string]bool {
	set := make(map[string]bool, len(items))
	for _, item := range items {
		set[item] = true
	}
	return set
}

func mergePressed(held map[string]bool, flashed map[string]uint64) map[string]bool {
	if len(flashed) == 0 {
		return held
	}
	merged := maps.Clone(held)
	if merged == nil {
		merged = make(map[string]bool, len(flashed))
	}
	for k := range flashed {
		merged[k] = true
	}
	return merged
}
