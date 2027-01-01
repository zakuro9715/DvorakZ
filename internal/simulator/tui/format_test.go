package tui

import (
	"os"
	"path/filepath"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/zakuro9715/DvorakZ/config/formats"
	"github.com/zakuro9715/DvorakZ/internal/simulator/ui"
)

const (
	dvkSource  = "global { remaps { a: b } }\n"
	tomlSource = "[global.remaps]\na = 'b'\n"
)

func TestIsConfigFileName(t *testing.T) {
	for _, name := range []string{"a.toml", "a.dvk", "a.DVK", "a.dvorakz"} {
		assert.True(t, ui.IsConfigFileName(name), name)
	}
	for _, name := range []string{"a.txt", "a.yaml", "dvk"} {
		assert.False(t, ui.IsConfigFileName(name), name)
	}
}

func TestModelOpensDVKFromPicker(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a.dvk")
	require.NoError(t, os.WriteFile(path, []byte(dvkSource), 0o600))
	m := mustNewModel(t, filepath.Join(dir, "b.toml"), tomlSource)
	m.openConfigPicker()
	m.pickerSelect(true)
	assert.Equal(t, path, m.configPath)
	assert.Equal(t, formats.DVK, m.currentFormat())
	assert.Equal(t, "b", m.bindings["a"].Label)
}

func TestModelEditsDVK(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.dvk")
	m := mustNewModel(t, path, dvkSource)
	defer m.cleanupTempFile()
	_ = m.openTUIEditor()
	assert.Contains(t, m.View().Content, "Edit Configuration (DVK)")

	temp, err := m.ensureTempConfigFile()
	require.NoError(t, err)
	assert.Equal(t, ".dvk", filepath.Ext(temp))

	edited := "global { remaps { a: c } }\n"
	_, ok, message := m.applyEditedConfig(edited)
	require.True(t, ok, message)
	assert.Equal(t, "c", m.bindings["a"].Label)
	_, err = m.saveToPath(path)
	require.NoError(t, err)
	saved, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, edited, string(saved))
}

func TestModelNewDVK(t *testing.T) {
	m, err := newModel("", "", formats.DVK)
	require.NoError(t, err)
	_, ok, message := m.applyEditedConfig(dvkSource)
	require.True(t, ok, message)
	_ = m.openSaveAs()
	assert.Equal(t, "config.dvk", m.saveAsInput.Value())
	assert.Equal(t, "config.dvk", m.saveAsInput.Placeholder)

	path := filepath.Join(t.TempDir(), "new.dvk")
	_, err = m.saveToPath(path)
	require.NoError(t, err)
	assert.Equal(t, path, m.configPath)
	assert.Equal(t, formats.Auto, m.configFormat)
}

func TestModelExplicitFormat(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.txt")
	require.NoError(t, os.WriteFile(path, []byte(tomlSource), 0o600))
	m, err := newModel(path, tomlSource, formats.TOML)
	require.NoError(t, err)

	// The format stays with its file, also under another spelling of the path.
	t.Chdir(dir)
	for _, same := range []string{path, "config.txt"} {
		_, err = m.saveToPath(same)
		require.NoError(t, err)
		assert.Equal(t, formats.TOML, m.configFormat)
		_, err = m.loadConfigFile(same)
		require.NoError(t, err)
		assert.Equal(t, formats.TOML, m.configFormat)
	}

	other := filepath.Join(dir, "other.toml")
	_, err = m.saveToPath(other)
	require.NoError(t, err)
	assert.Equal(t, formats.Auto, m.configFormat)
	assert.Equal(t, formats.TOML, m.currentFormat())
}

func TestModelSaveRejectsOtherFormat(t *testing.T) {
	dir := t.TempDir()
	m := mustNewModel(t, filepath.Join(dir, "a.toml"), tomlSource)
	for name, want := range map[string]string{
		"b.dvk":  "cannot save TOML text as a DVK file; use a .toml file name",
		"b.yaml": "unsupported config format",
	} {
		path := filepath.Join(dir, name)
		_, err := m.saveToPath(path)
		require.ErrorContains(t, err, want)
		assert.NoFileExists(t, path)
	}
}

func TestModelToggleFormat(t *testing.T) {
	// Empty config defaults to DVK and toggles to TOML and back via btnFormat.
	m := mustNewModel(t, "", "")
	defer m.cleanupTempFile()
	m, _ = updateModel(m, tea.WindowSizeMsg{Width: 120, Height: 48})
	assert.Equal(t, formats.DVK, m.currentFormat())
	assert.Contains(t, m.View().Content, "Format: DVK")

	clickFormat := func(m model) model {
		_, regions := m.renderLayout()
		m, _ = updateModel(m, tea.MouseClickMsg{
			X:      regions.buttons[btnFormat].x1 + 1,
			Y:      regions.buttons[btnFormat].y1,
			Button: tea.MouseLeft,
		})
		return m
	}

	m = clickFormat(m)
	assert.Equal(t, formats.TOML, m.currentFormat())
	assert.Contains(t, m.View().Content, "Format: TOML")
	_ = m.openSaveAs()
	assert.Equal(t, "config.toml", m.saveAsInput.Value())
	m.closeSaveAs()

	temp, err := m.ensureTempConfigFile()
	require.NoError(t, err)
	assert.Equal(t, ".toml", filepath.Ext(temp))

	m = clickFormat(m)
	assert.Equal(t, formats.DVK, m.currentFormat())
	assert.NoFileExists(t, temp)

	// Invalid under new format sets configErr while preserving engine bindings; toggling back succeeds.
	m = mustNewModel(t, "", dvkSource)
	m, _ = updateModel(m, tea.WindowSizeMsg{Width: 120, Height: 48})
	m = clickFormat(m)
	assert.Equal(t, formats.TOML, m.currentFormat())
	assert.NotEmpty(t, m.configErr)
	assert.Equal(t, "b", m.bindings["a"].Label)

	m = clickFormat(m)
	assert.Equal(t, formats.DVK, m.currentFormat())
	assert.Empty(t, m.configErr)
	assert.Equal(t, "b", m.bindings["a"].Label)

	// Toggling inside the inline editor updates its format without closing it.
	_ = m.openTUIEditor()
	m.editorErr = "previous error"
	assert.Contains(t, m.View().Content, "Edit Configuration (DVK)")
	m = clickFormat(m)
	assert.Equal(t, dialogEditor, m.dialog)
	assert.Empty(t, m.editorErr)
	assert.Contains(t, m.View().Content, "Edit Configuration (TOML)")
	m.editorArea.SetValue(tomlSource)
	m.applyTUIEditor()
	assert.NotEqual(t, dialogEditor, m.dialog)
	assert.Equal(t, "b", m.bindings["a"].Label)

	// External editor running blocks format toggle with notice.
	m.externalEditorRunning = true
	m.toggleFormat()
	assert.Equal(t, editorRunningNotice, m.statusNotice)
	assert.Equal(t, formats.TOML, m.currentFormat())
	m.externalEditorRunning = false

	// Invalid temp edit blocks format toggle and opens editor.
	tempPath, err := m.ensureTempConfigFile()
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(tempPath, []byte("broken = ["), 0o600))
	m.toggleFormat()
	assert.Equal(t, dialogEditor, m.dialog)
	assert.NotEmpty(t, m.editorErr)
	assert.Equal(t, formats.TOML, m.currentFormat())
	m.cancelTUIEditor()
}
