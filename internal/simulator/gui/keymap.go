package gui

import (
	"unicode"
	"unicode/utf8"

	"gioui.org/io/key"

	"github.com/zakuro9715/DvorakZ/internal/simulator/ui"
)

const allModifiers = key.ModCtrl | key.ModCommand | key.ModShift | key.ModAlt | key.ModSuper

var specialGioKeyMap = map[key.Name]string{
	key.NameEscape:         ui.KeyEsc,
	key.NameReturn:         ui.KeyEnter,
	key.NameEnter:          ui.KeyEnter,
	key.NameTab:            ui.KeyTab,
	key.NameDeleteBackward: ui.KeyBspc,
	key.NameDeleteForward:  ui.KeyDel,
	key.NameSpace:          ui.KeySpace,
	key.NameUpArrow:        ui.KeyUp,
	key.NameDownArrow:      ui.KeyDown,
	key.NameLeftArrow:      ui.KeyLeft,
	key.NameRightArrow:     ui.KeyRight,
	key.NameHome:           ui.KeyHome,
	key.NameEnd:            ui.KeyEnd,
	key.NamePageUp:         ui.KeyPgUp,
	key.NamePageDown:       ui.KeyPgDn,
	key.NameCtrl:           ui.KeyCtrl,
	key.NameShift:          ui.KeyShift,
	key.NameAlt:            ui.KeyAlt,
	key.NameSuper:          ui.KeyLMet,
	key.NameCommand:        ui.KeyLMet,
	key.NameF1:             "f1",
	key.NameF2:             "f2",
	key.NameF3:             "f3",
	key.NameF4:             "f4",
	key.NameF5:             "f5",
	key.NameF6:             "f6",
	key.NameF7:             "f7",
	key.NameF8:             "f8",
	key.NameF9:             "f9",
	key.NameF10:            "f10",
	key.NameF11:            "f11",
	key.NameF12:            "f12",
}

func gioKeyToName(ev key.Event, layout ui.KeyboardLayout) (string, bool) {
	if name, ok := specialGioKeyMap[ev.Name]; ok {
		return name, true
	}
	if utf8.RuneCountInString(string(ev.Name)) != 1 {
		return "", false
	}
	r, _ := utf8.DecodeRuneInString(string(ev.Name))
	if r >= 'A' && r <= 'Z' && !ev.Modifiers.Contain(key.ModShift) {
		r = unicode.ToLower(r)
	}
	if k, ok := layout.InputKey(r); ok {
		return k.Name, true
	}
	name, _, ok := ui.RuneToKeyName(r)
	return name, ok
}
