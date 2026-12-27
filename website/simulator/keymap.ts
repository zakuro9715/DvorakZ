export interface KeySpec {
  code?: string
  keyName?: string
  label: string
  width?: number
  spacer?: boolean
}

export const MAIN_KEYBOARD_ROWS: KeySpec[][] = [
  [
    { code: 'Escape', keyName: 'esc', label: 'Esc', width: 1 },
    { spacer: true, label: '', width: 1 },
    { code: 'F1', keyName: 'f1', label: 'F1' },
    { code: 'F2', keyName: 'f2', label: 'F2' },
    { code: 'F3', keyName: 'f3', label: 'F3' },
    { code: 'F4', keyName: 'f4', label: 'F4' },
    { spacer: true, label: '', width: 0.5 },
    { code: 'F5', keyName: 'f5', label: 'F5' },
    { code: 'F6', keyName: 'f6', label: 'F6' },
    { code: 'F7', keyName: 'f7', label: 'F7' },
    { code: 'F8', keyName: 'f8', label: 'F8' },
    { spacer: true, label: '', width: 0.5 },
    { code: 'F9', keyName: 'f9', label: 'F9' },
    { code: 'F10', keyName: 'f10', label: 'F10' },
    { code: 'F11', keyName: 'f11', label: 'F11' },
    { code: 'F12', keyName: 'f12', label: 'F12' },
  ],
  [
    { code: 'Backquote', keyName: 'grv', label: '`' },
    { code: 'Digit1', keyName: '1', label: '1' },
    { code: 'Digit2', keyName: '2', label: '2' },
    { code: 'Digit3', keyName: '3', label: '3' },
    { code: 'Digit4', keyName: '4', label: '4' },
    { code: 'Digit5', keyName: '5', label: '5' },
    { code: 'Digit6', keyName: '6', label: '6' },
    { code: 'Digit7', keyName: '7', label: '7' },
    { code: 'Digit8', keyName: '8', label: '8' },
    { code: 'Digit9', keyName: '9', label: '9' },
    { code: 'Digit0', keyName: '0', label: '0' },
    { code: 'Minus', keyName: '-', label: '-' },
    { code: 'Equal', keyName: '=', label: '=' },
    { code: 'Backspace', keyName: 'bspc', label: 'Bspc', width: 2 },
  ],
  [
    { code: 'Tab', keyName: 'tab', label: 'Tab', width: 1.5 },
    { code: 'KeyQ', keyName: 'q', label: 'Q' },
    { code: 'KeyW', keyName: 'w', label: 'W' },
    { code: 'KeyE', keyName: 'e', label: 'E' },
    { code: 'KeyR', keyName: 'r', label: 'R' },
    { code: 'KeyT', keyName: 't', label: 'T' },
    { code: 'KeyY', keyName: 'y', label: 'Y' },
    { code: 'KeyU', keyName: 'u', label: 'U' },
    { code: 'KeyI', keyName: 'i', label: 'I' },
    { code: 'KeyO', keyName: 'o', label: 'O' },
    { code: 'KeyP', keyName: 'p', label: 'P' },
    { code: 'BracketLeft', keyName: '[', label: '[' },
    { code: 'BracketRight', keyName: ']', label: ']' },
    { code: 'Backslash', keyName: '\\', label: '\\', width: 1.5 },
  ],
  [
    { code: 'CapsLock', keyName: 'caps', label: 'Caps', width: 1.75 },
    { code: 'KeyA', keyName: 'a', label: 'A' },
    { code: 'KeyS', keyName: 's', label: 'S' },
    { code: 'KeyD', keyName: 'd', label: 'D' },
    { code: 'KeyF', keyName: 'f', label: 'F' },
    { code: 'KeyG', keyName: 'g', label: 'G' },
    { code: 'KeyH', keyName: 'h', label: 'H' },
    { code: 'KeyJ', keyName: 'j', label: 'J' },
    { code: 'KeyK', keyName: 'k', label: 'K' },
    { code: 'KeyL', keyName: 'l', label: 'L' },
    { code: 'Semicolon', keyName: ';', label: ';' },
    { code: 'Quote', keyName: 'quote', label: "'" },
    { code: 'Enter', keyName: 'enter', label: 'Enter', width: 2.25 },
  ],
  [
    { code: 'ShiftLeft', keyName: 'shift', label: 'Shift', width: 2.25 },
    { code: 'KeyZ', keyName: 'z', label: 'Z' },
    { code: 'KeyX', keyName: 'x', label: 'X' },
    { code: 'KeyC', keyName: 'c', label: 'C' },
    { code: 'KeyV', keyName: 'v', label: 'V' },
    { code: 'KeyB', keyName: 'b', label: 'B' },
    { code: 'KeyN', keyName: 'n', label: 'N' },
    { code: 'KeyM', keyName: 'm', label: 'M' },
    { code: 'Comma', keyName: ',', label: ',' },
    { code: 'Period', keyName: '.', label: '.' },
    { code: 'Slash', keyName: '/', label: '/' },
    { code: 'ShiftRight', keyName: 'rshift', label: 'RShift', width: 2.75 },
  ],
  [
    { code: 'ControlLeft', keyName: 'ctrl', label: 'Ctrl', width: 1.25 },
    { code: 'MetaLeft', keyName: 'lmet', label: 'Win', width: 1.25 },
    { code: 'AltLeft', keyName: 'alt', label: 'Alt', width: 1.25 },
    { code: 'Space', keyName: 'space', label: 'Space', width: 6.25 },
    { code: 'AltRight', keyName: 'ralt', label: 'RAlt', width: 1.25 },
    { code: 'MetaRight', keyName: 'rmet', label: 'RWin', width: 1.25 },
    { code: 'ContextMenu', keyName: 'menu', label: 'Menu', width: 1.25 },
    { code: 'ControlRight', keyName: 'rctl', label: 'RCtrl', width: 1.25 },
  ],
]

export const NAV_KEYBOARD_ROWS: KeySpec[][] = [
  [
    { code: 'PrintScreen', keyName: 'prtsc', label: 'PrtSc' },
    { code: 'ScrollLock', keyName: 'scroll', label: 'ScrLk' },
    { code: 'Pause', keyName: 'pause', label: 'Pause' },
  ],
  [
    { code: 'Insert', keyName: 'ins', label: 'Ins' },
    { code: 'Home', keyName: 'home', label: 'Home' },
    { code: 'PageUp', keyName: 'pgup', label: 'PgUp' },
  ],
  [
    { code: 'Delete', keyName: 'del', label: 'Del' },
    { code: 'End', keyName: 'end', label: 'End' },
    { code: 'PageDown', keyName: 'pgdn', label: 'PgDn' },
  ],
  [
    { spacer: true, label: '', width: 1 },
    { spacer: true, label: '', width: 1 },
    { spacer: true, label: '', width: 1 },
  ],
  [
    { spacer: true, label: '', width: 1 },
    { code: 'ArrowUp', keyName: 'up', label: '↑' },
    { spacer: true, label: '', width: 1 },
  ],
  [
    { code: 'ArrowLeft', keyName: 'left', label: '←' },
    { code: 'ArrowDown', keyName: 'down', label: '↓' },
    { code: 'ArrowRight', keyName: 'right', label: '→' },
  ],
]

export const ALL_PREVIEW_KEYS: string[] = [
  ...MAIN_KEYBOARD_ROWS,
  ...NAV_KEYBOARD_ROWS,
]
  .flat()
  .map((spec) => spec.keyName)
  .filter((name): name is string => Boolean(name))

const CODE_TO_KEY_NAME: Record<string, string> = {
  ...Object.fromEntries(
    [...MAIN_KEYBOARD_ROWS, ...NAV_KEYBOARD_ROWS]
      .flat()
      .filter((spec) => spec.code && spec.keyName)
      .map((spec) => [spec.code!, spec.keyName!]),
  ),
  NumLock: 'numlock',
  Numpad0: 'kp0',
  Numpad1: 'kp1',
  Numpad2: 'kp2',
  Numpad3: 'kp3',
  Numpad4: 'kp4',
  Numpad5: 'kp5',
  Numpad6: 'kp6',
  Numpad7: 'kp7',
  Numpad8: 'kp8',
  Numpad9: 'kp9',
  NumpadSubtract: 'kp-',
  NumpadAdd: 'kp+',
  NumpadDecimal: 'kp.',
  NumpadMultiply: 'kp*',
  NumpadDivide: 'kp/',
  NumpadEnter: 'kpenter',
  IntlBackslash: 'intlbackslash',
  IntlRo: 'intlro',
  IntlYen: 'yen',
  Convert: 'henkan',
  NonConvert: 'muhenkan',
  KanaMode: 'kana',
  F13: 'f13',
  F14: 'f14',
  F15: 'f15',
  F16: 'f16',
  F17: 'f17',
  F18: 'f18',
  F19: 'f19',
  F20: 'f20',
  F21: 'f21',
  F22: 'f22',
  F23: 'f23',
  F24: 'f24',
}

export function codeToKeyName(code: string): string | null {
  return CODE_TO_KEY_NAME[code] ?? null
}

export interface TextBufferState {
  text: string
  cursor: number
  capsLock: boolean
}

const SHIFTED_CHARS: Record<string, string> = {
  '1': '!',
  '2': '@',
  '3': '#',
  '4': '$',
  '5': '%',
  '6': '^',
  '7': '&',
  '8': '*',
  '9': '(',
  '0': ')',
  '-': '_',
  '=': '+',
  '[': '{',
  ']': '}',
  '\\': '|',
  ';': ':',
  quote: '"',
  ',': '<',
  '.': '>',
  '/': '?',
  grv: '~',
}

const UNSHIFTED_CHARS: Record<string, string> = {
  '-': '-',
  '=': '=',
  '[': '[',
  ']': ']',
  '\\': '\\',
  ';': ';',
  quote: "'",
  ',': ',',
  '.': '.',
  '/': '/',
  grv: '`',
  'kp-': '-',
  'kp+': '+',
  'kp.': '.',
  'kp*': '*',
  'kp/': '/',
}

const NON_TEXT_MODIFIERS = ['ctrl', 'rctl', 'alt', 'ralt', 'lmet', 'rmet']

const graphemes = new Intl.Segmenter(undefined, { granularity: 'grapheme' })

function previousCursor(text: string, cursor: number): number {
  return graphemes.segment(text).containing(cursor - 1)?.index ?? 0
}

function nextCursor(text: string, cursor: number): number {
  const next = graphemes.segment(text).containing(cursor)
  return next ? next.index + next.segment.length : text.length
}

export function applyOutputKeyToText(
  state: TextBufferState,
  keyName: string,
  outputPressed: ReadonlySet<string>,
): TextBufferState {
  if (keyName === 'caps') {
    return { ...state, capsLock: !state.capsLock }
  }
  if (NON_TEXT_MODIFIERS.some((mod) => outputPressed.has(mod))) {
    return state
  }

  const { text, cursor, capsLock } = state
  switch (keyName) {
    case 'bspc':
      if (cursor === 0) return state
      return {
        ...state,
        text: text.slice(0, previousCursor(text, cursor)) + text.slice(cursor),
        cursor: previousCursor(text, cursor),
      }
    case 'del':
      if (cursor >= text.length) return state
      return {
        ...state,
        text: text.slice(0, cursor) + text.slice(nextCursor(text, cursor)),
      }
    case 'left':
      return { ...state, cursor: previousCursor(text, cursor) }
    case 'right':
      return { ...state, cursor: nextCursor(text, cursor) }
    case 'home': {
      const lineStart = text.lastIndexOf('\n', cursor - 1) + 1
      return { ...state, cursor: lineStart }
    }
    case 'end': {
      const lineEnd = text.indexOf('\n', cursor)
      return { ...state, cursor: lineEnd === -1 ? text.length : lineEnd }
    }
    case 'enter':
    case 'kpenter':
      return insertText(state, '\n')
    case 'tab':
      return insertText(state, '  ')
    case 'space':
      return insertText(state, ' ')
    default: {
      const shifted = outputPressed.has('shift') || outputPressed.has('rshift')
      const ch = resolvePrintableChar(keyName, shifted, capsLock)
      return ch ? insertText(state, ch) : state
    }
  }
}

export function insertText(
  state: TextBufferState,
  value: string,
): TextBufferState {
  const { text, cursor } = state
  return {
    ...state,
    text: text.slice(0, cursor) + value + text.slice(cursor),
    cursor: cursor + value.length,
  }
}

function resolvePrintableChar(
  keyName: string,
  shifted: boolean,
  capsLock: boolean,
): string | null {
  if (/^[a-z]$/.test(keyName)) {
    const upper = shifted !== capsLock
    return upper ? keyName.toUpperCase() : keyName
  }
  if (/^[0-9]$/.test(keyName)) {
    return shifted ? SHIFTED_CHARS[keyName] : keyName
  }
  if (/^kp[0-9]$/.test(keyName)) {
    return keyName.slice(2)
  }
  if (shifted && keyName in SHIFTED_CHARS) {
    return SHIFTED_CHARS[keyName]
  }
  return UNSHIFTED_CHARS[keyName] ?? null
}
