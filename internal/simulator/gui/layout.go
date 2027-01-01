package gui

import (
	"image"
	"image/color"
	"strconv"
	"strings"

	"gioui.org/font"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/zakuro9715/DvorakZ/internal/simulator"
	"github.com/zakuro9715/DvorakZ/internal/simulator/ui"
)

const (
	monoTypeface     = "Go Mono"
	previewRows      = 4
	maxPreviewHeight = 1 << 20
)

var (
	colBg           = color.NRGBA{R: 0x16, G: 0x19, B: 0x20, A: 0xff}
	colSurface      = color.NRGBA{R: 0x20, G: 0x25, B: 0x30, A: 0xff}
	colSurfaceAlt   = color.NRGBA{R: 0x2a, G: 0x30, B: 0x3e, A: 0xff}
	colBorder       = color.NRGBA{R: 0x3a, G: 0x42, B: 0x54, A: 0xff}
	colFg           = color.NRGBA{R: 0xe6, G: 0xed, B: 0xf7, A: 0xff}
	colMuted        = color.NRGBA{R: 0x94, G: 0xa0, B: 0xb8, A: 0xff}
	colBlack        = color.NRGBA{R: 0x10, G: 0x13, B: 0x18, A: 0xff}
	colAccent       = color.NRGBA{R: 0x4f, G: 0xa3, B: 0xff, A: 0xff}
	colPhysBg       = color.NRGBA{R: 0x1e, G: 0x3a, B: 0x5f, A: 0xff}
	colOutBg        = color.NRGBA{R: 0x16, G: 0x3d, B: 0x29, A: 0xff}
	colOutBorder    = color.NRGBA{R: 0x34, G: 0xc7, B: 0x7b, A: 0xff}
	colOutFg        = color.NRGBA{R: 0x9e, G: 0xf0, B: 0xbe, A: 0xff}
	colRemapFg      = color.NRGBA{R: 0x87, G: 0xce, B: 0xff, A: 0xff}
	colLayerBorder  = color.NRGBA{R: 0x34, G: 0xb3, B: 0x7e, A: 0xff}
	colLayerFg      = color.NRGBA{R: 0x74, G: 0xe3, B: 0xaa, A: 0xff}
	colActionBorder = color.NRGBA{R: 0xd9, G: 0x9b, B: 0x26, A: 0xff}
	colActionFg     = color.NRGBA{R: 0xf7, G: 0xca, B: 0x69, A: 0xff}
	colWarnBg       = color.NRGBA{R: 0x46, G: 0x31, B: 0x14, A: 0xff}
	colWarn         = color.NRGBA{R: 0xf6, G: 0xb9, B: 0x3b, A: 0xff}
	colErrBg        = color.NRGBA{R: 0x50, G: 0x1b, B: 0x22, A: 0xff}
	colErr          = color.NRGBA{R: 0xff, G: 0x6b, B: 0x7a, A: 0xff}
	colGreenBg      = color.NRGBA{R: 0x19, G: 0x3c, B: 0x28, A: 0xff}
	colBlueBg       = color.NRGBA{R: 0x1b, G: 0x32, B: 0x4e, A: 0xff}
)

func (s *guiState) layout(gtx layout.Context) {
	if s.asyncPending.Swap(false) {
		s.applyUpdate(s.session.Drain(), gtx.Now)
	}
	s.drainExternalEditor(gtx.Now)
	s.expireTimers(gtx.Now)

	if s.dialog == dialogEditor {
		for {
			if _, ok := s.editorWidget.Update(gtx); !ok {
				break
			}
		}
	}

	s.handleToolbarButtons(gtx)
	if !s.dialogOpen() {
		s.pollCaptureKeys(gtx)
	}

	paint.FillShape(gtx.Ops, colBg, clip.Rect{Max: gtx.Constraints.Max}.Op())

	layout.UniformInset(unit.Dp(12)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		children := []layout.FlexChild{
			layout.Rigid(s.layoutHeader),
			layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
			layout.Rigid(s.layoutStatusBar),
			layout.Rigid(layout.Spacer{Height: unit.Dp(10)}.Layout),
		}
		if s.dialogOpen() {
			children = append(children, layout.Flexed(1, s.layoutModal))
		} else {
			children = append(children,
				layout.Rigid(s.layoutKeyboardPanel),
				layout.Rigid(layout.Spacer{Height: unit.Dp(10)}.Layout),
				layout.Flexed(1, s.layoutLogPanel),
				layout.Rigid(layout.Spacer{Height: unit.Dp(10)}.Layout),
				layout.Rigid(s.layoutCapturePanel),
			)
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
	})

	if nextExpiry, ok := s.expireTimers(gtx.Now); ok {
		gtx.Execute(op.InvalidateCmd{At: nextExpiry})
	}
}

func (s *guiState) handleToolbarButtons(gtx layout.Context) {
	if s.btnReleaseAll.Clicked(gtx) {
		s.releaseAllKeys(gtx.Now)
	}
	if s.btnReset.Clicked(gtx) {
		s.resetEngine(gtx.Now)
	}
	if s.btnQuit.Clicked(gtx) {
		s.requestQuit(gtx.Now)
	}
	if s.btnConfig.Clicked(gtx) {
		s.quitConfirmOpen = false
		s.closeSaveAs()
		if s.dialog == dialogPicker {
			s.closePicker()
		} else {
			s.requestConfigPicker(gtx.Now)
		}
	}
	if s.btnFormat.Clicked(gtx) {
		s.toggleFormat(gtx.Now)
	}
	if s.btnEdit.Clicked(gtx) {
		s.quitConfirmOpen = false
		s.closeSaveAs()
		if s.dialog != dialogEditor {
			s.openInlineEditor(gtx.Now)
		}
	}
	if s.btnOpenEditor.Clicked(gtx) {
		s.quitConfirmOpen = false
		s.closeSaveAs()
		s.closePicker()
		s.openExternalEditor(gtx.Now)
	}
	if s.btnSaveAs.Clicked(gtx) {
		s.quitConfirmOpen = false
		if s.dialog == dialogSaveAs {
			s.closeSaveAs()
		} else {
			s.openSaveAs(gtx.Now)
		}
	}
	if s.btnSave.Clicked(gtx) {
		s.quitConfirmOpen = false
		s.closeSaveAs()
		s.saveDraft(gtx.Now)
	}
}

func (s *guiState) pollCaptureKeys(gtx layout.Context) {
	for !s.dialogOpen() {
		ev, ok := gtx.Event(
			key.Filter{Optional: allModifiers},
			key.Filter{Name: key.NameTab, Optional: allModifiers},
		)
		if !ok {
			break
		}
		if ke, ok := ev.(key.Event); ok {
			s.handleGioKeyEvent(ke, gtx.Now)
		}
	}
}

func (s *guiState) layoutHeader(gtx layout.Context) layout.Dimensions {
	title := material.H6(s.theme, "DvorakZ Simulator")
	title.Color = colAccent
	title.Font = font.Font{Weight: font.Bold}

	return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle, Gap: gtx.Dp(8)}.Layout(gtx,
		layout.Flexed(1, title.Layout),
		layout.Rigid(s.styledButton(&s.btnReleaseAll, "Release All", false)),
		layout.Rigid(s.styledButton(&s.btnReset, "Reset", true)),
		layout.Rigid(s.styledButton(&s.btnQuit, "Quit", false)),
	)
}

func (s *guiState) layoutStatusBar(gtx layout.Context) layout.Dimensions {
	configLabel := ui.DisplayConfigPath(s.configPath)
	if s.draftDirty {
		configLabel += " *"
	}

	btnRow := []layout.FlexChild{
		layout.Flexed(1, s.configButton("Config: "+configLabel)),
		layout.Rigid(s.styledButton(&s.btnFormat, "Format: "+ui.FormatLabel(s.currentFormat()), false)),
		layout.Rigid(s.styledButton(&s.btnEdit, "Edit", false)),
		layout.Rigid(s.styledButton(&s.btnOpenEditor, "Open Editor", false)),
		layout.Rigid(s.styledButton(&s.btnSaveAs, "Save As", false)),
	}
	if s.canSaveDraft() {
		btnRow = append(btnRow, layout.Rigid(s.styledButton(&s.btnSave, "Save", true)))
	}

	children := []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle, Gap: gtx.Dp(6)}.Layout(gtx, btnRow...)
		}),
		layout.Rigid(layout.Spacer{Height: unit.Dp(6)}.Layout),
		layout.Rigid(s.layoutBadges),
	}

	if s.configErr != "" {
		errLbl := material.Body2(s.theme, s.configErr)
		errLbl.Color = colErr
		children = append(children, layout.Rigid(layout.Spacer{Height: unit.Dp(4)}.Layout), layout.Rigid(errLbl.Layout))
	} else if s.statusNotice != "" {
		children = append(children, layout.Rigid(layout.Spacer{Height: unit.Dp(4)}.Layout), layout.Rigid(pillBadge(s.theme, s.statusNotice, colGreenBg, colOutFg)))
	}

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
}

func (s *guiState) layoutBadges(gtx layout.Context) layout.Dimensions {
	activeLayer := s.state.ActiveLayer
	if activeLayer == "" {
		activeLayer = "(default)"
	}
	baseLayer := s.state.BaseLayer
	if baseLayer == "" {
		baseLayer = "(default)"
	}

	badges := []layout.FlexChild{
		layout.Rigid(pillBadge(s.theme, "Active: "+activeLayer, colSurfaceAlt, colFg)),
		layout.Rigid(pillBadge(s.theme, "Base: "+baseLayer, colSurfaceAlt, colFg)),
	}
	if len(s.state.ToggledLayers) > 0 {
		badges = append(badges, layout.Rigid(pillBadge(s.theme, "Toggled: "+strings.Join(s.state.ToggledLayers, " -> "), colGreenBg, colOutFg)))
	}
	if len(s.state.ActiveModifiers) > 0 {
		badges = append(badges, layout.Rigid(pillBadge(s.theme, "Mods: "+strings.Join(s.state.ActiveModifiers, " + "), colBlueBg, colRemapFg)))
	}
	if s.state.Paused {
		badges = append(badges, layout.Rigid(pillBadge(s.theme, "PAUSED", colWarnBg, colWarn)))
	}
	if s.state.Exited {
		badges = append(badges, layout.Rigid(pillBadge(s.theme, "EXITED (click Reset)", colErrBg, colErr)))
	}
	return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle, Gap: gtx.Dp(6)}.Layout(gtx, badges...)
}

func (s *guiState) layoutLogPanel(gtx layout.Context) layout.Dimensions {
	if s.btnLogFilter.Clicked(gtx) {
		s.toggleLogFilter()
	}
	if s.btnClearLog.Clicked(gtx) {
		s.clearLog()
	}

	filterLabel := "Filter: All"
	if s.logOutputOnly {
		filterLabel = "Filter: Output & Control"
	}
	filtered := ui.FilterLogEvents(s.events, s.logOutputOnly)

	return panelCard(gtx, colBorder, func(gtx layout.Context) layout.Dimensions {
		title := material.Body1(s.theme, "Event Log")
		title.Font = font.Font{Weight: font.Bold}

		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle, Gap: gtx.Dp(8)}.Layout(gtx,
					layout.Rigid(title.Layout),
					layout.Rigid(s.styledButton(&s.btnLogFilter, filterLabel, false)),
					layout.Flexed(1, layout.Spacer{}.Layout),
					layout.Rigid(s.styledButton(&s.btnClearLog, "Clear", false)),
				)
			}),
			layout.Rigid(layout.Spacer{Height: unit.Dp(6)}.Layout),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				if len(filtered) == 0 {
					empty := material.Body2(s.theme, "No events recorded yet.")
					empty.Color = colMuted
					return empty.Layout(gtx)
				}
				return material.List(s.theme, &s.logList).Layout(gtx, len(filtered), func(gtx layout.Context, i int) layout.Dimensions {
					return s.layoutLogRow(gtx, filtered[i])
				})
			}),
		)
	})
}

func (s *guiState) layoutLogRow(gtx layout.Context, ev simulator.LogEvent) layout.Dimensions {
	badgeText, badgeCol := logBadgeStyle(ev.Source)
	var detail []string
	if ev.Key != "" {
		detail = append(detail, ev.Key)
	}
	if ev.Text != "" {
		detail = append(detail, ev.Text)
	}
	detail = append(detail, ev.Kind)
	if ev.Disposition != "" {
		detail = append(detail, "("+ev.Disposition+")")
	}
	if ev.Repeat {
		detail = append(detail, "repeat")
	}
	if ev.Message != "" {
		detail = append(detail, ev.Message)
	}

	seqLbl := material.Caption(s.theme, "#"+strconv.FormatUint(ev.Seq, 10))
	seqLbl.Color = colMuted
	seqLbl.Font = font.Font{Typeface: monoTypeface}

	badgeLbl := material.Caption(s.theme, badgeText)
	badgeLbl.Color = badgeCol
	badgeLbl.Font = font.Font{Typeface: monoTypeface, Weight: font.Bold}

	msgLbl := material.Caption(s.theme, strings.Join(detail, " "))
	msgLbl.Color = colFg
	msgLbl.Font = font.Font{Typeface: monoTypeface}

	return layout.Inset{Top: unit.Dp(1), Bottom: unit.Dp(1)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle, Gap: gtx.Dp(6)}.Layout(gtx,
			layout.Rigid(seqLbl.Layout),
			layout.Rigid(badgeLbl.Layout),
			layout.Rigid(msgLbl.Layout),
		)
	})
}

func logBadgeStyle(src simulator.EventSource) (string, color.NRGBA) {
	switch src {
	case simulator.SourceInput:
		return "[IN]  ", colAccent
	case simulator.SourceSynthetic:
		return "[OUT] ", colOutBorder
	case simulator.SourcePassthrough:
		return "[PASS]", colMuted
	case simulator.SourceControl:
		return "[CTRL]", colWarn
	default:
		return "[CTRL]", colWarn
	}
}

func (s *guiState) layoutCapturePanel(gtx layout.Context) layout.Dimensions {
	if s.btnClearText.Clicked(gtx) {
		s.textBuf.Clear()
	}

	return panelCard(gtx, colAccent, func(gtx layout.Context) layout.Dimensions {
		title := material.Body1(s.theme, "Output Text Preview & Keyboard Capture")
		title.Font = font.Font{Weight: font.Bold}
		hint := material.Caption(s.theme, "Type keys to simulate remapping, or click / right-click keys above.  |  Ctrl+O: config  |  Ctrl+Q: quit")
		hint.Color = colMuted

		headerChildren := []layout.FlexChild{layout.Rigid(title.Layout)}
		if s.textBuf.CapsLock() {
			headerChildren = append(headerChildren, layout.Rigid(pillBadge(s.theme, "CAPS", colSurfaceAlt, colWarn)))
		}
		headerChildren = append(headerChildren,
			layout.Flexed(1, layout.Spacer{}.Layout),
			layout.Rigid(s.styledButton(&s.btnClearText, "Clear", false)),
		)

		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle, Gap: gtx.Dp(8)}.Layout(gtx, headerChildren...)
			}),
			layout.Rigid(layout.Spacer{Height: unit.Dp(4)}.Layout),
			layout.Rigid(hint.Layout),
			layout.Rigid(layout.Spacer{Height: unit.Dp(6)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return widget.Border{Color: colBorder, CornerRadius: unit.Dp(4), Width: 1}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.UniformInset(unit.Dp(8)).Layout(gtx, s.layoutPreview)
				})
			}),
		)
	})
}

// layoutPreview shows at most previewRows lines and keeps the caret visible.
func (s *guiState) layoutPreview(gtx layout.Context) layout.Dimensions {
	content := s.textBuf.Text()
	cursor := s.textBuf.Cursor()
	beforeCaret := content[:cursor] + "|"

	call, size := s.recordPreviewText(gtx, beforeCaret+content[cursor:])
	_, caretSize := s.recordPreviewText(gtx, beforeCaret)
	_, maxSize := s.recordPreviewText(gtx, strings.Repeat("|\n", previewRows-1)+"|")

	height, offset := previewViewport(size.Y, caretSize.Y, min(maxSize.Y, gtx.Constraints.Max.Y))
	size.Y = height
	defer clip.Rect{Max: size}.Push(gtx.Ops).Pop()
	defer op.Offset(image.Pt(0, -offset)).Push(gtx.Ops).Pop()
	call.Add(gtx.Ops)
	return layout.Dimensions{Size: size}
}

// previewViewport returns the visible height and the scroll offset that puts the caret line in it.
func previewViewport(textHeight, caretBottom, maxHeight int) (height, offset int) {
	height = min(textHeight, maxHeight)
	return height, max(caretBottom-height, 0)
}

func (s *guiState) recordPreviewText(gtx layout.Context, content string) (op.CallOp, image.Point) {
	lbl := material.Body1(s.theme, content)
	lbl.Font = font.Font{Typeface: monoTypeface}
	lbl.Color = colFg
	// Wrapping between words could move the caret when text follows it.
	lbl.WrapPolicy = text.WrapGraphemes
	gtx.Constraints.Min.Y = 0
	gtx.Constraints.Max.Y = maxPreviewHeight
	macro := op.Record(gtx.Ops)
	dims := lbl.Layout(gtx)
	return macro.Stop(), dims.Size
}

func (s *guiState) configButton(label string) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		b := material.ButtonLayout(s.theme, &s.btnConfig)
		b.Background = colSurfaceAlt
		b.CornerRadius = unit.Dp(4)
		return b.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: unit.Dp(5), Bottom: unit.Dp(5), Left: unit.Dp(10), Right: unit.Dp(10)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				lbl := material.Body2(s.theme, label)
				lbl.TextSize = unit.Sp(12)
				lbl.Color = colFg
				lbl.MaxLines = 1
				lbl.Truncator = "…"
				return lbl.Layout(gtx)
			})
		})
	}
}

func (s *guiState) styledButton(btn *widget.Clickable, text string, primary bool) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		b := material.Button(s.theme, btn, text)
		b.CornerRadius = unit.Dp(4)
		b.TextSize = unit.Sp(12)
		b.Inset = layout.Inset{Top: unit.Dp(5), Bottom: unit.Dp(5), Left: unit.Dp(10), Right: unit.Dp(10)}
		if primary {
			b.Background = colAccent
			b.Color = colBlack
		} else {
			b.Background = colSurfaceAlt
			b.Color = colFg
		}
		return b.Layout(gtx)
	}
}

func panelCard(gtx layout.Context, borderCol color.NRGBA, w layout.Widget) layout.Dimensions {
	return layout.Background{}.Layout(gtx,
		func(gtx layout.Context) layout.Dimensions {
			return fillRoundedBox(gtx, gtx.Constraints.Min, colSurface, unit.Dp(6))
		},
		func(gtx layout.Context) layout.Dimensions {
			return widget.Border{Color: borderCol, CornerRadius: unit.Dp(6), Width: 1}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.UniformInset(unit.Dp(10)).Layout(gtx, w)
			})
		},
	)
}

func fillRoundedBox(gtx layout.Context, size image.Point, col color.NRGBA, radius unit.Dp) layout.Dimensions {
	defer clip.UniformRRect(image.Rectangle{Max: size}, gtx.Dp(radius)).Push(gtx.Ops).Pop()
	paint.Fill(gtx.Ops, col)
	return layout.Dimensions{Size: size}
}
