package tui

import (
	"math"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/zakuro9715/DvorakZ/internal/simulator"
	"github.com/zakuro9715/DvorakZ/internal/simulator/ui"
)

type keyHitbox struct {
	x1, y1, x2, y2 int
	keyName        string
}

type keyboardRender struct {
	content  string
	hitboxes []keyHitbox
}

const (
	// minKeyboardCols is the width of the smallest keyboard.
	minKeyboardCols = 48
	// panelFrameCols is the terminal width a panel does not leave to its content.
	panelFrameCols = 6
)

type keyboardRenderParams struct {
	bindings        map[string]simulator.BindingInfo
	physicalPressed map[string]bool
	outputPressed   map[string]bool
	latchedKeys     map[string]bool
	styles          uiStyles
	availWidth      int
	keyHeight       int
}

func renderVirtualKeyboard(params keyboardRenderParams) keyboardRender {
	unitCols := 5.0
	showNav := true
	if params.availWidth > 0 && params.availWidth < 96 {
		unitCols = 4.0
		if params.availWidth < 80 {
			showNav = false
		}
	}
	if params.availWidth > 0 && params.availWidth < 62 {
		unitCols = 3.0
	}

	mainCluster, mainHits, mainWidth := renderCluster(ui.MainKeyboardRows(), unitCols, params.keyHeight, 0, params)
	content := mainCluster
	hitboxes := mainHits

	if showNav {
		const clusterGap = 2
		navCluster, navHits, _ := renderCluster(ui.NavKeyboardRows(), unitCols, params.keyHeight, mainWidth+clusterGap, params)
		gap := strings.Repeat(" ", clusterGap)
		content = lipgloss.JoinHorizontal(lipgloss.Top, mainCluster, gap, navCluster)
		hitboxes = append(hitboxes, navHits...)
	}

	if params.keyHeight > 1 {
		content += "\n" + renderKeyboardLegend(params.styles)
	}
	return keyboardRender{
		content:  content,
		hitboxes: hitboxes,
	}
}

func renderCluster(
	rows [][]ui.KeySpec,
	unitCols float64,
	keyHeight int,
	originX int,
	params keyboardRenderParams,
) (string, []keyHitbox, int) {
	renderedRows := make([]string, 0, len(rows))
	var hitboxes []keyHitbox
	maxWidth := 0

	for rowIdx, row := range rows {
		var rowUnits float64
		prevCol := 0
		cells := make([]string, 0, len(row))
		rowY := rowIdx * keyHeight

		for _, spec := range row {
			rowUnits += spec.Width
			nextCol := int(math.Round(rowUnits * unitCols))
			cellWidth := max(nextCol-prevCol, 3)
			if spec.Spacer {
				cells = append(cells, renderSpacerCell(cellWidth, keyHeight))
			} else {
				cells = append(cells, renderKeyCap(spec, cellWidth, keyHeight, params))
				hitboxes = append(hitboxes, keyHitbox{
					x1:      originX + prevCol,
					y1:      rowY,
					x2:      originX + prevCol + cellWidth,
					y2:      rowY + keyHeight,
					keyName: spec.KeyName,
				})
			}
			prevCol += cellWidth
		}
		if prevCol > maxWidth {
			maxWidth = prevCol
		}
		renderedRows = append(renderedRows, lipgloss.JoinHorizontal(lipgloss.Top, cells...))
	}

	return lipgloss.JoinVertical(lipgloss.Left, renderedRows...), hitboxes, maxWidth
}

func renderSpacerCell(width, height int) string {
	blank := strings.Repeat(" ", width)
	lines := make([]string, height)
	for i := range lines {
		lines[i] = blank
	}
	return strings.Join(lines, "\n")
}

func renderKeyCap(spec ui.KeySpec, outerWidth, outerHeight int, params keyboardRenderParams) string {
	innerWidth := max(outerWidth-2, 1)
	innerHeight := max(outerHeight-2, 1)

	physLabel := truncateCell(spec.Label, innerWidth)
	binding := params.bindings[spec.KeyName]

	body := physLabel
	if innerHeight >= 2 {
		bindLabel := ""
		if binding.Kind != "" && binding.Kind != "passthrough" {
			bindLabel = truncateCell(binding.Label, innerWidth)
		}
		body = physLabel + "\n" + bindLabel
	} else if binding.Kind != "" && binding.Kind != "passthrough" && binding.Label != "" {
		body = truncateCell(binding.Label, innerWidth)
	}

	style := keyCapStyle(spec.KeyName, binding.Kind, params)
	if outerHeight == 1 {
		style = style.BorderTop(false).BorderBottom(false).BorderLeft(true).BorderRight(true)
	}
	return style.Width(outerWidth).Height(outerHeight).Render(body)
}

func keyCapStyle(keyName, bindingKind string, params keyboardRenderParams) lipgloss.Style {
	isPhysical := params.physicalPressed[keyName]
	isOutput := params.outputPressed[keyName]
	isLatched := params.latchedKeys[keyName]

	// A latched key is also pressed, so check it first.
	switch {
	case isLatched && isOutput:
		return params.styles.keyLatchedOutput
	case isLatched:
		return params.styles.keyLatched
	case isPhysical && isOutput:
		return params.styles.keyBoth
	case isOutput:
		return params.styles.keyOutput
	case isPhysical:
		return params.styles.keyPhysical
	}

	switch bindingKind {
	case "remap":
		return params.styles.keyRemap
	case "layer-toggle", "layer-switch":
		return params.styles.keyLayer
	case "action", "control", "noop":
		return params.styles.keyAction
	default:
		return params.styles.keyDefault
	}
}

func renderKeyboardLegend(styles uiStyles) string {
	parts := []string{
		styles.hint.Render("Click: press/release  Right-click: latch/unlatch"),
		styles.keyPhysical.UnsetBorderStyle().Render("[Phys]"),
		styles.keyOutput.UnsetBorderStyle().Render("[Out]"),
		styles.keyLatched.UnsetBorderStyle().Render("[Latch]"),
		styles.keyRemap.UnsetBorderStyle().Render("[Remap]"),
		styles.keyLayer.UnsetBorderStyle().Render("[Layer]"),
		styles.keyAction.UnsetBorderStyle().Render("[Action]"),
	}
	return strings.Join(parts, " ")
}

func truncateCell(s string, maxCols int) string {
	if maxCols <= 1 {
		return ansi.Truncate(s, maxCols, "")
	}
	return ansi.Truncate(s, maxCols, "…")
}
