package ui

import (
	"fmt"
	"maps"
	"slices"
	"unicode"
)

// LayoutKey identifies a physical key name and whether Shift is implied to type a character.
type LayoutKey struct {
	Name  string
	Shift bool
}

// KeyboardLayout maps layout-specific characters between terminal/GUI input and physical key names.
type KeyboardLayout struct {
	input  map[rune]LayoutKey
	output map[string][2]rune
}

// InputKey looks up a physical key mapping for rune r in this layout.
func (l KeyboardLayout) InputKey(r rune) (LayoutKey, bool) {
	key, ok := l.input[r]
	return key, ok
}

// InputRunes returns the sorted list of runes overridden by this layout.
func (l KeyboardLayout) InputRunes() []rune {
	return slices.Sorted(maps.Keys(l.input))
}

// OutputChar maps an output key name and modifier state to a character in this layout.
func (l KeyboardLayout) OutputChar(name string, shifted, capsLock bool) (string, bool) {
	pair, ok := l.output[name]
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

// usKeyboardLayout maps US QWERTY digits and punctuation once for both input and output.
var usKeyboardLayout = newKeyboardLayout(map[string]string{
	"1": "1!", "2": "2@", "3": "3#", "4": "4$", "5": "5%",
	"6": "6^", "7": "7&", "8": "8*", "9": "9(", "0": "0)",
	"-": "-_", "=": "=+", "[": "[{", "]": "]}", "\\": "\\|",
	";": ";:", KeyQuote: "'\"", ",": ",<", ".": ".>", "/": "/?", KeyGrv: "`~",
})

// Each entry lists the physical key name and its unshifted and shifted characters.
var keyboardLayouts = map[string]KeyboardLayout{
	"us": {},
	"jis": newKeyboardLayout(map[string]string{
		"2": "2\"", "6": "6&", "7": "7'", "8": "8(", "9": "9)",
		"0": "0", "-": "-=", "=": "^~", "[": "@`", "]": "[{",
		";": ";+", KeyQuote: ":*", "\\": "]}",
		"yen": "¥|", "intlro": "\\_",
	}),
	"de": newKeyboardLayout(map[string]string{
		KeyGrv: "^°", "2": "2\"", "3": "3§", "6": "6&", "7": "7/", "8": "8(", "9": "9)", "0": "0=",
		"-": "ß?", "=": "´`",
		"y": "zZ", "[": "üÜ", "]": "+*",
		";": "öÖ", KeyQuote: "äÄ", "\\": "#'",
		"intlbackslash": "<>", "z": "yY", ",": ",;", ".": ".:", "/": "-_",
	}),
	"fr": newKeyboardLayout(map[string]string{
		KeyGrv: "²", "1": "&1", "2": "é2", "3": "\"3", "4": "'4", "5": "(5",
		"6": "-6", "7": "è7", "8": "_8", "9": "ç9", "0": "à0", "-": ")°", "=": "=+",
		"q": "aA", "w": "zZ", "[": "^¨", "]": "$£",
		"a": "qQ", ";": "mM", KeyQuote: "ù%", "\\": "*µ",
		"intlbackslash": "<>", "z": "wW", "m": ",?", ",": ";.", ".": ":/", "/": "!§",
	}),
}

func lookupKeyboardLayout(name string) (KeyboardLayout, error) {
	layout, ok := keyboardLayouts[name]
	if !ok {
		return KeyboardLayout{}, fmt.Errorf("unknown keyboard layout %q (expected us, jis, de, or fr)", name)
	}
	return layout, nil
}

func newKeyboardLayout(keys map[string]string) KeyboardLayout {
	layout := KeyboardLayout{
		input:  make(map[rune]LayoutKey),
		output: make(map[string][2]rune, len(keys)),
	}
	for name, chars := range keys {
		var pair [2]rune
		for index, char := range []rune(chars) {
			pair[index] = char
			layout.input[char] = LayoutKey{Name: name, Shift: index == 1}
		}
		layout.output[name] = pair
	}
	return layout
}
