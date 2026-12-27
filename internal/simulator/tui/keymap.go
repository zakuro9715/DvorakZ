package tui

import (
	"slices"
	"strings"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"

	"github.com/zakuro9715/DvorakZ/keyboard"
)

const (
	keyEsc       = "esc"
	keyGrv       = "grv"
	keyBspc      = "bspc"
	keyTab       = "tab"
	keyCaps      = "caps"
	keyQuote     = "quote"
	keyKpDecimal = "kp."
	keyEnter     = "enter"
	keyShift     = "shift"
	keyRShift    = "rshift"
	keyCtrl      = "ctrl"
	keyLMet      = "lmet"
	keyAlt       = "alt"
	keySpace     = "space"
	keyRAlt      = "ralt"
	keyRMet      = "rmet"
	keyRCtrl     = "rctl"
	keyHome      = "home"
	keyPgUp      = "pgup"
	keyDel       = "del"
	keyEnd       = "end"
	keyLeft      = "left"
	keyDown      = "down"
	keyRight     = "right"
)

type keySpec struct {
	keyName string
	label   string
	width   float64
	spacer  bool
}

var mainKeyboardRows = [][]keySpec{
	{
		{keyName: keyEsc, label: "Esc", width: 1},
		{spacer: true, width: 1},
		{keyName: "f1", label: "F1", width: 1},
		{keyName: "f2", label: "F2", width: 1},
		{keyName: "f3", label: "F3", width: 1},
		{keyName: "f4", label: "F4", width: 1},
		{spacer: true, width: 0.5},
		{keyName: "f5", label: "F5", width: 1},
		{keyName: "f6", label: "F6", width: 1},
		{keyName: "f7", label: "F7", width: 1},
		{keyName: "f8", label: "F8", width: 1},
		{spacer: true, width: 0.5},
		{keyName: "f9", label: "F9", width: 1},
		{keyName: "f10", label: "F10", width: 1},
		{keyName: "f11", label: "F11", width: 1},
		{keyName: "f12", label: "F12", width: 1},
	},
	{
		{keyName: keyGrv, label: "`", width: 1},
		{keyName: "1", label: "1", width: 1},
		{keyName: "2", label: "2", width: 1},
		{keyName: "3", label: "3", width: 1},
		{keyName: "4", label: "4", width: 1},
		{keyName: "5", label: "5", width: 1},
		{keyName: "6", label: "6", width: 1},
		{keyName: "7", label: "7", width: 1},
		{keyName: "8", label: "8", width: 1},
		{keyName: "9", label: "9", width: 1},
		{keyName: "0", label: "0", width: 1},
		{keyName: "-", label: "-", width: 1},
		{keyName: "=", label: "=", width: 1},
		{keyName: keyBspc, label: "Bspc", width: 2},
	},
	{
		{keyName: keyTab, label: "Tab", width: 1.5},
		{keyName: "q", label: "Q", width: 1},
		{keyName: "w", label: "W", width: 1},
		{keyName: "e", label: "E", width: 1},
		{keyName: "r", label: "R", width: 1},
		{keyName: "t", label: "T", width: 1},
		{keyName: "y", label: "Y", width: 1},
		{keyName: "u", label: "U", width: 1},
		{keyName: "i", label: "I", width: 1},
		{keyName: "o", label: "O", width: 1},
		{keyName: "p", label: "P", width: 1},
		{keyName: "[", label: "[", width: 1},
		{keyName: "]", label: "]", width: 1},
		{keyName: "\\", label: "\\", width: 1.5},
	},
	{
		{keyName: keyCaps, label: "Caps", width: 1.75},
		{keyName: "a", label: "A", width: 1},
		{keyName: "s", label: "S", width: 1},
		{keyName: "d", label: "D", width: 1},
		{keyName: "f", label: "F", width: 1},
		{keyName: "g", label: "G", width: 1},
		{keyName: "h", label: "H", width: 1},
		{keyName: "j", label: "J", width: 1},
		{keyName: "k", label: "K", width: 1},
		{keyName: "l", label: "L", width: 1},
		{keyName: ";", label: ";", width: 1},
		{keyName: keyQuote, label: "'", width: 1},
		{keyName: keyEnter, label: "Enter", width: 2.25},
	},
	{
		{keyName: keyShift, label: "Shift", width: 2.25},
		{keyName: "z", label: "Z", width: 1},
		{keyName: "x", label: "X", width: 1},
		{keyName: "c", label: "C", width: 1},
		{keyName: "v", label: "V", width: 1},
		{keyName: "b", label: "B", width: 1},
		{keyName: "n", label: "N", width: 1},
		{keyName: "m", label: "M", width: 1},
		{keyName: ",", label: ",", width: 1},
		{keyName: ".", label: ".", width: 1},
		{keyName: "/", label: "/", width: 1},
		{keyName: keyRShift, label: "RShift", width: 2.75},
	},
	{
		{keyName: keyCtrl, label: "Ctrl", width: 1.25},
		{keyName: keyLMet, label: "Win", width: 1.25},
		{keyName: keyAlt, label: "Alt", width: 1.25},
		{keyName: keySpace, label: "Space", width: 6.25},
		{keyName: keyRAlt, label: "RAlt", width: 1.25},
		{keyName: keyRMet, label: "RWin", width: 1.25},
		{keyName: "menu", label: "Menu", width: 1.25},
		{keyName: keyRCtrl, label: "RCtrl", width: 1.25},
	},
}

var navKeyboardRows = [][]keySpec{
	{
		{keyName: "prtsc", label: "PrtSc", width: 1},
		{keyName: "scroll", label: "ScrLk", width: 1},
		{keyName: "pause", label: "Pause", width: 1},
	},
	{
		{keyName: "ins", label: "Ins", width: 1},
		{keyName: keyHome, label: "Home", width: 1},
		{keyName: keyPgUp, label: "PgUp", width: 1},
	},
	{
		{keyName: keyDel, label: "Del", width: 1},
		{keyName: keyEnd, label: "End", width: 1},
		{keyName: "pgdn", label: "PgDn", width: 1},
	},
	{
		{spacer: true, width: 1},
		{spacer: true, width: 1},
		{spacer: true, width: 1},
	},
	{
		{spacer: true, width: 1},
		{keyName: "up", label: "↑", width: 1},
		{spacer: true, width: 1},
	},
	{
		{keyName: keyLeft, label: "←", width: 1},
		{keyName: keyDown, label: "↓", width: 1},
		{keyName: keyRight, label: "→", width: 1},
	},
}

func allPreviewKeys() []string {
	keys := make([]string, 0, 88)
	for _, rows := range [][][]keySpec{mainKeyboardRows, navKeyboardRows} {
		for _, row := range rows {
			for _, spec := range row {
				if spec.keyName != "" {
					keys = append(keys, spec.keyName)
				}
			}
		}
	}
	return keys
}

type keyStep struct {
	keyName string
	kind    keyboard.EventKind
}

var specialTeaKeyMap = map[rune]string{
	tea.KeyEscape:      keyEsc,
	tea.KeyEnter:       keyEnter,
	tea.KeyTab:         keyTab,
	tea.KeyBackspace:   keyBspc,
	tea.KeyDelete:      keyDel,
	tea.KeySpace:       keySpace,
	tea.KeyUp:          "up",
	tea.KeyDown:        keyDown,
	tea.KeyLeft:        keyLeft,
	tea.KeyRight:       keyRight,
	tea.KeyHome:        keyHome,
	tea.KeyEnd:         keyEnd,
	tea.KeyPgUp:        keyPgUp,
	tea.KeyPgDown:      "pgdn",
	tea.KeyInsert:      "ins",
	tea.KeyCapsLock:    keyCaps,
	tea.KeyScrollLock:  "scroll",
	tea.KeyNumLock:     "numlock",
	tea.KeyPrintScreen: "prtsc",
	tea.KeyPause:       "pause",
	tea.KeyMenu:        "menu",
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
	tea.KeyKpDecimal:   keyKpDecimal,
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
	tea.KeyKpDelete:   keyKpDecimal,
	tea.KeyLeftShift:  keyShift,
	tea.KeyRightShift: keyRShift,
	tea.KeyLeftCtrl:   keyCtrl,
	tea.KeyRightCtrl:  keyRCtrl,
	tea.KeyLeftAlt:    keyAlt,
	tea.KeyRightAlt:   keyRAlt,
	tea.KeyLeftSuper:  keyLMet,
	tea.KeyRightSuper: keyRMet,
}

var shiftedRuneToBase = map[rune]string{
	'!': "1",
	'@': "2",
	'#': "3",
	'$': "4",
	'%': "5",
	'^': "6",
	'&': "7",
	'*': "8",
	'(': "9",
	')': "0",
	'_': "-",
	'+': "=",
	'{': "[",
	'}': "]",
	'|': "\\",
	':': ";",
	'"': keyQuote,
	'<': ",",
	'>': ".",
	'?': "/",
	'~': keyGrv,
}

func teaKeyToName(k tea.Key, layout keyboardLayout) (string, bool, bool) {
	if key, ok := layout.input[k.Code]; ok {
		return key.name, key.shift, true
	}
	code := k.Code
	if k.BaseCode != 0 {
		code = k.BaseCode
	}
	if name, ok := specialTeaKeyMap[code]; ok {
		return name, false, true
	}
	return runeToKeyName(code)
}

func runeToKeyName(r rune) (string, bool, bool) {
	if r >= 'a' && r <= 'z' {
		return string(r), false, true
	}
	if r >= 'A' && r <= 'Z' {
		return string(r + ('a' - 'A')), true, true
	}
	if r >= '0' && r <= '9' {
		return string(r), false, true
	}
	switch r {
	case '\'':
		return keyQuote, false, true
	case '`':
		return keyGrv, false, true
	case ' ':
		return keySpace, false, true
	case '-', '=', '[', ']', '\\', ';', ',', '.', '/':
		return string(r), false, true
	}
	if base, ok := shiftedRuneToBase[r]; ok {
		return base, true, true
	}
	return "", false, false
}

func isModifierKeyName(name string) bool {
	switch name {
	case keyCtrl, keyRCtrl, keyShift, keyRShift, keyAlt, keyRAlt, keyLMet, keyRMet:
		return true
	default:
		return false
	}
}

func teaKeyToTapSteps(k tea.Key, layout keyboardLayout) []keyStep {
	keyName, impliedShift, ok := teaKeyToName(k, layout)
	if !ok {
		return nil
	}
	if isModifierKeyName(keyName) {
		return []keyStep{
			{keyName: keyName, kind: keyboard.Press},
			{keyName: keyName, kind: keyboard.Release},
		}
	}

	var mods []string
	if k.Mod.Contains(tea.ModCtrl) {
		mods = append(mods, keyCtrl)
	}
	if k.Mod.Contains(tea.ModAlt) {
		mods = append(mods, keyAlt)
	}
	if k.Mod.Contains(tea.ModShift) || impliedShift {
		mods = append(mods, keyShift)
	}
	if k.Mod.Contains(tea.ModSuper) {
		mods = append(mods, keyLMet)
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

type textBuffer struct {
	text     string
	cursor   int
	capsLock bool
}

var shiftedChars = map[string]string{
	"1":      "!",
	"2":      "@",
	"3":      "#",
	"4":      "$",
	"5":      "%",
	"6":      "^",
	"7":      "&",
	"8":      "*",
	"9":      "(",
	"0":      ")",
	"-":      "_",
	"=":      "+",
	"[":      "{",
	"]":      "}",
	"\\":     "|",
	";":      ":",
	keyQuote: `"`,
	",":      "<",
	".":      ">",
	"/":      "?",
	keyGrv:   "~",
}

var unshiftedChars = map[string]string{
	"-":          "-",
	"=":          "=",
	"[":          "[",
	"]":          "]",
	"\\":         "\\",
	";":          ";",
	keyQuote:     "'",
	",":          ",",
	".":          ".",
	"/":          "/",
	keyGrv:       "`",
	"kp-":        "-",
	"kp+":        "+",
	keyKpDecimal: ".",
	"kp*":        "*",
	"kp/":        "/",
}

func (b *textBuffer) clear() {
	b.text = ""
	b.cursor = 0
}

func (b *textBuffer) applyOutputKey(keyName string, outputPressed map[string]bool, layout keyboardLayout) {
	if keyName == keyCaps {
		b.capsLock = !b.capsLock
		return
	}
	if hasNonTextModifier(outputPressed) {
		return
	}

	switch keyName {
	case keyBspc:
		_, size := utf8.DecodeLastRuneInString(b.text[:b.cursor])
		b.text = b.text[:b.cursor-size] + b.text[b.cursor:]
		b.cursor -= size
	case keyDel:
		_, size := utf8.DecodeRuneInString(b.text[b.cursor:])
		b.text = b.text[:b.cursor] + b.text[b.cursor+size:]
	case keyLeft:
		_, size := utf8.DecodeLastRuneInString(b.text[:b.cursor])
		b.cursor -= size
	case keyRight:
		_, size := utf8.DecodeRuneInString(b.text[b.cursor:])
		b.cursor += size
	case keyHome:
		idx := strings.LastIndexByte(b.text[:b.cursor], '\n')
		b.cursor = idx + 1
	case keyEnd:
		idx := strings.IndexByte(b.text[b.cursor:], '\n')
		if idx < 0 {
			b.cursor = len(b.text)
		} else {
			b.cursor += idx
		}
	case keyEnter, "kpenter":
		b.insert("\n")
	case keyTab:
		b.insert("  ")
	case keySpace:
		b.insert(" ")
	default:
		shifted := outputPressed[keyShift] || outputPressed[keyRShift]
		if ch, ok := layout.outputChar(keyName, shifted, b.capsLock); ok {
			b.insert(ch)
		}
	}
}

func (b *textBuffer) insert(s string) {
	b.text = b.text[:b.cursor] + s + b.text[b.cursor:]
	b.cursor += len(s)
}

func hasNonTextModifier(pressed map[string]bool) bool {
	for _, mod := range []string{keyCtrl, keyRCtrl, keyAlt, keyRAlt, keyLMet, keyRMet} {
		if pressed[mod] {
			return true
		}
	}
	return false
}

func resolvePrintableChar(keyName string, shifted, capsLock bool) (string, bool) {
	if len(keyName) == 1 && keyName[0] >= 'a' && keyName[0] <= 'z' {
		if shifted != capsLock {
			return strings.ToUpper(keyName), true
		}
		return keyName, true
	}
	if len(keyName) == 1 && keyName[0] >= '0' && keyName[0] <= '9' {
		if shifted {
			return shiftedChars[keyName], true
		}
		return keyName, true
	}
	if len(keyName) == 3 && strings.HasPrefix(keyName, "kp") && keyName[2] >= '0' && keyName[2] <= '9' {
		return keyName[2:], true
	}
	if shifted {
		if ch, ok := shiftedChars[keyName]; ok {
			return ch, true
		}
	}
	ch, ok := unshiftedChars[keyName]
	return ch, ok
}
