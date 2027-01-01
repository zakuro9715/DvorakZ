package tui

import (
	"slices"

	tea "charm.land/bubbletea/v2"

	"github.com/zakuro9715/DvorakZ/internal/simulator/ui"
	"github.com/zakuro9715/DvorakZ/keyboard"
)

type keyStep struct {
	keyName string
	kind    keyboard.EventKind
}

var specialTeaKeyMap = map[rune]string{
	tea.KeyEscape:      ui.KeyEsc,
	tea.KeyEnter:       ui.KeyEnter,
	tea.KeyTab:         ui.KeyTab,
	tea.KeyBackspace:   ui.KeyBspc,
	tea.KeyDelete:      ui.KeyDel,
	tea.KeySpace:       ui.KeySpace,
	tea.KeyUp:          ui.KeyUp,
	tea.KeyDown:        ui.KeyDown,
	tea.KeyLeft:        ui.KeyLeft,
	tea.KeyRight:       ui.KeyRight,
	tea.KeyHome:        ui.KeyHome,
	tea.KeyEnd:         ui.KeyEnd,
	tea.KeyPgUp:        ui.KeyPgUp,
	tea.KeyPgDown:      ui.KeyPgDn,
	tea.KeyInsert:      ui.KeyIns,
	tea.KeyCapsLock:    ui.KeyCaps,
	tea.KeyScrollLock:  ui.KeyScroll,
	tea.KeyNumLock:     ui.KeyNumLock,
	tea.KeyPrintScreen: ui.KeyPrtSc,
	tea.KeyPause:       ui.KeyPause,
	tea.KeyMenu:        ui.KeyMenu,
	tea.KeyF1:          "f1",
	tea.KeyF2:          "f2",
	tea.KeyF3:          "f3",
	tea.KeyF4:          "f4",
	tea.KeyF5:          "f5",
	tea.KeyF6:          "f6",
	tea.KeyF7:          "f7",
	tea.KeyF8:          "f8",
	tea.KeyF9:          "f9",
	tea.KeyF10:         "f10",
	tea.KeyF11:         "f11",
	tea.KeyF12:         "f12",
	tea.KeyF13:         "f13",
	tea.KeyF14:         "f14",
	tea.KeyF15:         "f15",
	tea.KeyF16:         "f16",
	tea.KeyF17:         "f17",
	tea.KeyF18:         "f18",
	tea.KeyF19:         "f19",
	tea.KeyF20:         "f20",
	tea.KeyF21:         "f21",
	tea.KeyF22:         "f22",
	tea.KeyF23:         "f23",
	tea.KeyF24:         "f24",
	tea.KeyKpEnter:     "kpenter",
	tea.KeyKpMultiply:  "kp*",
	tea.KeyKpPlus:      "kp+",
	tea.KeyKpMinus:     "kp-",
	tea.KeyKpDecimal:   ui.KeyKpDecimal,
	tea.KeyKpDivide:    "kp/",
	tea.KeyKp0:         "kp0",
	tea.KeyKp1:         "kp1",
	tea.KeyKp2:         "kp2",
	tea.KeyKp3:         "kp3",
	tea.KeyKp4:         "kp4",
	tea.KeyKp5:         "kp5",
	tea.KeyKp6:         "kp6",
	tea.KeyKp7:         "kp7",
	tea.KeyKp8:         "kp8",
	tea.KeyKp9:         "kp9",
	// The numpad reports navigation keys while NumLock is off.
	tea.KeyKpInsert:   "kp0",
	tea.KeyKpEnd:      "kp1",
	tea.KeyKpDown:     "kp2",
	tea.KeyKpPgDown:   "kp3",
	tea.KeyKpLeft:     "kp4",
	tea.KeyKpBegin:    "kp5",
	tea.KeyKpRight:    "kp6",
	tea.KeyKpHome:     "kp7",
	tea.KeyKpUp:       "kp8",
	tea.KeyKpPgUp:     "kp9",
	tea.KeyKpDelete:   ui.KeyKpDecimal,
	tea.KeyLeftShift:  ui.KeyShift,
	tea.KeyRightShift: ui.KeyRShift,
	tea.KeyLeftCtrl:   ui.KeyCtrl,
	tea.KeyRightCtrl:  ui.KeyRCtrl,
	tea.KeyLeftAlt:    ui.KeyAlt,
	tea.KeyRightAlt:   ui.KeyRAlt,
	tea.KeyLeftSuper:  ui.KeyLMet,
	tea.KeyRightSuper: ui.KeyRMet,
}

func teaKeyToName(k tea.Key, layout ui.KeyboardLayout) (string, bool, bool) {
	if key, ok := layout.InputKey(k.Code); ok {
		return key.Name, key.Shift, true
	}
	code := k.Code
	if k.BaseCode != 0 {
		code = k.BaseCode
	}
	if name, ok := specialTeaKeyMap[code]; ok {
		return name, false, true
	}
	return ui.RuneToKeyName(code)
}

func teaKeyToTapSteps(k tea.Key, layout ui.KeyboardLayout) []keyStep {
	keyName, impliedShift, ok := teaKeyToName(k, layout)
	if !ok {
		return nil
	}
	if ui.IsModifierKeyName(keyName) {
		return []keyStep{
			{keyName: keyName, kind: keyboard.Press},
			{keyName: keyName, kind: keyboard.Release},
		}
	}

	var mods []string
	if k.Mod.Contains(tea.ModCtrl) {
		mods = append(mods, ui.KeyCtrl)
	}
	if k.Mod.Contains(tea.ModAlt) {
		mods = append(mods, ui.KeyAlt)
	}
	if k.Mod.Contains(tea.ModShift) || impliedShift {
		mods = append(mods, ui.KeyShift)
	}
	if k.Mod.Contains(tea.ModSuper) {
		mods = append(mods, ui.KeyLMet)
	}

	steps := make([]keyStep, 0, len(mods)*2+2)
	for _, mod := range mods {
		steps = append(steps, keyStep{keyName: mod, kind: keyboard.Press})
	}
	steps = append(steps,
		keyStep{keyName: keyName, kind: keyboard.Press},
		keyStep{keyName: keyName, kind: keyboard.Release},
	)
	for _, mod := range slices.Backward(mods) {
		steps = append(steps, keyStep{keyName: mod, kind: keyboard.Release})
	}
	return steps
}
