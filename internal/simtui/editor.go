package simtui

import (
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

const noticeDuration = 2 * time.Second

type editorFinishedMsg struct {
	err error
}

type noticeExpireMsg struct {
	seq uint64
}

func resolveEditorCommand(getenv func(string) string, lookPath func(string) (string, error)) (string, []string) {
	for _, envName := range []string{"VISUAL", "EDITOR"} {
		if fields := strings.Fields(getenv(envName)); len(fields) > 0 {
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
	f, err := os.CreateTemp("", "dvorakz-config-*.toml")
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

func (m *model) openConfigEditor() tea.Cmd {
	m.configErr = ""
	m.statusNotice = ""
	tempPath, err := m.ensureTempConfigFile()
	if err != nil {
		m.configErr = err.Error()
		return nil
	}
	cmdBuilder := m.editorCmd
	if cmdBuilder == nil {
		cmdBuilder = defaultEditorCmd
	}
	cmd := cmdBuilder(tempPath)
	return tea.ExecProcess(cmd, func(err error) tea.Msg {
		return editorFinishedMsg{err: err}
	})
}

func (m *model) handleEditorFinished(msg editorFinishedMsg) {
	if msg.err != nil {
		m.configErr = "Editor failed: " + msg.err.Error()
		return
	}
	if m.tempConfigPath == "" {
		return
	}
	data, err := os.ReadFile(m.tempConfigPath)
	if err != nil {
		m.configErr = "Read temp config: " + err.Error()
		return
	}
	edited := string(data)
	if edited == m.savedSource {
		m.revertToSavedConfig()
		return
	}
	res := m.session.LoadConfigWithPath(m.configPath, edited)
	if !res.OK {
		m.configErr = res.Error
		return
	}
	m.configSource = edited
	m.draftDirty = true
	m.configErr = ""
	m.resetAfterConfigLoad()
}

func (m *model) revertToSavedConfig() {
	if m.configSource != m.savedSource {
		m.session.LoadConfigWithPath(m.configPath, m.savedSource)
		m.resetAfterConfigLoad()
	}
	m.configSource = m.savedSource
	m.draftDirty = false
	m.configErr = ""
	m.cleanupTempFile()
}

func (m model) canSaveDraft() bool {
	return m.draftDirty && m.configPath != "" && m.configErr == ""
}

func (m *model) saveDraft() tea.Cmd {
	if !m.canSaveDraft() {
		return nil
	}
	perm := os.FileMode(0o644)
	if info, err := os.Stat(m.configPath); err == nil {
		perm = info.Mode().Perm()
	}
	if err := os.WriteFile(m.configPath, []byte(m.configSource), perm); err != nil {
		m.configErr = "Save config: " + err.Error()
		return nil
	}
	m.savedSource = m.configSource
	m.draftDirty = false
	m.configErr = ""
	m.cleanupTempFile()
	return m.showNotice("Saved: " + m.configPath)
}

func (m *model) showNotice(text string) tea.Cmd {
	m.statusNotice = text
	m.noticeSeq++
	seq := m.noticeSeq
	return tea.Tick(noticeDuration, func(time.Time) tea.Msg {
		return noticeExpireMsg{seq: seq}
	})
}
