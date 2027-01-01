package ui_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/zakuro9715/DvorakZ/config/formats"
	"github.com/zakuro9715/DvorakZ/internal/simulator"
	"github.com/zakuro9715/DvorakZ/internal/simulator/ui"
)

func TestKeyboardLayouts(t *testing.T) {
	_, err := ui.LookupKeyboardLayout("unknown")
	require.ErrorContains(t, err, "unknown keyboard layout")

	us, err := ui.LookupKeyboardLayout("us")
	require.NoError(t, err)
	assert.Empty(t, us.InputRunes())
	_, ok := us.InputKey('a')
	assert.False(t, ok)

	jis, err := ui.LookupKeyboardLayout("jis")
	require.NoError(t, err)
	assert.NotEmpty(t, jis.InputRunes())
	k, ok := jis.InputKey(':')
	require.True(t, ok)
	assert.Equal(t, ui.KeyQuote, k.Name)
	assert.False(t, k.Shift)

	ch, ok := jis.OutputChar(ui.KeyQuote, true, false)
	require.True(t, ok)
	assert.Equal(t, "*", ch)
	_, ok = jis.OutputChar("0", true, false)
	assert.False(t, ok)

	fr, err := ui.LookupKeyboardLayout("fr")
	require.NoError(t, err)
	ch, ok = fr.OutputChar("q", false, true)
	require.True(t, ok)
	assert.Equal(t, "A", ch)
	ch, ok = fr.OutputChar("q", false, false)
	require.True(t, ok)
	assert.Equal(t, "a", ch)

	base := ui.USKeyboardLayout()
	k, ok = base.InputKey('!')
	require.True(t, ok)
	assert.Equal(t, "1", k.Name)
	assert.True(t, k.Shift)
}

func TestKeymapHelpers(t *testing.T) {
	assert.NotEmpty(t, ui.MainKeyboardRows())
	assert.NotEmpty(t, ui.NavKeyboardRows())
	keys := ui.AllPreviewKeys()
	assert.Contains(t, keys, "a")
	assert.Contains(t, keys, ui.KeyRight)

	assert.True(t, ui.IsModifierKeyName(ui.KeyCtrl))
	assert.True(t, ui.IsModifierKeyName(ui.KeyRMet))
	assert.False(t, ui.IsModifierKeyName("a"))

	name, shift, ok := ui.RuneToKeyName(' ')
	assert.True(t, ok)
	assert.False(t, shift)
	assert.Equal(t, ui.KeySpace, name)

	name, shift, ok = ui.RuneToKeyName('A')
	assert.True(t, ok)
	assert.True(t, shift)
	assert.Equal(t, "a", name)

	name, shift, ok = ui.RuneToKeyName('a')
	assert.True(t, ok)
	assert.False(t, shift)
	assert.Equal(t, "a", name)

	name, shift, ok = ui.RuneToKeyName('@')
	assert.True(t, ok)
	assert.True(t, shift)
	assert.Equal(t, "2", name)

	_, _, ok = ui.RuneToKeyName('あ')
	assert.False(t, ok)

	s, ok := ui.ResolvePrintableChar("kp0", false, false)
	assert.True(t, ok)
	assert.Equal(t, "0", s)

	s, ok = ui.ResolvePrintableChar("kp+", false, false)
	assert.True(t, ok)
	assert.Equal(t, "+", s)

	s, ok = ui.ResolvePrintableChar("a", false, false)
	assert.True(t, ok)
	assert.Equal(t, "a", s)

	s, ok = ui.ResolvePrintableChar("a", false, true)
	assert.True(t, ok)
	assert.Equal(t, "A", s)

	s, ok = ui.ResolvePrintableChar(ui.KeyQuote, false, false)
	assert.True(t, ok)
	assert.Equal(t, "'", s)

	s, ok = ui.ResolvePrintableChar(ui.KeyQuote, true, false)
	assert.True(t, ok)
	assert.Equal(t, "\"", s)

	_, ok = ui.ResolvePrintableChar("f1", false, false)
	assert.False(t, ok)
}

func TestTextBuffer(t *testing.T) {
	var buf ui.TextBuffer
	us, err := ui.LookupKeyboardLayout("us")
	require.NoError(t, err)
	out := map[string]bool{}

	buf.ApplyOutputKey("a", out, us)
	buf.ApplyOutputKey(ui.KeyCaps, out, us)
	buf.ApplyOutputKey("b", out, us)
	assert.Equal(t, "aB", buf.Text())
	assert.True(t, buf.CapsLock())
	assert.Equal(t, 2, buf.Cursor())

	out[ui.KeyShift] = true
	buf.ApplyOutputKey("c", out, us)
	buf.ApplyOutputKey("1", out, us)
	buf.ApplyOutputKey(ui.KeyQuote, out, us)
	assert.Equal(t, "aBc!\"", buf.Text())
	delete(out, ui.KeyShift)

	buf.ApplyOutputKey(ui.KeyCaps, out, us)
	buf.ApplyOutputKey("kp7", out, us)
	buf.ApplyOutputKey("kp-", out, us)
	buf.ApplyOutputKey(ui.KeySpace, out, us)
	buf.ApplyOutputKey(ui.KeyTab, out, us)
	buf.ApplyOutputKey(ui.KeyEnter, out, us)
	buf.ApplyOutputKey("d", out, us)
	assert.Equal(t, "aBc!\"7-   \nd", buf.Text())

	buf.ApplyOutputKey(ui.KeyLeft, out, us)
	buf.ApplyOutputKey(ui.KeyHome, out, us)
	buf.ApplyOutputKey(ui.KeyRight, out, us)
	buf.ApplyOutputKey(ui.KeyEnd, out, us)
	buf.ApplyOutputKey(ui.KeyBspc, out, us)
	buf.ApplyOutputKey(ui.KeyHome, out, us)
	buf.ApplyOutputKey(ui.KeyDel, out, us)
	assert.Equal(t, "aBc!\"7-   \n", buf.Text())

	// End stops at newline when cursor is on an earlier line.
	buf.ApplyOutputKey(ui.KeyHome, out, us)
	buf.ApplyOutputKey(ui.KeyLeft, out, us)
	buf.ApplyOutputKey(ui.KeyHome, out, us)
	buf.ApplyOutputKey(ui.KeyEnd, out, us)
	assert.Equal(t, len("aBc!\"7-   "), buf.Cursor())

	// Non-text modifier suppresses character insertion.
	out[ui.KeyCtrl] = true
	buf.ApplyOutputKey("z", out, us)
	delete(out, ui.KeyCtrl)
	assert.Equal(t, "aBc!\"7-   \n", buf.Text())

	// Boundary checks for cursor at 0 and end.
	buf.Clear()
	buf.ApplyOutputKey(ui.KeyLeft, out, us)
	buf.ApplyOutputKey(ui.KeyBspc, out, us)
	buf.ApplyOutputKey(ui.KeyRight, out, us)
	buf.ApplyOutputKey(ui.KeyDel, out, us)
	assert.Empty(t, buf.Text())

	// ApplyOutputEvent handles text, press, repeated caps, and release.
	replay := map[string]bool{}
	buf.ApplyOutputEvent(simulator.LogEvent{Source: simulator.SourceSynthetic, Kind: "text", Text: "x"}, replay, us)
	buf.ApplyOutputEvent(simulator.LogEvent{Source: simulator.SourceSynthetic, Kind: "press", Key: ui.KeyCaps}, replay, us)
	buf.ApplyOutputEvent(simulator.LogEvent{Source: simulator.SourceSynthetic, Kind: "press", Key: ui.KeyCaps}, replay, us)
	buf.ApplyOutputEvent(simulator.LogEvent{Source: simulator.SourcePassthrough, Kind: "press", Key: "a"}, replay, us)
	buf.ApplyOutputEvent(simulator.LogEvent{Source: simulator.SourcePassthrough, Kind: "release", Key: "a"}, replay, us)
	assert.Equal(t, "xA", buf.Text())
	assert.True(t, buf.CapsLock())
	assert.False(t, replay["a"])
	assert.Equal(t, 2, buf.CursorUTF16())

	// CursorUTF16 counts UTF-16 code units for BMP and surrogate-pair characters.
	buf.Clear()
	assert.Equal(t, 0, buf.CursorUTF16())
	buf.Insert("aé😀b")
	assert.Equal(t, 5, buf.CursorUTF16())
	buf.ApplyOutputKey(ui.KeyLeft, out, us)
	assert.Equal(t, 4, buf.CursorUTF16())
	buf.ApplyOutputKey(ui.KeyLeft, out, us)
	assert.Equal(t, 2, buf.CursorUTF16())

	// ApplyUpdate replays events starting from nil or existing prevOutput.
	var replayBuf ui.TextBuffer
	replayBuf.ApplyUpdate(nil, []simulator.LogEvent{
		{Source: simulator.SourceSynthetic, Kind: "press", Key: "a"},
		{Source: simulator.SourceSynthetic, Kind: "release", Key: "a"},
	}, us)
	assert.Equal(t, "a", replayBuf.Text())

	replayBuf.ApplyUpdate(map[string]bool{ui.KeyShift: true}, []simulator.LogEvent{
		{Source: simulator.SourceSynthetic, Kind: "press", Key: "b"},
	}, us)
	assert.Equal(t, "aB", replayBuf.Text())
}

func TestFilterAndAppendLogEvents(t *testing.T) {
	events := []simulator.LogEvent{
		{Seq: 1, Source: simulator.SourceInput, Key: "a", Kind: "press"},
		{Seq: 2, Source: simulator.SourceSynthetic, Key: "b", Kind: "press"},
		{Seq: 3, Source: simulator.SourceControl, Kind: "exit"},
	}
	assert.Len(t, ui.FilterLogEvents(events, false), 3)
	filtered := ui.FilterLogEvents(events, true)
	require.Len(t, filtered, 2)
	assert.Equal(t, simulator.SourceSynthetic, filtered[0].Source)

	assert.Nil(t, ui.AppendLogEvents(nil, nil))
	log := ui.AppendLogEvents(nil, events)
	assert.Len(t, log, 3)

	bulk := make([]simulator.LogEvent, ui.MaxLogEntries+5)
	for i := range bulk {
		bulk[i] = simulator.LogEvent{Seq: uint64(i + 1)}
	}
	trimmed := ui.AppendLogEvents(nil, bulk)
	require.Len(t, trimmed, ui.MaxLogEntries)
	assert.Equal(t, uint64(6), trimmed[0].Seq)
}

func TestConfigPicker(t *testing.T) {
	root := t.TempDir()
	emptyDir := filepath.Join(root, "01-empty")
	subDir := filepath.Join(root, "02-sub")
	require.NoError(t, os.MkdirAll(emptyDir, 0o700))
	require.NoError(t, os.MkdirAll(subDir, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(root, ".hidden.toml"), nil, 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(root, "03-notes.txt"), nil, 0o600))
	cfgPath := filepath.Join(root, "04-cfg.toml")
	require.NoError(t, os.WriteFile(cfgPath, []byte("[global.remaps]\na='b'\n"), 0o600))
	linkDir := filepath.Join(root, "05-link")
	if err := os.Symlink(subDir, linkDir); err != nil {
		t.Logf("skip symlink check: %v", err)
	}

	p, err := ui.NewConfigPicker(filepath.Join(root, "missing.toml"))
	require.NoError(t, err)
	p.SetHeight(2)
	assert.Equal(t, root, p.Dir())
	assert.Equal(t, 2, p.Height())
	assert.Equal(t, 0, p.Selected())
	assert.Equal(t, 0, p.Offset())
	assert.Equal(t, 0, p.CursorRow())
	for _, entry := range p.Entries() {
		assert.False(t, strings.HasPrefix(entry.Name, "."))
	}

	p.MoveToBottom()
	assert.Equal(t, len(p.Entries())-1, p.Selected())
	assert.NotEmpty(t, p.HighlightedPath())
	p.MoveToTop()
	assert.Equal(t, 0, p.Selected())

	assert.False(t, p.HoverRow(-1))
	assert.True(t, p.HoverRow(1))
	assert.Equal(t, 1, p.Selected())
	assert.False(t, p.SelectIndex(-1))
	assert.True(t, p.SelectIndex(2)) // 03-notes.txt
	selected, err := p.OpenSelected(true)
	require.NoError(t, err)
	assert.Empty(t, selected)

	p.Move(1) // 04-cfg.toml
	selected, err = p.OpenSelected(false)
	require.NoError(t, err)
	assert.Empty(t, selected)
	selected, err = p.OpenSelected(true)
	require.NoError(t, err)
	assert.Equal(t, cfgPath, selected)

	// Open empty directory and navigate back.
	p.MoveToTop()
	_, err = p.OpenSelected(true)
	require.NoError(t, err)
	assert.Equal(t, emptyDir, p.Dir())
	assert.Empty(t, p.HighlightedPath())
	assert.Equal(t, -1, p.CursorRow())
	p.SetHeight(5)
	p.MoveToTop()
	assert.Equal(t, -1, p.CursorRow())
	assert.Zero(t, p.Offset())
	p.Move(1)
	selected, err = p.OpenSelected(true)
	require.NoError(t, err)
	assert.Empty(t, selected)
	require.NoError(t, p.GoBack())
	assert.Equal(t, root, p.Dir())

	// Going back without history finds child in parent.
	p2, err := ui.NewConfigPicker(filepath.Join(emptyDir, "x.toml"))
	require.NoError(t, err)
	require.NoError(t, p2.GoBack())
	assert.Equal(t, root, p2.Dir())

	for _, name := range []string{"a.toml", "a.dvk", "a.DVK", "a.dvorakz"} {
		assert.True(t, ui.IsConfigFileName(name), name)
	}
	for _, name := range []string{"a.txt", "a.yaml", "dvk"} {
		assert.False(t, ui.IsConfigFileName(name), name)
	}

	assert.Equal(t, "(none)", ui.DisplayConfigPath(""))
	assert.Equal(t, "local.toml", ui.DisplayConfigPath("local.toml"))
	sub := filepath.Join(root, "02-sub", "a.toml")
	t.Chdir(root)
	assert.Equal(t, filepath.Base(cfgPath), ui.DisplayConfigPath(cfgPath))
	assert.Equal(t, filepath.Join("02-sub", "a.toml"), ui.DisplayConfigPath(sub))
	t.Chdir(subDir)
	shortOutside := "/x.toml"
	if runtime.GOOS == "windows" {
		shortOutside = `C:\x.toml`
	}
	assert.Equal(t, shortOutside, ui.DisplayConfigPath(shortOutside))

	// Scroll down & up to exercise clampOffset.
	p.SetHeight(1)
	p.Move(1)
	p.Move(-1)
	p.MoveToBottom()
	assert.GreaterOrEqual(t, p.CursorRow(), 0)
	p.MoveToTop()
	assert.Equal(t, 0, p.CursorRow())
	p.SetHeight(2)
	p.MoveToBottom()
	p.SetHeight(10)
	assert.Equal(t, 0, p.Offset())
}

func TestConfigPickerErrors(t *testing.T) {
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("needs Unix permissions")
	}
	dir := t.TempDir()
	locked := filepath.Join(dir, "locked")
	require.NoError(t, os.MkdirAll(locked, 0o700))
	p, err := ui.NewConfigPicker(filepath.Join(dir, "x.toml"))
	require.NoError(t, err)
	require.NoError(t, os.Chmod(locked, 0o000))
	t.Cleanup(func() { _ = os.Chmod(locked, 0o700) })

	_, err = p.OpenSelected(true)
	require.Error(t, err)

	_, err = ui.NewConfigPicker(filepath.Join(locked, "x.toml"))
	require.Error(t, err)

	// Going back to an unreadable parent returns an error.
	parentLocked := t.TempDir()
	childDir := filepath.Join(parentLocked, "child")
	require.NoError(t, os.MkdirAll(childDir, 0o700))
	pChild, err := ui.NewConfigPicker(filepath.Join(childDir, "x.toml"))
	require.NoError(t, err)
	require.NoError(t, os.Chmod(parentLocked, 0o000))
	t.Cleanup(func() { _ = os.Chmod(parentLocked, 0o700) })
	require.Error(t, pChild.GoBack())

	// Opening a directory entry that was deleted fails.
	missingDir := filepath.Join(dir, "vanished")
	require.NoError(t, os.MkdirAll(missingDir, 0o700))
	p2, err := ui.NewConfigPicker(filepath.Join(dir, "x.toml"))
	require.NoError(t, err)
	for i, e := range p2.Entries() {
		if e.Name == "vanished" {
			p2.SelectIndex(i)
			break
		}
	}
	require.NoError(t, os.Remove(missingDir))
	_, err = p2.OpenSelected(true)
	require.Error(t, err)

	// Opening a removed config file fails stat.
	tempCfg := filepath.Join(dir, "temp.toml")
	require.NoError(t, os.WriteFile(tempCfg, []byte(""), 0o600))
	p3, err := ui.NewConfigPicker(filepath.Join(dir, "x.toml"))
	require.NoError(t, err)
	for i, e := range p3.Entries() {
		if e.Name == "temp.toml" {
			p3.SelectIndex(i)
			break
		}
	}
	require.NoError(t, os.Remove(tempCfg))
	_, err = p3.OpenSelected(true)
	require.Error(t, err)
}

func TestEditorHelpers(t *testing.T) {
	assert.Equal(t, []string{"code", "--wait", "-n"}, ui.SplitCommand(`code "--wait" '-n'`))
	assert.Empty(t, ui.SplitCommand("   "))

	name, args := ui.ResolveEditorCommand(func(k string) string {
		if k == "VISUAL" {
			return `code --wait`
		}
		return ""
	}, func(string) (string, error) { return "", os.ErrNotExist })
	assert.Equal(t, "code", name)
	assert.Equal(t, []string{"--wait"}, args)

	name, args = ui.ResolveEditorCommand(func(k string) string {
		if k == "EDITOR" {
			return `C:\My Tools\editor.exe`
		}
		return ""
	}, func(string) (string, error) { return "", nil })
	assert.Equal(t, `C:\My Tools\editor.exe`, name)
	assert.Nil(t, args)

	name, args = ui.ResolveEditorCommand(func(string) string { return "" }, func(c string) (string, error) {
		if c == "nano" {
			return "/usr/bin/nano", nil
		}
		return "", os.ErrNotExist
	})
	if runtime.GOOS == "windows" {
		assert.Equal(t, "notepad", name)
	} else {
		assert.Equal(t, "nano", name)
		assert.Nil(t, args)
	}

	name, _ = ui.ResolveEditorCommand(func(string) string { return "" }, func(string) (string, error) {
		return "", os.ErrNotExist
	})
	if runtime.GOOS != "windows" {
		assert.Equal(t, "vi", name)
	}

	t.Setenv("VISUAL", "")
	t.Setenv("EDITOR", "vi")
	cmd := ui.DefaultEditorCmd("/tmp/cfg.toml")
	assert.Equal(t, []string{"vi", "/tmp/cfg.toml"}, cmd.Args)

	name, args = ui.ResolveEditorCommand(func(k string) string {
		if k == "VISUAL" {
			return `""`
		}
		return ""
	}, func(string) (string, error) { return "", os.ErrNotExist })
	if runtime.GOOS != "windows" {
		assert.Equal(t, "vi", name)
		assert.Nil(t, args)
	}

	assert.True(t, ui.IsGUIEditor(&exec.Cmd{Path: "notepad++.exe"}))
	assert.False(t, ui.IsGUIEditor(&exec.Cmd{Path: "/usr/bin/vim"}))

	assert.Equal(t, "TOML", ui.FormatLabel(formats.TOML))
	assert.Equal(t, formats.DVK, ui.ToggleFormat(formats.TOML))
	assert.Equal(t, formats.TOML, ui.ToggleFormat(formats.DVK))
	assert.Equal(t, formats.TOML, ui.ToggleFormat(formats.DvorakZ))
	assert.Equal(t, formats.TOML, ui.ToggleFormat(formats.Auto))

	home := t.TempDir()
	homeEnv := "HOME"
	if runtime.GOOS == "windows" {
		homeEnv = "USERPROFILE"
	}
	t.Setenv(homeEnv, home)
	expanded, err := ui.ExpandHome("~/a.toml")
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(home, "a.toml"), expanded)
	plain, err := ui.ExpandHome("~other/a.toml")
	require.NoError(t, err)
	assert.Equal(t, "~other/a.toml", plain)
	t.Setenv(homeEnv, "")
	_, err = ui.ExpandHome("~/a.toml")
	require.Error(t, err)
}

func TestWriteConfigFileAndSameFile(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target.toml")
	require.NoError(t, ui.WriteConfigFile(target, "old"))
	require.NoError(t, ui.WriteConfigFile(target, "new"))
	data, err := os.ReadFile(target)
	require.NoError(t, err)
	assert.Equal(t, "new", string(data))
	assert.True(t, ui.SameFile(target, target))
	assert.False(t, ui.SameFile(target, filepath.Join(dir, "missing.toml")))

	require.Error(t, ui.WriteConfigFile(filepath.Join(target, "child.toml"), "x"))
	require.ErrorContains(t, ui.WriteConfigFile(dir, "a = 'b'\n"), "non-regular file")

	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		return
	}
	require.NoError(t, os.Chmod(target, 0o400))
	require.Error(t, ui.WriteConfigFile(target, "read-only file"))
	require.NoError(t, os.Chmod(target, 0o600))
	require.NoError(t, os.Chmod(dir, 0o500))       //nolint:gosec // directories need execute bit
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) }) //nolint:gosec // directories need execute bit
	require.Error(t, ui.WriteConfigFile(target, "read-only dir"))
}
