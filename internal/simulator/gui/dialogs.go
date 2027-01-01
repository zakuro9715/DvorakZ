package gui

import (
	"errors"
	"fmt"
	"image/color"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"gioui.org/font"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/zakuro9715/DvorakZ/config/formats"
	"github.com/zakuro9715/DvorakZ/internal/simulator"
	"github.com/zakuro9715/DvorakZ/internal/simulator/ui"
)

func (s *guiState) ensureTempConfigFile() (string, error) {
	if s.tempConfigPath != "" {
		if _, err := os.Stat(s.tempConfigPath); err == nil {
			return s.tempConfigPath, nil
		}
		s.tempConfigPath = ""
	}
	f, err := os.CreateTemp("", "dvorakz-config-*."+string(s.currentFormat()))
	if err != nil {
		return "", err
	}
	tempPath := f.Name()
	if _, err := f.WriteString(s.configSource); err != nil {
		_ = f.Close()
		_ = os.Remove(tempPath)
		return "", err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tempPath)
		return "", err
	}
	s.tempConfigPath = tempPath
	return tempPath, nil
}

func (s *guiState) cleanupTempFile() {
	if s.tempConfigPath != "" {
		_ = os.Remove(s.tempConfigPath)
		s.tempConfigPath = ""
	}
}

func (s *guiState) currentFormat() formats.Format {
	path := s.configPath
	if path == "" {
		path = simulator.DefaultConfigName(s.configFormat)
	}
	format, _ := formats.Resolve(path, s.configFormat)
	return format
}

func (s *guiState) formatFor(path string) formats.Format {
	if path == s.configPath || ui.SameFile(path, s.configPath) {
		return s.configFormat
	}
	return formats.Auto
}

func (s *guiState) checkSaveFormat(path string, format formats.Format) error {
	destination, err := formats.Resolve(path, format)
	if err != nil {
		return err
	}
	if current := s.currentFormat(); destination != current {
		return fmt.Errorf("cannot save %s text as a %s file; use a .%s file name",
			ui.FormatLabel(current), ui.FormatLabel(destination), current)
	}
	return nil
}

func (s *guiState) resetAfterConfigLoad(now time.Time) {
	clear(s.latchedKeys)
	clear(s.mouseHeld)
	clear(s.flashPhysical)
	clear(s.flashOutput)
	s.events = nil
	s.applyUpdate(s.session.Reset(), now)
}

func (s *guiState) loadConfigFile(path string, now time.Time) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read config %q: %w", path, err)
	}
	source := string(data)
	format := s.formatFor(path)
	res := s.session.LoadConfigAs(path, format, source)
	if !res.OK {
		return errors.New(res.Error)
	}
	s.cleanupTempFile()
	s.configPath = path
	s.configFormat = format
	s.configSource = source
	s.savedSource = source
	s.overwriteSource = ""
	s.overwriteWarned = false
	s.draftDirty = false
	s.configErr = ""
	s.statusNotice = ""
	s.resetAfterConfigLoad(now)
	return nil
}

func (s *guiState) applyEditedConfig(edited string, now time.Time) (bool, string) {
	if edited == s.savedSource {
		return s.revertToSavedConfig(now)
	}
	res := s.session.LoadConfigAs(s.configPath, s.configFormat, edited)
	if !res.OK {
		return false, res.Error
	}
	s.configSource = edited
	s.draftDirty = true
	s.configErr = ""
	if s.tempConfigPath != "" {
		_ = os.WriteFile(s.tempConfigPath, []byte(edited), 0o600)
	}
	s.resetAfterConfigLoad(now)
	return true, ""
}

func (s *guiState) revertToSavedConfig(now time.Time) (bool, string) {
	if res := s.session.LoadConfigAs(s.configPath, s.configFormat, s.savedSource); !res.OK {
		return false, res.Error
	}
	s.resetAfterConfigLoad(now)
	s.configSource = s.savedSource
	s.draftDirty = false
	s.configErr = ""
	s.cleanupTempFile()
	return true, ""
}

func (s *guiState) canSaveDraft() bool {
	return s.draftDirty && s.configPath != ""
}

func (s *guiState) checkDiskChanges() error {
	data, err := os.ReadFile(s.configPath)
	disk := string(data)
	if err != nil || disk == s.savedSource || (s.overwriteWarned && disk == s.overwriteSource) {
		return nil //nolint:nilerr // writing reports unreadable files
	}
	s.overwriteSource = disk
	s.overwriteWarned = true
	return errors.New(ui.DisplayConfigPath(s.configPath) + " changed on disk. Save again to overwrite.")
}

func (s *guiState) overwritesOtherFile(path string) bool {
	target, err := os.Stat(path)
	return err == nil && !target.IsDir() && !ui.SameFile(path, s.configPath)
}

func (s *guiState) saveToPath(path string, now time.Time) error {
	if path == "" {
		return errors.New("file path is empty")
	}
	cleanPath := filepath.Clean(path)
	if ui.SameFile(cleanPath, s.configPath) {
		if err := s.checkDiskChanges(); err != nil {
			return err
		}
	}
	moved := cleanPath != s.configPath
	format := s.formatFor(cleanPath)
	if moved {
		if err := s.checkSaveFormat(cleanPath, format); err != nil {
			return err
		}
		if res := simulator.NewSession().LoadConfigAs(cleanPath, format, s.configSource); !res.OK {
			return errors.New(res.Error)
		}
	}
	if err := ui.WriteConfigFile(cleanPath, s.configSource); err != nil {
		return err
	}
	if moved {
		res := s.session.LoadConfigAs(cleanPath, format, s.configSource)
		if res.OK && res.Update != nil {
			s.applyUpdate(*res.Update, now)
		}
	}
	s.configPath = cleanPath
	s.configFormat = format
	s.savedSource = s.configSource
	s.overwriteSource = ""
	s.overwriteWarned = false
	s.draftDirty = false
	s.configErr = ""
	s.cleanupTempFile()
	s.showNotice("Saved: "+ui.DisplayConfigPath(cleanPath), now)
	return nil
}

func (s *guiState) openInlineEditor(now time.Time) {
	if s.externalEditorRunning {
		s.showNotice(editorRunningNotice, now)
		return
	}
	s.releaseHeldKeys(now)
	s.closePicker()
	s.closeSaveAs()
	s.configErr = ""
	s.statusNotice = ""
	s.editorErr = ""
	source := s.configSource
	if s.tempConfigPath != "" {
		if data, err := os.ReadFile(s.tempConfigPath); err == nil {
			if tempText := string(data); tempText != source {
				source = tempText
			}
		}
	}
	s.editorWidget.SetText(source)
	s.dialog = dialogEditor
}

func (s *guiState) closeInlineEditor() {
	if s.dialog == dialogEditor {
		s.dialog = dialogNone
	}
	s.editorErr = ""
}

func (s *guiState) cancelInlineEditor() {
	if s.dialog == dialogEditor {
		s.closeInlineEditor()
		s.cleanupTempFile()
	}
}

func (s *guiState) applyInlineEditor(now time.Time) bool {
	ok, errMsg := s.applyEditedConfig(s.editorWidget.Text(), now)
	if !ok {
		s.editorErr = errMsg
		return false
	}
	s.closeInlineEditor()
	return true
}

func (s *guiState) toggleFormat(now time.Time) {
	if s.externalEditorRunning {
		s.showNotice(editorRunningNotice, now)
		return
	}
	s.quitConfirmOpen = false
	s.closePicker()
	s.closeSaveAs()
	if !s.importTempEdit(now) {
		return
	}
	s.configFormat = ui.ToggleFormat(s.currentFormat())
	s.cleanupTempFile()
	s.configErr = ""
	s.statusNotice = ""
	if s.dialog == dialogEditor {
		s.editorErr = ""
		return
	}
	if s.configSource == "" {
		return
	}
	res := s.session.LoadConfigAs(s.configPath, s.configFormat, s.configSource)
	if !res.OK {
		s.configErr = res.Error
		return
	}
	s.applyUpdate(*res.Update, now)
}

const defaultTerminalExecFlag = "-e"

type terminalSpec struct {
	name string
	args []string
}

var unixTerminals = []terminalSpec{
	{name: "x-terminal-emulator", args: []string{defaultTerminalExecFlag}},
	{name: "gnome-terminal", args: []string{"--wait", "--"}},
	{name: "konsole", args: []string{"--nofork", defaultTerminalExecFlag}},
	{name: "xfce4-terminal", args: []string{"--disable-server", "-x"}},
	{name: "kitty", args: []string{defaultTerminalExecFlag}},
	{name: "alacritty", args: []string{defaultTerminalExecFlag}},
	{name: "wezterm", args: []string{"start", "--"}},
	{name: "foot", args: []string{defaultTerminalExecFlag}},
	{name: "ghostty", args: []string{defaultTerminalExecFlag}},
	{name: "xterm", args: []string{defaultTerminalExecFlag}},
}

func terminalExecArgs(name string) []string {
	base := strings.ToLower(filepath.Base(name))
	for _, spec := range unixTerminals {
		if spec.name == base {
			return spec.args
		}
	}
	return []string{defaultTerminalExecFlag}
}

// guiEditorCmd runs known GUI editors directly and wraps terminal editors in a terminal emulator.
func guiEditorCmd(path string) (*exec.Cmd, error) {
	cmd := ui.DefaultEditorCmd(path)
	if ui.IsGUIEditor(cmd) {
		return cmd, nil
	}
	return wrapTerminalEditor(runtime.GOOS, os.Getenv, exec.LookPath, cmd.Args)
}

func wrapTerminalEditor(
	goos string,
	getenv func(string) string,
	lookPath func(string) (string, error),
	editorArgs []string,
) (*exec.Cmd, error) {
	if goos == "windows" {
		args := make([]string, 0, 4+len(editorArgs))
		args = append(args, "/c", "start", "/wait", "")
		args = append(args, editorArgs...)
		return exec.Command("cmd", args...), nil
	}
	if fields := ui.SplitCommand(strings.TrimSpace(getenv("TERMINAL"))); len(fields) > 0 {
		termArgs := fields[1:]
		if len(termArgs) == 0 {
			termArgs = terminalExecArgs(fields[0])
		}
		args := make([]string, 0, len(termArgs)+len(editorArgs))
		args = append(args, termArgs...)
		args = append(args, editorArgs...)
		return exec.Command(fields[0], args...), nil
	}
	for _, spec := range unixTerminals {
		if path, err := lookPath(spec.name); err == nil {
			args := make([]string, 0, len(spec.args)+len(editorArgs))
			args = append(args, spec.args...)
			args = append(args, editorArgs...)
			return exec.Command(path, args...), nil
		}
	}
	return nil, fmt.Errorf(
		`no terminal emulator found for %s; set TERMINAL or VISUAL (e.g. "code --wait"), or use Edit`,
		filepath.Base(editorArgs[0]),
	)
}

func (s *guiState) openExternalEditor(now time.Time) {
	if s.externalEditorRunning {
		s.showNotice(editorRunningNotice, now)
		return
	}
	s.releaseHeldKeys(now)
	s.configErr = ""
	s.statusNotice = ""
	tempPath, err := s.ensureTempConfigFile()
	if err != nil {
		s.configErr = err.Error()
		return
	}
	cmd, err := s.editorCmd(tempPath)
	if err != nil {
		s.configErr = err.Error()
		return
	}
	if s.dialog == dialogEditor {
		if err := os.WriteFile(tempPath, []byte(s.editorWidget.Text()), 0o600); err != nil {
			s.configErr = err.Error()
			return
		}
		s.closeInlineEditor()
	}
	s.externalEditorRunning = true
	go func() {
		err := cmd.Run()
		s.extMu.Lock()
		s.extResult = &err
		s.extMu.Unlock()
		s.invalidate()
	}()
}

func (s *guiState) drainExternalEditor(now time.Time) {
	s.extMu.Lock()
	res := s.extResult
	s.extResult = nil
	s.extMu.Unlock()
	if res == nil {
		return
	}
	s.handleEditorFinished(*res, now)
}

func (s *guiState) handleEditorFinished(err error, now time.Time) {
	s.externalEditorRunning = false
	editorFailure := ""
	if err != nil {
		editorFailure = "Editor failed: " + err.Error()
	}
	if s.tempConfigPath == "" {
		s.configErr = editorFailure
		return
	}
	data, readErr := os.ReadFile(s.tempConfigPath)
	if readErr != nil {
		s.configErr = "Read temp config: " + readErr.Error()
		return
	}
	edited := string(data)
	if err != nil {
		if edited == s.configSource {
			s.configErr = editorFailure
			return
		}
		s.reopenRejectedEdit(editorFailure, now)
		return
	}
	if edited == s.configSource {
		s.statusNotice = noEditorChangesNotice
		s.noticeUntil = time.Time{}
		return
	}
	if ok, errMsg := s.applyEditedConfig(edited, now); !ok {
		s.reopenRejectedEdit(errMsg, now)
	}
}

func (s *guiState) importTempEdit(now time.Time) bool {
	if s.tempConfigPath == "" || s.externalEditorRunning || s.dialog == dialogEditor {
		return true
	}
	data, err := os.ReadFile(s.tempConfigPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return true
		}
		s.configErr = "Read temp config: " + err.Error()
		return false
	}
	if string(data) == s.configSource {
		return true
	}
	if ok, errMsg := s.applyEditedConfig(string(data), now); !ok {
		s.reopenRejectedEdit(errMsg, now)
		return false
	}
	return true
}

func (s *guiState) reopenRejectedEdit(reason string, now time.Time) {
	s.openInlineEditor(now)
	s.editorErr = reason
}

func (s *guiState) saveDraft(now time.Time) {
	if s.externalEditorRunning {
		s.showNotice(editorRunningNotice, now)
		return
	}
	if s.dialog == dialogEditor && !s.applyInlineEditor(now) {
		return
	}
	if !s.importTempEdit(now) || !s.canSaveDraft() {
		return
	}
	if err := s.saveToPath(s.configPath, now); err != nil {
		s.configErr = "Save config: " + err.Error()
	}
}

func (s *guiState) openSaveAs(now time.Time) {
	if s.externalEditorRunning {
		s.showNotice(editorRunningNotice, now)
		return
	}
	if s.dialog == dialogEditor && !s.applyInlineEditor(now) {
		return
	}
	if !s.importTempEdit(now) {
		return
	}
	s.releaseHeldKeys(now)
	s.closePicker()
	s.configErr = ""
	s.statusNotice = ""
	s.saveAsErr = ""
	s.overwritePath = ""
	initialPath := simulator.DefaultConfigName(s.currentFormat())
	if s.configPath != "" {
		initialPath = ui.DisplayConfigPath(s.configPath)
	}
	s.saveAsWidget.SetText(initialPath)
	s.saveAsWidget.SetCaret(len(initialPath), len(initialPath))
	s.dialog = dialogSaveAs
}

func (s *guiState) closeSaveAs() {
	if s.dialog == dialogSaveAs {
		s.dialog = dialogNone
	}
	s.saveAsErr = ""
	s.overwritePath = ""
}

func (s *guiState) confirmSaveAs(now time.Time) {
	input, err := ui.ExpandHome(strings.TrimSpace(s.saveAsWidget.Text()))
	if err != nil {
		s.saveAsErr = "Save config: " + err.Error()
		return
	}
	path := filepath.Clean(input)
	if s.overwritePath != path && s.overwritesOtherFile(path) {
		s.overwritePath = path
		s.saveAsErr = ui.DisplayConfigPath(path) + " already exists. Save again to overwrite."
		return
	}
	s.overwritePath = ""
	if !s.importTempEdit(now) {
		return
	}
	if err := s.saveToPath(input, now); err != nil {
		s.saveAsErr = "Save config: " + err.Error()
		return
	}
	s.closeSaveAs()
}

func (s *guiState) openConfigPicker(now time.Time) {
	s.releaseHeldKeys(now)
	p, err := ui.NewConfigPicker(s.configPath)
	s.closeInlineEditor()
	s.closeSaveAs()
	s.picker = p
	s.syncPickerItems()
	s.dialog = dialogPicker
	s.pickerErr = ""
	if err != nil {
		s.pickerErr = err.Error()
	}
	s.configErr = ""
	s.statusNotice = ""
}

func (s *guiState) closePicker() {
	if s.dialog == dialogPicker {
		s.dialog = dialogNone
	}
	s.pickerErr = ""
}

func (s *guiState) syncPickerItems() {
	n := len(s.picker.Entries())
	if cap(s.pickerItems) < n {
		s.pickerItems = make([]pickerRowWidget, n)
	} else {
		s.pickerItems = s.pickerItems[:n]
		clear(s.pickerItems)
	}
}

func (s *guiState) pickerGoBack() {
	if err := s.picker.GoBack(); err != nil {
		s.pickerErr = err.Error()
		return
	}
	s.pickerErr = ""
	s.syncPickerItems()
}

func (s *guiState) pickerSelect(idx int, now time.Time) {
	s.picker.SelectIndex(idx)
	path, err := s.picker.OpenSelected(true)
	if err != nil {
		s.pickerErr = err.Error()
		return
	}
	if path == "" {
		s.pickerErr = ""
		s.syncPickerItems()
		return
	}
	if err := s.loadConfigFile(path, now); err != nil {
		s.pickerErr = err.Error()
		return
	}
	s.closePicker()
}

func (s *guiState) hasUnsavedChanges() bool {
	return s.externalEditorRunning || s.draftDirty || (s.dialog == dialogEditor && s.editorWidget.Text() != s.savedSource)
}

func (s *guiState) canSaveOnQuit() bool {
	return !s.externalEditorRunning && s.configPath != "" && (s.dialog == dialogEditor || s.canSaveDraft())
}

func (s *guiState) requestQuit(now time.Time) {
	s.confirmUnsaved(confirmQuit, now)
}

func (s *guiState) requestConfigPicker(now time.Time) {
	if s.externalEditorRunning {
		s.showNotice(editorRunningNotice, now)
		return
	}
	s.confirmUnsaved(confirmOpenConfig, now)
}

func (s *guiState) confirmUnsaved(action confirmAction, now time.Time) {
	if !s.importTempEdit(now) {
		return
	}
	s.confirmAction = action
	if !s.hasUnsavedChanges() {
		s.finishConfirm(now)
		return
	}
	s.releaseHeldKeys(now)
	s.quitConfirmOpen = true
}

func (s *guiState) finishConfirm(now time.Time) {
	if s.confirmAction == confirmOpenConfig {
		s.quitConfirmOpen = false
		s.cancelInlineEditor()
		s.openConfigPicker(now)
		return
	}
	s.quitConfirmOpen = false
	s.quitRequested = true
}

func (s *guiState) saveAndContinue(now time.Time) {
	if s.externalEditorRunning {
		s.showNotice(editorRunningNotice, now)
		return
	}
	if !s.importTempEdit(now) {
		s.quitConfirmOpen = false
		return
	}
	if !s.canSaveOnQuit() {
		return
	}
	if s.dialog == dialogEditor {
		if !s.applyInlineEditor(now) {
			s.quitConfirmOpen = false
			return
		}
		if !s.draftDirty {
			s.finishConfirm(now)
			return
		}
	}
	s.saveDraft(now)
	if s.configErr != "" {
		s.quitConfirmOpen = false
		return
	}
	s.finishConfirm(now)
}

func (s *guiState) layoutModal(gtx layout.Context) layout.Dimensions {
	if s.quitConfirmOpen {
		return s.layoutQuitConfirmDialog(gtx)
	}
	switch s.dialog {
	case dialogPicker:
		return s.layoutPickerDialog(gtx)
	case dialogEditor:
		return s.layoutEditorDialog(gtx)
	case dialogSaveAs:
		return s.layoutSaveAsDialog(gtx)
	case dialogNone:
	}
	return layout.Dimensions{}
}

func (s *guiState) layoutQuitConfirmDialog(gtx layout.Context) layout.Dimensions {
	s.pollModalCancel(gtx, func() { s.quitConfirmOpen = false })

	question, verb := "Save before quitting?", "Quit"
	if s.confirmAction == confirmOpenConfig {
		question, verb = "Save before opening another configuration?", "Open"
	}
	body := "You have unsaved configuration changes. " + question
	if s.configPath != "" {
		body = "You have unsaved changes for " + ui.DisplayConfigPath(s.configPath) + ". " + question
	}
	if s.externalEditorRunning {
		body = "The external editor is still open. Quit and discard its changes?"
	}

	if s.btnQuitSave.Clicked(gtx) {
		s.saveAndContinue(gtx.Now)
	}
	if s.btnQuitDiscard.Clicked(gtx) {
		s.finishConfirm(gtx.Now)
	}
	if s.btnQuitCancel.Clicked(gtx) {
		s.quitConfirmOpen = false
	}

	return panelCard(gtx, colAccent, func(gtx layout.Context) layout.Dimensions {
		title := material.Body1(s.theme, "Unsaved Configuration Changes")
		title.Font = font.Font{Weight: font.Bold}
		bodyLbl := material.Body2(s.theme, body)

		var btns []layout.FlexChild
		if s.canSaveOnQuit() {
			btns = append(btns, layout.Rigid(s.styledButton(&s.btnQuitSave, "Save & "+verb, true)))
		}
		btns = append(btns,
			layout.Rigid(s.styledButton(&s.btnQuitDiscard, "Discard & "+verb, false)),
			layout.Rigid(s.styledButton(&s.btnQuitCancel, "Cancel", false)),
		)

		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle, Gap: gtx.Dp(8)}.Layout(gtx,
					layout.Rigid(pillBadge(s.theme, "WARNING", colWarnBg, colWarn)),
					layout.Rigid(title.Layout),
				)
			}),
			layout.Rigid(layout.Spacer{Height: unit.Dp(10)}.Layout),
			layout.Rigid(bodyLbl.Layout),
			layout.Rigid(layout.Spacer{Height: unit.Dp(12)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Gap: gtx.Dp(8)}.Layout(gtx, btns...)
			}),
		)
	})
}

func (s *guiState) layoutPickerDialog(gtx layout.Context) layout.Dimensions {
	s.pollModalCancel(gtx, s.closePicker)
	if s.btnPickerParent.Clicked(gtx) {
		s.pickerGoBack()
	}
	if s.btnPickerCancel.Clicked(gtx) {
		s.closePicker()
	}

	entries := s.picker.Entries()
	clickedIdx := -1
	dims := panelCard(gtx, colAccent, func(gtx layout.Context) layout.Dimensions {
		title := material.Body1(s.theme, "Select Configuration (.toml, .dvk, .dvorakz)")
		title.Font = font.Font{Weight: font.Bold}
		dirLbl := material.Caption(s.theme, "Directory: "+s.picker.Dir())
		dirLbl.Color = colMuted

		children := []layout.FlexChild{
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle, Gap: gtx.Dp(8)}.Layout(gtx,
					layout.Flexed(1, title.Layout),
					layout.Rigid(s.styledButton(&s.btnPickerParent, "..", false)),
					layout.Rigid(s.styledButton(&s.btnPickerCancel, "Cancel", false)),
				)
			}),
			layout.Rigid(layout.Spacer{Height: unit.Dp(6)}.Layout),
			layout.Rigid(dirLbl.Layout),
		}
		if s.pickerErr != "" {
			errLbl := material.Body2(s.theme, s.pickerErr)
			errLbl.Color = colErr
			children = append(children, layout.Rigid(layout.Spacer{Height: unit.Dp(4)}.Layout), layout.Rigid(errLbl.Layout))
		}
		children = append(children,
			layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				if len(entries) == 0 {
					empty := material.Body2(s.theme, "No files found.")
					empty.Color = colMuted
					return empty.Layout(gtx)
				}
				return material.List(s.theme, &s.pickerList).Layout(gtx, len(entries), func(gtx layout.Context, i int) layout.Dimensions {
					if s.pickerItems[i].click.Clicked(gtx) {
						clickedIdx = i
					}
					return s.layoutPickerRow(gtx, i, entries[i])
				})
			}),
		)
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
	})
	if clickedIdx >= 0 {
		s.pickerSelect(clickedIdx, gtx.Now)
		gtx.Execute(op.InvalidateCmd{})
	}
	return dims
}

func (s *guiState) layoutPickerRow(gtx layout.Context, i int, entry ui.PickerEntry) layout.Dimensions {
	label := entry.Name
	fg := colFg
	if entry.IsDir {
		label += "/"
		fg = colAccent
	} else if !ui.IsConfigFileName(entry.Name) {
		fg = colMuted
	}
	return s.pickerItems[i].click.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(4), Left: unit.Dp(6), Right: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			lbl := material.Body2(s.theme, label)
			lbl.Color = fg
			lbl.Font = font.Font{Typeface: monoTypeface}
			return lbl.Layout(gtx)
		})
	})
}

func (s *guiState) layoutEditorDialog(gtx layout.Context) layout.Dimensions {
	s.pollEditorKeys(gtx)
	if s.btnEditorApply.Clicked(gtx) {
		s.applyInlineEditor(gtx.Now)
	}
	if s.btnEditorCancel.Clicked(gtx) {
		s.cancelInlineEditor()
	}

	return panelCard(gtx, colAccent, func(gtx layout.Context) layout.Dimensions {
		title := material.Body1(s.theme, "Edit Configuration ("+ui.FormatLabel(s.currentFormat())+")")
		title.Font = font.Font{Weight: font.Bold}

		children := []layout.FlexChild{
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle, Gap: gtx.Dp(8)}.Layout(gtx,
					layout.Flexed(1, title.Layout),
					layout.Rigid(s.styledButton(&s.btnEditorApply, "Apply", true)),
					layout.Rigid(s.styledButton(&s.btnEditorCancel, "Cancel", false)),
				)
			}),
		}
		if s.editorErr != "" {
			errLbl := material.Body2(s.theme, s.editorErr)
			errLbl.Color = colErr
			children = append(children, layout.Rigid(layout.Spacer{Height: unit.Dp(6)}.Layout), layout.Rigid(errLbl.Layout))
		}
		children = append(children,
			layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return borderedEditor(gtx, s.theme, &s.editorWidget, "Edit DvorakZ configuration...", true)
			}),
		)
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
	})
}

func (s *guiState) layoutSaveAsDialog(gtx layout.Context) layout.Dimensions {
	s.pollModalCancel(gtx, s.closeSaveAs)
	for {
		ev, ok := s.saveAsWidget.Update(gtx)
		if !ok {
			break
		}
		switch ev.(type) {
		case widget.ChangeEvent:
			s.saveAsErr = ""
			s.overwritePath = ""
		case widget.SubmitEvent:
			s.confirmSaveAs(gtx.Now)
		}
	}
	if s.btnSaveAsOK.Clicked(gtx) {
		s.confirmSaveAs(gtx.Now)
	}
	if s.btnSaveAsCancel.Clicked(gtx) {
		s.closeSaveAs()
	}

	saveLabel := "Save"
	if s.overwritePath != "" {
		saveLabel = "Overwrite"
	}

	return panelCard(gtx, colAccent, func(gtx layout.Context) layout.Dimensions {
		title := material.Body1(s.theme, "Save Configuration As")
		title.Font = font.Font{Weight: font.Bold}
		children := []layout.FlexChild{
			layout.Rigid(title.Layout),
			layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return borderedEditor(gtx, s.theme, &s.saveAsWidget, simulator.DefaultConfigName(s.currentFormat()), false)
			}),
		}
		if s.saveAsErr != "" {
			errLbl := material.Body2(s.theme, s.saveAsErr)
			errLbl.Color = colErr
			children = append(children, layout.Rigid(layout.Spacer{Height: unit.Dp(6)}.Layout), layout.Rigid(errLbl.Layout))
		}
		children = append(children,
			layout.Rigid(layout.Spacer{Height: unit.Dp(10)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Gap: gtx.Dp(8)}.Layout(gtx,
					layout.Rigid(s.styledButton(&s.btnSaveAsOK, saveLabel, true)),
					layout.Rigid(s.styledButton(&s.btnSaveAsCancel, "Cancel", false)),
				)
			}),
		)
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
	})
}

func (s *guiState) pollModalCancel(gtx layout.Context, onCancel func()) {
	for {
		ev, ok := gtx.Event(
			key.Filter{Name: key.NameEscape},
			key.Filter{Name: "Q", Required: key.ModCtrl},
		)
		if !ok {
			break
		}
		ke, ok := ev.(key.Event)
		if !ok || ke.State != key.Press {
			continue
		}
		if ke.Name == key.NameEscape {
			onCancel()
		} else {
			s.requestQuit(gtx.Now)
		}
	}
}

func (s *guiState) pollEditorKeys(gtx layout.Context) {
	for s.dialog == dialogEditor && !s.quitConfirmOpen {
		ev, ok := gtx.Event(
			key.Filter{Name: key.NameEscape},
			key.Filter{Name: "S", Required: key.ModCtrl},
			key.Filter{Name: "Q", Required: key.ModCtrl},
		)
		if !ok {
			break
		}
		ke, ok := ev.(key.Event)
		if !ok || ke.State != key.Press {
			continue
		}
		switch string(ke.Name) {
		case string(key.NameEscape):
			s.cancelInlineEditor()
		case "S":
			s.applyInlineEditor(gtx.Now)
		case "Q":
			s.requestQuit(gtx.Now)
		}
	}
}

func borderedEditor(gtx layout.Context, th *material.Theme, ed *widget.Editor, hint string, fill bool) layout.Dimensions {
	return widget.Border{
		Color:        colBorder,
		CornerRadius: unit.Dp(4),
		Width:        1,
	}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		if fill {
			gtx.Constraints.Min.Y = gtx.Constraints.Max.Y
		}
		return layout.UniformInset(unit.Dp(8)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			style := material.Editor(th, ed, hint)
			style.Font = font.Font{Typeface: monoTypeface}
			style.TextSize = unit.Sp(13)
			style.Color = colFg
			style.HintColor = colMuted
			return style.Layout(gtx)
		})
	})
}

func pillBadge(th *material.Theme, text string, bg, fg color.NRGBA) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		return layout.Background{}.Layout(gtx,
			func(gtx layout.Context) layout.Dimensions {
				return fillRoundedBox(gtx, gtx.Constraints.Min, bg, unit.Dp(4))
			},
			func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Top: unit.Dp(3), Bottom: unit.Dp(3), Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					lbl := material.Caption(th, text)
					lbl.Color = fg
					lbl.Font = font.Font{Weight: font.SemiBold}
					return lbl.Layout(gtx)
				})
			},
		)
	}
}
