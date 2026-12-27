package keys

// keyNames lists the available key names.
// Each row is the key, its canonical name, and any aliases.
// Letter names are case-sensitive; all other names are case-insensitive.
var keyNames = []keyName{
	// Digits
	key(sc(Digit1), "1"),
	key(sc(Digit2), "2"),
	key(sc(Digit3), "3"),
	key(sc(Digit4), "4"),
	key(sc(Digit5), "5"),
	key(sc(Digit6), "6"),
	key(sc(Digit7), "7"),
	key(sc(Digit8), "8"),
	key(sc(Digit9), "9"),
	key(sc(Digit0), "0"),

	// Letters
	key(sc(A), "a"),
	key(sc(B), "b"),
	key(sc(C), "c"),
	key(sc(D), "d"),
	key(sc(E), "e"),
	key(sc(F), "f"),
	key(sc(G), "g"),
	key(sc(H), "h"),
	key(sc(I), "i"),
	key(sc(J), "j"),
	key(sc(K), "k"),
	key(sc(L), "l"),
	key(sc(M), "m"),
	key(sc(N), "n"),
	key(sc(O), "o"),
	key(sc(P), "p"),
	key(sc(Q), "q"),
	key(sc(R), "r"),
	key(sc(S), "s"),
	key(sc(T), "t"),
	key(sc(U), "u"),
	key(sc(V), "v"),
	key(sc(W), "w"),
	key(sc(X), "x"),
	key(sc(Y), "y"),
	key(sc(Z), "z"),

	// Editing and whitespace
	key(sc(Backspace), "bspc", "bks", "backspace", "⌫"),
	key(sc(Tab), "tab", "⇥", "↹"),
	key(sc(Enter), "enter", "ret", "return", "⏎", "↵", "↩"),
	key(sc(CapsLock), "caps", "capslock", "⇪"),
	key(sc(Escape), "esc", "escape", "⎋"),
	key(sc(Space), "space", "spc", "␣", "␠"),

	// Modifiers
	key(sc(LeftShift), "shift", "lsft", "lshift", "leftshift", "⇧"),
	key(sc(RightShift), "rshift", "rsft", "rightshift"),
	key(sc(LeftCtrl), "ctrl", "lctl", "lctrl", "leftctrl", "⌃"),
	key(ext(RightCtrl), "rctl", "rctrl", "rightctrl"),
	key(sc(LeftAlt), "alt", "lalt", "leftalt", "⌥"),
	key(ext(RightAlt), "ralt", "rightalt"),
	key(ext(LeftWin), "lmet", "met", "lwin", "leftwin", "win", "windows", "super", "meta", "⌘", "⊞", "❖"),
	key(ext(RightWin), "rmet", "rwin", "rightwin"),

	// Function keys
	key(sc(F1), "f1"),
	key(sc(F2), "f2"),
	key(sc(F3), "f3"),
	key(sc(F4), "f4"),
	key(sc(F5), "f5"),
	key(sc(F6), "f6"),
	key(sc(F7), "f7"),
	key(sc(F8), "f8"),
	key(sc(F9), "f9"),
	key(sc(F10), "f10"),
	key(sc(F11), "f11"),
	key(sc(F12), "f12"),
	key(sc(F13), "f13"),
	key(sc(F14), "f14"),
	key(sc(F15), "f15"),
	key(sc(F16), "f16"),
	key(sc(F17), "f17"),
	key(sc(F18), "f18"),
	key(sc(F19), "f19"),
	key(sc(F20), "f20"),
	key(sc(F21), "f21"),
	key(sc(F22), "f22"),
	key(sc(F23), "f23"),
	key(sc(F24), "f24"),

	// Locks
	key(sc(NumLock), "numlock", "num", "⇭"),
	key(sc(ScrollLock), "scroll", "scrolllock", "⇳"),

	// Navigation and system
	key(ext(PrintScreen), "prtsc", "print", "printscreen", "⎙"),
	key(ext(Home), "home", "arrowhome", "↖", "⇱", "⤒"),
	key(ext(ArrowUp), "up", "arrowup", "↑"),
	key(ext(PageUp), "pgup", "pageup", "⇞"),
	key(ext(ArrowLeft), "left", "arrowleft", "←"),
	key(ext(ArrowRight), "right", "arrowright", "→"),
	key(ext(End), "end", "↘", "⇲", "⤓"),
	key(ext(ArrowDown), "down", "arrowdown", "↓"),
	key(ext(PageDown), "pgdn", "pgdown", "pagedown", "⇟"),
	key(ext(Insert), "ins", "insert", "⎀"),
	key(ext(Delete), "del", "delete", "⌦"),
	key(ext(Menu), "menu", "apps", "☰"),
	key(ext(Power), "power", "⏻"),
	key(ext(Sleep), "sleep", "⏾"),
	key(ext(Wake), "wake"),

	// Symbols
	key(sc(Grave), "grv", "`", "grave", "backtick", "hankaku", "zenkaku"),
	key(sc(Minus), "-", "minus", "hyphen"),
	key(sc(Equal), "=", "equal", "equals"),
	key(sc(LeftBracket), "[", "leftbracket", "lbrc", "lbracket"),
	key(sc(RightBracket), "]", "rightbracket", "rbrc", "rbracket"),
	key(sc(Backslash), "\\", "backslash", "bksl"),
	key(sc(Semicolon), ";", "semicolon", "semi"),
	key(sc(Quote), "quote", "'"),
	key(sc(Comma), ",", "comma"),
	key(sc(Period), ".", "period", "dot"),
	key(sc(Slash), "/", "slash"),

	// Numpad
	key(sc(Numpad0), "kp0", "numpad0"),
	key(sc(Numpad1), "kp1", "numpad1"),
	key(sc(Numpad2), "kp2", "numpad2"),
	key(sc(Numpad3), "kp3", "numpad3"),
	key(sc(Numpad4), "kp4", "numpad4"),
	key(sc(Numpad5), "kp5", "numpad5"),
	key(sc(Numpad6), "kp6", "numpad6"),
	key(sc(Numpad7), "kp7", "numpad7"),
	key(sc(Numpad8), "kp8", "numpad8"),
	key(sc(Numpad9), "kp9", "numpad9"),
	key(sc(NumpadSubtract), "kp-", "numpad-", "numpadminus"),
	key(sc(NumpadAdd), "kp+", "numpad+", "numpadplus"),
	key(sc(NumpadDecimal), "kp.", "numpad.", "numpaddecimal"),
	key(sc(NumpadMultiply), "kp*", "numpad*", "numpadmultiply"),
	key(ext(Enter), "kpenter", "numpadenter", "⌤", "⌅"),
	key(ext(Slash), "kp/", "numpad/", "numpaddivide"),

	// Japanese, Korean, and ISO keys
	key(sc(Kana), "kana", "hiragana", "katakana", "hiragana-katakana"),
	key(sc(Hanja), "hanja", "lang2"),
	key(sc(Hangul), "hangul", "lang1"),
	key(sc(IntlRo), "intlro", "ro"),
	key(sc(Henkan), "henkan", "hnk", "convert", "conv", "cnv"),
	key(sc(Muhenkan), "muhenkan", "mhnk", "nonconvert", "nconv", "ncnv"),
	key(sc(Yen), "yen", "intlyen", "jisyen", "¥"),
	key(sc(IntlBackslash), "intlbackslash", "iso"),

	// Control
	key(vk(VirtualKeyCancel), "break", "cancel"),
	key(vk(VirtualKeyClear), "clear", "⌧"),
	key(vk(VirtualKeyPause), "pause", "⏸"),
	key(vk(VirtualKeySelect), "select"),
	key(vk(VirtualKeyExecute), "execute"),
	key(vk(VirtualKeyHelp), "help"),
	key(vk(VirtualKeyZoom), "zoom"),

	// Browser
	key(vk(VirtualKeyBrowserBack), "browserback", "browser-back"),
	key(vk(VirtualKeyBrowserForward), "browserforward", "browser-forward"),
	key(vk(VirtualKeyBrowserRefresh), "browserrefresh", "browser-refresh"),
	key(vk(VirtualKeyBrowserStop), "browserstop", "browser-stop"),
	key(vk(VirtualKeyBrowserSearch), "browsersearch", "browser-search"),
	key(vk(VirtualKeyBrowserFavorites), "browserfavorites", "browser-favorites"),
	key(vk(VirtualKeyBrowserHome), "browserhome", "browser-home"),

	// Volume and media
	key(vk(VirtualKeyVolumeMute), "volumemute", "mute", "volume-mute", "🔇"),
	key(vk(VirtualKeyVolumeDown), "volumedown", "volume-down", "🔉"),
	key(vk(VirtualKeyVolumeUp), "volumeup", "volume-up", "🔊"),
	key(vk(VirtualKeyMediaNext), "medianext", "media-next", "nexttrack", "next-track", "⏭"),
	key(vk(VirtualKeyMediaPrevious), "mediaprev", "media-previous", "prevtrack", "prev-track", "⏮"),
	key(vk(VirtualKeyMediaStop), "mediastop", "media-stop", "⏹"),
	key(vk(VirtualKeyMediaPlayPause), "mediaplaypause", "media-play-pause", "playpause", "⏯"),

	// Launch
	key(vk(VirtualKeyLaunchMail), "launchmail", "launch-mail", "mail"),
	key(vk(VirtualKeyLaunchMedia), "launchmedia", "launch-media"),
	key(vk(VirtualKeyLaunchApp1), "launchapp1", "launch-app1"),
	key(vk(VirtualKeyLaunchApp2), "launchapp2", "launch-app2"),

	// Mouse
	key(vk(VirtualKeyMouseLeft), "mouseleft", "mouse-left", "lclick", "leftclick", "left-click", "mlft", "lmb", "mb1", "mouse1"),
	key(vk(VirtualKeyMouseRight), "mouseright", "mouse-right", "rclick", "rightclick", "right-click", "mrgt", "rmb", "mb2", "mouse2"),
	key(vk(VirtualKeyMouseMiddle), "mousemiddle", "mouse-middle", "mclick", "middleclick", "middle-click", "mmid", "mmb", "mb3", "mouse3"),
	key(vk(VirtualKeyMouseBack), "mouseback", "mouse-back", "mbck", "mb4", "mouse4", "xbutton1", "xbtn1"),
	key(vk(VirtualKeyMouseForward), "mouseforward", "mouse-forward", "mfwd", "mb5", "mouse5", "xbutton2", "xbtn2"),

	// Mouse wheel
	key(wheel(WheelUp), "wheelup", "wheel-up", "mwu", "mwheelup", "mwheel-up", "mousewheelup", "mouse-wheel-up", "scrollup", "scroll-up"),
	key(wheel(WheelDown), "wheeldown", "wheel-down", "mwd", "mwheeldown", "mwheel-down", "mousewheeldown", "mouse-wheel-down", "scrolldown", "scroll-down"),
	key(wheel(WheelLeft), "wheelleft", "wheel-left", "mwl", "mwheelleft", "mwheel-left", "mousewheelleft", "mouse-wheel-left", "scrollleft", "scroll-left"),
	key(wheel(WheelRight), "wheelright", "wheel-right", "mwr", "mwheelright", "mwheel-right", "mousewheelright", "mouse-wheel-right", "scrollright", "scroll-right"),
}

// usShiftedKeys lists the US keyboard symbols and aliases that mean Shift plus a key.
var usShiftedKeys = map[string]uint16{
	"!": Digit1, "@": Digit2, "#": Digit3, "$": Digit4, "%": Digit5,
	"^": Digit6, "&": Digit7, "*": Digit8, "(": Digit9, ")": Digit0,
	"~": Grave, "_": Minus, "+": Equal,
	"{": LeftBracket, "lbrace": LeftBracket,
	"}": RightBracket, "rbrace": RightBracket,
	"|": Backslash, ":": Semicolon, "\"": Quote,
	"<": Comma, ">": Period, "?": Slash,
}
