package keys_test

import (
	"errors"
	"testing"

	"github.com/zakuro9715/DvorakZ/keys"
)

func TestLookup(t *testing.T) {
	tests := []struct {
		name string
		want keys.Key
	}{
		{name: "a", want: keys.Key{ScanCode: 0x1E}},
		{name: "z", want: keys.Key{ScanCode: keys.Z}},
		{name: "A", want: keys.Key{}},
		{name: "Z", want: keys.Key{}},
		{name: "ctrl", want: keys.Key{ScanCode: 0x1D}},
		{name: "rctl", want: keys.Key{ScanCode: 0x1D, Extended: true}},
		{name: "ENTER", want: keys.Key{ScanCode: 0x1C}},
		{name: "Esc", want: keys.Key{ScanCode: keys.Escape}},
		{name: "ESC", want: keys.Key{ScanCode: keys.Escape}},
		{name: "{", want: keys.Key{}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, ok := keys.Lookup(test.name)
			if test.want == (keys.Key{}) {
				if ok {
					t.Fatalf("Lookup(%q) = %#v, want unknown", test.name, got)
				}
				return
			}
			if !ok || got != test.want {
				t.Fatalf("Lookup(%q) = (%#v, %t), want (%#v, true)", test.name, got, ok, test.want)
			}
		})
	}
}

func TestLookupNamedKeys(t *testing.T) {
	tests := []struct {
		name string
		want keys.Key
	}{
		{name: "F1", want: keys.Key{ScanCode: keys.F1}},
		{name: "F12", want: keys.Key{ScanCode: keys.F12}},
		{name: "F24", want: keys.Key{ScanCode: keys.F24}},
		{name: "backspace", want: keys.Key{ScanCode: keys.Backspace}},
		{name: "lshift", want: keys.Key{ScanCode: keys.LeftShift}},
		{name: "rshift", want: keys.Key{ScanCode: keys.RightShift}},
		{name: "lctrl", want: keys.Key{ScanCode: keys.LeftCtrl}},
		{name: "rctrl", want: keys.Key{ScanCode: keys.RightCtrl, Extended: true}},
		{name: "leftshift", want: keys.Key{ScanCode: keys.LeftShift}},
		{name: "rightctrl", want: keys.Key{ScanCode: keys.RightCtrl, Extended: true}},
		{name: "arrowup", want: keys.Key{ScanCode: keys.ArrowUp, Extended: true}},
		{name: "lbrc", want: keys.Key{ScanCode: keys.LeftBracket}},
		{name: "lbracket", want: keys.Key{ScanCode: keys.LeftBracket}},
		{name: "rbrc", want: keys.Key{ScanCode: keys.RightBracket}},
		{name: "rbracket", want: keys.Key{ScanCode: keys.RightBracket}},
		{name: "grave", want: keys.Key{ScanCode: keys.Grave}},
		{name: "home", want: keys.Key{ScanCode: keys.Home, Extended: true}},
		{name: "PAGEUP", want: keys.Key{ScanCode: keys.PageUp, Extended: true}},
		{name: "printscreen", want: keys.Key{ScanCode: keys.PrintScreen, Extended: true}},
		{name: "pagedown", want: keys.Key{ScanCode: keys.PageDown, Extended: true}},
		{name: "delete", want: keys.Key{ScanCode: keys.Delete, Extended: true}},
		{name: "numpad5", want: keys.Key{ScanCode: keys.Numpad5}},
		{name: "numpadplus", want: keys.Key{ScanCode: keys.NumpadAdd}},
		{name: "numpaddivide", want: keys.Key{ScanCode: keys.Slash, Extended: true}},
		{name: "kp*", want: keys.Key{ScanCode: keys.NumpadMultiply}},
		{name: "numpad/", want: keys.Key{ScanCode: keys.Slash, Extended: true}},
		{name: "hiragana", want: keys.Key{ScanCode: keys.Kana}},
		{name: "convert", want: keys.Key{ScanCode: keys.Henkan}},
		{name: "nonconvert", want: keys.Key{ScanCode: keys.Muhenkan}},
		{name: "lang1", want: keys.Key{ScanCode: keys.Hangul}},
		{name: "lang2", want: keys.Key{ScanCode: keys.Hanja}},
		{name: "intlyen", want: keys.Key{ScanCode: keys.Yen}},
		{name: "iso", want: keys.Key{ScanCode: keys.IntlBackslash}},
		{name: "pause", want: keys.Key{VirtualKeyCode: keys.VirtualKeyPause}},
		{name: "break", want: keys.Key{VirtualKeyCode: keys.VirtualKeyCancel}},
		{name: "browserback", want: keys.Key{VirtualKeyCode: keys.VirtualKeyBrowserBack}},
		{name: "browser-forward", want: keys.Key{VirtualKeyCode: keys.VirtualKeyBrowserForward}},
		{name: "mute", want: keys.Key{VirtualKeyCode: keys.VirtualKeyVolumeMute}},
		{name: "volumeup", want: keys.Key{VirtualKeyCode: keys.VirtualKeyVolumeUp}},
		{name: "mediaplaypause", want: keys.Key{VirtualKeyCode: keys.VirtualKeyMediaPlayPause}},
		{name: "playpause", want: keys.Key{VirtualKeyCode: keys.VirtualKeyMediaPlayPause}},
		{name: "←", want: keys.Key{ScanCode: keys.ArrowLeft, Extended: true}},
		{name: "↑", want: keys.Key{ScanCode: keys.ArrowUp, Extended: true}},
		{name: "→", want: keys.Key{ScanCode: keys.ArrowRight, Extended: true}},
		{name: "↓", want: keys.Key{ScanCode: keys.ArrowDown, Extended: true}},
		{name: "⏎", want: keys.Key{ScanCode: keys.Enter}},
		{name: "↵", want: keys.Key{ScanCode: keys.Enter}},
		{name: "↩", want: keys.Key{ScanCode: keys.Enter}},
		{name: "↩\uFE0E", want: keys.Key{ScanCode: keys.Enter}},
		{name: "⌤", want: keys.Key{ScanCode: keys.Enter, Extended: true}},
		{name: "⌅", want: keys.Key{ScanCode: keys.Enter, Extended: true}},
		{name: "⌫", want: keys.Key{ScanCode: keys.Backspace}},
		{name: "⌦", want: keys.Key{ScanCode: keys.Delete, Extended: true}},
		{name: "⇥", want: keys.Key{ScanCode: keys.Tab}},
		{name: "↹", want: keys.Key{ScanCode: keys.Tab}},
		{name: "⎋", want: keys.Key{ScanCode: keys.Escape}},
		{name: "␣", want: keys.Key{ScanCode: keys.Space}},
		{name: "␠", want: keys.Key{ScanCode: keys.Space}},
		{name: "⇪", want: keys.Key{ScanCode: keys.CapsLock}},
		{name: "⇧", want: keys.Key{ScanCode: keys.LeftShift}},
		{name: "⌃", want: keys.Key{ScanCode: keys.LeftCtrl}},
		{name: "⌃\uFE0F", want: keys.Key{ScanCode: keys.LeftCtrl}},
		{name: "⌥", want: keys.Key{ScanCode: keys.LeftAlt}},
		{name: "⌘", want: keys.Key{ScanCode: keys.LeftWin, Extended: true}},
		{name: "⊞", want: keys.Key{ScanCode: keys.LeftWin, Extended: true}},
		{name: "❖", want: keys.Key{ScanCode: keys.LeftWin, Extended: true}},
		{name: "↖", want: keys.Key{ScanCode: keys.Home, Extended: true}},
		{name: "⇱", want: keys.Key{ScanCode: keys.Home, Extended: true}},
		{name: "⤒", want: keys.Key{ScanCode: keys.Home, Extended: true}},
		{name: "↘", want: keys.Key{ScanCode: keys.End, Extended: true}},
		{name: "⇲", want: keys.Key{ScanCode: keys.End, Extended: true}},
		{name: "⤓", want: keys.Key{ScanCode: keys.End, Extended: true}},
		{name: "⇞", want: keys.Key{ScanCode: keys.PageUp, Extended: true}},
		{name: "⇟", want: keys.Key{ScanCode: keys.PageDown, Extended: true}},
		{name: "⎀", want: keys.Key{ScanCode: keys.Insert, Extended: true}},
		{name: "⇭", want: keys.Key{ScanCode: keys.NumLock}},
		{name: "⇳", want: keys.Key{ScanCode: keys.ScrollLock}},
		{name: "⎙", want: keys.Key{ScanCode: keys.PrintScreen, Extended: true}},
		{name: "☰", want: keys.Key{ScanCode: keys.Menu, Extended: true}},
		{name: "⏻", want: keys.Key{ScanCode: keys.Power, Extended: true}},
		{name: "⏾", want: keys.Key{ScanCode: keys.Sleep, Extended: true}},
		{name: "¥", want: keys.Key{ScanCode: keys.Yen}},
		{name: "⌧", want: keys.Key{VirtualKeyCode: keys.VirtualKeyClear}},
		{name: "⏸", want: keys.Key{VirtualKeyCode: keys.VirtualKeyPause}},
		{name: "🔇", want: keys.Key{VirtualKeyCode: keys.VirtualKeyVolumeMute}},
		{name: "🔉", want: keys.Key{VirtualKeyCode: keys.VirtualKeyVolumeDown}},
		{name: "🔊", want: keys.Key{VirtualKeyCode: keys.VirtualKeyVolumeUp}},
		{name: "⏭", want: keys.Key{VirtualKeyCode: keys.VirtualKeyMediaNext}},
		{name: "⏮", want: keys.Key{VirtualKeyCode: keys.VirtualKeyMediaPrevious}},
		{name: "⏹", want: keys.Key{VirtualKeyCode: keys.VirtualKeyMediaStop}},
		{name: "⏯", want: keys.Key{VirtualKeyCode: keys.VirtualKeyMediaPlayPause}},
		{name: "⏯\uFE0F", want: keys.Key{VirtualKeyCode: keys.VirtualKeyMediaPlayPause}},
		{name: "mouseleft", want: keys.Key{VirtualKeyCode: keys.VirtualKeyMouseLeft}},
		{name: "lmb", want: keys.Key{VirtualKeyCode: keys.VirtualKeyMouseLeft}},
		{name: "mouseright", want: keys.Key{VirtualKeyCode: keys.VirtualKeyMouseRight}},
		{name: "rclick", want: keys.Key{VirtualKeyCode: keys.VirtualKeyMouseRight}},
		{name: "mousemiddle", want: keys.Key{VirtualKeyCode: keys.VirtualKeyMouseMiddle}},
		{name: "mmb", want: keys.Key{VirtualKeyCode: keys.VirtualKeyMouseMiddle}},
		{name: "mouseback", want: keys.Key{VirtualKeyCode: keys.VirtualKeyMouseBack}},
		{name: "xbutton1", want: keys.Key{VirtualKeyCode: keys.VirtualKeyMouseBack}},
		{name: "mouseforward", want: keys.Key{VirtualKeyCode: keys.VirtualKeyMouseForward}},
		{name: "xbtn2", want: keys.Key{VirtualKeyCode: keys.VirtualKeyMouseForward}},
		{name: "wheelup", want: keys.Key{Wheel: keys.WheelUp}},
		{name: "mwu", want: keys.Key{Wheel: keys.WheelUp}},
		{name: "wheeldown", want: keys.Key{Wheel: keys.WheelDown}},
		{name: "scrolldown", want: keys.Key{Wheel: keys.WheelDown}},
		{name: "wheelleft", want: keys.Key{Wheel: keys.WheelLeft}},
		{name: "mwl", want: keys.Key{Wheel: keys.WheelLeft}},
		{name: "wheelright", want: keys.Key{Wheel: keys.WheelRight}},
		{name: "mouse-wheel-right", want: keys.Key{Wheel: keys.WheelRight}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, ok := keys.Lookup(test.name)
			if !ok || got != test.want {
				t.Fatalf("Lookup(%q) = (%#v, %t), want (%#v, true)", test.name, got, ok, test.want)
			}
		})
	}
}

func TestNew(t *testing.T) {
	tests := []struct {
		name       string
		virtualKey uint16
		scanCode   uint16
		extended   bool
		want       keys.Key
	}{
		{
			name:       "pause",
			virtualKey: keys.VirtualKeyPause,
			scanCode:   0x45,
			want:       keys.Key{VirtualKeyCode: keys.VirtualKeyPause},
		},
		{
			name:       "ordinary key",
			virtualKey: 0x41,
			scanCode:   keys.A,
			want:       keys.Key{ScanCode: keys.A},
		},
		{
			name:       "extended key",
			virtualKey: 0x25,
			scanCode:   keys.ArrowLeft,
			extended:   true,
			want:       keys.Key{ScanCode: keys.ArrowLeft, Extended: true},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := keys.New(test.virtualKey, test.scanCode, test.extended); got != test.want {
				t.Errorf("New(%#x, %#x, %t) = %#v, want %#v",
					test.virtualKey, test.scanCode, test.extended, got, test.want)
			}
		})
	}
}

func TestNameNamedKeys(t *testing.T) {
	tests := []struct {
		key  keys.Key
		want string
	}{
		{key: keys.Key{ScanCode: keys.F1}, want: "f1"},
		{key: keys.Key{ScanCode: keys.F24}, want: "f24"},
		{key: keys.Key{ScanCode: keys.NumLock}, want: "numlock"},
		{key: keys.Key{ScanCode: keys.NumpadMultiply}, want: "kp*"},
		{key: keys.Key{ScanCode: keys.RightShift}, want: "rshift"},
		{key: keys.Key{ScanCode: keys.Home, Extended: true}, want: "home"},
		{key: keys.Key{ScanCode: keys.PageDown, Extended: true}, want: "pgdn"},
		{key: keys.Key{ScanCode: keys.Delete, Extended: true}, want: "del"},
		{key: keys.Key{ScanCode: keys.Enter, Extended: true}, want: "kpenter"},
		{key: keys.Key{VirtualKeyCode: keys.VirtualKeyPause}, want: "pause"},
		{key: keys.Key{VirtualKeyCode: keys.VirtualKeyMediaPlayPause}, want: "mediaplaypause"},
		{key: keys.Key{VirtualKeyCode: keys.VirtualKeyMouseLeft}, want: "mouseleft"},
		{key: keys.Key{VirtualKeyCode: keys.VirtualKeyMouseRight}, want: "mouseright"},
		{key: keys.Key{VirtualKeyCode: keys.VirtualKeyMouseMiddle}, want: "mousemiddle"},
		{key: keys.Key{VirtualKeyCode: keys.VirtualKeyMouseBack}, want: "mouseback"},
		{key: keys.Key{VirtualKeyCode: keys.VirtualKeyMouseForward}, want: "mouseforward"},
		{key: keys.Key{Wheel: keys.WheelUp}, want: "wheelup"},
		{key: keys.Key{Wheel: keys.WheelDown}, want: "wheeldown"},
		{key: keys.Key{Wheel: keys.WheelLeft}, want: "wheelleft"},
		{key: keys.Key{Wheel: keys.WheelRight}, want: "wheelright"},
	}
	for _, test := range tests {
		if got := keys.Name(test.key); got != test.want {
			t.Errorf("Name(%#v) = %q, want %q", test.key, got, test.want)
		}
	}
}

func TestNameUnknownKey(t *testing.T) {
	if got := keys.Name(keys.Key{ScanCode: 0x99}); got != "0x99" {
		t.Errorf("Name(0x99) = %q, want %q", got, "0x99")
	}
	if got := keys.Name(keys.Key{VirtualKeyCode: 0x99}); got != "0xVK99" {
		t.Errorf("Name(VK 0x99) = %q, want %q", got, "0xVK99")
	}
}

func TestNewChord(t *testing.T) {
	t.Parallel()

	a := keys.Key{ScanCode: keys.A}
	if got := keys.NewChord(a); got != (keys.Chord{Key: a}) {
		t.Errorf("NewChord(a) = %#v, want unmodified a", got)
	}
	if got := keys.NewChord(a, keys.ModLeftCtrl); got != (keys.Chord{Modifiers: keys.ModLeftCtrl, Key: a}) {
		t.Errorf("NewChord(a, ModLeftCtrl) = %#v", got)
	}
	if got := keys.NewChord(a, keys.ModLeftCtrl, keys.ModLeftShift); got != (keys.Chord{Modifiers: keys.ModLeftCtrl | keys.ModLeftShift, Key: a}) {
		t.Errorf("NewChord(a, variadic) = %#v", got)
	}
	if got := keys.NewChord(a, keys.ModLeftCtrl|keys.ModLeftAlt); got != (keys.Chord{Modifiers: keys.ModLeftCtrl | keys.ModLeftAlt, Key: a}) {
		t.Errorf("NewChord(a, bitmask) = %#v", got)
	}
}

func TestLookupChord(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		want   keys.Chord
		wantOK bool
	}{
		{name: "a", want: keys.NewChord(keys.Key{ScanCode: keys.A}), wantOK: true},
		{name: "A", want: keys.NewChord(keys.Key{ScanCode: keys.A}, keys.ModShift), wantOK: true},
		{name: "Z", want: keys.NewChord(keys.Key{ScanCode: keys.Z}, keys.ModShift), wantOK: true},
		{name: "Esc", want: keys.NewChord(keys.Key{ScanCode: keys.Escape}), wantOK: true},
		{name: "ESC", want: keys.NewChord(keys.Key{ScanCode: keys.Escape}), wantOK: true},
		{name: "C-a"},
		{name: ""},
		{name: "unknown"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := keys.LookupChord(tc.name)
			if ok != tc.wantOK || got != tc.want {
				t.Errorf("LookupChord(%q) = (%#v, %t), want (%#v, %t)", tc.name, got, ok, tc.want, tc.wantOK)
			}
		})
	}
}

func TestParseChordValid(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		want keys.Chord
	}{
		{name: "a", want: keys.NewChord(keys.Key{ScanCode: keys.A})},
		{name: "-", want: keys.NewChord(keys.Key{ScanCode: keys.Minus})},
		{name: "+", want: keys.NewChord(keys.Key{ScanCode: keys.Equal}, keys.ModShift)},
		{name: "C-!", want: keys.NewChord(keys.Key{ScanCode: keys.Digit1}, keys.ModCtrl, keys.ModShift)},
		{name: "kp+", want: keys.NewChord(keys.Key{ScanCode: keys.NumpadAdd})},
		{name: "kp-", want: keys.NewChord(keys.Key{ScanCode: keys.NumpadSubtract})},
		{name: "volume-up", want: keys.NewChord(keys.Key{VirtualKeyCode: keys.VirtualKeyVolumeUp})},
		{name: "ctrl", want: keys.NewChord(keys.Key{ScanCode: keys.LeftCtrl})},
		{name: "rctl", want: keys.NewChord(keys.Key{ScanCode: keys.RightCtrl, Extended: true})},
		{name: "C-1", want: keys.NewChord(keys.Key{ScanCode: keys.Digit1}, keys.ModCtrl)},
		{name: "c-a", want: keys.NewChord(keys.Key{ScanCode: keys.A}, keys.ModCtrl)},
		{name: "ctrl+2", want: keys.NewChord(keys.Key{ScanCode: keys.Digit2}, keys.ModCtrl)},
		{name: "C-S-a", want: keys.NewChord(keys.Key{ScanCode: keys.A}, keys.ModCtrl, keys.ModShift)},
		{name: "S-C-a", want: keys.NewChord(keys.Key{ScanCode: keys.A}, keys.ModCtrl, keys.ModShift)},
		{name: "M-2", want: keys.NewChord(keys.Key{ScanCode: keys.Digit2}, keys.ModAlt)},
		{name: "W-tab", want: keys.NewChord(keys.Key{ScanCode: keys.Tab}, keys.ModWin)},
		{name: "win+a", want: keys.NewChord(keys.Key{ScanCode: keys.A}, keys.ModWin)},
		{name: "super+a", want: keys.NewChord(keys.Key{ScanCode: keys.A}, keys.ModWin)},
		{name: "meta+a", want: keys.NewChord(keys.Key{ScanCode: keys.A}, keys.ModWin)},
		{name: "lctrl+a", want: keys.NewChord(keys.Key{ScanCode: keys.A}, keys.ModLeftCtrl)},
		{name: "lwin+a", want: keys.NewChord(keys.Key{ScanCode: keys.A}, keys.ModLeftWin)},
		{name: "LC-a", want: keys.NewChord(keys.Key{ScanCode: keys.A}, keys.ModLeftCtrl)},
		{name: "RC-a", want: keys.NewChord(keys.Key{ScanCode: keys.A}, keys.ModRightCtrl)},
		{name: "LS-a", want: keys.NewChord(keys.Key{ScanCode: keys.A}, keys.ModLeftShift)},
		{name: "RS-a", want: keys.NewChord(keys.Key{ScanCode: keys.A}, keys.ModRightShift)},
		{name: "LM-a", want: keys.NewChord(keys.Key{ScanCode: keys.A}, keys.ModLeftAlt)},
		{name: "RM-a", want: keys.NewChord(keys.Key{ScanCode: keys.A}, keys.ModRightAlt)},
		{name: "LW-a", want: keys.NewChord(keys.Key{ScanCode: keys.A}, keys.ModLeftWin)},
		{name: "RW-a", want: keys.NewChord(keys.Key{ScanCode: keys.A}, keys.ModRightWin)},
		{name: "lc+rw+a", want: keys.NewChord(keys.Key{ScanCode: keys.A}, keys.ModLeftCtrl, keys.ModRightWin)},
		{name: "LC-RC-a", want: keys.NewChord(keys.Key{ScanCode: keys.A}, keys.ModLeftCtrl, keys.ModRightCtrl)},
		{name: "rc-rs-a", want: keys.NewChord(keys.Key{ScanCode: keys.A}, keys.ModRightCtrl, keys.ModRightShift)},
		{name: "rctrl+rshift+a", want: keys.NewChord(keys.Key{ScanCode: keys.A}, keys.ModRightCtrl, keys.ModRightShift)},
		{name: "Ctrl-Alt+Delete", want: keys.NewChord(keys.Key{ScanCode: keys.Delete, Extended: true}, keys.ModCtrl, keys.ModAlt)},
		{name: "C--", want: keys.NewChord(keys.Key{ScanCode: keys.Minus}, keys.ModCtrl)},
		{name: "C-kp+", want: keys.NewChord(keys.Key{ScanCode: keys.NumpadAdd}, keys.ModCtrl)},
		{name: "C-volume-up", want: keys.NewChord(keys.Key{VirtualKeyCode: keys.VirtualKeyVolumeUp}, keys.ModCtrl)},
		{name: "C-alt", want: keys.NewChord(keys.Key{ScanCode: keys.LeftAlt}, keys.ModCtrl)},
		{name: "S-ctrl", want: keys.NewChord(keys.Key{ScanCode: keys.LeftCtrl}, keys.ModShift)},
		{name: "LC-rctl", want: keys.NewChord(keys.Key{ScanCode: keys.RightCtrl, Extended: true}, keys.ModLeftCtrl)},
		{name: "RC-ctrl", want: keys.NewChord(keys.Key{ScanCode: keys.LeftCtrl}, keys.ModRightCtrl)},
		{name: "A", want: keys.NewChord(keys.Key{ScanCode: keys.A}, keys.ModShift)},
		{name: "Z", want: keys.NewChord(keys.Key{ScanCode: keys.Z}, keys.ModShift)},
		{name: "C-A", want: keys.NewChord(keys.Key{ScanCode: keys.A}, keys.ModCtrl, keys.ModShift)},
		{name: "S-A", want: keys.NewChord(keys.Key{ScanCode: keys.A}, keys.ModShift)},
		{name: "LS-A", want: keys.NewChord(keys.Key{ScanCode: keys.A}, keys.ModLeftShift)},
		{name: "RS-A", want: keys.NewChord(keys.Key{ScanCode: keys.A}, keys.ModRightShift)},
		{name: "C-S-A", want: keys.NewChord(keys.Key{ScanCode: keys.A}, keys.ModCtrl, keys.ModShift)},
		{name: "ctrl+A", want: keys.NewChord(keys.Key{ScanCode: keys.A}, keys.ModCtrl, keys.ModShift)},
		{name: "shift+A", want: keys.NewChord(keys.Key{ScanCode: keys.A}, keys.ModShift)},
		{name: "lshift+A", want: keys.NewChord(keys.Key{ScanCode: keys.A}, keys.ModLeftShift)},
		{name: "rshift+A", want: keys.NewChord(keys.Key{ScanCode: keys.A}, keys.ModRightShift)},
		{name: "LS-RS-A", want: keys.NewChord(keys.Key{ScanCode: keys.A}, keys.ModLeftShift, keys.ModRightShift)},
		{name: "⌃", want: keys.NewChord(keys.Key{ScanCode: keys.LeftCtrl})},
		{name: "⌃a", want: keys.NewChord(keys.Key{ScanCode: keys.A}, keys.ModCtrl)},
		{name: "⌘c", want: keys.NewChord(keys.Key{ScanCode: keys.C}, keys.ModWin)},
		{name: "⊞e", want: keys.NewChord(keys.Key{ScanCode: keys.E}, keys.ModWin)},
		{name: "❖r", want: keys.NewChord(keys.Key{ScanCode: keys.R}, keys.ModWin)},
		{name: "⌃⇧a", want: keys.NewChord(keys.Key{ScanCode: keys.A}, keys.ModCtrl, keys.ModShift)},
		{name: "⌃⇧⌥⌘a", want: keys.NewChord(keys.Key{ScanCode: keys.A}, keys.ModCtrl, keys.ModShift, keys.ModAlt, keys.ModWin)},
		{name: "⌃-a", want: keys.NewChord(keys.Key{ScanCode: keys.A}, keys.ModCtrl)},
		{name: "⌘+c", want: keys.NewChord(keys.Key{ScanCode: keys.C}, keys.ModWin)},
		{name: "⌃⇧-a", want: keys.NewChord(keys.Key{ScanCode: keys.A}, keys.ModCtrl, keys.ModShift)},
		{name: "C-⇧a", want: keys.NewChord(keys.Key{ScanCode: keys.A}, keys.ModCtrl, keys.ModShift)},
		{name: "⌃←", want: keys.NewChord(keys.Key{ScanCode: keys.ArrowLeft, Extended: true}, keys.ModCtrl)},
		{name: "⌃A", want: keys.NewChord(keys.Key{ScanCode: keys.A}, keys.ModCtrl, keys.ModShift)},
		{name: "⇧A", want: keys.NewChord(keys.Key{ScanCode: keys.A}, keys.ModShift)},
		{name: "⌃!", want: keys.NewChord(keys.Key{ScanCode: keys.Digit1}, keys.ModCtrl, keys.ModShift)},
		{name: "⌃--", want: keys.NewChord(keys.Key{ScanCode: keys.Minus}, keys.ModCtrl)},
		{name: "⌃-+", want: keys.NewChord(keys.Key{ScanCode: keys.Equal}, keys.ModCtrl, keys.ModShift)},
		{name: "⌃{", want: keys.NewChord(keys.Key{ScanCode: keys.LeftBracket}, keys.ModCtrl, keys.ModShift)},
		{name: "⌃\uFE0Fa", want: keys.NewChord(keys.Key{ScanCode: keys.A}, keys.ModCtrl)},
		{name: "⌃⏯\uFE0F", want: keys.NewChord(keys.Key{VirtualKeyCode: keys.VirtualKeyMediaPlayPause}, keys.ModCtrl)},
		{name: "mouse-left", want: keys.NewChord(keys.Key{VirtualKeyCode: keys.VirtualKeyMouseLeft})},
		{name: "C-mouse-left", want: keys.NewChord(keys.Key{VirtualKeyCode: keys.VirtualKeyMouseLeft}, keys.ModCtrl)},
		{name: "C-lmb", want: keys.NewChord(keys.Key{VirtualKeyCode: keys.VirtualKeyMouseLeft}, keys.ModCtrl)},
		{name: "wheel-up", want: keys.NewChord(keys.Key{Wheel: keys.WheelUp})},
		{name: "C-wheel-up", want: keys.NewChord(keys.Key{Wheel: keys.WheelUp}, keys.ModCtrl)},
		{name: "C-mwd", want: keys.NewChord(keys.Key{Wheel: keys.WheelDown}, keys.ModCtrl)},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := keys.ParseChord(tc.name)
			if err != nil {
				t.Fatalf("ParseChord(%q) error = %v", tc.name, err)
			}
			if got != tc.want {
				t.Errorf("ParseChord(%q) = %#v, want %#v", tc.name, got, tc.want)
			}
		})
	}
}

func TestParseChordErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		wantErr error
	}{
		{name: "", wantErr: keys.ErrInvalidChord},
		{name: "unknown", wantErr: keys.ErrInvalidChord},
		{name: "X-a", wantErr: keys.ErrInvalidChord},
		{name: "foo-a", wantErr: keys.ErrInvalidChord},
		{name: "C-", wantErr: keys.ErrInvalidChord},
		{name: "ctrl+", wantErr: keys.ErrInvalidChord},
		{name: "-a", wantErr: keys.ErrInvalidChord},
		{name: "C-unknown", wantErr: keys.ErrInvalidChord},
		{name: "C-C-a", wantErr: keys.ErrDuplicateModifier},
		{name: "C-LC-a", wantErr: keys.ErrDuplicateModifier},
		{name: "LC-C-a", wantErr: keys.ErrDuplicateModifier},
		{name: "C-RC-a", wantErr: keys.ErrDuplicateModifier},
		{name: "RC-C-a", wantErr: keys.ErrDuplicateModifier},
		{name: "C-ctrl-a", wantErr: keys.ErrDuplicateModifier},
		{name: "C-ctrl", wantErr: keys.ErrSelfModifyingChord},
		{name: "C-rctl", wantErr: keys.ErrSelfModifyingChord},
		{name: "rctrl+rctl", wantErr: keys.ErrSelfModifyingChord},
		{name: "RC-rctl", wantErr: keys.ErrSelfModifyingChord},
		{name: "S-S-A", wantErr: keys.ErrDuplicateModifier},
		{name: "S-LS-A", wantErr: keys.ErrDuplicateModifier},
		{name: "A-b", wantErr: keys.ErrInvalidChord},
		{name: "⌃-", wantErr: keys.ErrInvalidChord},
		{name: "⌃+", wantErr: keys.ErrInvalidChord},
		{name: "⌃⇧-", wantErr: keys.ErrInvalidChord},
		{name: "⌃⌃a", wantErr: keys.ErrDuplicateModifier},
		{name: "⌃-⌃a", wantErr: keys.ErrDuplicateModifier},
		{name: "C-⌃a", wantErr: keys.ErrDuplicateModifier},
		{name: "⌘⊞a", wantErr: keys.ErrDuplicateModifier},
		{name: "⌃⌃", wantErr: keys.ErrSelfModifyingChord},
		{name: "C-⌃", wantErr: keys.ErrSelfModifyingChord},
		{name: "⌃unknown", wantErr: keys.ErrInvalidChord},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := keys.ParseChord(tc.name)
			if !errors.Is(err, tc.wantErr) {
				t.Errorf("ParseChord(%q) error = %v, want %v", tc.name, err, tc.wantErr)
			}
		})
	}
}

func TestParseShiftValid(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		want keys.Chord
	}{
		{name: "ctrl", want: keys.Chord{Modifiers: keys.ModCtrl}},
		{name: "CTRL", want: keys.Chord{Modifiers: keys.ModCtrl}},
		{name: "shift", want: keys.Chord{Modifiers: keys.ModShift}},
		{name: "alt", want: keys.Chord{Modifiers: keys.ModAlt}},
		{name: "win", want: keys.Chord{Modifiers: keys.ModWin}},
		{name: "windows", want: keys.Chord{Modifiers: keys.ModWin}},
		{name: "super", want: keys.Chord{Modifiers: keys.ModWin}},
		{name: "meta", want: keys.Chord{Modifiers: keys.ModWin}},
		{name: "met", want: keys.Chord{Modifiers: keys.ModWin}},
		{name: "lctl", want: keys.Chord{Modifiers: keys.ModLeftCtrl}},
		{name: "lctrl", want: keys.Chord{Modifiers: keys.ModLeftCtrl}},
		{name: "rctl", want: keys.Chord{Modifiers: keys.ModRightCtrl}},
		{name: "lsft", want: keys.Chord{Modifiers: keys.ModLeftShift}},
		{name: "rsft", want: keys.Chord{Modifiers: keys.ModRightShift}},
		{name: "lalt", want: keys.Chord{Modifiers: keys.ModLeftAlt}},
		{name: "ralt", want: keys.Chord{Modifiers: keys.ModRightAlt}},
		{name: "lmet", want: keys.Chord{Modifiers: keys.ModLeftWin}},
		{name: "lwin", want: keys.Chord{Modifiers: keys.ModLeftWin}},
		{name: "rmet", want: keys.Chord{Modifiers: keys.ModRightWin}},
		{name: "0", want: keys.NewChord(keys.Key{ScanCode: keys.Digit0})},
		{name: "c", want: keys.NewChord(keys.Key{ScanCode: keys.C})},
		{name: "C", want: keys.NewChord(keys.Key{ScanCode: keys.C})},
		{name: "s", want: keys.NewChord(keys.Key{ScanCode: keys.S})},
		{name: "m", want: keys.NewChord(keys.Key{ScanCode: keys.M})},
		{name: "w", want: keys.NewChord(keys.Key{ScanCode: keys.W})},
		{name: "-", want: keys.NewChord(keys.Key{ScanCode: keys.Minus})},
		{name: "kp-", want: keys.NewChord(keys.Key{ScanCode: keys.NumpadSubtract})},
		{name: "kp+", want: keys.NewChord(keys.Key{ScanCode: keys.NumpadAdd})},
		{name: "volume-up", want: keys.NewChord(keys.Key{VirtualKeyCode: keys.VirtualKeyVolumeUp})},
		{name: "ctrl-shift", want: keys.Chord{Modifiers: keys.ModCtrl | keys.ModShift}},
		{name: "ctrl+shift", want: keys.Chord{Modifiers: keys.ModCtrl | keys.ModShift}},
		{name: "lctl-rctl", want: keys.Chord{Modifiers: keys.ModLeftCtrl | keys.ModRightCtrl}},
		{name: "ctrl-lalt-rwin", want: keys.Chord{Modifiers: keys.ModCtrl | keys.ModLeftAlt | keys.ModRightWin}},
		{name: "ctrl-0", want: keys.NewChord(keys.Key{ScanCode: keys.Digit0}, keys.ModCtrl)},
		{name: "ctrl+shift+0", want: keys.NewChord(keys.Key{ScanCode: keys.Digit0}, keys.ModCtrl, keys.ModShift)},
		{name: "ctrl--", want: keys.NewChord(keys.Key{ScanCode: keys.Minus}, keys.ModCtrl)},
		{name: "ctrl-volume-up", want: keys.NewChord(keys.Key{VirtualKeyCode: keys.VirtualKeyVolumeUp}, keys.ModCtrl)},
		{name: "ctrl-shift-media-play-pause", want: keys.NewChord(keys.Key{VirtualKeyCode: keys.VirtualKeyMediaPlayPause}, keys.ModCtrl, keys.ModShift)},
		{name: "⌃", want: keys.Chord{Modifiers: keys.ModCtrl}},
		{name: "⌃⇧", want: keys.Chord{Modifiers: keys.ModCtrl | keys.ModShift}},
		{name: "⌃-⇧", want: keys.Chord{Modifiers: keys.ModCtrl | keys.ModShift}},
		{name: "⌃0", want: keys.NewChord(keys.Key{ScanCode: keys.Digit0}, keys.ModCtrl)},
		{name: "⌃⇧0", want: keys.NewChord(keys.Key{ScanCode: keys.Digit0}, keys.ModCtrl, keys.ModShift)},
		{name: "←", want: keys.NewChord(keys.Key{ScanCode: keys.ArrowLeft, Extended: true})},
		{name: "⌃\uFE0F⇧", want: keys.Chord{Modifiers: keys.ModCtrl | keys.ModShift}},
		{name: "mouseback", want: keys.NewChord(keys.Key{VirtualKeyCode: keys.VirtualKeyMouseBack})},
		{name: "ctrl-mouse-back", want: keys.NewChord(keys.Key{VirtualKeyCode: keys.VirtualKeyMouseBack}, keys.ModCtrl)},
		{name: "wheelup", want: keys.NewChord(keys.Key{Wheel: keys.WheelUp})},
		{name: "ctrl-wheel-up", want: keys.NewChord(keys.Key{Wheel: keys.WheelUp}, keys.ModCtrl)},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := keys.ParseShift(tc.name)
			if err != nil {
				t.Fatalf("ParseShift(%q) error = %v", tc.name, err)
			}
			if got != tc.want {
				t.Errorf("ParseShift(%q) = %#v, want %#v", tc.name, got, tc.want)
			}
		})
	}
}

func TestParseShiftErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		wantErr error
	}{
		{name: "", wantErr: keys.ErrInvalidChord},
		{name: "unknown", wantErr: keys.ErrInvalidChord},
		{name: "ctrl-", wantErr: keys.ErrInvalidChord},
		{name: "+ctrl", wantErr: keys.ErrInvalidChord},
		{name: "a-b", wantErr: keys.ErrInvalidChord},
		{name: "c-0", wantErr: keys.ErrInvalidChord},
		{name: "ctrl-unknown", wantErr: keys.ErrInvalidChord},
		{name: "ctrl-shift-unknown", wantErr: keys.ErrInvalidChord},
		{name: "ctrl-ctrl", wantErr: keys.ErrDuplicateModifier},
		{name: "ctrl-lctl", wantErr: keys.ErrDuplicateModifier},
		{name: "lctl-ctrl", wantErr: keys.ErrDuplicateModifier},
		{name: "ctrl-ctrl-0", wantErr: keys.ErrDuplicateModifier},
		{name: "ctrl-lctl-0", wantErr: keys.ErrDuplicateModifier},
		{name: "⌃-", wantErr: keys.ErrInvalidChord},
		{name: "⌃+", wantErr: keys.ErrInvalidChord},
		{name: "⌃⌃", wantErr: keys.ErrDuplicateModifier},
		{name: "⌃-ctrl", wantErr: keys.ErrDuplicateModifier},
		{name: "⌃unknown", wantErr: keys.ErrInvalidChord},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := keys.ParseShift(tc.name)
			if !errors.Is(err, tc.wantErr) {
				t.Errorf("ParseShift(%q) error = %v, want %v", tc.name, err, tc.wantErr)
			}
		})
	}
}

func TestLookupShiftedChord(t *testing.T) {
	for _, tc := range []struct {
		name string
		base uint16
	}{
		{name: "+", base: keys.Equal},
		{name: "{", base: keys.LeftBracket},
		{name: "lbrace", base: keys.LeftBracket},
	} {
		t.Run(tc.name, func(t *testing.T) {
			want := keys.Chord{Key: keys.Key{ScanCode: tc.base}, Modifiers: keys.ModShift}
			if got, ok := keys.LookupShiftedChord(tc.name); !ok || got != want {
				t.Errorf("LookupShiftedChord(%q) = (%v, %t), want (%v, true)", tc.name, got, ok, want)
			}
		})
	}
	if _, ok := keys.LookupShiftedChord("a"); ok {
		t.Error("LookupShiftedChord accepted an unshifted key")
	}
}

func TestModifierKeyAndModifierOf(t *testing.T) {
	ctrl, ok := keys.Lookup("leftctrl")
	if !ok {
		t.Fatal("Lookup could not find left Ctrl")
	}
	if got, ok := keys.ModifierKey(keys.ModLeftCtrl); !ok || got != ctrl {
		t.Errorf("ModifierKey(ModLeftCtrl) = (%v, %t), want (%v, true)", got, ok, ctrl)
	}
	if got, ok := keys.ModifierOf(ctrl); !ok || got != keys.ModLeftCtrl {
		t.Errorf("ModifierOf(%v) = (%v, %t), want (%v, true)", ctrl, got, ok, keys.ModLeftCtrl)
	}
}

func TestIsMouse(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		key  keys.Key
		want bool
	}{
		{name: "mouseleft", key: keys.Key{VirtualKeyCode: keys.VirtualKeyMouseLeft}, want: true},
		{name: "mouseright", key: keys.Key{VirtualKeyCode: keys.VirtualKeyMouseRight}, want: true},
		{name: "mousemiddle", key: keys.Key{VirtualKeyCode: keys.VirtualKeyMouseMiddle}, want: true},
		{name: "mouseback", key: keys.Key{VirtualKeyCode: keys.VirtualKeyMouseBack}, want: true},
		{name: "mouseforward", key: keys.Key{VirtualKeyCode: keys.VirtualKeyMouseForward}, want: true},
		{name: "wheelup", key: keys.Key{Wheel: keys.WheelUp}, want: true},
		{name: "wheeldown", key: keys.Key{Wheel: keys.WheelDown}, want: true},
		{name: "wheelleft", key: keys.Key{Wheel: keys.WheelLeft}, want: true},
		{name: "wheelright", key: keys.Key{Wheel: keys.WheelRight}, want: true},
		{name: "scan code", key: keys.Key{ScanCode: keys.A}, want: false},
		{name: "extended scan code", key: keys.Key{ScanCode: keys.ArrowLeft, Extended: true}, want: false},
		{name: "cancel vk", key: keys.Key{VirtualKeyCode: keys.VirtualKeyCancel}, want: false},
		{name: "pause vk", key: keys.Key{VirtualKeyCode: keys.VirtualKeyPause}, want: false},
		{name: "mouse vk with scancode", key: keys.Key{ScanCode: 1, VirtualKeyCode: keys.VirtualKeyMouseLeft}, want: false},
		{name: "mouse vk with extended", key: keys.Key{Extended: true, VirtualKeyCode: keys.VirtualKeyMouseLeft}, want: false},
		{name: "mouse vk with wheel", key: keys.Key{Wheel: keys.WheelUp, VirtualKeyCode: keys.VirtualKeyMouseLeft}, want: false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := keys.IsMouse(tc.key); got != tc.want {
				t.Errorf("IsMouse(%#v) = %t, want %t", tc.key, got, tc.want)
			}
		})
	}
}

func TestIsWheel(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		key  keys.Key
		want bool
	}{
		{name: "wheelup", key: keys.Key{Wheel: keys.WheelUp}, want: true},
		{name: "wheeldown", key: keys.Key{Wheel: keys.WheelDown}, want: true},
		{name: "wheelleft", key: keys.Key{Wheel: keys.WheelLeft}, want: true},
		{name: "wheelright", key: keys.Key{Wheel: keys.WheelRight}, want: true},
		{name: "mouse button", key: keys.Key{VirtualKeyCode: keys.VirtualKeyMouseLeft}, want: false},
		{name: "scan code", key: keys.Key{ScanCode: keys.A}, want: false},
		{name: "wheel with scancode", key: keys.Key{ScanCode: 1, Wheel: keys.WheelUp}, want: false},
		{name: "wheel with extended", key: keys.Key{Extended: true, Wheel: keys.WheelUp}, want: false},
		{name: "wheel with vk", key: keys.Key{VirtualKeyCode: keys.VirtualKeyMouseLeft, Wheel: keys.WheelUp}, want: false},
		{name: "unknown wheel dir", key: keys.Key{Wheel: 99}, want: false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := keys.IsWheel(tc.key); got != tc.want {
				t.Errorf("IsWheel(%#v) = %t, want %t", tc.key, got, tc.want)
			}
		})
	}
}
