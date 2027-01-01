package gui

import (
	"errors"
	"maps"
	"os/exec"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"gioui.org/font/gofont"
	"gioui.org/io/key"
	"gioui.org/text"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/zakuro9715/DvorakZ/config/formats"
	"github.com/zakuro9715/DvorakZ/internal/simulator"
	"github.com/zakuro9715/DvorakZ/internal/simulator/ui"
	"github.com/zakuro9715/DvorakZ/keyboard"
)

const (
	maxLogEntries         = 300
	keyFlashDuration      = 150 * time.Millisecond
	noticeDuration        = 2 * time.Second
	editorRunningNotice   = "Finish editing in the external editor first."
	noEditorChangesNotice = `No changes read. GUI editors must wait until closed, e.g. "code --wait".`
	kindPress             = "press"
)

type dialogKind int

const (
	dialogNone dialogKind = iota
	dialogPicker
	dialogEditor
	dialogSaveAs
)

type confirmAction int

const (
	confirmQuit confirmAction = iota
	confirmOpenConfig
)

type pickerRowWidget struct {
	click widget.Clickable
}

type guiState struct {
	theme      *material.Theme
	invalidate func()

	session        *simulator.Session
	keyboardLayout ui.KeyboardLayout
	editorCmd      func(string) (*exec.Cmd, error)

	configPath      string
	configFormat    formats.Format
	configSource    string
	savedSource     string
	tempConfigPath  string
	draftDirty      bool
	configErr       string
	statusNotice    string
	noticeUntil     time.Time
	overwriteSource string
	overwriteWarned bool

	externalEditorRunning bool
	extMu                 sync.Mutex
	extResult             *error

	asyncPending atomic.Bool
	nowFunc      func() time.Time

	state           simulator.StateSnapshot
	bindings        map[string]simulator.BindingInfo
	physicalPressed map[string]bool
	outputPressed   map[string]bool
	latchedKeys     map[string]bool
	mouseHeld       map[string]bool
	hardwareHeld    map[string]bool
	flashPhysical   map[string]time.Time
	flashOutput     map[string]time.Time

	textBuf       ui.TextBuffer
	events        []simulator.LogEvent
	logOutputOnly bool
	logList       widget.List

	dialog          dialogKind
	quitConfirmOpen bool
	confirmAction   confirmAction
	quitRequested   bool

	picker      ui.ConfigPicker
	pickerErr   string
	pickerList  widget.List
	pickerItems []pickerRowWidget

	editorWidget widget.Editor
	editorErr    string

	saveAsWidget  widget.Editor
	saveAsErr     string
	overwritePath string

	keyTags map[string]*byte

	btnReleaseAll   widget.Clickable
	btnReset        widget.Clickable
	btnQuit         widget.Clickable
	btnConfig       widget.Clickable
	btnFormat       widget.Clickable
	btnEdit         widget.Clickable
	btnOpenEditor   widget.Clickable
	btnSaveAs       widget.Clickable
	btnSave         widget.Clickable
	btnClearText    widget.Clickable
	btnLogFilter    widget.Clickable
	btnClearLog     widget.Clickable
	btnPickerParent widget.Clickable
	btnPickerCancel widget.Clickable
	btnEditorApply  widget.Clickable
	btnEditorCancel widget.Clickable
	btnSaveAsOK     widget.Clickable
	btnSaveAsCancel widget.Clickable
	btnQuitSave     widget.Clickable
	btnQuitDiscard  widget.Clickable
	btnQuitCancel   widget.Clickable
}

func newState(cfg runConfig, invalidate func()) (*guiState, error) {
	if invalidate == nil {
		invalidate = func() {}
	}
	th := material.NewTheme()
	th.Shaper = text.NewShaper(text.WithCollection(gofont.Collection()))
	th.Palette = material.Palette{
		Bg:         colBg,
		Fg:         colFg,
		ContrastBg: colAccent,
		ContrastFg: colBlack,
	}

	sess := simulator.NewSession()
	update := sess.SetPreviewKeys(ui.AllPreviewKeys())

	configPath := cfg.customPath
	if configPath == "" && cfg.customSource != "" {
		configPath = simulator.DefaultConfigName(cfg.configFormat)
	}

	s := &guiState{
		theme:           th,
		invalidate:      invalidate,
		session:         sess,
		keyboardLayout:  cfg.keyboardLayout,
		editorCmd:       guiEditorCmd,
		configPath:      configPath,
		configFormat:    cfg.configFormat,
		configSource:    cfg.customSource,
		savedSource:     cfg.customSource,
		nowFunc:         time.Now,
		bindings:        make(map[string]simulator.BindingInfo),
		physicalPressed: make(map[string]bool),
		outputPressed:   make(map[string]bool),
		latchedKeys:     make(map[string]bool),
		mouseHeld:       make(map[string]bool),
		hardwareHeld:    make(map[string]bool),
		flashPhysical:   make(map[string]time.Time),
		flashOutput:     make(map[string]time.Time),
		keyTags:         make(map[string]*byte),
	}
	s.logList.Axis = 1 // layout.Vertical
	s.logList.ScrollToEnd = true
	s.pickerList.Axis = 1
	s.saveAsWidget.SingleLine = true
	s.saveAsWidget.Submit = true

	for _, keyName := range ui.AllPreviewKeys() {
		s.keyTags[keyName] = new(byte)
	}

	sess.SetOnUpdate(func() {
		s.asyncPending.Store(true)
		s.invalidate()
	})

	s.applyUpdate(update, s.nowFunc())
	if configPath != "" || cfg.customSource != "" {
		res := sess.LoadConfigAs(configPath, cfg.configFormat, cfg.customSource)
		if !res.OK {
			return nil, errors.New(res.Error)
		}
		if res.Update != nil {
			s.applyUpdate(*res.Update, s.nowFunc())
		}
	}
	return s, nil
}

func (s *guiState) dialogOpen() bool {
	return s.quitConfirmOpen || s.dialog != dialogNone
}

func (s *guiState) closeSession() {
	s.session.SetOnUpdate(nil)
	s.session.ReleaseAll()
	s.cleanupTempFile()
}

func (s *guiState) sendKey(keyName string, kind keyboard.EventKind, now time.Time) {
	update, err := s.session.HandleKey(keyName, kind)
	if err != nil {
		return
	}
	s.applyUpdate(update, now)
}

func (s *guiState) handleGioKeyEvent(ev key.Event, now time.Time) {
	if ev.State == key.Press && ev.Modifiers == key.ModCtrl {
		if ev.Name == "Q" {
			s.requestQuit(now)
			return
		}
		if ev.Name == "O" {
			s.requestConfigPicker(now)
			return
		}
	}
	keyName, ok := gioKeyToName(ev, s.keyboardLayout)
	if !ok {
		return
	}
	if ev.State == key.Release {
		delete(s.hardwareHeld, keyName)
		if s.latchedKeys[keyName] || s.mouseHeld[keyName] || !s.physicalPressed[keyName] {
			return
		}
		s.sendKey(keyName, keyboard.Release, now)
		return
	}
	s.hardwareHeld[keyName] = true
	s.sendKey(keyName, keyboard.Press, now)
}

func (s *guiState) pressVirtualKey(keyName string, now time.Time) {
	if s.latchedKeys[keyName] {
		s.toggleLatch(keyName, now)
		return
	}
	if !s.mouseHeld[keyName] {
		s.mouseHeld[keyName] = true
		s.sendKey(keyName, keyboard.Press, now)
	}
}

func (s *guiState) releaseMouseKey(keyName string, now time.Time) {
	if !s.mouseHeld[keyName] {
		return
	}
	delete(s.mouseHeld, keyName)
	if !s.latchedKeys[keyName] && !s.hardwareHeld[keyName] {
		s.sendKey(keyName, keyboard.Release, now)
	}
}

func (s *guiState) toggleLatch(keyName string, now time.Time) {
	if s.latchedKeys[keyName] {
		delete(s.latchedKeys, keyName)
		if !s.hardwareHeld[keyName] && !s.mouseHeld[keyName] {
			s.sendKey(keyName, keyboard.Release, now)
		}
		return
	}
	s.latchedKeys[keyName] = true
	if !s.physicalPressed[keyName] {
		s.sendKey(keyName, keyboard.Press, now)
	}
}

// releaseHeldKeys releases every key that is not latched before focus leaves capture.
func (s *guiState) releaseHeldKeys(now time.Time) {
	clear(s.mouseHeld)
	clear(s.hardwareHeld)
	for _, keyName := range slices.Sorted(maps.Keys(s.physicalPressed)) {
		if !s.latchedKeys[keyName] {
			s.sendKey(keyName, keyboard.Release, now)
		}
	}
}

func (s *guiState) releaseAllKeys(now time.Time) {
	clear(s.latchedKeys)
	clear(s.mouseHeld)
	clear(s.hardwareHeld)
	clear(s.flashPhysical)
	clear(s.flashOutput)
	s.applyUpdate(s.session.ReleaseAll(), now)
}

func (s *guiState) resetEngine(now time.Time) {
	clear(s.latchedKeys)
	clear(s.mouseHeld)
	clear(s.hardwareHeld)
	clear(s.flashPhysical)
	clear(s.flashOutput)
	s.applyUpdate(s.session.Reset(), now)
}

func (s *guiState) clearLog() {
	s.events = nil
}

func (s *guiState) toggleLogFilter() {
	s.logOutputOnly = !s.logOutputOnly
}

func (s *guiState) applyUpdate(update simulator.Update, now time.Time) {
	replayOutput := maps.Clone(s.outputPressed)
	justExited := update.State.Exited && !s.state.Exited
	s.state = update.State
	if update.Bindings != nil {
		s.bindings = update.Bindings
	} else {
		s.bindings = make(map[string]simulator.BindingInfo)
	}
	s.physicalPressed = sliceToSet(update.PhysicalPressed)
	s.outputPressed = sliceToSet(update.OutputPressed)

	if justExited {
		clear(s.latchedKeys)
		clear(s.mouseHeld)
		clear(s.flashPhysical)
		clear(s.flashOutput)
	}

	expiry := now.Add(keyFlashDuration)
	for _, ev := range update.Events {
		s.recordPressFlash(ev, expiry)
		s.textBuf.ApplyOutputEvent(ev, replayOutput, s.keyboardLayout)
	}

	if len(update.Events) > 0 {
		s.events = append(s.events, update.Events...)
		if len(s.events) > maxLogEntries {
			s.events = slices.Clone(s.events[len(s.events)-maxLogEntries:])
		}
	}
}

func (s *guiState) recordPressFlash(ev simulator.LogEvent, expiry time.Time) {
	if ev.Kind != kindPress || ev.Key == "" {
		return
	}
	switch ev.Source {
	case simulator.SourceInput:
		s.flashPhysical[ev.Key] = expiry
	case simulator.SourceSynthetic, simulator.SourcePassthrough:
		s.flashOutput[ev.Key] = expiry
	case simulator.SourceControl:
	}
}

func (s *guiState) expireTimers(now time.Time) (time.Time, bool) {
	var next time.Time
	hasNext := false
	consider := func(t time.Time) {
		if !hasNext || t.Before(next) {
			next = t
			hasNext = true
		}
	}

	for k, exp := range s.flashPhysical {
		if !exp.After(now) {
			delete(s.flashPhysical, k)
		} else {
			consider(exp)
		}
	}
	for k, exp := range s.flashOutput {
		if !exp.After(now) {
			delete(s.flashOutput, k)
		} else {
			consider(exp)
		}
	}
	if s.statusNotice != "" && !s.noticeUntil.IsZero() {
		if !s.noticeUntil.After(now) {
			s.statusNotice = ""
			s.noticeUntil = time.Time{}
		} else {
			consider(s.noticeUntil)
		}
	}
	return next, hasNext
}

func (s *guiState) showNotice(text string, now time.Time) {
	s.statusNotice = text
	s.noticeUntil = now.Add(noticeDuration)
}

func sliceToSet(items []string) map[string]bool {
	set := make(map[string]bool, len(items))
	for _, item := range items {
		set[item] = true
	}
	return set
}
