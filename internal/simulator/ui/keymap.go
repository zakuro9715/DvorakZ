package ui

import (
	"slices"
	"strings"
)

// Canonical key names used by the simulator UI packages.
const (
	KeyEsc       = "esc"
	KeyGrv       = "grv"
	KeyBspc      = "bspc"
	KeyTab       = "tab"
	KeyCaps      = "caps"
	KeyQuote     = "quote"
	KeyKpDecimal = "kp."
	KeyEnter     = "enter"
	KeyShift     = "shift"
	KeyRShift    = "rshift"
	KeyCtrl      = "ctrl"
	KeyLMet      = "lmet"
	KeyAlt       = "alt"
	KeySpace     = "space"
	KeyRAlt      = "ralt"
	KeyRMet      = "rmet"
	KeyRCtrl     = "rctl"
	KeyHome      = "home"
	KeyPgUp      = "pgup"
	KeyDel       = "del"
	KeyEnd       = "end"
	KeyLeft      = "left"
	KeyDown      = "down"
	KeyRight     = "right"
	KeyUp        = "up"
	KeyPgDn      = "pgdn"
	KeyIns       = "ins"
	KeyPrtSc     = "prtsc"
	KeyScroll    = "scroll"
	KeyPause     = "pause"
	KeyNumLock   = "numlock"
	KeyMenu      = "menu"
)

// KeySpec describes a single cell in a virtual keyboard row.
type KeySpec struct {
	KeyName string  `json:"keyName,omitempty"`
	Label   string  `json:"label"`
	Width   float64 `json:"width,omitempty"`
	Spacer  bool    `json:"spacer,omitempty"`
}

var mainRows = [][]KeySpec{
	{
		{KeyName: KeyEsc, Label: "Esc", Width: 1},
		{Spacer: true, Width: 1},
		{KeyName: "f1", Label: "F1", Width: 1},
		{KeyName: "f2", Label: "F2", Width: 1},
		{KeyName: "f3", Label: "F3", Width: 1},
		{KeyName: "f4", Label: "F4", Width: 1},
		{Spacer: true, Width: 0.5},
		{KeyName: "f5", Label: "F5", Width: 1},
		{KeyName: "f6", Label: "F6", Width: 1},
		{KeyName: "f7", Label: "F7", Width: 1},
		{KeyName: "f8", Label: "F8", Width: 1},
		{Spacer: true, Width: 0.5},
		{KeyName: "f9", Label: "F9", Width: 1},
		{KeyName: "f10", Label: "F10", Width: 1},
		{KeyName: "f11", Label: "F11", Width: 1},
		{KeyName: "f12", Label: "F12", Width: 1},
	},
	{
		{KeyName: KeyGrv, Label: "`", Width: 1},
		{KeyName: "1", Label: "1", Width: 1},
		{KeyName: "2", Label: "2", Width: 1},
		{KeyName: "3", Label: "3", Width: 1},
		{KeyName: "4", Label: "4", Width: 1},
		{KeyName: "5", Label: "5", Width: 1},
		{KeyName: "6", Label: "6", Width: 1},
		{KeyName: "7", Label: "7", Width: 1},
		{KeyName: "8", Label: "8", Width: 1},
		{KeyName: "9", Label: "9", Width: 1},
		{KeyName: "0", Label: "0", Width: 1},
		{KeyName: "-", Label: "-", Width: 1},
		{KeyName: "=", Label: "=", Width: 1},
		{KeyName: KeyBspc, Label: "Bspc", Width: 2},
	},
	{
		{KeyName: KeyTab, Label: "Tab", Width: 1.5},
		{KeyName: "q", Label: "Q", Width: 1},
		{KeyName: "w", Label: "W", Width: 1},
		{KeyName: "e", Label: "E", Width: 1},
		{KeyName: "r", Label: "R", Width: 1},
		{KeyName: "t", Label: "T", Width: 1},
		{KeyName: "y", Label: "Y", Width: 1},
		{KeyName: "u", Label: "U", Width: 1},
		{KeyName: "i", Label: "I", Width: 1},
		{KeyName: "o", Label: "O", Width: 1},
		{KeyName: "p", Label: "P", Width: 1},
		{KeyName: "[", Label: "[", Width: 1},
		{KeyName: "]", Label: "]", Width: 1},
		{KeyName: "\\", Label: "\\", Width: 1.5},
	},
	{
		{KeyName: KeyCaps, Label: "Caps", Width: 1.75},
		{KeyName: "a", Label: "A", Width: 1},
		{KeyName: "s", Label: "S", Width: 1},
		{KeyName: "d", Label: "D", Width: 1},
		{KeyName: "f", Label: "F", Width: 1},
		{KeyName: "g", Label: "G", Width: 1},
		{KeyName: "h", Label: "H", Width: 1},
		{KeyName: "j", Label: "J", Width: 1},
		{KeyName: "k", Label: "K", Width: 1},
		{KeyName: "l", Label: "L", Width: 1},
		{KeyName: ";", Label: ";", Width: 1},
		{KeyName: KeyQuote, Label: "'", Width: 1},
		{KeyName: KeyEnter, Label: "Enter", Width: 2.25},
	},
	{
		{KeyName: KeyShift, Label: "Shift", Width: 2.25},
		{KeyName: "z", Label: "Z", Width: 1},
		{KeyName: "x", Label: "X", Width: 1},
		{KeyName: "c", Label: "C", Width: 1},
		{KeyName: "v", Label: "V", Width: 1},
		{KeyName: "b", Label: "B", Width: 1},
		{KeyName: "n", Label: "N", Width: 1},
		{KeyName: "m", Label: "M", Width: 1},
		{KeyName: ",", Label: ",", Width: 1},
		{KeyName: ".", Label: ".", Width: 1},
		{KeyName: "/", Label: "/", Width: 1},
		{KeyName: KeyRShift, Label: "RShift", Width: 2.75},
	},
	{
		{KeyName: KeyCtrl, Label: "Ctrl", Width: 1.25},
		{KeyName: KeyLMet, Label: "Win", Width: 1.25},
		{KeyName: KeyAlt, Label: "Alt", Width: 1.25},
		{KeyName: KeySpace, Label: "Space", Width: 6.25},
		{KeyName: KeyRAlt, Label: "RAlt", Width: 1.25},
		{KeyName: KeyRMet, Label: "RWin", Width: 1.25},
		{KeyName: KeyMenu, Label: "Menu", Width: 1.25},
		{KeyName: KeyRCtrl, Label: "RCtrl", Width: 1.25},
	},
}

var navRows = [][]KeySpec{
	{
		{KeyName: KeyPrtSc, Label: "PrtSc", Width: 1},
		{KeyName: KeyScroll, Label: "ScrLk", Width: 1},
		{KeyName: KeyPause, Label: "Pause", Width: 1},
	},
	{
		{KeyName: KeyIns, Label: "Ins", Width: 1},
		{KeyName: KeyHome, Label: "Home", Width: 1},
		{KeyName: KeyPgUp, Label: "PgUp", Width: 1},
	},
	{
		{KeyName: KeyDel, Label: "Del", Width: 1},
		{KeyName: KeyEnd, Label: "End", Width: 1},
		{KeyName: KeyPgDn, Label: "PgDn", Width: 1},
	},
	{
		{Spacer: true, Width: 1},
		{Spacer: true, Width: 1},
		{Spacer: true, Width: 1},
	},
	{
		{Spacer: true, Width: 1},
		{KeyName: KeyUp, Label: "↑", Width: 1},
		{Spacer: true, Width: 1},
	},
	{
		{KeyName: KeyLeft, Label: "←", Width: 1},
		{KeyName: KeyDown, Label: "↓", Width: 1},
		{KeyName: KeyRight, Label: "→", Width: 1},
	},
}

func cloneRows(rows [][]KeySpec) [][]KeySpec {
	out := make([][]KeySpec, len(rows))
	for i, row := range rows {
		out[i] = slices.Clone(row)
	}
	return out
}

func mainKeyboardRows() [][]KeySpec {
	return cloneRows(mainRows)
}

func navKeyboardRows() [][]KeySpec {
	return cloneRows(navRows)
}

func allPreviewKeys() []string {
	keys := make([]string, 0, 88)
	for _, rows := range [][][]KeySpec{mainRows, navRows} {
		for _, row := range rows {
			for _, spec := range row {
				if spec.KeyName != "" {
					keys = append(keys, spec.KeyName)
				}
			}
		}
	}
	return keys
}

func runeToKeyName(r rune) (string, bool, bool) {
	if r >= 'a' && r <= 'z' {
		return string(r), false, true
	}
	if r >= 'A' && r <= 'Z' {
		return string(r + ('a' - 'A')), true, true
	}
	if r == ' ' {
		return KeySpace, false, true
	}
	if key, ok := usKeyboardLayout.input[r]; ok {
		return key.Name, key.Shift, true
	}
	return "", false, false
}

func isModifierKeyName(name string) bool {
	switch name {
	case KeyCtrl, KeyRCtrl, KeyShift, KeyRShift, KeyAlt, KeyRAlt, KeyLMet, KeyRMet:
		return true
	default:
		return false
	}
}

var keypadChars = map[string]string{
	"kp-":        "-",
	"kp+":        "+",
	KeyKpDecimal: ".",
	"kp*":        "*",
	"kp/":        "/",
}

func resolvePrintableChar(keyName string, shifted, capsLock bool) (string, bool) {
	if len(keyName) == 1 && keyName[0] >= 'a' && keyName[0] <= 'z' {
		if shifted != capsLock {
			return strings.ToUpper(keyName), true
		}
		return keyName, true
	}
	if len(keyName) == 3 && strings.HasPrefix(keyName, "kp") && keyName[2] >= '0' && keyName[2] <= '9' {
		return keyName[2:], true
	}
	if ch, ok := keypadChars[keyName]; ok {
		return ch, true
	}
	pair, ok := usKeyboardLayout.output[keyName]
	if !ok {
		return "", false
	}
	if shifted {
		return string(pair[1]), true
	}
	return string(pair[0]), true
}
