package tui

type layoutKey struct {
	name  string
	shift bool
}

type keyboardLayout map[rune]layoutKey

// Each entry lists the physical key name and its unshifted and shifted characters.
var keyboardLayouts = map[string]keyboardLayout{
	"us": nil,
	"jis": newKeyboardLayout(map[string]string{
		"2": "2\"", "6": "6&", "7": "7'", "8": "8(", "9": "9)",
		"-": "-=", "=": "^~", "[": "@`", "]": "[{",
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
	layout := make(keyboardLayout)
	for name, chars := range keys {
		for index, char := range []rune(chars) {
			layout[char] = layoutKey{name: name, shift: index == 1}
		}
	}
	return layout
}
