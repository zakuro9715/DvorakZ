# DVK Syntax Reference

Reference for DVK configuration files (`.dvk` and `.dvorakz`). For conceptual explanations and runtime behavior, see [/docs/config.md](/docs/config.md).

## Comments & Strings

```dvk
// Line comment
/* Block comment /* nested */ */

key: unquoted-token          // Quotes are optional for bare identifiers
cmd: send-keys "a" b         // Double-quoted argument after whitespace
chord: C-'                   // Quote inside an unquoted token stays literal (with `"` too)
escaped: {pause}             // `{x}` is always the key `x` (see Escaped Keys)
literal-quote: '             // `'` is always a literal key/character (no single-quoted strings)

esc: "line1\n\t\"\\\x61\u0062\U00000063"  // Double-quoted: supports \\, \", \n, \t, \r, \x, \u, \U
```

Only double-quoted strings (`"..."`) are quoted strings in `.dvk`; `'` is always treated as a literal character/key.

## Escaped Keys

`{x}` means the key `x` itself. Use it for keys that clash with syntax or with an action name. Double quotes (`"..."`) only handle syntax and do not interpret `{x}`: `a: "pause"` is still the pause action, `"{"` is the `{` key, and `"{pause}"` is an error.

```dvk
src { ' {,} [ ] }

remaps {
  [: ]                       // `[` and `]` are always literal everywhere
  a: {pause}                 // Pause key (`a: pause` is the pause action)
  b: send-keys {,} x         // Arguments, also inside `(...)`
  c: ({,}, x)                // Multi-action steps
}

tap-dance { d: {,} ' }       // Targets
```

- `{x}` must be a whole token without spaces: `{,}x` and `C-{,}` are errors. Write chords as `C-'`, `C-[`, `C-comma`, or `"C-,"`.
- Both `{x}` and `"..."` work in multi-key `taps` / `tap-dance` sequences (e.g. `a {,}: x`, `a ",": x`).
- `//` starts a line comment and `/*` starts a nested block comment (`*/` closes it), so quote any `include` path containing `//` or `/*`.

| Key | `src` / `def` | Left side of `:`                             | Right side of `:`                            |
| --- | ------------- | -------------------------------------------- | -------------------------------------------- |
| `,` | `,`           | `comma`, `","`, `{,}`, `C-comma`, or `"C-,"` | `comma`, `","`, `{,}`, `C-comma`, or `"C-,"` |
| `[` | `[`           | `[` or `C-[`                                 | `[` or `C-[`                                 |
| `]` | `]`           | `]` or `C-]`                                 | `]` or `C-]`                                 |
| `'` | `'`           | `'` or `C-'`                                 | `'` or `C-'`                                 |

Outside `src` and `def`, `,` is always a separator (for `include` blocks, table entries, `(...)` multi-actions, and `tap-dance` targets). Write the comma key as `comma`, `","`, or `{,}`, and chords as `C-comma` or `"C-,"`.

Inside `(...)`, `[`, `]`, and `'` are literal (`(send-keys [ ] ')`), while `,` separates steps (`{,}` or `","` for the comma key).

Quoted forms such as `"["` and `","` also work on both sides.

## Top-Level Layout

```dvk
include { base.dvk }         // Optional, at most once per file (comma or newline separated)

default: main                // Optional when 0 or 1 layer is defined, or a layer is named `default`

src {
  <key> <key> ...
}

global {
  ...                        // Same fields as a layer; def is optional
}

<layer-name> { ... }
"layer:name" { ... }         // Quotes allow special chars or reserved names ("src", "global", ...)
layer <name> { ... }         // Allows unquoted reserved names (e.g. `layer src {}`)
layer {}                     // Defines a layer literally named "layer"

app { ... }                  // Layer switching by application; may be repeated
```

- `src`, `global`, `include`, and layer names must be unique within a file. These names and `app` are reserved.
- `default: <layer>` is the only top-level setting. A layer named `default` is the starting layer and cannot be combined with it.

## Application Layers

```dvk
app { exe: firefox.exe, layer: firefox }
app { class: ^Chrome, regex: true, layer: chromium }

app {
  exe { chrome.exe, C:\Program Files\Edge\msedge.exe }  // Any of them; `bin` is an alias
  class: Chrome_WidgetWin_1
  title: \bgithub\b
  ignore-case: true          // true or false, without quotes
  not { title: ^Draft }      // May be repeated
  not { exe: msedge.exe, class: Popup }
  layer: github              // Required
}
```

- Text without quotes is read as written, including spaces, `\`, and `(`. Quote it if it contains `,`, `{`, `}`, `//`, or `/*`: `title: "\\d{2}"`.
- `app` blocks in `env` blocks, and `not` blocks in `env` blocks of an `app`, are added to the others in the order of the file.
- The `app` blocks of a file replace those of included files.
- See [/docs/config.md](/docs/config.md#layer-switching) for how entries match and which one takes precedence.

## Environment Conditions

```dvk
env LAYOUT=alt {             // Top level: any top-level setting
  src { 4 5 6 }
}

global {
  env LAYOUT=alt { def-ctrl { x y z } }

  remaps {
    a: b
    env LAYOUT { a: c }                  // LAYOUT is not empty
    env LAYOUT!=alt { a: d }
    env LAYOUT=alt "DIR=C:\\my dir" { a: e }  // All conditions must match
  }
}
```

- `env` blocks may appear at the top level, in `global` and layers, and in `actions`, `remaps`, `taps`, `tap-dance`, and their option blocks, and in `app` and its `not`, but not inside `src`, `def`, `include`, or step blocks. Wrap those blocks instead.
- Quote the whole condition if its value is empty or contains spaces or any of `{ } : , "`, as in `"VAR="`. The opening `{` must be on the same line as `env`.
- `env` followed by `{` or `:` is an ordinary name. Quote names that start with `env` and a space, e.g. `"env a": noop`.
- Names must be unique within each `env` block. See [/docs/config.md](/docs/config.md#environment-conditional-configuration) for which definition wins when several match.

## Blocks, Tables & Multi-Actions

Blocks open with `name { ... }` (`name: { ... }` is a syntax error) and contain settings, or keys for `src` and `def`; scalar and `(...)` values use `key: value`.

Multi-actions have two forms:

- `name { ... }` lists one step per line (or separated by `,`). Use it in `actions`, `remaps`, and the `to` option of `taps`. Each step has the same syntax as a value after `:`. Put a space or newline after `{`; `a {pause}` is an error.
- `(step1, step2)` works everywhere, including `def` and `tap-dance` targets. Only `,` separates steps (trailing comma optional), and newlines are plain whitespace. `(step)` is a single step.

Multi-actions cannot be nested. `[` and `]` are literal characters everywhere in `.dvk`.

```dvk
// Key-value tables (newlines or `,` separate entries; `[` is literal in keys)
section {
  key: value
  nested { a: 1 }
  inline { a: 1, b: 2 }
}

// Multi-actions
m1 {
  send-keys a b
  10ms
  (ctrl c)
}
m2: (send-keys a b, 10ms, (ctrl c))
```

## Definitions (`src`, `def`, shifting `def`)

`def` and shifting `def` must use `{ ... }` blocks (`def { ... }`; `def: ...` forms are rejected).

```dvk
// Physical source keys (`_` is not allowed; `[` and `]` are literal)
src {
  grv 1 2 3 4 5 6 7 8 [ ] \
  a | b | c | {'} | {,}
}

<layer> {
  // Token separators: whitespace or `|` (`,` `'` `\` `[` `]` are literal keys)
  def {
    a b _                    // Key remaps (`_` passes through to next stage)
    @my-action               // Named action reference
    noop passthrough 50ms    // Single-token inline shorthands (`passthrough` or `(_)` short-circuits)
    ((ctrl c), 25ms, _)      // Inline multi-action (`_` inside it means passthrough)
    ( a , b )                // Spaces and newlines are allowed inside
    C-c                      // Modifier chord
    (ctrl c)                 // Parenthesized multi-key `keys` shorthand
    (send-keys x y)          // Inline action call
    [ ]                      // Two keys; `[ m , . ]` is five keys
    {,} {'} {[} {]}          // Escaped keys (optional for these keys)
  }

  // Shifting `def` variants (same syntax as `def { ... }`)
  def-<cond> { ... }         // e.g. `def-0`, `def-ctrl`, `def-ctrl-shift`, `def-ctrl-0`
}
```

- `<cond>` is a key, or modifier key names optionally followed by a key. Use names such as `ctrl` and `lsft`; short forms such as `C-S` are not accepted. The TOML spelling `def:<cond>` is rejected in `.dvk`.
- Every layer `def` and shifting `def` must match `src` in length. Omitting `def` on a layer inherits all keys from `src` unchanged.
- `[` and `]` are literal keys in `def`; use `(step1, step2)` for inline multi-actions.
- `"..."` quoted tokens are accepted in `src` and `def` (for example `"|"`, `"("`, `")"`).
- `(action args)` calls an inline action, `(k1 k2 ...)` is the `keys` shorthand, and `{key}` escapes a key.
- `src` lists physical keys, so chords are not accepted there.

## Actions

```dvk
actions {
  // Command style (unquoted)
  c1: noop
  c2: passthrough            // Alias: _
  c3: pause                  // Also: resume, exit
  c4: keys ctrl c
  c5: send-keys C-x C-s      // Keys or chords
  c6: delay 100ms            // Go duration > 0 (ns, us/µs, ms, s, m, h)
  c7: layer-switch nav
  c8: layer-toggle sym
  c9: unicode "Hi, é" U+1F600 // Text and code points, joined without spaces

  // Parenthesized call style (newlines and comments allowed)
  p1: (noop)                 // Same for exit, pause, resume, passthrough, _
  p2: (keys ctrl c)
  p3: (send-keys a b c )
  p4: (delay 100ms)
  p5: (layer-switch nav)
  p6: (layer-toggle sym)

  // Shorthands & references
  s1: @c1
  s2: 50ms                   // delay 50ms
  s3: (ctrl c)               // keys ctrl c (2+ keys must use parentheses)
  s4: C-c                    // keys C-c (single key or chord allowed in `actions` and multi-actions)

  // Multi-action
  m1: (@s3, 10ms, (layer-switch nav))
  m2 {
    layer-toggle sym
    _                        // passthrough inside multi-action
  }
  m3: (@c1)                  // Same as `@c1`
}
```

- Inside `(...)`, content without `,` and without nested `(...)` is one step: a leading command name runs that action; one other token is a key, chord, `@name`, or duration (e.g. `(C-c)`, `(50ms)`); 2+ tokens starting with a non-command resolve as `keys(...)` (e.g. `(ctrl c)`, `(' a)`).
- `(x)` is the action `keys x`, so it skips the remaining remap stages. A bare `x` in `def` or `remaps` continues to them.
- Multiple steps separated by `,`, or a single step with a trailing `,` (e.g. `(a,)`, `((ctrl c),)`), parse as a multi-action. Nested `(...)` without `,` (e.g. `((x))`) and nested multi-actions (`((a, b), c)`) are rejected, also inside `{ ... }`.
- Chords such as `C-c` work wherever a key is sent: `def`, `keys`, `send-keys`, multi-action steps, `remaps`, `taps`, and `tap-dance`.
- Unparenthesized multi-key `ctrl c` strings and action tables (`name { send-keys: ... }`) are rejected in `.dvk` (only `.toml` includes may use them).
- `@name` resolves statically: `global` searches `global.actions`; a layer searches its own `actions` first, then `global.actions`.
- Multi-actions allow at most one `passthrough`/`_`, expand at most 4,096 steps per action, and share a 65,536 step/key expansion limit per configuration.

## Remaps

```dvk
remaps {
  <source>: <target>

  caps: ctrl
  C-a: home                  // Modifiers: C/LC/RC, S/LS/RS, M/LM/RM, W/LW/RW
  ctrl+1: @to-nav            // `+` or `-` join modifiers (case-insensitive)
  M-c: C-c
  a: A                       // Uppercase `A` equals `S-a`
  [: ]                       // `[` and `]` are literal on both sides
  C-comma: C-.               // `,` is a separator; use `comma`, `","`, or `{,}` (or `C-comma` / `"C-,"`)
  .: comma
  /: [                       // `[` and `]` require no escaping
  ': {pause}                 // Escaped keys work on both sides
  x: (ctrl c)                // Parenthesized multi-key shorthand
  y: send-keys 1 2           // Inline action; `(send-keys 1 2)` is the same
  z: (layer-toggle nav, _)   // Inline multi-action
  f13 {                      // Same, one step per line
    send-keys esc
    @to-nav
  }
}
```

## Multi-Tap (`taps`) & Tap-Dance (`tap-dance`)

```dvk
taps {
  // 2+ space-separated chords -> target
  a a a: 3                             // Default timeout: 200ms
  j k: esc
  d d: (send-keys e, 10ms)             // Multi-action target
  C-x C-s { to: @save, timeout: 500ms }
  g g { to { send-keys C-home, _ }, timeout: 1s }  // `to { ... }` lists steps
}

tap-dance {
  // 1 chord (repeated) or N chords (N >= 2) -> N targets
  // Target lists accept keys, chords, `_`, `@action`, `(action args)`, `(k1 k2)`, `(step1, step2)`, `{x}`, and quotes,
  // separated by whitespace or `|` on one line. A parenthesized multi-action `(step1, step2)` is one target.
  f: x y z                             // Space-separated targets
  b: (ctrl c) (send-keys x) | @act     // Calls and shorthands as targets
  1 2: @act (send-keys h, 10ms)        // Inline multi-action target
  4 5 6: a b @act                      // One target per key
  q w e { to: @a1 @a2 @a3, timeout: 300ms }
  C-a { to: _ C-b (send-keys c d), timeout: 250ms }
  r {
    to {
      @a1
      (send-keys x, 10ms)
      _
    }
    timeout: 300ms
  }
}
```

- Within the same stage (`global` or one layer), the first key of a `tap-dance` rule cannot conflict with any `taps` or other `tap-dance` rule.

## Includes

```dvk
include { common.dvk }
include { base.dvk, overrides.toml }
include {
  base.dvk
  overrides.toml
}
```

- Relative paths resolve from the declaring file's directory (max 256 file reads; circular includes rejected).
- `.toml`, `.dvk`, and `.dvorakz` files may all be included. Files merge in listed order followed by the root file; tables merge recursively, and later scalars, arrays, and `def` blocks replace earlier ones. Shifting `def` blocks with the same condition replace each other regardless of spelling (`def-ctrl-shift` and `def-shift-ctrl`, or `def:ctrl` in TOML).
