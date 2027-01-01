package tui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/zakuro9715/DvorakZ/internal/simulator/ui"
)

func renderPickerView(p ui.ConfigPicker, width int, styles uiStyles) string {
	h := max(p.Height(), 1)
	entries := p.Entries()
	if len(entries) == 0 {
		lines := make([]string, h)
		lines[0] = ansi.Truncate(styles.hint.Render("No files found."), width, "…")
		return strings.Join(lines, "\n")
	}
	lines := make([]string, h)
	offset := p.Offset()
	selected := p.Selected()
	for row := range h {
		idx := offset + row
		if idx >= len(entries) {
			continue
		}
		e := entries[idx]
		label := e.Name
		if e.IsDir {
			label += "/"
		}
		selectable := e.IsDir || ui.IsConfigFileName(e.Name)
		var rendered string
		switch {
		case idx == selected && selectable:
			rendered = styles.logIn.Render("> ") + styles.panelTitle.Render(label)
		case idx == selected:
			rendered = styles.hint.Render("> " + label)
		case e.IsDir:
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
