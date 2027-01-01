package gui

import (
	"image"
	"image/color"
	"math"

	"gioui.org/font"
	"gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/zakuro9715/DvorakZ/internal/simulator/ui"
)

type keyPalette struct {
	bg     color.NRGBA
	border color.NRGBA
	fg     color.NRGBA
	bw     unit.Dp
}

func (s *guiState) keyCapColors(keyName, bindingKind string) keyPalette {
	isPhysical := s.physicalPressed[keyName] || !s.flashPhysical[keyName].IsZero()
	isOutput := s.outputPressed[keyName] || !s.flashOutput[keyName].IsZero()
	isLatched := s.latchedKeys[keyName]

	switch {
	case isLatched && isOutput:
		return keyPalette{bg: colOutBg, border: colWarn, fg: colOutFg, bw: 2}
	case isLatched:
		return keyPalette{bg: colSurfaceAlt, border: colWarn, fg: colWarn, bw: 2}
	case isPhysical && isOutput:
		return keyPalette{bg: colOutBg, border: colOutBorder, fg: colOutFg, bw: 2}
	case isOutput:
		return keyPalette{bg: colOutBg, border: colOutBorder, fg: colOutFg, bw: 1.5}
	case isPhysical:
		return keyPalette{bg: colPhysBg, border: colAccent, fg: colFg, bw: 2}
	}

	switch bindingKind {
	case "remap":
		return keyPalette{bg: colSurface, border: colAccent, fg: colRemapFg, bw: 1}
	case "layer-toggle", "layer-switch":
		return keyPalette{bg: colSurface, border: colLayerBorder, fg: colLayerFg, bw: 1}
	case "action", "control", "noop":
		return keyPalette{bg: colSurface, border: colActionBorder, fg: colActionFg, bw: 1}
	default:
		return keyPalette{bg: colSurface, border: colBorder, fg: colFg, bw: 1}
	}
}

func (s *guiState) layoutKeyboardPanel(gtx layout.Context) layout.Dimensions {
	return panelCard(gtx, colBorder, func(gtx layout.Context) layout.Dimensions {
		mainRows := ui.MainKeyboardRows()
		navRows := ui.NavKeyboardRows()
		mainUnits := rowUnits(mainRows[0])
		navUnits := rowUnits(navRows[0])
		gapPx := gtx.Dp(12)

		showNav := gtx.Constraints.Max.X >= gtx.Dp(620)
		totalUnits := mainUnits
		avail := gtx.Constraints.Max.X
		if showNav {
			totalUnits += navUnits
			avail -= gapPx
		}
		unitPx := max(float64(avail)/totalUnits, 24)
		keyH := clampInt(int(math.Round(unitPx*0.9)), gtx.Dp(34), gtx.Dp(48))

		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				children := []layout.FlexChild{
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return s.layoutCluster(gtx, mainRows, unitPx, keyH)
					}),
				}
				if showNav {
					children = append(children,
						layout.Rigid(layout.Spacer{Width: unit.Dp(12)}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return s.layoutCluster(gtx, navRows, unitPx, keyH)
						}),
					)
				}
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Start}.Layout(gtx, children...)
			}),
			layout.Rigid(layout.Spacer{Height: unit.Dp(6)}.Layout),
			layout.Rigid(s.layoutKeyboardLegend),
		)
	})
}

func rowUnits(row []ui.KeySpec) float64 {
	var total float64
	for _, spec := range row {
		total += spec.Width
	}
	return total
}

func (s *guiState) layoutCluster(gtx layout.Context, rows [][]ui.KeySpec, unitPx float64, keyH int) layout.Dimensions {
	const keyGap = 2
	children := make([]layout.FlexChild, 0, len(rows))
	for _, row := range rows {
		r := row
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return s.layoutKeyboardRow(gtx, r, unitPx, keyH, keyGap)
		}))
	}
	return layout.Flex{Axis: layout.Vertical, Gap: gtx.Dp(keyGap)}.Layout(gtx, children...)
}

func (s *guiState) layoutKeyboardRow(gtx layout.Context, row []ui.KeySpec, unitPx float64, keyH, keyGap int) layout.Dimensions {
	var rowUnitsAcc float64
	prevX := 0
	rowChildren := make([]layout.FlexChild, 0, len(row))
	for _, spec := range row {
		sp := spec
		rowUnitsAcc += sp.Width
		nextX := int(math.Round(rowUnitsAcc * unitPx))
		w := max(nextX-prevX-keyGap, 16)
		prevX = nextX
		rowChildren = append(rowChildren, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Right: unit.Dp(keyGap)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				size := image.Pt(w, keyH)
				if sp.Spacer {
					return layout.Dimensions{Size: size}
				}
				return s.layoutKeyCap(gtx, sp, size)
			})
		}))
	}
	return layout.Flex{Axis: layout.Horizontal}.Layout(gtx, rowChildren...)
}

func (s *guiState) layoutKeyCap(gtx layout.Context, spec ui.KeySpec, size image.Point) layout.Dimensions {
	tag := s.keyTags[spec.KeyName]
	s.pollKeyPointer(gtx, spec.KeyName, tag)

	binding := s.bindings[spec.KeyName]
	pal := s.keyCapColors(spec.KeyName, binding.Kind)
	rect := image.Rectangle{Max: size}
	rr := gtx.Dp(4)

	stack := clip.UniformRRect(rect, rr).Push(gtx.Ops)
	paint.Fill(gtx.Ops, pal.bg)
	event.Op(gtx.Ops, tag)
	stack.Pop()

	return widget.Border{
		Color:        pal.border,
		CornerRadius: unit.Dp(4),
		Width:        pal.bw,
	}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints = layout.Exact(size)
		return layout.UniformInset(unit.Dp(3)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			bindText := ""
			if binding.Kind != "" && binding.Kind != "passthrough" {
				bindText = binding.Label
			}
			physLbl := material.Body2(s.theme, spec.Label)
			physLbl.Color = pal.fg
			physLbl.TextSize = unit.Sp(11)
			physLbl.Font = font.Font{Weight: font.Bold}
			physLbl.MaxLines = 1

			if bindText == "" {
				return physLbl.Layout(gtx)
			}
			bindLbl := material.Body2(s.theme, bindText)
			bindLbl.Color = pal.fg
			bindLbl.TextSize = unit.Sp(10)
			bindLbl.MaxLines = 1
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(physLbl.Layout),
				layout.Rigid(bindLbl.Layout),
			)
		})
	})
}

func (s *guiState) pollKeyPointer(gtx layout.Context, keyName string, tag event.Tag) {
	for {
		ev, ok := gtx.Event(pointer.Filter{
			Target: tag,
			Kinds:  pointer.Press | pointer.Release | pointer.Cancel,
		})
		if !ok {
			break
		}
		pe, ok := ev.(pointer.Event)
		if !ok {
			continue
		}
		switch pe.Kind {
		case pointer.Press:
			if pe.Buttons.Contain(pointer.ButtonSecondary) {
				delete(s.mouseHeld, keyName)
				s.toggleLatch(keyName, gtx.Now)
			} else if pe.Buttons.Contain(pointer.ButtonPrimary) {
				s.pressVirtualKey(keyName, gtx.Now)
			}
		case pointer.Release, pointer.Cancel:
			s.releaseMouseKey(keyName, gtx.Now)
		case pointer.Move, pointer.Drag, pointer.Enter, pointer.Leave, pointer.Scroll:
		}
	}
}

func (s *guiState) layoutKeyboardLegend(gtx layout.Context) layout.Dimensions {
	hint := material.Caption(s.theme, "Click: press/release  Right-click: latch/unlatch")
	hint.Color = colMuted

	swatches := []struct {
		label string
		fg    color.NRGBA
	}{
		{"[Phys]", colAccent},
		{"[Out]", colOutFg},
		{"[Latch]", colWarn},
		{"[Remap]", colRemapFg},
		{"[Layer]", colLayerFg},
		{"[Action]", colActionFg},
	}

	items := make([]layout.FlexChild, 0, len(swatches)+1)
	items = append(items, layout.Rigid(hint.Layout))
	for _, sw := range swatches {
		lbl := material.Caption(s.theme, sw.label)
		lbl.Color = sw.fg
		lbl.Font = font.Font{Weight: font.SemiBold}
		items = append(items, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(8)}.Layout(gtx, lbl.Layout)
		}))
	}
	return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx, items...)
}

func clampInt(v, low, high int) int {
	return min(max(v, low), high)
}
