package simtui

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

type asyncUpdateMsg struct {
	update simulator.Update
}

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
	editorOpen      bool
	editorErr       string
	quitConfirmOpen bool
	quitFocus       buttonID
	saveAsInput     textinput.Model
	saveAsOpen      bool
	saveAsErr       string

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

	supportsEventTypes bool
	width              int
	height             int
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
		return m.handleKeyRelease(msg), nil
	case tea.MouseReleaseMsg:
		m.releaseMouseHeld()
		return m, nil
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
		m.supportsEventTypes = msg.SupportsEventTypes()
		return m, nil, true
	case asyncUpdateMsg:
		return m, m.applyUpdate(msg.update), true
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
		m.handleEditorFinished(msg)
		return m, nil, true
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
	case "s", "S":
		if m.canSaveOnQuit() {
			return m, m.saveAndQuit()
		}
	case "d", "D", "y", "Y", keyCtrlC, keyCtrlQ:
		return m, tea.Quit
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
	var cmd tea.Cmd
	m.saveAsInput, cmd = m.saveAsInput.Update(msg)
	return m, cmd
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
	var cmd tea.Cmd
	m.saveAsInput, cmd = m.saveAsInput.Update(msg)
	return m, cmd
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
		m.closeTUIEditor()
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
	var cmd tea.Cmd
	m.picker, cmd = m.picker.Update(msg)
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

func (m model) View() tea.View {
	content, _ := m.renderLayout()
	v := tea.NewView(content)
	v.AltScreen = true
	v.MouseMode = tea.MouseModeAllMotion
	v.KeyboardEnhancements.ReportEventTypes = true
	return v
}

func (m *model) handleWindowSize(msg tea.WindowSizeMsg) {
	m.width = msg.Width
	m.height = msg.Height
	innerWidth := max(msg.Width-4, 20)
	m.logView.SetWidth(innerWidth)
	m.logView.SetHeight(m.computeLogViewHeight())
	m.picker.SetHeight(max(msg.Height-12, 6))
	if m.editorOpen {
		m.editorArea.SetWidth(max(msg.Width-6, 20))
		m.editorArea.SetHeight(max(msg.Height-14, 6))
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
		return m, m.openConfigPicker()
	}
	key := msg.Key()
	if m.supportsEventTypes {
		if keyName, _, ok := teaKeyToName(key); ok {
			return m, m.sendKey(keyName, keyboard.Press)
		}
		return m, nil
	}
	var cmd tea.Cmd
	for _, step := range teaKeyToTapSteps(key) {
		if c := m.sendKey(step.keyName, step.kind); c != nil {
			cmd = c
		}
	}
	return m, cmd
}

func (m model) handleKeyRelease(msg tea.KeyReleaseMsg) model {
	if !m.supportsEventTypes {
		return m
	}
	keyName, _, ok := teaKeyToName(msg.Key())
	if !ok || m.latchedKeys[keyName] {
		return m
	}
	m.sendKey(keyName, keyboard.Release)
	return m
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
		return true, m.saveAndQuit()
	case btnQuitDiscard:
		return true, tea.Quit
	case btnQuitCancel:
		m.quitConfirmOpen = false
		return true, m.flashButton(btnQuitCancel)
	case btnConfig:
		return true, m.toggleConfigPicker()
	case btnPickerParent:
		var cmd tea.Cmd
		m.picker, cmd = m.picker.Update(tea.KeyPressMsg{Code: tea.KeyBackspace})
		return true, tea.Batch(cmd, m.flashButton(btnPickerParent))
	case btnPickerCancel:
		m.pickerOpen = false
		m.pickerErr = ""
		return true, m.flashButton(btnPickerCancel)
	case btnEditConfig:
		return true, m.toggleTUIEditor()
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
		m.closeTUIEditor()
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
	m.closeTUIEditor()
	if m.pickerOpen {
		m.pickerOpen = false
		m.pickerErr = ""
		return m.flashButton(btnConfig)
	}
	return tea.Batch(m.openConfigPicker(), m.flashButton(btnConfig))
}

func (m *model) toggleTUIEditor() tea.Cmd {
	m.quitConfirmOpen = false
	m.closeSaveAs()
	if m.editorOpen {
		m.closeTUIEditor()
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
	m.picker = newConfigPicker(m.configPath, m.height)
	return m.picker.Init()
}

func newConfigPicker(configPath string, height int) filepicker.Model {
	fp := filepicker.New()
	fp.AllowedTypes = []string{".toml"}
	fp.AutoHeight = false
	fp.SetHeight(max(height-12, 6))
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

func (m *model) releaseMouseHeld() {
	if len(m.mouseHeld) == 0 {
		return
	}
	for keyName := range m.mouseHeld {
		delete(m.mouseHeld, keyName)
		if !m.latchedKeys[keyName] {
			m.sendKey(keyName, keyboard.Release)
		}
	}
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
				replayOutput[ev.Key] = true
				m.textBuf.applyOutputKey(ev.Key, replayOutput)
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
		quitHelp := "Tab / Shift+Tab: move  |  Enter: select  |  d / y / Ctrl+Q: discard & quit  |  Esc / n: cancel"
		if m.canSaveOnQuit() {
			quitHelp = "Tab / Shift+Tab: move  |  Enter: select  |  s: save & quit  |  d / y / Ctrl+Q: discard & quit  |  Esc / n: cancel"
		}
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

	kbY := lipgloss.Height(header) + lipgloss.Height(statusBar)
	kbPanel := m.renderKeyboardPanel(&regions, kbY)
	topHeight := kbY + lipgloss.Height(kbPanel)

	var dummyRegions uiRegions
	captureProbe := m.renderCapturePanel(&dummyRegions, 0)
	helpBar := m.renderHelpBar()
	bottomHeight := lipgloss.Height(captureProbe) + lipgloss.Height(helpBar)

	logViewHeight := max(m.height-topHeight-bottomHeight-5, 1)
	logPanel := m.renderLogPanel(&regions, topHeight, logViewHeight)

	captureY := topHeight + lipgloss.Height(logPanel)
	capturePanel := m.renderCapturePanel(&regions, captureY)

	content := lipgloss.JoinVertical(
		lipgloss.Left,
		header,
		statusBar,
		kbPanel,
		logPanel,
		capturePanel,
		helpBar,
	)
	return content, regions
}

func (m model) computeLogViewHeight() int {
	var regions uiRegions
	header := m.renderHeader(&regions, 0)
	statusBar := m.renderStatusBar(&regions, 0)
	kbPanel := m.renderKeyboardPanel(&regions, 0)
	capturePanel := m.renderCapturePanel(&regions, 0)
	helpBar := m.renderHelpBar()
	used := lipgloss.Height(header) +
		lipgloss.Height(statusBar) +
		lipgloss.Height(kbPanel) +
		lipgloss.Height(capturePanel) +
		lipgloss.Height(helpBar) + 5
	return max(m.height-used, 1)
}

func (m model) renderHeader(regions *uiRegions, startY int) string {
	title := m.styles.title.Render("DvorakZ Simulator")
	relBtn := m.buttonStyle(btnReleaseAll, false).Render("Release All")
	resetBtn := m.buttonStyle(btnReset, true).Render("Reset")
	quitBtn := m.buttonStyle(btnQuit, false).Render("Quit")

	row := lipgloss.JoinHorizontal(lipgloss.Center, title, "  ", relBtn, " ", resetBtn, " ", quitBtn)
	btnHeight := lipgloss.Height(relBtn)
	rowHeight := lipgloss.Height(row)
	btnY := startY + (rowHeight-btnHeight)/2

	x := lipgloss.Width(title) + 2
	placeBtn := func(rendered string) rectRegion {
		w := lipgloss.Width(rendered)
		r := rectRegion{x1: x, y1: btnY, x2: x + w, y2: btnY + btnHeight}
		x += w + 1
		return r
	}
	regions.releaseAll = placeBtn(relBtn)
	regions.reset = placeBtn(resetBtn)
	regions.quit = placeBtn(quitBtn)

	return row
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
	body := "You have unsaved configuration changes. Save before quitting?"
	if m.configPath != "" {
		body = "You have unsaved changes for " + m.configPath + ". Save before quitting?"
	}

	var buttons []string
	var saveBtn string
	if m.canSaveOnQuit() {
		saveBtn = m.quitButtonStyle(btnQuitSave).Render("Save & Quit")
		buttons = append(buttons, saveBtn, " ")
	}
	discardBtn := m.quitButtonStyle(btnQuitDiscard).Render("Discard & Quit")
	cancelBtn := m.quitButtonStyle(btnQuitCancel).Render("Cancel")
	buttons = append(buttons, discardBtn, " ", cancelBtn)
	btnRow := lipgloss.JoinHorizontal(lipgloss.Center, buttons...)

	content := strings.Join([]string{title, "", body, "", btnRow}, "\n")
	innerWidth := max(m.width-2, 20)
	rendered := m.styles.panelFocused.Width(innerWidth).Render(content)

	btnY := startY + 1 + lipgloss.Height(title) + 1 + lipgloss.Height(body) + 1
	x := 2
	placeBtn := func(btn string) rectRegion {
		w := lipgloss.Width(btn)
		h := lipgloss.Height(btn)
		r := rectRegion{x1: x, y1: btnY, x2: x + w, y2: btnY + h}
		x += w + 1
		return r
	}
	if saveBtn != "" {
		regions.quitSave = placeBtn(saveBtn)
	}
	regions.quitDiscard = placeBtn(discardBtn)
	regions.quitCancel = placeBtn(cancelBtn)
	return rendered
}

func (m *model) movePickerToRow(relY int) bool {
	lines := strings.Split(ansi.Strip(m.picker.View()), "\n")
	if relY < 0 || relY >= len(lines) || strings.TrimSpace(lines[relY]) == "" {
		return false
	}
	curRow := -1
	for i, line := range lines {
		if strings.HasPrefix(line, m.picker.Cursor) {
			curRow = i
			break
		}
	}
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
	var cmd tea.Cmd
	m.picker, cmd = m.picker.Update(enterMsg)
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
	header := lipgloss.JoinHorizontal(lipgloss.Center, title, "  ", parentBtn, " ", cancelBtn)

	btnHeight := lipgloss.Height(parentBtn)
	btnY := startY + 1 + (lipgloss.Height(header)-btnHeight)/2
	parentX := 2 + lipgloss.Width(title) + 2
	parentW := lipgloss.Width(parentBtn)
	regions.pickerParent = rectRegion{x1: parentX, y1: btnY, x2: parentX + parentW, y2: btnY + btnHeight}
	cancelX := parentX + parentW + 1
	regions.pickerCancel = rectRegion{x1: cancelX, y1: btnY, x2: cancelX + lipgloss.Width(cancelBtn), y2: btnY + btnHeight}

	dirLine := m.styles.hint.Render("Directory: " + m.picker.CurrentDirectory)
	pickerView := m.picker.View()
	innerWidth := max(m.width-2, 20)
	listY := startY + 1 + lipgloss.Height(header) + lipgloss.Height(dirLine)
	regions.pickerList = rectRegion{
		x1: 2,
		y1: listY,
		x2: 2 + max(innerWidth-4, 1),
		y2: listY + lipgloss.Height(pickerView),
	}

	parts := []string{header, dirLine, pickerView}
	if m.pickerErr != "" {
		parts = append(parts, m.styles.errorText.Render(m.pickerErr))
	}
	return m.styles.panelFocused.Width(innerWidth).Render(strings.Join(parts, "\n"))
}

func (m model) renderSaveAsPanel(regions *uiRegions, startY int) string {
	title := m.styles.panelTitle.Render("Save Configuration As")
	inputView := m.saveAsInput.View()
	saveBtn := m.buttonStyle(btnSaveAsConfirm, true).Render("Save")
	cancelBtn := m.buttonStyle(btnSaveAsCancel, false).Render("Cancel")
	btnRow := lipgloss.JoinHorizontal(lipgloss.Center, saveBtn, " ", cancelBtn)

	parts := []string{title, "", inputView, ""}
	if m.saveAsErr != "" {
		parts = append(parts, m.styles.errorText.Render(m.saveAsErr), "")
	}
	parts = append(parts, btnRow)
	content := strings.Join(parts, "\n")

	innerWidth := max(m.width-2, 20)
	rendered := m.styles.panelFocused.Width(innerWidth).Render(content)

	btnY := startY + 1 + lipgloss.Height(title) + 1 + lipgloss.Height(inputView) + 1
	if m.saveAsErr != "" {
		btnY += lipgloss.Height(m.styles.errorText.Render(m.saveAsErr)) + 1
	}
	x := 2
	placeBtn := func(btn string) rectRegion {
		w := lipgloss.Width(btn)
		h := lipgloss.Height(btn)
		r := rectRegion{x1: x, y1: btnY, x2: x + w, y2: btnY + h}
		x += w + 1
		return r
	}
	regions.saveAsConfirm = placeBtn(saveBtn)
	regions.saveAsCancel = placeBtn(cancelBtn)
	return rendered
}

func (m model) renderEditorPanel(regions *uiRegions, startY int) string {
	title := m.styles.panelTitle.Render("Edit Configuration (TOML)")
	applyBtn := m.buttonStyle(btnEditorApply, true).Render("Apply")
	cancelBtn := m.buttonStyle(btnEditorCancel, false).Render("Cancel")
	header := lipgloss.JoinHorizontal(lipgloss.Center, title, "  ", applyBtn, " ", cancelBtn)

	btnHeight := lipgloss.Height(applyBtn)
	btnY := startY + 1 + (lipgloss.Height(header)-btnHeight)/2
	applyX := 2 + lipgloss.Width(title) + 2
	applyW := lipgloss.Width(applyBtn)
	regions.editorApply = rectRegion{x1: applyX, y1: btnY, x2: applyX + applyW, y2: btnY + btnHeight}
	cancelX := applyX + applyW + 1
	regions.editorCancel = rectRegion{x1: cancelX, y1: btnY, x2: cancelX + lipgloss.Width(cancelBtn), y2: btnY + btnHeight}

	editorView := m.editorArea.View()
	editorY := startY + 1 + lipgloss.Height(header)
	regions.editorArea = rectRegion{
		x1: 2,
		y1: editorY,
		x2: 2 + lipgloss.Width(editorView),
		y2: editorY + lipgloss.Height(editorView),
	}

	parts := []string{header, editorView}
	if m.editorErr != "" {
		parts = append(parts, m.styles.errorText.Render(m.editorErr))
	}
	innerWidth := max(m.width-2, 20)
	return m.styles.panelFocused.Width(innerWidth).Render(strings.Join(parts, "\n"))
}

func (m model) renderStatusBar(regions *uiRegions, startY int) string {
	configLabel := m.configPath
	if configLabel == "" {
		configLabel = "(none)"
	}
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

	badges := []string{
		m.styles.badge.Render("Active: " + activeLayer),
		m.styles.badge.Render("Base: " + baseLayer),
	}
	if len(m.state.ToggledLayers) > 0 {
		badges = append(badges, m.styles.badgeGreen.Render("Toggled: "+strings.Join(m.state.ToggledLayers, " -> ")))
	}
	if len(m.state.ActiveModifiers) > 0 {
		badges = append(badges, m.styles.badgeBlue.Render("Mods: "+strings.Join(m.state.ActiveModifiers, " + ")))
	}
	if m.state.Paused {
		badges = append(badges, m.styles.badgeWarn.Render("PAUSED"))
	}
	if m.state.Exited {
		badges = append(badges, m.styles.badgeErr.Render("EXITED (click Reset)"))
	}

	rowParts := []string{cfgBtn, " ", editBtn, " ", extEditBtn, " ", saveAsBtn}
	var saveBtn string
	if m.canSaveDraft() {
		saveBtn = m.buttonStyle(btnSaveConfig, true).Render("Save")
		rowParts = append(rowParts, " ", saveBtn)
	}
	btnRow := lipgloss.JoinHorizontal(lipgloss.Center, rowParts...)

	btnHeight := lipgloss.Height(cfgBtn)
	btnY := startY + (lipgloss.Height(btnRow)-btnHeight)/2
	x := 0
	placeBtn := func(rendered string) rectRegion {
		w := lipgloss.Width(rendered)
		r := rectRegion{x1: x, y1: btnY, x2: x + w, y2: btnY + btnHeight}
		x += w + 1
		return r
	}
	regions.configBtn = placeBtn(cfgBtn)
	regions.editConfig = placeBtn(editBtn)
	regions.extEditConfig = placeBtn(extEditBtn)
	regions.saveAsConfig = placeBtn(saveAsBtn)
	if saveBtn != "" {
		regions.saveConfig = placeBtn(saveBtn)
	}

	lines := []string{btnRow, strings.Join(badges, " ")}
	if m.configErr != "" {
		lines = append(lines, m.styles.errorText.Render(m.configErr))
	} else if m.statusNotice != "" {
		lines = append(lines, m.styles.badgeGreen.Render(m.statusNotice))
	}
	return strings.Join(lines, "\n")
}

func (m model) renderCapturePanel(regions *uiRegions, startY int) string {
	title := m.styles.panelTitle.Render("Output Text Preview & Keyboard Capture")
	left := title
	if m.textBuf.capsLock {
		left = lipgloss.JoinHorizontal(lipgloss.Center, title, "  ", m.styles.tagNeutral.Render("CAPS"))
	}
	clearBtn := m.buttonStyle(btnClearText, false).Render("Clear")
	innerWidth := max(m.width-2, 20)
	contentWidth := max(innerWidth-4, 1)
	gap := max(contentWidth-lipgloss.Width(left)-lipgloss.Width(clearBtn), 1)
	header := lipgloss.JoinHorizontal(lipgloss.Center, left, strings.Repeat(" ", gap), clearBtn)

	hintText := "Type keys to simulate remapping, or click / right-click keys above."

	caret := m.styles.caret.Render(" ")
	outputText := m.textBuf.text[:m.textBuf.cursor] + caret + m.textBuf.text[m.textBuf.cursor:]
	content := strings.Join([]string{
		header,
		m.styles.hint.Render(hintText),
		outputText,
	}, "\n")

	rendered := m.styles.panelFocused.Width(innerWidth).Render(content)

	btnW := lipgloss.Width(clearBtn)
	btnH := lipgloss.Height(clearBtn)
	btnX := 2 + lipgloss.Width(left) + gap
	regions.clearText = rectRegion{x1: btnX, y1: startY + 1, x2: btnX + btnW, y2: startY + 1 + btnH}
	return rendered
}

func (m model) renderKeyboardPanel(regions *uiRegions, startY int) string {
	kbRender := renderVirtualKeyboard(keyboardRenderParams{
		bindings:        m.bindings,
		physicalPressed: mergePressed(m.physicalPressed, m.flashPhysical),
		outputPressed:   mergePressed(m.outputPressed, m.flashOutput),
		latchedKeys:     m.latchedKeys,
		styles:          m.styles,
		availWidth:      m.width - 6,
		compact:         m.height < 42,
	})
	innerWidth := max(m.width-2, 20)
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
	gap := max(contentWidth-lipgloss.Width(left)-lipgloss.Width(clearBtn), 1)
	header := lipgloss.JoinHorizontal(lipgloss.Center, left, strings.Repeat(" ", gap), clearBtn)

	lv := m.logView
	lv.SetHeight(viewHeight)
	content := header + "\n" + lv.View()
	rendered := m.styles.panel.Width(innerWidth).Render(content)
	totalW := lipgloss.Width(rendered)
	totalH := lipgloss.Height(rendered)
	regions.logPanel = rectRegion{x1: 0, y1: startY, x2: totalW, y2: startY + totalH}

	btnY := startY + 1
	filterX := 2 + lipgloss.Width(title) + 2
	filterW := lipgloss.Width(filterBtn)
	btnH := lipgloss.Height(filterBtn)
	regions.logFilter = rectRegion{x1: filterX, y1: btnY, x2: filterX + filterW, y2: btnY + btnH}
	clearX := 2 + lipgloss.Width(left) + gap
	regions.clearLog = rectRegion{x1: clearX, y1: btnY, x2: clearX + lipgloss.Width(clearBtn), y2: btnY + btnH}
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
