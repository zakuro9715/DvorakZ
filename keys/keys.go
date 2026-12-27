// Package keys defines configured key names and keyboard scan codes.
package keys

import (
	"fmt"
	"strings"
)

// WheelDirection identifies a mouse wheel scroll direction.
type WheelDirection uint8

// Mouse wheel direction constants.
const (
	WheelUp WheelDirection = iota + 1
	WheelDown
	WheelLeft
	WheelRight
)

// Key identifies a keyboard scan code, mouse wheel direction, or virtual-key code.
type Key struct {
	ScanCode       uint16
	Extended       bool
	Wheel          WheelDirection
	VirtualKeyCode uint16
}

// Scan code constants identify physical keyboard keys.
const (
	Escape         = 0x01
	Digit1         = 0x02
	Digit2         = 0x03
	Digit3         = 0x04
	Digit4         = 0x05
	Digit5         = 0x06
	Digit6         = 0x07
	Digit7         = 0x08
	Digit8         = 0x09
	Digit9         = 0x0A
	Digit0         = 0x0B
	Minus          = 0x0C
	Equal          = 0x0D
	Backspace      = 0x0E
	Tab            = 0x0F
	Q              = 0x10
	W              = 0x11
	E              = 0x12
	R              = 0x13
	T              = 0x14
	Y              = 0x15
	U              = 0x16
	I              = 0x17
	O              = 0x18
	P              = 0x19
	LeftBracket    = 0x1A
	RightBracket   = 0x1B
	Enter          = 0x1C
	LeftCtrl       = 0x1D
	A              = 0x1E
	S              = 0x1F
	D              = 0x20
	F              = 0x21
	G              = 0x22
	H              = 0x23
	J              = 0x24
	K              = 0x25
	L              = 0x26
	Semicolon      = 0x27
	Quote          = 0x28
	Grave          = 0x29
	LeftShift      = 0x2A
	Backslash      = 0x2B
	Z              = 0x2C
	X              = 0x2D
	C              = 0x2E
	V              = 0x2F
	B              = 0x30
	N              = 0x31
	M              = 0x32
	Comma          = 0x33
	Period         = 0x34
	Slash          = 0x35
	RightShift     = 0x36
	PrintScreen    = 0x37
	LeftAlt        = 0x38
	Space          = 0x39
	CapsLock       = 0x3A
	F1             = 0x3B
	F2             = 0x3C
	F3             = 0x3D
	F4             = 0x3E
	F5             = 0x3F
	F6             = 0x40
	F7             = 0x41
	F8             = 0x42
	F9             = 0x43
	F10            = 0x44
	NumLock        = 0x45
	ScrollLock     = 0x46
	Numpad7        = 0x47
	Numpad8        = 0x48
	Numpad9        = 0x49
	NumpadSubtract = 0x4A
	Numpad4        = 0x4B
	Numpad5        = 0x4C
	Numpad6        = 0x4D
	NumpadAdd      = 0x4E
	Numpad1        = 0x4F
	Numpad2        = 0x50
	Numpad3        = 0x51
	Numpad0        = 0x52
	NumpadDecimal  = 0x53
	NumpadMultiply = 0x37
	F11            = 0x57
	F12            = 0x58
	IntlBackslash  = 0x56
	RightCtrl      = 0x1D
	RightAlt       = 0x38
	LeftWin        = 0x5B
	RightWin       = 0x5C
	Kana           = 0x70
	Hanja          = 0x71
	Hangul         = 0x72
	IntlRo         = 0x73
	Henkan         = 0x79
	Muhenkan       = 0x7B
	Yen            = 0x7D
	F13            = 0x64
	F14            = 0x65
	F15            = 0x66
	F16            = 0x67
	F17            = 0x68
	F18            = 0x69
	F19            = 0x6A
	F20            = 0x6B
	F21            = 0x6C
	F22            = 0x6D
	F23            = 0x6E
	F24            = 0x76

	Home       = 0x47
	ArrowUp    = 0x48
	PageUp     = 0x49
	ArrowLeft  = 0x4B
	ArrowRight = 0x4D
	End        = 0x4F
	ArrowDown  = 0x50
	PageDown   = 0x51
	Insert     = 0x52
	Delete     = 0x53
	Menu       = 0x5D
	Power      = 0x5E
	Sleep      = 0x5F
	Wake       = 0x63
)

// Virtual-key constants identify Windows virtual-key codes.
const (
	VirtualKeyCancel           = 0x03
	VirtualKeyClear            = 0x0C
	VirtualKeyPause            = 0x13
	VirtualKeySelect           = 0x29
	VirtualKeyExecute          = 0x2B
	VirtualKeyHelp             = 0x2F
	VirtualKeyZoom             = 0xFB
	VirtualKeyBrowserBack      = 0xA6
	VirtualKeyBrowserForward   = 0xA7
	VirtualKeyBrowserRefresh   = 0xA8
	VirtualKeyBrowserStop      = 0xA9
	VirtualKeyBrowserSearch    = 0xAA
	VirtualKeyBrowserFavorites = 0xAB
	VirtualKeyBrowserHome      = 0xAC
	VirtualKeyVolumeMute       = 0xAD
	VirtualKeyVolumeDown       = 0xAE
	VirtualKeyVolumeUp         = 0xAF
	VirtualKeyMediaNext        = 0xB0
	VirtualKeyMediaPrevious    = 0xB1
	VirtualKeyMediaStop        = 0xB2
	VirtualKeyMediaPlayPause   = 0xB3
	VirtualKeyLaunchMail       = 0xB4
	VirtualKeyLaunchMedia      = 0xB5
	VirtualKeyLaunchApp1       = 0xB6
	VirtualKeyLaunchApp2       = 0xB7
	VirtualKeyMouseLeft        = 0x01 // VK_LBUTTON
	VirtualKeyMouseRight       = 0x02 // VK_RBUTTON
	VirtualKeyMouseMiddle      = 0x04 // VK_MBUTTON
	VirtualKeyMouseBack        = 0x05 // VK_XBUTTON1
	VirtualKeyMouseForward     = 0x06 // VK_XBUTTON2
)

type keyName struct {
	key     Key
	name    string
	aliases []string
}

func key(k Key, name string, aliases ...string) keyName {
	return keyName{key: k, name: name, aliases: aliases}
}

func sc(code uint16) Key           { return Key{ScanCode: code} }
func ext(code uint16) Key          { return Key{ScanCode: code, Extended: true} }
func vk(code uint16) Key           { return Key{VirtualKeyCode: code} }
func wheel(dir WheelDirection) Key { return Key{Wheel: dir} }

var named, canonical = indexKeyNames(keyNames)

func indexKeyNames(entries []keyName) (map[string]Key, map[Key]string) {
	byName := make(map[string]Key)
	byKey := make(map[Key]string, len(entries))
	for _, entry := range entries {
		byKey[entry.key] = entry.name
		byName[entry.name] = entry.key
		for _, alias := range entry.aliases {
			byName[alias] = entry.key
		}
	}
	return byName, byKey
}

func newKey(virtualKeyCode, scanCode uint16, extended bool) Key {
	key := vk(virtualKeyCode)
	if _, ok := canonical[key]; ok && !isMouse(key) {
		return key
	}
	return Key{ScanCode: scanCode, Extended: extended}
}

func isWheel(key Key) bool {
	if key.ScanCode != 0 || key.Extended || key.VirtualKeyCode != 0 {
		return false
	}
	switch key.Wheel {
	case WheelUp, WheelDown, WheelLeft, WheelRight:
		return true
	default:
		return false
	}
}

func isMouse(key Key) bool {
	if isWheel(key) {
		return true
	}
	if key.ScanCode != 0 || key.Extended || key.Wheel != 0 {
		return false
	}
	switch key.VirtualKeyCode {
	case VirtualKeyMouseLeft, VirtualKeyMouseRight, VirtualKeyMouseMiddle, VirtualKeyMouseBack, VirtualKeyMouseForward:
		return true
	default:
		return false
	}
}

func isUpperLetter(name string) bool {
	return len(name) == 1 && name[0] >= 'A' && name[0] <= 'Z'
}

func stripVariationSelectors(s string) string {
	if !strings.ContainsAny(s, "\uFE0E\uFE0F") {
		return s
	}
	return strings.Map(func(r rune) rune {
		if r == '\uFE0E' || r == '\uFE0F' {
			return -1
		}
		return r
	}, s)
}

func lookup(name string) (Key, bool) {
	name = stripVariationSelectors(name)
	if isUpperLetter(name) {
		return Key{}, false
	}
	name = strings.ToLower(name)
	if key, ok := named[name]; ok {
		return key, true
	}
	return Key{}, false
}

func name(key Key) string {
	if name, ok := canonical[key]; ok {
		return name
	}
	if key.VirtualKeyCode != 0 {
		return fmt.Sprintf("0xVK%X", key.VirtualKeyCode)
	}
	return fmt.Sprintf("0x%X", key.ScanCode)
}

func lookupShiftedChord(name string) (Chord, bool) {
	base, ok := usShiftedKeys[name]
	if !ok {
		return Chord{}, false
	}
	return NewChord(Key{ScanCode: base}, ModShift), true
}
