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

	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/textinput"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/zakuro9715/DvorakZ/config/formats"
	"github.com/zakuro9715/DvorakZ/internal/simulator"
	"github.com/zakuro9715/DvorakZ/keyboard"
)

const (
	maxLogEntries    = 300
	keyFlashDuration = 150 * time.Millisecond
	keyCtrlC         = "ctrl+c"
	keyCtrlQ         = "ctrl+q"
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

type dialogKind int

const (
	dialogNone dialogKind = iota
	dialogPicker
	dialogEditor
	dialogSaveAs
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
	btnCount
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
	for id := btnNone + 1; id < btnCount; id++ {
		if r.buttons[id].contains(x, y) {
			return id
		}
	}
	return btnNone
}

type uiRegions struct {
	buttons     [btnCount]rectRegion
	pickerList  rectRegion
	editorArea  rectRegion
	logPanel    rectRegion
	keyboardX   int
	keyboardY   int
	keyHitboxes []keyHitbox
}

type model struct {
	session         *simulator.Session
	styles          uiStyles
	configPath      string
	configFormat    formats.Format // formats.Auto follows the extension of configPath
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
	editorErr       string
	quitConfirmOpen bool
	confirmAction   confirmAction
	quitFocus       buttonID
	saveAsInput     textinput.Model
	saveAsErr       string
	overwritePath   string
	overwriteSource string
	overwriteWarned bool
	dialog          dialogKind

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

	textBuf   textBuffer
	events    []simulator.LogEvent
	logFilter logFilterMode
	picker    configPicker
	pickerErr string

	reportsAllKeys bool
	width          int
	height         int
}

func newModel(configPath, configSource string, format formats.Format) (model, error) {
	lv := viewport.New(viewport.WithWidth(76), viewport.WithHeight(6))
	lv.MouseWheelEnabled = true

	sess := simulator.NewSession()
	update := sess.SetPreviewKeys(allPreviewKeys())

	if configPath == "" && configSource != "" {
		configPath = simulator.DefaultConfigName(format)
	}

	m := model{
		session:         sess,
		styles:          newUIStyles(),
		configPath:      configPath,
		configFormat:    format,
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
		res := sess.LoadConfigAs(configPath, format, configSource)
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
	if _, isMotion := msg.(tea.MouseMotionMsg); isMotion {
		return next, cmd
	}
	if next.dialogOpen() {
		next.fitDialog()
	} else {
		next.fitLogView()
	}
	return next, cmd
}

func (m model) dispatch(msg tea.Msg) (model, tea.Cmd) {
	if m.quitConfirmOpen {
		return m.updateQuitConfirm(msg)
	}
	switch m.dialog {
	case dialogSaveAs:
		return m.updateSaveAs(msg)
	case dialogPicker:
		return m.updatePicker(msg)
	case dialogEditor:
		return m.updateEditor(msg)
	case dialogNone:
	}
	if next, cmd, ok := m.handleCommonMsg(msg); ok {
		return next, cmd
	}
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		return m.handleKeyPress(msg)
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
	case tea.KeyReleaseMsg:
		next, cmd := m.handleKeyRelease(msg)
		return next, cmd, true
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
		if !m.quitConfirmOpen && m.dialog == dialogPicker && regions.pickerList.contains(mouse.X, mouse.Y) {
			m.picker.hoverRow(mouse.Y - regions.pickerList.y1)
		}
		if !m.quitConfirmOpen && m.dialog == dialogEditor {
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
			m.picker.move(-1)
			return m, nil
		}
		if mouse.Button == tea.MouseWheelDown {
			m.picker.move(1)
		}
		return m, nil
	}
	return m, nil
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
		return m, m.applyTUIEditor()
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
		m.closePicker()
	case "up", "k", "ctrl+p":
		m.picker.move(-1)
	case keyDown, "j", "ctrl+n":
		m.picker.move(1)
	case "pgup", "K":
		m.picker.move(-max(m.picker.height, 1))
	case "pgdown", "J":
		m.picker.move(max(m.picker.height, 1))
	case "g", keyHome:
		m.picker.moveToTop()
	case "G", keyEnd:
		m.picker.moveToBottom()
	case "backspace", keyLeft, "h":
		m.pickerGoBack()
	case "l", keyRight:
		return m, m.pickerSelect(false)
	case keyEnter:
		return m, m.pickerSelect(true)
	}
	return m, nil
}

func (m *model) pickerGoBack() {
	if err := m.picker.goBack(); err != nil {
		m.pickerErr = err.Error()
		return
	}
	m.pickerErr = ""
}

func (m *model) pickerSelect(allowFile bool) tea.Cmd {
	path, err := m.picker.openSelected(allowFile)
	if err != nil {
		m.pickerErr = err.Error()
		return nil
	}
	if path == "" {
		m.pickerErr = ""
		return nil
	}
	cmd, err := m.loadConfigFile(path)
	if err != nil {
		m.pickerErr = err.Error()
		return cmd
	}
	m.closePicker()
	return cmd
}

func (m model) dialogOpen() bool {
	return m.quitConfirmOpen || m.dialog != dialogNone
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
	m.logView.SetWidth(max(msg.Width-panelFrameCols, 16))
	if m.dialog == dialogEditor {
		m.editorArea.SetWidth(max(msg.Width-6, 20))
	}
	if m.dialog == dialogSaveAs {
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
		if step.kind == keyboard.Release && (m.latchedKeys[step.keyName] || m.mouseHeld[step.keyName]) {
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
		if !m.quitConfirmOpen && m.dialog == dialogPicker && regions.pickerList.contains(mouse.X, mouse.Y) {
			return m, m.handlePickerClick(mouse.Y - regions.pickerList.y1)
		}
		if !m.quitConfirmOpen && m.dialog == dialogEditor && regions.editorArea.contains(mouse.X, mouse.Y) {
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
		m.pickerGoBack()
		return true, m.flashButton(btnPickerParent)
	case btnPickerCancel:
		m.closePicker()
		return true, m.flashButton(btnPickerCancel)
	case btnEditConfig:
		return true, m.showTUIEditor()
	case btnExtEditConfig:
		m.quitConfirmOpen = false
		m.closeSaveAs()
		m.closePicker()
		return true, tea.Batch(m.openConfigEditor(), m.flashButton(btnExtEditConfig))
	case btnEditorApply:
		return true, tea.Batch(m.applyTUIEditor(), m.flashButton(btnEditorApply))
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
		return true, tea.Batch(m.releaseAllKeys(), m.flashButton(btnReleaseAll))
	case btnReset:
		return true, tea.Batch(m.resetEngine(), m.flashButton(btnReset))
	case btnClearText:
		m.clearTextBuffer()
		return true, m.flashButton(btnClearText)
	case btnLogFilter:
		m.toggleLogFilter()
		return true, m.flashButton(btnLogFilter)
	case btnClearLog:
		m.clearLog()
		return true, m.flashButton(btnClearLog)
	case btnNone, btnCount:
		return false, nil
	default:
		return false, nil
	}
}

func (m *model) closePicker() {
	if m.dialog == dialogPicker {
		m.dialog = dialogNone
	}
	m.pickerErr = ""
}

func (m *model) toggleConfigPicker() tea.Cmd {
	m.quitConfirmOpen = false
	m.closeSaveAs()
	if m.dialog == dialogPicker {
		m.closePicker()
		return m.flashButton(btnConfig)
	}
	return tea.Batch(m.requestConfigPicker(), m.flashButton(btnConfig))
}

func (m *model) showTUIEditor() tea.Cmd {
	m.quitConfirmOpen = false
	m.closeSaveAs()
	if m.dialog == dialogEditor {
		return m.flashButton(btnEditConfig)
	}
	return tea.Batch(m.openTUIEditor(), m.flashButton(btnEditConfig))
}

func (m *model) toggleSaveAs() tea.Cmd {
	m.quitConfirmOpen = false
	if m.dialog == dialogSaveAs {
		m.closeSaveAs()
		return m.flashButton(btnSaveAsConfig)
	}
	return tea.Batch(m.openSaveAs(), m.flashButton(btnSaveAsConfig))
}

func (m *model) openConfigPicker() {
	p, err := newConfigPicker(m.configPath)
	m.closeTUIEditor()
	m.closeSaveAs()
	m.picker = p
	m.dialog = dialogPicker
	m.pickerErr = ""
	if err != nil {
		m.pickerErr = err.Error()
	}
	m.configErr = ""
	m.statusNotice = ""
	m.fitDialog()
}

func (m *model) loadConfigFile(path string) (tea.Cmd, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config %q: %w", path, err)
	}
	source := string(data)
	format := m.formatFor(path)
	res := m.session.LoadConfigAs(path, format, source)
	if !res.OK {
		return nil, errors.New(res.Error)
	}
	m.cleanupTempFile()
	m.configPath = path
	m.configFormat = format
	m.configSource = source
	m.savedSource = source
	m.overwriteSource = ""
	m.overwriteWarned = false
	m.draftDirty = false
	m.configErr = ""
	m.statusNotice = ""
	return m.resetAfterConfigLoad(), nil
}

func (m *model) resetAfterConfigLoad() tea.Cmd {
	clear(m.latchedKeys)
	clear(m.mouseHeld)
	clear(m.flashPhysical)
	clear(m.flashOutput)
	m.events = nil
	cmd := m.applyUpdate(m.session.Reset())
	m.syncLogViewportContent(false)
	return cmd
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

func (m *model) releaseAllKeys() tea.Cmd {
	clear(m.latchedKeys)
	clear(m.mouseHeld)
	clear(m.flashPhysical)
	clear(m.flashOutput)
	return m.applyUpdate(m.session.ReleaseAll())
}

func (m *model) resetEngine() tea.Cmd {
	clear(m.latchedKeys)
	clear(m.mouseHeld)
	clear(m.flashPhysical)
	clear(m.flashOutput)
	return m.applyUpdate(m.session.Reset())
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
	justExited := update.State.Exited && !m.state.Exited
	m.state = update.State
	if update.Bindings != nil {
		m.bindings = update.Bindings
	} else {
		m.bindings = make(map[string]simulator.BindingInfo)
	}
	m.physicalPressed = sliceToSet(update.PhysicalPressed)
	m.outputPressed = sliceToSet(update.OutputPressed)

	if justExited {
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
		m.textBuf.insert(ev.Text)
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
	if ev.Text != "" {
		parts = append(parts, ev.Text)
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
	switch m.dialog {
	case dialogSaveAs:
		saveAsPanel := m.renderSaveAsPanel(&regions, lipgloss.Height(header)+lipgloss.Height(statusBar))
		saveAsHelp := m.styles.hint.Render("Enter / Save: write file  |  Esc / Cancel: close  |  Ctrl+Q / Ctrl+C: quit")
		return lipgloss.JoinVertical(lipgloss.Left, header, statusBar, saveAsPanel, saveAsHelp), regions
	case dialogPicker:
		pickerPanel := m.renderPickerPanel(&regions, lipgloss.Height(header)+lipgloss.Height(statusBar))
		pickerHelp := m.styles.hint.Render("Click / Enter: open or select config  |  Wheel / Up / Down: move  |  .. / Backspace: parent dir  |  Esc / Cancel: close")
		return lipgloss.JoinVertical(lipgloss.Left, header, statusBar, pickerPanel, pickerHelp), regions
	case dialogEditor:
		editorPanel := m.renderEditorPanel(&regions, lipgloss.Height(header)+lipgloss.Height(statusBar))
		editorHelp := m.styles.hint.Render("Type to edit  |  Ctrl+S / Apply: apply to simulator  |  Esc / Cancel: close  |  Ctrl+Q / Ctrl+C: quit")
		return lipgloss.JoinVertical(lipgloss.Left, header, statusBar, editorPanel, editorHelp), regions
	case dialogNone:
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

const minDialogRows = 1

// fitDialog resizes the file list or the editor so that the open dialog fills
// the terminal, including any error above it.
func (m *model) fitDialog() {
	if m.quitConfirmOpen || (m.dialog != dialogPicker && m.dialog != dialogEditor) {
		return
	}
	var regions uiRegions
	header := m.renderHeader(&regions, 0)
	statusY := lipgloss.Height(header)
	statusBar := m.renderStatusBar(&regions, statusY)
	startY := statusY + lipgloss.Height(statusBar)
	contentWidth := max(max(m.width-2, 20)-4, 1)

	above := m.renderPickerAbove(&regions, startY, contentWidth)
	if m.dialog == dialogEditor {
		above = m.renderEditorAbove(&regions, startY, contentWidth)
	}
	// 3 = 2 panel border rows + 1 help bar row.
	rows := max(m.height-(startY+3+lipgloss.Height(above)), minDialogRows)
	if m.dialog == dialogEditor {
		m.editorArea.SetHeight(rows)
		return
	}
	m.picker.setHeight(rows)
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
		{rendered: relBtn, gapAfter: 1, region: &regions.buttons[btnReleaseAll]},
		{rendered: resetBtn, gapAfter: 1, region: &regions.buttons[btnReset]},
		{rendered: quitBtn, region: &regions.buttons[btnQuit]},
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
			region:   &regions.buttons[btnQuitSave],
		})
	}
	items = append(items,
		layoutItem{
			rendered: m.quitButtonStyle(btnQuitDiscard).Render("Discard & " + verb),
			gapAfter: 1,
			region:   &regions.buttons[btnQuitDiscard],
		},
		layoutItem{
			rendered: m.quitButtonStyle(btnQuitCancel).Render("Cancel"),
			region:   &regions.buttons[btnQuitCancel],
		},
	)

	btnY := startY + 1 + lipgloss.Height(title) + 1 + lipgloss.Height(bodyBlock) + 1
	btnRow := renderWrappedRow(items, 2, btnY, contentWidth)
	content := strings.Join([]string{title, "", bodyBlock, "", btnRow}, "\n")
	return m.styles.panelFocused.Width(innerWidth).Render(content)
}

func (m *model) handlePickerClick(relY int) tea.Cmd {
	if m.picker.hoverRow(relY) {
		return m.pickerSelect(true)
	}
	return nil
}

func (m model) renderPickerAbove(regions *uiRegions, startY, contentWidth int) string {
	title := m.styles.panelTitle.Render("Select Configuration (.toml, .dvk, .dvorakz)")
	parentBtn := m.buttonStyle(btnPickerParent, false).Render("..")
	cancelBtn := m.buttonStyle(btnPickerCancel, false).Render("Cancel")
	header := renderWrappedRow([]layoutItem{
		{rendered: title, gapAfter: 2},
		{rendered: parentBtn, gapAfter: 1, region: &regions.buttons[btnPickerParent]},
		{rendered: cancelBtn, region: &regions.buttons[btnPickerCancel]},
	}, 2, startY+1, contentWidth)
	const directoryLabel = "Directory: "
	dir := m.picker.dir
	if overflow := ansi.StringWidth(directoryLabel+dir) - contentWidth; overflow > 0 {
		dir = ansi.TruncateLeft(dir, overflow+1, "…")
	}
	dirLine := m.styles.hint.Render(directoryLabel + dir)
	return strings.Join(append([]string{header}, append(m.dialogError(m.pickerErr, contentWidth), dirLine)...), "\n")
}

func (m model) renderPickerPanel(regions *uiRegions, startY int) string {
	innerWidth := max(m.width-2, 20)
	contentWidth := max(innerWidth-4, 1)
	above := m.renderPickerAbove(regions, startY, contentWidth)
	pickerView := m.picker.view(contentWidth, m.styles)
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
		{rendered: saveBtn, gapAfter: 1, region: &regions.buttons[btnSaveAsConfirm]},
		{rendered: cancelBtn, region: &regions.buttons[btnSaveAsCancel]},
	}, 2, btnY, contentWidth)

	parts := []string{title, "", inputView, ""}
	if m.saveAsErr != "" {
		parts = append(parts, errView, "")
	}
	parts = append(parts, btnRow)
	content := strings.Join(parts, "\n")
	return m.styles.panelFocused.Width(innerWidth).Render(content)
}

func (m model) renderEditorAbove(regions *uiRegions, startY, contentWidth int) string {
	title := m.styles.panelTitle.Render("Edit Configuration (" + formatLabel(m.currentFormat()) + ")")
	applyBtn := m.buttonStyle(btnEditorApply, true).Render("Apply")
	cancelBtn := m.buttonStyle(btnEditorCancel, false).Render("Cancel")
	header := renderWrappedRow([]layoutItem{
		{rendered: title, gapAfter: 2},
		{rendered: applyBtn, gapAfter: 1, region: &regions.buttons[btnEditorApply]},
		{rendered: cancelBtn, region: &regions.buttons[btnEditorCancel]},
	}, 2, startY+1, contentWidth)
	return strings.Join(append([]string{header}, m.dialogError(m.editorErr, contentWidth)...), "\n")
}

func (m model) renderEditorPanel(regions *uiRegions, startY int) string {
	innerWidth := max(m.width-2, 20)
	contentWidth := max(innerWidth-4, 1)
	above := m.renderEditorAbove(regions, startY, contentWidth)
	editorView := m.editorArea.View()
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
		{rendered: cfgBtn, gapAfter: 1, region: &regions.buttons[btnConfig]},
		{rendered: editBtn, gapAfter: 1, region: &regions.buttons[btnEditConfig]},
		{rendered: extEditBtn, gapAfter: 1, region: &regions.buttons[btnExtEditConfig]},
		{rendered: saveAsBtn, gapAfter: 1, region: &regions.buttons[btnSaveAsConfig]},
	}
	if m.canSaveDraft() {
		btnItems = append(btnItems, layoutItem{
			rendered: m.buttonStyle(btnSaveConfig, true).Render("Save"),
			region:   &regions.buttons[btnSaveConfig],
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
		regions.buttons[btnClearText] = rectRegion{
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
		items = append(items, layoutItem{rendered: clearBtn, region: &regions.buttons[btnClearText]})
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
		regions.buttons[btnLogFilter] = rectRegion{x1: filterX, y1: btnY, x2: filterX + filterW, y2: btnY + btnH}
		clearX := 2 + lipgloss.Width(left) + gap
		regions.buttons[btnClearLog] = rectRegion{x1: clearX, y1: btnY, x2: clearX + lipgloss.Width(clearBtn), y2: btnY + btnH}
	} else {
		header = renderWrappedRow([]layoutItem{
			{rendered: title, gapAfter: 2},
			{rendered: filterBtn, gapAfter: 1, region: &regions.buttons[btnLogFilter]},
			{rendered: clearBtn, region: &regions.buttons[btnClearLog]},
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
