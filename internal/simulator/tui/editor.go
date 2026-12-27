package tui

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unicode"

	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/zakuro9715/DvorakZ/config/formats"
	"github.com/zakuro9715/DvorakZ/internal/simulator"
)

const (
	editorRunningNotice   = "Finish editing in the external editor first."
	noticeDuration        = 2 * time.Second
	noEditorChangesNotice = `No changes read. GUI editors must wait until closed, e.g. "code --wait".`
)

type editorFinishedMsg struct {
	err error
}

type noticeExpireMsg struct {
	seq uint64
}

// splitCommand splits a command line on whitespace outside single or double quotes.
// Backslashes are kept as is because they separate Windows paths.
func splitCommand(command string) []string {
	var quote rune
	var fields []string
	var field strings.Builder
	flush := func() {
		if field.Len() > 0 {
			fields = append(fields, field.String())
			field.Reset()
		}
	}
	for _, r := range command {
		switch {
		case quote != 0 && r == quote:
			quote = 0
		case quote == 0 && (r == '"' || r == '\''):
			quote = r
		case quote == 0 && unicode.IsSpace(r):
			flush()
		default:
			field.WriteRune(r)
		}
	}
	flush()
	return fields
}

func resolveEditorCommand(getenv func(string) string, lookPath func(string) (string, error)) (string, []string) {
	for _, envName := range []string{"VISUAL", "EDITOR"} {
		value := strings.TrimSpace(getenv(envName))
		if value == "" {
			continue
		}
		// An unquoted path may contain spaces.
		if _, err := lookPath(value); err == nil {
			return value, nil
		}
		if fields := splitCommand(value); len(fields) > 0 {
			return fields[0], fields[1:]
		}
	}
	if runtime.GOOS == "windows" {
		return "notepad", nil
	}
	for _, candidate := range []string{"nvim", "vim", "nano", "vi"} {
		if _, err := lookPath(candidate); err == nil {
			return candidate, nil
		}
	}
	return "vi", nil
}

func defaultEditorCmd(path string) *exec.Cmd {
	name, args := resolveEditorCommand(os.Getenv, exec.LookPath)
	cmdArgs := make([]string, 0, len(args)+1)
	cmdArgs = append(cmdArgs, args...)
	cmdArgs = append(cmdArgs, path)
	return exec.Command(name, cmdArgs...)
}

func (m *model) ensureTempConfigFile() (string, error) {
	if m.tempConfigPath != "" {
		if _, err := os.Stat(m.tempConfigPath); err == nil {
			return m.tempConfigPath, nil
		}
		m.tempConfigPath = ""
	}
	f, err := os.CreateTemp("", "dvorakz-config-*."+string(m.currentFormat()))
	if err != nil {
		return "", err
	}
	tempPath := f.Name()
	if _, err := f.WriteString(m.configSource); err != nil {
		_ = f.Close()
		_ = os.Remove(tempPath)
		return "", err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tempPath)
		return "", err
	}
	m.tempConfigPath = tempPath
	return tempPath, nil
}

func (m *model) cleanupTempFile() {
	if m.tempConfigPath != "" {
		_ = os.Remove(m.tempConfigPath)
		m.tempConfigPath = ""
	}
}

func newConfigTextarea(source string, width int) textarea.Model {
	ta := textarea.New()
	ta.ShowLineNumbers = true
	ta.CharLimit = 0
	ta.MaxHeight = 0
	ta.Placeholder = "Edit DvorakZ configuration..."
	ta.SetWidth(max(width-6, 20))
	ta.SetHeight(minDialogRows)
	// The textarea turns each CR and LF into its own line break.
	ta.SetValue(strings.ReplaceAll(source, "\r\n", "\n"))
	return ta
}

func (m *model) openTUIEditor() tea.Cmd {
	if m.externalEditorRunning {
		return m.showNotice(editorRunningNotice)
	}
	m.closePicker()
	m.closeSaveAs()
	m.configErr = ""
	m.statusNotice = ""
	m.editorErr = ""
	source := m.configSource
	if m.tempConfigPath != "" {
		if data, err := os.ReadFile(m.tempConfigPath); err == nil {
			if tempText := string(data); tempText != source {
				source = tempText
			}
		}
	}
	m.editorArea = newConfigTextarea(source, m.width)
	m.editorSource = source
	m.editorInitial = m.editorArea.Value()
	m.dialog = dialogEditor
	m.fitDialog()
	return m.editorArea.Focus()
}

// editedSource returns the editor content with the line endings of the opened source.
// Unedited lines keep their tabs, which the textarea expands.
func (m model) editedSource() string {
	value := m.editorArea.Value()
	if value == m.editorInitial {
		return m.editorSource
	}
	value = restoreLines(value, m.editorInitial, strings.ReplaceAll(m.editorSource, "\r\n", "\n"))
	if strings.Contains(m.editorSource, "\r\n") {
		return strings.ReplaceAll(value, "\n", "\r\n")
	}
	return value
}

// restoreLines replaces the lines of edited that still match a line of displayed
// with the original line it was made from. Equal lines are matched in order.
func restoreLines(edited, displayed, original string) string {
	displayedLines, originalLines := strings.Split(displayed, "\n"), strings.Split(original, "\n")
	if len(displayedLines) != len(originalLines) {
		return edited
	}
	originals := make(map[string][]string, len(displayedLines))
	for i, line := range displayedLines {
		originals[line] = append(originals[line], originalLines[i])
	}
	lines := strings.Split(edited, "\n")
	for i, line := range lines {
		candidates := originals[line]
		if len(candidates) == 0 {
			continue
		}
		lines[i] = candidates[0]
		if len(candidates) > 1 {
			originals[line] = candidates[1:]
		}
	}
	return strings.Join(lines, "\n")
}

func (m *model) closeTUIEditor() {
	if m.dialog == dialogEditor {
		m.dialog = dialogNone
	}
	m.editorErr = ""
	m.editorArea.Blur()
}

// cancelTUIEditor closes the editor and drops its text, including the copy in
// the temp file that would otherwise be opened next time.
func (m *model) cancelTUIEditor() {
	if m.dialog == dialogEditor {
		m.closeTUIEditor()
		m.cleanupTempFile()
	}
}

func (m *model) applyTUIEditor() tea.Cmd {
	cmd, ok, errMsg := m.applyEditedConfig(m.editedSource())
	if !ok {
		m.editorErr = errMsg
		return cmd
	}
	m.closeTUIEditor()
	return cmd
}

// isGUIEditor reports whether cmd is known to open its own window. Other editors
// get the terminal, which also works for a GUI editor but blocks the simulator.
func isGUIEditor(cmd *exec.Cmd) bool {
	name := strings.ToLower(filepath.Base(cmd.Path))
	switch extension := filepath.Ext(name); extension {
	case ".exe", ".cmd", ".bat":
		name = strings.TrimSuffix(name, extension)
	}
	switch name {
	case "code", "code-insiders", "codium", "vscodium", "cursor", "windsurf", "zed", "zeditor",
		"subl", "sublime_text", "gvim", "mvim", "gedit", "gnome-text-editor", "kate", "kwrite",
		"mousepad", "xed", "pluma", "geany", "bbedit", "mate", "notepad", "notepad++":
		return true
	default:
		return false
	}
}

func (m *model) openConfigEditor() tea.Cmd {
	if m.externalEditorRunning {
		return m.showNotice(editorRunningNotice)
	}
	m.configErr = ""
	m.statusNotice = ""
	tempPath, err := m.ensureTempConfigFile()
	if err != nil {
		m.configErr = err.Error()
		return nil
	}
	if m.dialog == dialogEditor {
		if err := os.WriteFile(tempPath, []byte(m.editedSource()), 0o600); err != nil {
			m.configErr = err.Error()
			return nil
		}
		m.closeTUIEditor()
	}
	cmdBuilder := m.editorCmd
	if cmdBuilder == nil {
		cmdBuilder = defaultEditorCmd
	}
	cmd := cmdBuilder(tempPath)
	finished := func(err error) tea.Msg {
		return editorFinishedMsg{err: err}
	}
	if !isGUIEditor(cmd) {
		return tea.Batch(m.releaseHeldKeys(), tea.ExecProcess(cmd, finished))
	}
	m.externalEditorRunning = true
	return func() tea.Msg {
		return finished(cmd.Run())
	}
}

func (m *model) applyEditedConfig(edited string) (tea.Cmd, bool, string) {
	if edited == m.savedSource {
		return m.revertToSavedConfig()
	}
	res := m.session.LoadConfigAs(m.configPath, m.configFormat, edited)
	if !res.OK {
		return nil, false, res.Error
	}
	m.configSource = edited
	m.draftDirty = true
	m.configErr = ""
	if m.tempConfigPath != "" {
		_ = os.WriteFile(m.tempConfigPath, []byte(edited), 0o600)
	}
	return m.resetAfterConfigLoad(), true, ""
}

func (m *model) handleEditorFinished(msg editorFinishedMsg) tea.Cmd {
	m.externalEditorRunning = false
	editorFailure := ""
	if msg.err != nil {
		editorFailure = "Editor failed: " + msg.err.Error()
	}
	if m.tempConfigPath == "" {
		m.configErr = editorFailure
		return nil
	}
	data, err := os.ReadFile(m.tempConfigPath)
	if err != nil {
		m.configErr = "Read temp config: " + err.Error()
		return nil
	}
	edited := string(data)
	if msg.err != nil {
		if edited == m.configSource {
			m.configErr = editorFailure
			return nil
		}
		return m.reopenRejectedEdit(editorFailure)
	}
	if edited == m.configSource {
		// The editor may still have the temp file open, so keep it.
		m.noticeSeq++
		m.statusNotice = noEditorChangesNotice
		return nil
	}
	cmd, ok, errMsg := m.applyEditedConfig(edited)
	if !ok {
		return tea.Batch(cmd, m.reopenRejectedEdit(errMsg))
	}
	return cmd
}

// importTempEdit applies text that an editor saved after its command had returned.
// It returns false if the text is invalid and was opened in the TUI editor instead.
func (m *model) importTempEdit() (tea.Cmd, bool) {
	if m.tempConfigPath == "" || m.externalEditorRunning || m.dialog == dialogEditor {
		return nil, true
	}
	data, err := os.ReadFile(m.tempConfigPath)
	if err != nil || string(data) == m.configSource {
		return nil, true
	}
	cmd, ok, errMsg := m.applyEditedConfig(string(data))
	if !ok {
		return tea.Batch(cmd, m.reopenRejectedEdit(errMsg)), false
	}
	return cmd, true
}

// reopenRejectedEdit shows the temp file in the TUI editor so its text counts as
// unsaved changes.
func (m *model) reopenRejectedEdit(reason string) tea.Cmd {
	cmd := m.openTUIEditor()
	m.editorErr = reason
	return cmd
}

func (m *model) revertToSavedConfig() (tea.Cmd, bool, string) {
	// Reload even unchanged text because an included file may have changed.
	if res := m.session.LoadConfigAs(m.configPath, m.configFormat, m.savedSource); !res.OK {
		return nil, false, res.Error
	}
	cmd := m.resetAfterConfigLoad()
	m.configSource = m.savedSource
	m.draftDirty = false
	m.configErr = ""
	m.cleanupTempFile()
	return cmd, true, ""
}

func (m model) canSaveDraft() bool {
	return m.draftDirty && m.configPath != ""
}

func (m *model) reloadSourceAt(path string, format formats.Format) (tea.Cmd, error) {
	res := m.session.LoadConfigAs(path, format, m.configSource)
	if !res.OK {
		return nil, errors.New(res.Error)
	}
	return m.applyUpdate(*res.Update), nil
}

func writeConfigFile(path, source string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	target, err := filepath.EvalSymlinks(path)
	if err != nil {
		return os.WriteFile(path, []byte(source), 0o644) // There is no file to protect yet.
	}
	return replaceFile(target, source)
}

// replaceFile swaps in the new content at once, so that a failed write keeps the
// old file and other programs never read a partial one.
func replaceFile(path, source string) error {
	// Renaming would also replace a read-only file, so check for write access.
	existing, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	info, statErr := existing.Stat()
	if err := errors.Join(statErr, existing.Close()); err != nil {
		return err
	}
	temp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(temp.Name()) }()
	_, err = temp.WriteString(source)
	err = errors.Join(err, temp.Sync(), temp.Close(), os.Chmod(temp.Name(), info.Mode().Perm()))
	if err != nil {
		return err
	}
	return os.Rename(temp.Name(), path)
}

// currentFormat returns the format of the current configuration text.
func (m model) currentFormat() formats.Format {
	path := m.configPath
	if path == "" {
		path = simulator.DefaultConfigName(m.configFormat)
	}
	format, _ := formats.Resolve(path, m.configFormat) // Loading already rejected unsupported formats.
	return format
}

// formatFor keeps an explicit format only for the file it was given for.
func (m model) formatFor(path string) formats.Format {
	if path == m.configPath || sameFile(path, m.configPath) {
		return m.configFormat
	}
	return formats.Auto
}

// checkSaveFormat rejects a destination that would be read in another format, because
// saving does not convert the text.
func (m model) checkSaveFormat(path string, format formats.Format) error {
	destination, err := formats.Resolve(path, format)
	if err != nil {
		return err
	}
	if current := m.currentFormat(); destination != current {
		return fmt.Errorf("cannot save %s text as a %s file; use a .%s file name",
			formatLabel(current), formatLabel(destination), current)
	}
	return nil
}

func formatLabel(format formats.Format) string {
	return strings.ToUpper(string(format))
}

func (m *model) saveToPath(path string) (tea.Cmd, error) {
	if path == "" {
		return nil, errors.New("file path is empty")
	}
	cleanPath := filepath.Clean(path)
	if sameFile(cleanPath, m.configPath) {
		if err := m.checkDiskChanges(); err != nil {
			return nil, err
		}
	}
	// Validate at the destination without mutating the live session until write succeeds.
	moved := cleanPath != m.configPath
	format := m.formatFor(cleanPath)
	if moved {
		if err := m.checkSaveFormat(cleanPath, format); err != nil {
			return nil, err
		}
		if res := simulator.NewSession().LoadConfigAs(cleanPath, format, m.configSource); !res.OK {
			return nil, errors.New(res.Error)
		}
	}
	if err := writeConfigFile(cleanPath, m.configSource); err != nil {
		return nil, err
	}
	var reloadCmd tea.Cmd
	if moved {
		reloadCmd, _ = m.reloadSourceAt(cleanPath, format)
	}
	m.configPath = cleanPath
	m.configFormat = format
	m.savedSource = m.configSource
	m.overwriteSource = ""
	m.overwriteWarned = false
	m.draftDirty = false
	m.configErr = ""
	m.cleanupTempFile()
	return tea.Batch(reloadCmd, m.showNotice("Saved: "+displayConfigPath(cleanPath))), nil
}

func (m *model) saveDraft() tea.Cmd {
	if m.externalEditorRunning {
		return m.showNotice(editorRunningNotice)
	}
	var cmds []tea.Cmd
	if m.dialog == dialogEditor {
		cmds = append(cmds, m.applyTUIEditor())
		if m.editorErr != "" {
			return tea.Batch(cmds...)
		}
	}
	importCmd, ok := m.importTempEdit()
	cmds = append(cmds, importCmd)
	if !ok {
		return tea.Batch(cmds...)
	}
	if !m.canSaveDraft() {
		return tea.Batch(cmds...)
	}
	cmd, err := m.saveToPath(m.configPath)
	cmds = append(cmds, cmd)
	if err != nil {
		m.configErr = "Save config: " + err.Error()
		return tea.Batch(cmds...)
	}
	return tea.Batch(cmds...)
}

func newSaveAsInput(initialPath, placeholder string, width int) textinput.Model {
	ti := textinput.New()
	ti.Prompt = "Path: "
	ti.Placeholder = placeholder
	ti.CharLimit = 0
	ti.SetWidth(max(width-14, 20))
	ti.SetValue(initialPath)
	ti.CursorEnd()
	return ti
}

func (m *model) openSaveAs() tea.Cmd {
	if m.externalEditorRunning {
		return m.showNotice(editorRunningNotice)
	}
	var cmds []tea.Cmd
	if m.dialog == dialogEditor {
		cmds = append(cmds, m.applyTUIEditor())
		if m.editorErr != "" {
			return tea.Batch(cmds...)
		}
	}
	importCmd, ok := m.importTempEdit()
	cmds = append(cmds, importCmd)
	if !ok {
		return tea.Batch(cmds...)
	}
	m.closePicker()
	m.configErr = ""
	m.statusNotice = ""
	m.saveAsErr = ""
	m.overwritePath = ""
	defaultName := simulator.DefaultConfigName(m.currentFormat())
	initialPath := defaultName
	if m.configPath != "" {
		initialPath = displayConfigPath(m.configPath)
	}
	m.saveAsInput = newSaveAsInput(initialPath, defaultName, m.width)
	m.dialog = dialogSaveAs
	return m.saveAsInput.Focus()
}

func (m *model) closeSaveAs() {
	if m.dialog == dialogSaveAs {
		m.dialog = dialogNone
	}
	m.saveAsErr = ""
	m.overwritePath = ""
	m.saveAsInput.Blur()
}

func (m *model) updateSaveAsInput(msg tea.Msg) tea.Cmd {
	before := m.saveAsInput.Value()
	var cmd tea.Cmd
	m.saveAsInput, cmd = m.saveAsInput.Update(msg)
	if m.saveAsInput.Value() != before {
		m.saveAsErr = ""
		m.overwritePath = ""
	}
	return cmd
}

// overwritesOtherFile reports whether path is an existing file other than the current config.
func (m model) overwritesOtherFile(path string) bool {
	target, err := os.Stat(path)
	return err == nil && !target.IsDir() && !sameFile(path, m.configPath)
}

func sameFile(a, b string) bool {
	infoA, errA := os.Stat(a)
	infoB, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(infoA, infoB)
}

// checkDiskChanges fails once for each version of the current file that another
// program wrote, so that saving again overwrites it.
func (m *model) checkDiskChanges() error {
	data, err := os.ReadFile(m.configPath)
	disk := string(data)
	if err != nil || disk == m.savedSource || (m.overwriteWarned && disk == m.overwriteSource) {
		return nil //nolint:nilerr // writing reports unreadable files
	}
	m.overwriteSource = disk
	m.overwriteWarned = true
	return errors.New(displayConfigPath(m.configPath) + " changed on disk. Save again to overwrite.")
}

// expandHome replaces a leading "~" directory with the home directory.
func expandHome(path string) (string, error) {
	if path != "~" && !strings.HasPrefix(path, "~/") && !strings.HasPrefix(path, "~"+string(filepath.Separator)) {
		return path, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, path[1:]), nil
}

func (m *model) confirmSaveAs() tea.Cmd {
	input, err := expandHome(strings.TrimSpace(m.saveAsInput.Value()))
	if err != nil {
		m.saveAsErr = "Save config: " + err.Error()
		return nil
	}
	path := filepath.Clean(input)
	if m.overwritePath != path && m.overwritesOtherFile(path) {
		m.overwritePath = path
		m.saveAsErr = displayConfigPath(path) + " already exists. Save again to overwrite."
		return nil
	}
	m.overwritePath = ""
	importCmd, ok := m.importTempEdit()
	if !ok {
		return importCmd
	}
	saveCmd, err := m.saveToPath(input)
	if err != nil {
		m.saveAsErr = "Save config: " + err.Error()
		return tea.Batch(importCmd, saveCmd)
	}
	m.closeSaveAs()
	return tea.Batch(importCmd, saveCmd)
}

func (m *model) showNotice(text string) tea.Cmd {
	m.statusNotice = text
	m.noticeSeq++
	seq := m.noticeSeq
	return tea.Tick(noticeDuration, func(time.Time) tea.Msg {
		return noticeExpireMsg{seq: seq}
	})
}

func (m model) hasUnsavedChanges() bool {
	// Text in a running editor is unknown, so assume it has changes.
	return m.externalEditorRunning || m.draftDirty || (m.dialog == dialogEditor && m.editedSource() != m.savedSource)
}

func (m model) canSaveOnQuit() bool {
	return !m.externalEditorRunning && m.configPath != "" && (m.dialog == dialogEditor || m.canSaveDraft())
}

func (m model) quitConfirmButtons() []buttonID {
	if m.canSaveOnQuit() {
		return []buttonID{btnQuitSave, btnQuitDiscard, btnQuitCancel}
	}
	return []buttonID{btnQuitDiscard, btnQuitCancel}
}

func (m *model) moveQuitFocus(delta int) {
	btns := m.quitConfirmButtons()
	for i, id := range btns {
		if id == m.quitFocus {
			m.quitFocus = btns[(i+delta+len(btns))%len(btns)]
			return
		}
	}
	m.quitFocus = btns[0]
}

func (m *model) activateQuitFocus() tea.Cmd {
	if m.quitFocus == btnQuitSave {
		return m.saveAndContinue()
	}
	if m.quitFocus == btnQuitDiscard {
		return m.finishConfirm()
	}
	if m.quitFocus == btnQuitCancel {
		m.quitConfirmOpen = false
	}
	return nil
}

func (m *model) requestQuit() tea.Cmd {
	return m.confirmUnsaved(confirmQuit)
}

func (m *model) requestConfigPicker() tea.Cmd {
	if m.externalEditorRunning {
		return m.showNotice(editorRunningNotice)
	}
	return m.confirmUnsaved(confirmOpenConfig)
}

// confirmUnsaved runs action, asking first when there are unsaved changes.
func (m *model) confirmUnsaved(action confirmAction) tea.Cmd {
	if cmd, ok := m.importTempEdit(); !ok {
		return cmd
	}
	m.confirmAction = action
	if !m.hasUnsavedChanges() {
		return m.finishConfirm()
	}
	m.quitConfirmOpen = true
	m.quitFocus = m.quitConfirmButtons()[0]
	return nil
}

func (m *model) finishConfirm() tea.Cmd {
	if m.confirmAction == confirmOpenConfig {
		m.quitConfirmOpen = false
		m.cancelTUIEditor()
		m.openConfigPicker()
		return nil
	}
	return tea.Quit
}

func (m *model) saveAndContinue() tea.Cmd {
	if m.externalEditorRunning {
		return m.showNotice(editorRunningNotice)
	}
	if cmd, ok := m.importTempEdit(); !ok {
		m.quitConfirmOpen = false
		return cmd
	}
	if !m.canSaveOnQuit() {
		return nil
	}
	if m.dialog == dialogEditor {
		applyCmd := m.applyTUIEditor()
		if m.editorErr != "" {
			m.quitConfirmOpen = false
			return applyCmd
		}
		if !m.draftDirty {
			finishCmd := m.finishConfirm()
			if m.confirmAction == confirmOpenConfig {
				return tea.Batch(applyCmd, finishCmd)
			}
			return finishCmd
		}
	}
	saveCmd := m.saveDraft()
	if m.configErr != "" {
		m.quitConfirmOpen = false
		return saveCmd
	}
	finishCmd := m.finishConfirm()
	if m.confirmAction == confirmOpenConfig {
		return tea.Batch(saveCmd, finishCmd)
	}
	return finishCmd
}
