import type { ConfigFormat } from './types'

export interface Preset {
  id: string
  name: string
  description: string
  sources: Record<ConfigFormat, string>
}

export const PRESETS: Preset[] = [
  {
    id: 'dvorak',
    name: 'Dvorak + CapsLock as Ctrl',
    description:
      'Classic QWERTY-to-Dvorak layout remapping with CapsLock acting as Ctrl.',
    sources: {
      toml: `default = "dvorak"

[global.remaps]
caps = "ctrl"

[src]
def = [
  'grv', '1', '2', '3', '4', '5', '6', '7', '8', '9', '0', '-', '=', 'bspc',
  'tab', 'q', 'w', 'e', 'r', 't', 'y', 'u', 'i', 'o', 'p', '[', ']', '\\',
  'caps', 'a', 's', 'd', 'f', 'g', 'h', 'j', 'k', 'l', ';', "'", 'ret',
  'lsft', 'z', 'x', 'c', 'v', 'b', 'n', 'm', ',', '.', '/', 'rsft',
  'lctl', 'lmet', 'lalt', 'spc', 'ralt', 'rmet', 'rctl',
]

[dvorak]
def = """
_ _ _ _ _ _ _ _ _ _ _ [ ] _
_ ' {,} . p y f g c r l / = _
_ a o e u i d h t n s - _
_ ; q j k x b m w v z _
_ _ _ _ _ _ _
"""
`,
      dvk: `default: dvorak

global {
  remaps { caps: ctrl }
}

src {
  grv 1 2 3 4 5 6 7 8 9 0 - = bspc
  tab q w e r t y u i o p [ ] \\
  caps a s d f g h j k l ; ' ret
  lsft z x c v b n m , . / rsft
  lctl lmet lalt spc ralt rmet rctl
}

dvorak {
  def {
    _ _ _ _ _ _ _ _ _ _ _ [ ] _
    _ ' , . p y f g c r l / = _
    _ a o e u i d h t n s - _
    _ ; q j k x b m w v z _
    _ _ _ _ _ _ _
  }
}
`,
    },
  },
  {
    id: 'layers',
    name: 'Layer Toggle & Switch',
    description:
      'Hold CapsLock (or right-click Caps on the virtual keyboard) to toggle the nav layer; tap F1/F2 to switch base layers.',
    sources: {
      toml: `default = "base"

[global.actions]
toggle-nav = { layer-toggle = "nav" }
switch-base = { layer-switch = "base" }
switch-num = { layer-switch = "num" }

[global.remaps]
caps = "@toggle-nav"
f1 = "@switch-base"
f2 = "@switch-num"

[src]
def = """
h j k l
q w e r t y u i o p
"""

[base]

[nav]
def = """
left down up right
_    _    _ _ _ _ _ _ _ _
"""

[num]
def = """
_ _ _ _
1 2 3 4 5 6 7 8 9 0
"""
`,
      dvk: `default: base

global {
  actions {
    toggle-nav: layer-toggle nav
    switch-base: layer-switch base
    switch-num: layer-switch num
  }
  remaps {
    caps: @toggle-nav
    f1: @switch-base
    f2: @switch-num
  }
}

src {
  h j k l
  q w e r t y u i o p
}

base {}

nav {
  def {
    left down up right
    _    _    _ _ _ _ _ _ _ _
  }
}

num {
  def {
    _ _ _ _
    1 2 3 4 5 6 7 8 9 0
  }
}
`,
    },
  },
  {
    id: 'modifiers',
    name: 'Modifier Remaps & Suppression',
    description:
      'Demonstrates chord remapping and automatic modifier suppression (M-a -> C-a, C-h -> Backspace, C-j -> Enter).',
    sources: {
      toml: `default = "base"

[global.remaps]
M-a = "C-a"
C-h = "bspc"
C-j = "enter"
C-u = "home"
C-e = "end"

[base]
`,
      dvk: `default: base

global {
  remaps {
    M-a: C-a
    C-h: bspc
    C-j: enter
    C-u: home
    C-e: end
  }
}

base {}
`,
    },
  },
  {
    id: 'macros',
    name: 'Macros & Delay Actions',
    description:
      'Press F2 or F3 to run multi-step send-keys macros with asynchronous delay steps.',
    sources: {
      toml: `default = "base"

[global.actions]
greet = [{ send-keys = "h i" }, "200ms", { send-keys = "spc d v o r a k z" }]
delayed-switch = [{ send-keys = "1" }, "300ms", { layer-switch = "shifted" }]

[global.remaps]
f2 = "@greet"
f3 = "@delayed-switch"
f1 = { layer-switch = "base" }

[base]

[shifted]
remaps = { a = "S-a", b = "S-b", c = "S-c" }
`,
      dvk: `default: base

global {
  actions {
    greet {
      send-keys h i
      200ms
      send-keys spc d v o r a k z
    }
    delayed-switch: (send-keys 1, 300ms, layer-switch shifted)
  }
  remaps {
    f2: @greet
    f3: @delayed-switch
    f1: layer-switch base
  }
}

base {}

shifted {
  remaps { a: S-a, b: S-b, c: S-c }
}
`,
    },
  },
  {
    id: 'control',
    name: 'Pause / Resume / Exit',
    description:
      'Tests control actions: F8 pauses remapping, F9 resumes, F10 exits the engine (use Reset to restart).',
    sources: {
      toml: `default = "base"

[global.remaps]
a = "b"
b = "a"
f8 = "pause"
f9 = "resume"
f10 = "exit"

[base]
`,
      dvk: `default: base

global {
  remaps {
    a: b
    b: a
    f8: pause
    f9: resume
    f10: exit
  }
}

base {}
`,
    },
  },
]
