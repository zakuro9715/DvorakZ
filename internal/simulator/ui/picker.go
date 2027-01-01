package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// PickerEntry represents a directory or file entry shown in ConfigPicker.
type PickerEntry struct {
	Name  string
	IsDir bool
}

// ConfigPicker navigates directories and selects configuration files.
type ConfigPicker struct {
	dir      string
	entries  []PickerEntry
	selected int
	offset   int
	height   int
	history  []int
}

func newConfigPicker(configPath string) (ConfigPicker, error) {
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
	return ConfigPicker{
		dir:     dir,
		entries: entries,
		height:  1,
	}, err
}

func readPickerEntries(dir string) ([]PickerEntry, error) {
	dirEntries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	entries := make([]PickerEntry, 0, len(dirEntries))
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
		entries = append(entries, PickerEntry{Name: name, IsDir: isDir})
	}
	return entries, nil
}

// Dir returns the current directory path.
func (p ConfigPicker) Dir() string { return p.dir }

// Entries returns the visible directory entries.
func (p ConfigPicker) Entries() []PickerEntry { return p.entries }

// Selected returns the selected entry index.
func (p ConfigPicker) Selected() int { return p.selected }

// Offset returns the first visible row index.
func (p ConfigPicker) Offset() int { return p.offset }

// Height returns the viewport row count.
func (p ConfigPicker) Height() int { return p.height }

// HighlightedPath returns the full path of the currently selected entry, or empty if none.
func (p ConfigPicker) HighlightedPath() string {
	if len(p.entries) == 0 {
		return ""
	}
	return filepath.Join(p.dir, p.entries[p.selected].Name)
}

// CursorRow returns the visible row index of the selected entry, or -1 if off-screen or empty.
func (p ConfigPicker) CursorRow() int {
	if len(p.entries) == 0 {
		return -1
	}
	row := p.selected - p.offset
	if row < 0 || row >= p.height {
		return -1
	}
	return row
}

// SetHeight sets the visible row count and clamps the scroll offset.
func (p *ConfigPicker) SetHeight(h int) {
	p.height = max(h, 1)
	p.clampOffset()
}

func (p *ConfigPicker) clampOffset() {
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

// Move adjusts the selection by delta rows.
func (p *ConfigPicker) Move(delta int) {
	if len(p.entries) == 0 {
		return
	}
	p.selected = min(max(p.selected+delta, 0), len(p.entries)-1)
	p.clampOffset()
}

// MoveToTop selects the first entry.
func (p *ConfigPicker) MoveToTop() {
	p.selected = 0
	p.clampOffset()
}

// MoveToBottom selects the last entry.
func (p *ConfigPicker) MoveToBottom() {
	p.selected = max(len(p.entries)-1, 0)
	p.clampOffset()
}

// HoverRow moves selection to the visible row relY when valid.
func (p *ConfigPicker) HoverRow(relY int) bool {
	idx := p.offset + relY
	if relY < 0 || relY >= p.height || idx < 0 || idx >= len(p.entries) {
		return false
	}
	p.selected = idx
	return true
}

// SelectIndex sets the selected entry index directly when in bounds.
func (p *ConfigPicker) SelectIndex(idx int) bool {
	if idx < 0 || idx >= len(p.entries) {
		return false
	}
	p.selected = idx
	p.clampOffset()
	return true
}

// GoBack navigates to the parent directory.
func (p *ConfigPicker) GoBack() error {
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
			if e.Name == childName {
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

// OpenSelected enters a selected directory or returns the selected config file path.
func (p *ConfigPicker) OpenSelected(allowFile bool) (string, error) {
	if len(p.entries) == 0 {
		return "", nil
	}
	e := p.entries[p.selected]
	fullPath := filepath.Join(p.dir, e.Name)
	if e.IsDir {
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
	if !allowFile || !isConfigFileName(e.Name) {
		return "", nil
	}
	info, err := os.Stat(fullPath)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("%s is not a regular file", e.Name)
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
