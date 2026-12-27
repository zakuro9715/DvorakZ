package tui

import "unicode"

type layoutKey struct {
	name  string
	shift bool
}

type keyboardLayout struct {
	input  map[rune]layoutKey
	output map[string][2]rune
}

// usKeyboardLayout maps US QWERTY digits and punctuation once for both input and output.
var usKeyboardLayout = newKeyboardLayout(map[string]string{
	"1": "1!", "2": "2@", "3": "3#", "4": "4$", "5": "5%",
	"6": "6^", "7": "7&", "8": "8*", "9": "9(", "0": "0)",
	"-": "-_", "=": "=+", "[": "[{", "]": "]}", "\\": "\\|",
	";": ";:", keyQuote: "'\"", ",": ",<", ".": ".>", "/": "/?", keyGrv: "`~",
})

// Each entry lists the physical key name and its unshifted and shifted characters.
var keyboardLayouts = map[string]keyboardLayout{
	"us": {},
	"jis": newKeyboardLayout(map[string]string{
		"2": "2\"", "6": "6&", "7": "7'", "8": "8(", "9": "9)",
		"0": "0", "-": "-=", "=": "^~", "[": "@`", "]": "[{",
		";": ";+", keyQuote: ":*", "\\": "]}",
		"yen": "¥|", "intlro": "\\_",
	}),
	"de": newKeyboardLayout(map[string]string{
		keyGrv: "^°", "2": "2\"", "3": "3§", "6": "6&", "7": "7/", "8": "8(", "9": "9)", "0": "0=",
		"-": "ß?", "=": "´`",
		"y": "zZ", "[": "üÜ", "]": "+*",
		";": "öÖ", keyQuote: "äÄ", "\\": "#'",
		"intlbackslash": "<>", "z": "yY", ",": ",;", ".": ".:", "/": "-_",
	}),
	"fr": newKeyboardLayout(map[string]string{
		keyGrv: "²", "1": "&1", "2": "é2", "3": "\"3", "4": "'4", "5": "(5",
		"6": "-6", "7": "è7", "8": "_8", "9": "ç9", "0": "à0", "-": ")°", "=": "=+",
		"q": "aA", "w": "zZ", "[": "^¨", "]": "$£",
		"a": "qQ", ";": "mM", keyQuote: "ù%", "\\": "*µ",
		"intlbackslash": "<>", "z": "wW", "m": ",?", ",": ";.", ".": ":/", "/": "!§",
	}),
}

func newKeyboardLayout(keys map[string]string) keyboardLayout {
	layout := keyboardLayout{
		input:  make(map[rune]layoutKey),
		output: make(map[string][2]rune, len(keys)),
	}
	for name, chars := range keys {
		var pair [2]rune
		for index, char := range []rune(chars) {
			pair[index] = char
			layout.input[char] = layoutKey{name: name, shift: index == 1}
		}
		layout.output[name] = pair
	}
	return layout
}

func (layout keyboardLayout) outputChar(name string, shifted, capsLock bool) (string, bool) {
	pair, ok := layout.output[name]
	if !ok {
		return resolvePrintableChar(name, shifted, capsLock)
	}
	if capsLock && unicode.IsLower(pair[0]) && unicode.ToUpper(pair[0]) == pair[1] {
		shifted = !shifted
	}
	if shifted {
		return string(pair[1]), pair[1] != 0
	}
	return string(pair[0]), true
}
