package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

type pickerEntry struct {
	name  string
	isDir bool
}

type configPicker struct {
	dir      string
	entries  []pickerEntry
	selected int
	offset   int
	height   int
	history  []int
}

func newConfigPicker(configPath string) (configPicker, error) {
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
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	entries, err := readPickerEntries(dir)
	return configPicker{
		dir:     dir,
		entries: entries,
		height:  minDialogRows,
	}, err
}

func readPickerEntries(dir string) ([]pickerEntry, error) {
	dirEntries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	entries := make([]pickerEntry, 0, len(dirEntries))
	for _, de := range dirEntries {
		name := de.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		isDir := de.IsDir()
		if !isDir && de.Type()&os.ModeSymlink != 0 {
			if info, statErr := os.Stat(filepath.Join(dir, name)); statErr == nil {
				isDir = info.IsDir()
			}
		}
		entries = append(entries, pickerEntry{name: name, isDir: isDir})
	}
	return entries, nil
}

func (p configPicker) highlightedPath() string {
	if len(p.entries) == 0 {
		return ""
	}
	return filepath.Join(p.dir, p.entries[p.selected].name)
}

func (p configPicker) cursorRow() int {
	if len(p.entries) == 0 {
		return -1
	}
	row := p.selected - p.offset
	if row < 0 || row >= p.height {
		return -1
	}
	return row
}

func (p *configPicker) setHeight(h int) {
	p.height = max(h, 1)
	p.clampOffset()
}

func (p *configPicker) clampOffset() {
	if len(p.entries) == 0 {
		p.selected = 0
		p.offset = 0
		return
	}
	p.selected = min(max(p.selected, 0), len(p.entries)-1)
	h := max(p.height, 1)
	if p.selected < p.offset {
		p.offset = p.selected
	} else if p.selected >= p.offset+h {
		p.offset = p.selected - h + 1
	}
	p.offset = min(max(p.offset, 0), max(len(p.entries)-h, 0))
}

func (p *configPicker) move(delta int) {
	if len(p.entries) == 0 {
		return
	}
	p.selected = min(max(p.selected+delta, 0), len(p.entries)-1)
	p.clampOffset()
}

func (p *configPicker) moveToTop() {
	p.selected = 0
	p.clampOffset()
}

func (p *configPicker) moveToBottom() {
	p.selected = max(len(p.entries)-1, 0)
	p.clampOffset()
}

func (p *configPicker) hoverRow(relY int) bool {
	idx := p.offset + relY
	if relY < 0 || relY >= p.height || idx < 0 || idx >= len(p.entries) {
		return false
	}
	p.selected = idx
	return true
}

func (p *configPicker) goBack() error {
	parent := filepath.Dir(p.dir)
	entries, err := readPickerEntries(parent)
	if err != nil {
		return err
	}
	sel := 0
	if n := len(p.history); n > 0 {
		sel = p.history[n-1]
		p.history = p.history[:n-1]
	} else if parent != p.dir {
		childName := filepath.Base(p.dir)
		for i, e := range entries {
			if e.name == childName {
				sel = i
				break
			}
		}
	}
	p.dir = parent
	p.entries = entries
	p.selected = sel
	p.offset = 0
	p.clampOffset()
	return nil
}

func (p *configPicker) openSelected(allowFile bool) (string, error) {
	if len(p.entries) == 0 {
		return "", nil
	}
	e := p.entries[p.selected]
	fullPath := filepath.Join(p.dir, e.name)
	if e.isDir {
		entries, err := readPickerEntries(fullPath)
		if err != nil {
			return "", err
		}
		p.history = append(p.history, p.selected)
		p.dir = fullPath
		p.entries = entries
		p.selected = 0
		p.offset = 0
		return "", nil
	}
	if !allowFile || !isConfigFileName(e.name) {
		return "", nil
	}
	info, err := os.Stat(fullPath)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("%s is not a regular file", e.name)
	}
	return fullPath, nil
}

func isConfigFileName(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".toml", ".dvk", ".dvorakz":
		return true
	default:
		return false
	}
}

func (p configPicker) view(width int, styles uiStyles) string {
	h := max(p.height, 1)
	if len(p.entries) == 0 {
		lines := make([]string, h)
		lines[0] = ansi.Truncate(styles.hint.Render("No files found."), width, "…")
		return strings.Join(lines, "\n")
	}
	lines := make([]string, h)
	for row := range h {
		idx := p.offset + row
		if idx >= len(p.entries) {
			continue
		}
		e := p.entries[idx]
		label := e.name
		if e.isDir {
			label += "/"
		}
		selectable := e.isDir || isConfigFileName(e.name)
		var rendered string
		switch {
		case idx == p.selected && selectable:
			rendered = styles.logIn.Render("> ") + styles.panelTitle.Render(label)
		case idx == p.selected:
			rendered = styles.hint.Render("> " + label)
		case e.isDir:
			rendered = "  " + styles.logIn.Render(label)
		case selectable:
			rendered = "  " + label
		default:
			rendered = "  " + styles.hint.Render(label)
		}
		lines[row] = ansi.Truncate(rendered, width, "…")
	}
	return strings.Join(lines, "\n")
}
