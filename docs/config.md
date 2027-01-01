# Configuration Reference

## Default configuration file

DvorakZ looks for `config.toml`, `config.dvk`, or `config.dvorakz` next to the executable.
If more than one exists, choose one in the terminal or use `--config <path>`.
Use `--no-config` to run with an empty configuration instead.

Use `--config -` to read from standard input. It is read as DVK unless `--format toml` is set,
and includes are relative to the working directory.

```sh
echo "global { remaps { caps: ctrl } }" | dvorakz --config -
```

## Formats

DvorakZ supports TOML (`.toml`) and DVK (`.dvk` or `.dvorakz`). Both formats use the
same configuration concepts and remapping behavior.

Save configuration files as UTF-8, with or without a BOM. Other encodings are rejected.

| Purpose       | TOML                                                     | DVK                                            |
| ------------- | -------------------------------------------------------- | ---------------------------------------------- |
| Startup layer | `default = "base"`                                       | `default: base`                                |
| Source keys   | `[src]` with `def = "h j k l"`                           | `src { h j k l }`                              |
| Layer         | `[nav]`                                                  | `nav { ... }`                                  |
| Remap         | `[nav.remaps]` with `h = "left"`                         | `nav { remaps { h: left } }`                   |
| Named action  | `[global.actions]` with `nav = { layer-toggle = "nav" }` | `global { actions { nav: layer-toggle nav } }` |

TOML uses tables and quoted strings. DVK uses blocks and bare tokens, with
double quotes when needed for strings. TOML supports `#` line comments.
DVK supports `//` line comments and nested block comments delimited by `/*` and `*/`.
See [/docs/dvk-reference.md](/docs/dvk-reference.md) for DVK quoting,
escaped keys, and separators.

## Example

### TOML

```toml
default = "qwerty"

[global]
remaps={ caps = 'ctrl', "0" = "@dv" }

[global.actions]
dv = { layer-switch = 'dvorak' }
abcd = [{ send-keys = 'a b' }, { send-keys = 'c d' }]

[src]
def=[
    'grv', '1', '2', '3', '4', '5', '6', '7', '8', '9', '0', '-', '=', 'bspc',
    'tab', 'q', 'w', 'e', 'r', 't', 'y', 'u', 'i', 'o', 'p', '[', ']', '\',
    'caps', 'a', 's', 'd', 'f', 'g', 'h', 'j', 'k', 'l', ';', "{'}", 'ret',
    'lsft', 'z', 'x', 'c', 'v', 'b', 'n', 'm', ',', '.', '/', 'rsft',
    'lctl', 'lmet', 'lalt', 'spc', 'ralt', 'rmet', 'rctl',
]

[qwerty]

[dvorak]
def = '''
_ 1 2 3 4 5 6 7 8 9 0 [ ] _
_|'|,|.|p|y|f|g|c|r|l|/|=|\
_|a|o|e|u|i|d|h|t|n|s|-|_
_|;|q|j|k|x|b|m|w|v|z|_
_|_|_|_|_|_|_
'''
```

### DVK

```dvk
default: qwerty

global {
    remaps {
        caps: ctrl
        0   : @dv
    }
    actions {
        dv: layer-switch dvorak
        abcd {
            send-keys a b
            send-keys c d
        }
    }
}

src {
    grv 1 2 3 4 5 6 7 8 9 0 - = bspc
    tab q w e r t y u i o p [ ] \
    caps a s d f g h j k l ; ' ret
    lsft z x c v b n m , . / rsft
    lctl lmet lalt spc ralt rmet rctl
}

qwerty {}

dvorak {
    def {
        // separator is `|` or space.
        _ 1 2 3 4 5 6 7 8 9 0 [ ] _
        _|'|,|.|p|y|f|g|c|r|l|/|=|\
        _|a|o|e|u|i|d|h|t|n|s|-|_
        _|;|q|j|k|x|b|m|w|v|z|_
        _ _ _ _ _ _ _
    }
}
```

## Specify the format

The file extension selects the input format. Use `--format dvk` (or
`--format dvorakz`) or `--format toml` to override it:

```powershell
.\dvorakz.exe --config config.txt --format toml
```

Included files still use their own extensions.

## Test and edit config with the simulator

Use `dvorakz simulator --config config.toml` to try a configuration. See
[/docs/simulator.md](/docs/simulator.md) for supported features and limitations.

## Print the resolved configuration

Run `dvorakz --print-config` to print the configuration with its includes merged.
The output uses the format of the root file. To convert it, specify the output
format with `=`. You can use `dvorakz` as an alias for `dvk`:

```powershell
.\dvorakz.exe --config config.toml --print-config=dvk
.\dvorakz.exe --config config.dvk --print-config=toml
```

Comments are omitted. Settings that TOML cannot express, such as a layer
named `src`, are errors for TOML output. `--format` selects only the
format in which the root file is read.

Terminal output uses syntax highlighting. Pipes and redirects receive plain
text. Set `NO_COLOR=1` to disable highlighting in a terminal. Highlighting is
also disabled when `TERM=dumb`.

## Include

Declare includes with a string or an array of strings in TOML, or a block of
paths separated by commas or newlines in DVK.

```toml
include = "base.toml"
# or
include = [
    "base1.toml",
    "base2.toml",
]
```

```dvk
include { base.dvk }
// or
include {
    base1.dvk
    base2.toml
}
```

Declare `include` at the top level. Relative paths are resolved from the
directory of the file that declares them. Absolute paths and nested includes
are supported. DVK and TOML files can include either format. Files with a
`.toml` extension are read as TOML, and all other files as DVK. Known formats
that are not supported, such as `.yaml`, `.json`, and `.ahk`, are rejected.
See [/config/formats/formats.go](/config/formats/formats.go) for the full list.

Files are merged in the listed order, followed by the file that declares
`include`. Tables merge recursively. When values conflict, the later value
wins. Arrays, action tables, and DVK definition blocks are replaced as a whole. Different
spellings of the same key, such as `comma` and `{,}`, are the same entry in
`remaps`, `taps`, and `tap-dance`.

Includes must refer to regular files. Each configuration load can read up to
256 includes, counting repeated references. Configuration diagnostics can show
source lines from included files. Use include declarations and files you trust.

Included files are read sequentially on each load and reload rather than as a
single cross-file snapshot. To publish several configuration files as one
update, prepare the new includes under new paths, then atomically replace the
root file that references them.

For example, if `base.toml` maps Caps Lock to Escape, either root file
below overrides that binding and keeps the other settings from `base.toml`.

```toml
include = "base.toml"

[global.remaps]
caps = "ctrl"
```

```dvk
include { base.toml }

global {
    remaps { caps: ctrl }
}
```

## Resolve Flow

### Remaps

Each remap stage uses the key produced by the previous stage.
Single-key remaps continue to the next stage, whereas matching an `@action` reference,
an [inline action](#inline-actions), or a modifier-chord destination (e.g., `M-c = "C-c"`) short-circuits all remaining stages.

1. Global `def`
2. Global `remaps`
3. Global `taps` / `tap-dance`
4. Layer `def`
5. Layer `remaps`
6. Layer `taps` / `tap-dance`

In each `def` stage, if a matching [shifting `def`](#shifting) (`def-<key>` or `"def:<key>"`) is active, it is used instead of `def`, and any matched shift condition key or modifier is consumed before subsequent stages.

```toml
[src]
def = "1 2 3"

[global]
def = "a _ _"
remaps = { a = "2" }

[layer]
def = "x y z"
remaps = { y = "0" }
```

```dvk
src { 1 2 3 }
global {
    def { a _ _ }
    remaps { a: 2 }
}
layer {
    def { x y z }
    remaps { y: 0 }
}
```

With this configuration, `1` is remapped to `0`.

- `1` -> `a` by global `def`.
- `a` -> `2` by global `remaps`.
- `2` -> `y` by layer `def`.
- `y` -> `0` by layer `remaps`.

See also [/tests/remaps/remaps-flow.toml](/tests/remaps/remaps-flow.toml).

## default

Set `default` to the name of the starting layer. In TOML, write it before the
first table header.

```toml
default = "base"

[base]
```

```dvk
default: base

base {}
```

To define the starting layer directly, name the layer `default`. Actions can
switch to it by that name.

```toml
[default.remaps]
caps = "ctrl"

[nav.remaps]
h = "left"
```

```dvk
default {
    remaps { caps: ctrl }
}

nav {
    remaps { h: left }
}
```

A file cannot use both forms. If included files use different forms, the later
one wins, and a name replaces the included `default` layer.

You can omit `default` if you define zero or one layer and no [`app`](#layer-switching).
If you define only one layer and omit `default`, that layer becomes the default.

## src

The source definition lists the physical input keys for global and layer
`def` entries. In TOML, put the keys in `[src].def` as a string or array.
In DVK, list them directly in the `src { ... }` block.

```toml
[src]
def = '1 2 3'
[layer]
def = 'a b c'
```

```dvk
src { 1 2 3 }

layer {
    def { a b c }
}
```

You can omit `src` when both `global` and all layers omit `def` (including shifting `def`). See [Minimal config without `src` or `def`](#minimal-config-without-src-or-def).

## Global

Use `[global]` in TOML or `global { ... }` in DVK. The global section runs
for every layer and accepts the same fields as a layer.

See [Layers](#layers) for config.

See [Resolve Flow](#resolve-flow) for details of how global config works.

## Layers

Define layers with `[layer-name]` tables in TOML or `layer-name { ... }`
blocks in DVK. A configuration with no layers uses only the global section.

### def

A `def` maps the keys listed in `src`, with one entry per source key. Each
entry can be a target key, a modifier chord such as `C-c`, a `_` placeholder, an `@action-name` reference, or
an [inline action](#inline-actions). TOML accepts a string or an array. DVK
uses a `def { ... }` block with entries separated by whitespace or `|`.

```toml
[src]
def = '1 2 3'
[layer]
def = 'a b c'
```

```dvk
src { 1 2 3 }

layer {
    def { a b c }
}
```

Omit `def` to skip this stage unless a shifting definition matches.

#### shifting

Use `def-<condition>` (or `"def:<condition>"` in TOML) to select another definition while a key or modifier is held. You can define it in `[global]` or any layer:

```toml
[src]
def = '1 2 3'

[layer]
def = 'a b c'
def-0 = '0 1 2'
"def:ctrl" = 'x y z'
def-ctrl-shift = 'p _ r'
```

```dvk
src { 1 2 3 }
layer {
    def { a b c }
    def-0 { 0 1 2 }
    def-ctrl { x y z }
    def-ctrl-shift { p _ r }
}
```

- The condition is a key name, or modifier key names (such as `ctrl`, not `C`) optionally followed by a key name, joined with `-` or `+`.
- `_` leaves that source key unchanged. It does not fall back to the base `def`.
- If multiple conditions match, the most specific one wins. A key cannot activate its own condition.
- Matching modifiers are consumed while the shifted definition emits its output.

See also [/examples/shifting-def.toml](/examples/shifting-def.toml), [/tests/definitions/def-shifting-basic.toml](/tests/definitions/def-shifting-basic.toml), [/tests/definitions/def-shifting-modifiers.toml](/tests/definitions/def-shifting-modifiers.toml), and [/tests/definitions/def-shifting-stages.toml](/tests/definitions/def-shifting-stages.toml).

### remaps

Each `remaps` entry maps a source key or chord to a target key, chord, or
action.

```toml
[layer]
remaps = { a = 'b', c = 'd' }
```

```dvk
layer {
    remaps {
        a: b
        c: d
    }
}
```

#### With modifiers

`remaps` supports modifier chords on both the source and destination sides.
Join one or more modifier prefixes and a main key with `-` or `+` (case-insensitive),
or prepend Unicode modifier symbols directly without a separator (e.g. `⌃a`, `⌃⇧a`, `⌘c`).

| Modifier    | Short | Symbol        | Key names                                | Side          |
| ----------- | ----- | ------------- | ---------------------------------------- | ------------- |
| Ctrl        | `C`   | `⌃`           | `ctrl`                                   | Left or Right |
| Left Ctrl   | `LC`  |               | `lctl`, `lctrl`, `leftctrl`              | Left          |
| Right Ctrl  | `RC`  |               | `rctl`, `rctrl`, `rightctrl`             | Right         |
| Shift       | `S`   | `⇧`           | `shift`                                  | Left or Right |
| Left Shift  | `LS`  |               | `lsft`, `lshift`, `leftshift`            | Left          |
| Right Shift | `RS`  |               | `rsft`, `rshift`, `rightshift`           | Right         |
| Alt         | `M`   | `⌥`           | `alt`                                    | Left or Right |
| Left Alt    | `LM`  |               | `lalt`, `leftalt`                        | Left          |
| Right Alt   | `RM`  |               | `ralt`, `rightalt`                       | Right         |
| Win         | `W`   | `⌘`, `⊞`, `❖` | `win`, `windows`, `super`, `meta`, `met` | Left or Right |
| Left Win    | `LW`  |               | `lmet`, `lwin`, `leftwin`                | Left          |
| Right Win   | `RW`  |               | `rmet`, `rwin`, `rightwin`               | Right         |

On the destination side, `Left or Right` modifiers output the left key.

Consumed modifiers are temporarily released while emitting remapped output (unless the destination also holds them)
and restored when the trigger key is released.

```toml
[global.remaps]
C-a = "home"
C-S-b = "end"
M-c = "C-c"
"ctrl+1" = "f1"
```

```dvk
global {
    remaps {
        C-a: home
        C-S-b: end
        M-c: C-c
        ctrl+1: f1
    }
}
```

See also [/examples/remaps-with-modifiers.toml](/examples/remaps-with-modifiers.toml).

#### Capital Letter

`remaps` supports capital letters. You can use capital letters as source and destination keys.

```toml
[global.remaps]
A = "B"
```

```dvk
global {
    remaps {
        A: B
    }
}
```

US shifted symbols can also appear on either side of a remap. Quote TOML
keys that contain symbols. For example, `"%" = "@"` maps Shift+5 to Shift+2,
and `"C-%" = "RS-?"` maps Ctrl+Shift+5 to Right Shift+Slash. A source such
as `"%"` and `"S-5"` refers to the same chord, so defining both is a duplicate.
Use `"{_}"` as a destination to emit an underscore.

### Key names

See [/keys/key_names.go](/keys/key_names.go) for all available key names and aliases.
Unicode key symbols (such as `←`, `↑`, `→`, `↓`, `⏎`, `⌫`, `⌦`, `⇥`, `⎋`, `␣`, `⇪`, `⇧`, `⌃`, `⌥`, `⌘`, `⏯`) are also accepted as aliases.
See [Non-US keyboards](#non-us-keyboards) to find key names on non-US keyboards.

Letter key names (`a` through `z`) are case-sensitive.
All other key names are case-insensitive. For example, `esc` and `Esc` refer to the same key.

An uppercase letter (`A` through `Z`) means `Shift` plus the corresponding lowercase letter, so `A` is the same as `S-a`.
Uppercase letters can be used in global and layer `def`, `remaps`, [`keys`](#keys), and [`send-keys`](#send-keys).
The source definition lists physical keys, so it accepts only lowercase letters.

In `remaps`, an uppercase letter combines with modifier prefixes: `C-A` is the same as `C-S-a`, while `S-A`, `LS-A`, and `RS-A` keep the specified side of `Shift` (`S-a`, `LS-a`, and `RS-a`).
A remap source such as `A` and `S-a` refers to the same chord, so defining both is a duplicate.

US keyboard symbols can be used in remaps as shorthand for Shift plus the
corresponding key. TOML definitions also support these symbols. For example,
`def = '% ! ?'` emits Shift+5, Shift+1, and Shift+Slash.

The supported symbols are `! @ # $ % ^ & * ( ) ~ _ + { } | : " < > ?`.
TOML string definitions separate keys with whitespace or `|`, so escape `|` as
`{|}`, and `#` as `{#}`. In DVK,
`#` is a regular symbol and can be written directly in definitions and remaps.
Use `{_}` for an underscore, since `_` is a placeholder in either form.
Use `lbrace` and `rbrace` for braces in TOML definitions. TOML arrays also accept
literal brace entries such as `['{', '}']`. In DVK, `"{"` and `"}"` also work directly.
A standalone `@` is a symbol, while `@name` refers to an action.


```toml
[src]
def = "a b c"
[layer-caps]
def = "A B C"
[layer-caps.remaps]
x = "X"
y = "Y"
z = "Z"
5 = "#"
```

```dvk
src { a b c }

layer-caps {
    def { A B C }
    remaps {
        x: X
        y: Y
        z: Z
        5: "#"
    }
}
```

See also [/examples/shifted-letters.toml](/examples/shifted-letters.toml).

Mouse buttons are configured as keys and work in `remaps`, `def`, `taps`, `tap-dance`, `keys`, `send-keys`, modifier chords, and `def-<key>` conditions:

| Button       | Canonical      | Aliases                                       |
| ------------ | -------------- | --------------------------------------------- |
| Left         | `mouseleft`    | `mouse-left`, `leftclick`, `left-click`       |
|              |                | `lclick`, `mlft`, `lmb`                       |
|              |                | `mb1`, `mouse1`                               |
| Right        | `mouseright`   | `mouse-right`, `rightclick`, `right-click`    |
|              |                | `rclick`, `mrgt`, `rmb`                       |
|              |                | `mb2`, `mouse2`                               |
| Middle       | `mousemiddle`  | `mouse-middle`, `middleclick`, `middle-click` |
|              |                | `mclick`, `mmid`, `mmb`                       |
|              |                | `mb3`, `mouse3`                               |
| Back (X1)    | `mouseback`    | `mouse-back`                                  |
|              |                | `mbck`                                        |
|              |                | `mb4`, `mouse4`, `xbutton1`, `xbtn1`          |
| Forward (X2) | `mouseforward` | `mouse-forward`                               |
|              |                | `mfwd`                                        |
|              |                | `mb5`, `mouse5`, `xbutton2`, `xbtn2`          |

Holding a keyboard key remapped to a mouse button sends a single press and holds it for dragging without repeating clicks. Use [`send-keys`](#send-keys) to repeat clicks while held.

Mouse wheel directions are also configured as keys (`1` standard notch per event):

| Direction | Canonical    | Aliases                                               |
| --------- | ------------ | ----------------------------------------------------- |
| Up        | `wheelup`    | `wheel-up`, `mousewheelup`, `mouse-wheel-up`          |
|           |              | `scrollup`, `scroll-up`                               |
|           |              | `mwu`, `mwheelup`, `mwheel-up`                        |
| Down      | `wheeldown`  | `wheel-down`, `mousewheeldown`, `mouse-wheel-down`    |
|           |              | `scrolldown`, `scroll-down`                           |
|           |              | `mwd`, `mwheeldown`, `mwheel-down`                    |
| Left      | `wheelleft`  | `wheel-left`, `mousewheelleft`, `mouse-wheel-left`    |
|           |              | `scrollleft`, `scroll-left`                           |
|           |              | `mwl`, `mwheelleft`, `mwheel-left`                    |
| Right     | `wheelright` | `wheel-right`, `mousewheelright`, `mouse-wheel-right` |
|           |              | `scrollright`, `scroll-right`                         |
|           |              | `mwr`, `mwheelright`, `mwheel-right`                  |

Holding a keyboard key remapped to a wheel key repeats scrolling while held. For custom or fractional scroll amounts, use the [`wheel`](#wheel) action.

See also [/examples/mouse.toml](/examples/mouse.toml).

### Multi-tap

`taps` maps a sequence of two or more space-separated keys (or modifier chords) entered within a timeout to a key or action.
Define rules in `taps` inside `global` or a layer.

```toml
[layer.taps]
"a a a" = "3"                                              # default: timeout = "200ms"
"j k" = "esc"
"b b b" = { to = "3", timeout = "300ms" }                  # b b b -> 3
"C-x C-s" = { to = "C-s", timeout = "500ms" }
```

```dvk
layer {
    taps {
        a a a: 3
        j k: esc
        b b b { to: 3, timeout: 300ms }
        C-x C-s { to: C-s, timeout: 500ms }
    }
}
```

- `to` (required in option tables): Target key, modifier chord, `@action`, or inline action (same syntax as `remaps`).
- `timeout` (default `"200ms"`): Maximum press-to-press interval between consecutive taps (`d > 0`).

Prefix keys are always buffered until the sequence completes, times out, or is interrupted. For immediate per-tap output (for example emitting prefix keys and transforming only the final tap), use `tap-dance` with `"_"`.

See also [/examples/multi-tap.toml](/examples/multi-tap.toml).

### Tap-dance

`tap-dance` runs one target per tap for a sequence of two or more taps within a timeout.
Define rules in `tap-dance` inside `global` or a layer.

```toml
[layer.tap-dance]
a = ["x", "y", "z"]                                               # a -> x, a a -> x y, a a a -> x y z
"1 2 3" = ["x", "y", "z"]                                         # 1 -> x, 1 2 -> x y, 1 2 3 -> x y z
"q w e" = { to = ["x", "y", "z"], timeout = "300ms" }
"C-a" = ["_", "C-b", { send-keys = "c d" }]
```

```dvk
layer {
    tap-dance {
        a: x y z
        1 2 3: x y z
        q w e { to: x y z, timeout: 300ms }
        C-a: _ C-b (send-keys c d)
    }
}
```

- Key: A single key/chord (repeated to match the number of targets) or space-separated keys/chords of the same length. Cannot share its first key with `taps` or another `tap-dance` in the same stage.
- `to` (required in option tables): Two or more targets in a TOML array, a DVK list, or a DVK `to { ... }` block (same syntax as `remaps`).
- `timeout` (default `"200ms"`): Maximum press-to-press interval between consecutive taps (`d > 0`).

See also [/examples/tap-dance.toml](/examples/tap-dance.toml).

### Base layer and layer stack

Layers are organized into a **base layer** and a **layer stack**.
The base layer is always active, and the layer stack is empty by default.
The base layer can be switched with [`layer-switch`](#layer-switch) and the layer stack can be modified with [`layer-toggle`](#layer-toggle).

[`layer-toggle`](#layer-toggle) pushes and pops layers on the **layer stack**.
The top layer in the stack is active, and its mappings are used for remaps.
When the stack is empty, the base layer is active.

The **layer stack** holds one temporary entry for each pressed
[`layer-toggle`](#layer-toggle) key. Pressing a toggle key adds its entry to
the top of the stack. Repeating that key moves its existing entry to the top.
Releasing a toggle key removes its entry from any position in the stack.

The top entry determines which layer supplies the layer-specific mappings.
When the stack is empty, the base layer supplies those mappings. For example,
with `layer1` as the base, pressing toggles for `layer2` and then `layer3`
makes `layer3` active. Switching the base to `layer4` and releasing the
`layer2` toggle leaves `layer3` active. Releasing the last toggle then
activates `layer4`.

See also [/examples/base-layer-and-layer-stack.toml](/examples/base-layer-and-layer-stack.toml).

## Actions

### User-defined Actions

Define named actions in `actions` inside `global` or a layer, and reference them as `@action-name` in `def`, `remaps`, or [multi-actions](#multi).

```toml
[src]
def = '1 2 3'
[global]
remaps = { 0 = '@global-action' }
[layer1]
remaps = { a = '@layer-action' }
def = '@layer-action @global-action _'
[global.actions]
global-action = { send-keys = '1' }
[layer1.actions]
layer-action = { send-keys = 'b' }
```

```dvk
src { 1 2 3 }
global {
    remaps {
        0: @global-action
    }
    actions {
        global-action: send-keys 1
    }
}
layer1 {
    def { @layer-action @global-action _ }
    remaps {
        a: @layer-action
    }
    actions {
        layer-action: send-keys b
    }
}
```

### Inline Actions

Write actions directly in `remaps` or `def` in the global section or a layer.

In TOML:

- In `remaps` and array-form `def` (`def = [...]`), inline tables, [multi-action](#multi) arrays, and action string [shorthand](#shorthand) (`'noop'`, `'passthrough'`, `'pause'`, `'resume'`, `'exit'`, `'_'`, positive durations such as `'100ms'`, and space-separated multi-key strings such as `'ctrl c'`) are supported.
- In string-form `def` (`def = '...'`), single-token shorthand (`'noop'`, `'passthrough'`, `'pause'`, `'resume'`, `'exit'`, and positive durations) are supported.
- Single-key strings (e.g., `'b'`) remain regular key remaps, and modifier chords (e.g., `'C-c'`) in `remaps` remain chord remaps.

In TOML `def`, a top-level `'_'` remains a placeholder that passes the key to the next stage. To write an inline [`passthrough`](#passthrough) action directly in `def`, use `'passthrough'`, `{ passthrough = [] }`, or `{ _ = [] }` (`'_'` inside a multi-action array still means `passthrough`).

`@action-name` references inside an inline multi-action follow the [lookup](#lookup) rules of the enclosing table, and matching an inline action short-circuits all remaining remap stages.

In DVK, `remaps` accepts bare action commands such as `send-keys a b`.
Both `remaps` and definition blocks accept inline multi-actions such as
`(step1, step2)`, calls such as `(action args)`, multi-key shorthand such as
`(ctrl c)`, and single-token shorthands. At the top level of a definition,
`_` is a placeholder and `passthrough` or `(_)` ends remapping.

```toml
default = 'nav'

[src]
def = '1 2 3'

[global.actions]
shared = { send-keys = 'g' }

[global.remaps]
0 = { send-keys = '1' }
1 = 'noop'
2 = 'ctrl c'

[nav]
def = [
    { send-keys = 'x' },
    '_',
    [{ layer-toggle = 'nav' }, '_'],
]

[nav.remaps]
a = [{ send-keys = 'x' }, '10ms', '@shared']
b = [{ layer-toggle = 'nav' }, '_']
```

```dvk
src { 1 2 3 }
global {
    actions {
        shared: send-keys g
    }
    remaps {
        0: send-keys 1
        1: noop
        2: (ctrl c)
    }
}
nav {
    def { (send-keys x) _ (layer-toggle nav, _) }
    remaps {
        a: (send-keys x, 10ms, @shared)
        b: (layer-toggle nav, _)
    }
}
```

See also [/tests/actions/inline-actions.toml](/tests/actions/inline-actions.toml) and [/tests/actions/def-inline-actions.toml](/tests/actions/def-inline-actions.toml).

### Lookup

Action references (`@action-name`) are resolved by where they are declared, not by runtime state such as the active layer or layer stack.

- The global section searches only its own `actions`.
- A layer searches its own `actions` first, then the global `actions`.

```toml
[global]
remaps = { 0 = '@act' }
[layer1]
remaps = { a = '@act', b = '@act0' }
[global.actions]
act0 = { send-keys = '0' }
act = { send-keys = '1' }
[layer1.actions]
act = { send-keys = 'b' }
```

```dvk
global {
    remaps {
        0: @act
    }
    actions {
        act0: send-keys 0
        act: send-keys 1
    }
}

layer1 {
    remaps {
        a: @act
        b: @act0
    }
    actions {
        act: send-keys b
    }
}
```

While `layer1` is active:

- `0` sends `1` because `0 = '@act'` is declared in `[global]`, which only searches `[global.actions]`.
- `a` sends `b` because `a = '@act'` is declared in `[layer1]`, where `[layer1.actions]` takes precedence over `[global.actions]`.
- `b` sends `0` because `act0` is not in `[layer1.actions]`, so lookup falls back to `[global.actions]`.

See also [/tests/actions/action-lookup.toml](/tests/actions/action-lookup.toml).

### Syntax

| Form                      | TOML                          | DVK                                  |
| ------------------------- | ----------------------------- | ------------------------------------ |
| Action with arguments     | `{ send-keys = ["a", "b"] }`  | `send-keys a b` or `(send-keys a b)` |
| Single argument           | `{ layer-toggle = "nav" }`    | `layer-toggle nav`                   |
| Zero arguments            | `"noop"` or `{ noop = [] }`   | `noop` or `(noop)`                   |
| Action reference          | `"@copy"`                     | `@copy`                              |
| [Keys](#keys) shorthand   | `"ctrl c"`                    | `(ctrl c)`                           |
| [Delay](#delay) shorthand | `"100ms"`                     | `100ms`                              |
| Sequence                  | `["ctrl c", "10ms", "@next"]` | `((ctrl c), 10ms, @next)`            |

In DVK definitions, parenthesize any action call with arguments so it
counts as one entry in the layout.

#### Shorthand

Both formats accept action names such as `noop`, action references, key
shorthands, and positive Go duration strings such as `100ms` and `1.5s`.
Use a string in TOML or a bare token in DVK. For a multi-key shorthand,
use a space-separated string in TOML or parentheses in DVK.

#### Multi

Use a TOML array, or a DVK `{ ... }` block or `(step1, step2)` sequence, to run
multiple actions in order. Each step can be an action call, an in-scope reference, or a shorthand.
In DVK, write one step per line in a `name { ... }` block. Blocks work in
`actions`, `remaps`, and the `to` option of `taps`. Use `(step1, step2)` for
one-line sequences and in `def` and `tap-dance`; only commas separate its steps.
Nested DVK sequences are invalid.


```toml
default = "main"

[nav]

[main.actions]
ab = [{ send-keys = "a" }, { send-keys = "b" }]
abcd = ["@ab", { send-keys = "c d" }]
copy-and-nav = ["ctrl c", { layer-switch = "nav" }]
```

```dvk
default: main
nav {}

main {
    actions {
        ab: (send-keys a, send-keys b)
        abcd: (@ab, send-keys c d)
        copy-and-nav {
            (ctrl c)
            layer-switch nav
        }
    }
}
```

```toml
[layer]

[global.actions]
toggle-and-send = [{ layer-toggle = "layer" }, '_']
```

```dvk
layer {}

global {
    actions {
        toggle-and-send: (layer-toggle layer, _)
    }
}
```

Limits apply to multi-actions.

- Layer switches and toggles in a multi-action take effect after all key output succeeds.
- A multi-action can expand up to 4,096 steps from references (repeated references count each time they appear).
- Across the configuration, referenced steps and their individual keys count toward a shared limit of 65,536.

See also [/examples/multi.toml](/examples/multi.toml).

### Pause, Resume, Exit

Use [`pause`](#pause), [`resume`](#resume), and [`exit`](#exit) to control DvorakZ.

```toml
[global.remaps]
'C-S-p' = 'pause'
'C-S-r' = 'resume'
'C-S-q' = 'exit'
```

```dvk
global {
    remaps {
        C-S-p: pause
        C-S-r: resume
        C-S-q: exit
    }
}
```

While paused, DvorakZ passes through normal input. It matches standalone
`pause`, `resume`, and `exit` actions in the global `remaps` against the
physical key and modifiers. These bindings can be written inline or refer to
named actions in the global `actions`. Among matching control bindings, the
usual chord precedence applies. To resume from any layer, configure a
standalone global `resume` binding before pausing.

See also [/examples/pause-resume-exit.toml](/examples/pause-resume-exit.toml).

### Pre-defined Actions

#### noop

Does nothing. Useful for disabling a key.

```toml
[global]
remaps = { a = '@disable-key' }
[global.actions]
disable-key = 'noop' # or { noop = [] }
```

```dvk
global {
    remaps {
        a: @disable-key
    }
    actions {
        disable-key: noop
    }
}
```

#### keys

Presses and holds one or more keys, similar to `remaps`. Accepts a space-separated string or an array of key names.

With multiple keys, pressing the trigger presses and holds all keys in order, auto-repeat repeats all keys in order, and releasing the trigger releases them in reverse order.

```toml
[global.actions]
copy = 'ctrl c'                            # ctrl:down c:down c:up ctrl:up
abc = { keys = 'a b c' }                   # a:down b:down c:down c:up b:up a:up
hyper = { keys = ['ctrl', 'shift', 'alt'] }
```

```dvk
global {
    actions {
        copy: (ctrl c)   // ctrl:down c:down c:up ctrl:up
        abc: keys a b c  // a:down b:down c:down c:up b:up a:up
        hyper: keys ctrl shift alt
    }
}
```

`keys` and `send-keys` also accept modifier chords such as `C-c`.

See also [/examples/keys.toml](/examples/keys.toml).

#### send-keys

Presses and releases each key in order, including modifiers. Accepts a space-separated string or an array of key names. Use [`keys`](#keys) instead when you want to hold a key combination.

```toml
[global.actions]
send-abc1 = { send-keys = 'a b c' }
send-abc2 = { send-keys = ['a', 'b', 'c'] }
modifier = { send-keys = ['ctrl', 'c'] } # ctrl:down ctrl:up c:down c:up
save = { send-keys = 'C-x C-s' }
```

```dvk
global {
    actions {
        send-abc1: send-keys a b c
        send-abc2: send-keys a b c
        modifier: send-keys ctrl c // ctrl:down ctrl:up c:down c:up
        save: send-keys C-x C-s
    }
}
```

While the trigger key is held down, the sequence repeats until the key is released:

```toml
[global.actions]
abc = { send-keys = "a b c" }
[global.remaps]
a = "@abc"

# Holding `a` sends `a:down a:up b:down b:up c:down c:up a:down a:up ...` until `a` is released.
```

```dvk
global {
    actions {
        abc: send-keys a b c
    }
    remaps {
        a: @abc
    }
}

// Holding `a` sends `a:down a:up b:down b:up c:down c:up a:down a:up ...` until `a` is released.
```

#### unicode

Types text, including characters that are not on the keyboard. Accepts a string or an array of strings, which are joined.
A string in the form `U+XXXX` is a code point.

```toml
[global.actions]
e-acute = { unicode = 'é' }
code-point = { unicode = 'U+00E9' } # é
hello = { unicode = 'こんにちは' }
joined = { unicode = ['na', 'U+00EF', 've'] } # naïve
```

```dvk
global {
    actions {
        e-acute: unicode é
        code-point: unicode U+00E9 // é
        hello: unicode こんにちは
        joined: unicode na U+00EF ve // naïve
    }
}
```

In DVK, arguments are joined without spaces. Quote text that contains spaces or DVK syntax.

The text repeats while the trigger key is held down. Control characters are not allowed; use [`send-keys`](#send-keys) for keys such as Enter and Tab.

See also [/examples/unicode.toml](/examples/unicode.toml) and [/examples/unicode.dvk](/examples/unicode.dvk).

#### passthrough

Keeps the current key, including any remap applied by an earlier stage, and skips all subsequent stages.
Use `_` as an alias for `passthrough`. Use either name as a zero-argument action.

```toml
[global.actions]
pass1 = { passthrough = [] }
pass2 = { _ = [] }
pass3 = 'passthrough'
pass4 = '_'
```

```dvk
global {
    actions {
        pass1: passthrough
        pass2: _
        pass3: passthrough
        pass4: _
    }
}
```

A multi-action can contain at most one `passthrough` step, including one expanded from an action reference.
A tap emits the current key at that step, a physical press holds the key until physical release, and a repeat emits a repeat of that key at the same step.

```toml
[global.actions]
keep-and-send = ['_', { send-keys = 'a b c' }]

[global.remaps]
0 = '@keep-and-send'
```

```dvk
global {
    actions {
        keep-and-send: (_, send-keys a b c)
    }
    remaps {
        0: @keep-and-send
    }
}
```

#### layer-switch

Switches the base layer by name. While any `layer-toggle` keys are
held, the highest-priority toggle remains active. The new base layer becomes
active when the last toggle key is released.

```toml
[nav]

[global.actions]
switch-to-nav = { layer-switch = "nav" }
```

```dvk
nav {}

global {
    actions { switch-to-nav: layer-switch nav }
}
```

#### layer-toggle

Pushes a layer by name onto the [layer stack](#base-layer-and-layer-stack) while the trigger key is held.

```toml
[layer]

[global.actions]
toggle-layer = { layer-toggle = "layer" } # toggle layer while the trigger key is held
```

```dvk
layer {}

global {
    actions {
        toggle-layer: layer-toggle layer // toggle layer while the trigger key is held
    }
}
```

See also [/examples/layer-toggle.toml](/examples/layer-toggle.toml).

#### delay

Pauses execution before continuing to the next step in a multi-action.
`delay` takes a single positive duration string parsed with Go's `time.ParseDuration` (supported units: `ns`, `us`/`µs`, `ms`, `s`, `m`, `h`, such as `'100ms'` or `'1.5s'`, strictly greater than `0`).
TOML accepts `{ delay = ['100ms'] }`, `{ delay = '100ms' }`, or `'100ms'`.
DVK accepts `delay 100ms`, `(delay 100ms)`, or `100ms`.

```toml
[global.actions]
wait = '100ms'
with-delay = [{ send-keys = 'a' }, { delay = ['100ms'] }, { send-keys = 'b' }]
shorthand = [{ send-keys = 'c' }, '10ms', { send-keys = 'd' }]
```

```dvk
global {
    actions {
        wait: 100ms
        with-delay: (send-keys a, delay 100ms, send-keys b)
        shorthand: (send-keys c, 10ms, send-keys d)
    }
}
```

See also [/examples/delay.toml](/examples/delay.toml).

#### wheel

Sends a mouse wheel scroll event with a direction (`up`, `down`, `left`, or `right`) and an optional positive scroll amount in notches (default `1`, where `1` notch equals `120` Windows wheel delta). Fractional values such as `0.5` (`60` delta) are supported for fine scrolling.
TOML accepts `{ wheel = 'up 3' }`, `{ wheel = ['down', '0.5'] }`, or `{ wheel = 'left' }`.
DVK accepts `wheel up 3`, `(wheel down 0.5)`, or `wheel left`.

```toml
[global.actions]
scroll-fast = { wheel = 'up 3' }
scroll-fine = { wheel = ['down', '0.5'] }
```

```dvk
global {
    actions {
        scroll-fast: wheel up 3
        scroll-fine: (wheel down 0.5)
    }
}
```

Holding a key bound to `wheel` repeats the scroll event on keyboard auto-repeat. See also [/examples/mouse.toml](/examples/mouse.toml).

#### pause

Suspends remapping until resumed. It takes no arguments and can be written
as `'pause'` or `{ pause = [] }` in TOML, or as `pause` in DVK. Pressing it again while paused leaves
remapping suspended.

Pause stops remapping new key presses and suppresses repeats from held
remaps. Running multi-actions continue through any remaining steps and delays,
including when one of their steps is `pause`. Held keys and temporary layers
keep their usual release behavior.

See [Pause, Resume, Exit](#pause-resume-exit) for details.

#### resume

Resumes remapping for new key presses. It takes no arguments and can be
written as `'resume'` or `{ resume = [] }` in TOML, or as `resume` in DVK. Keys already held keep their
press-time handling through release. A `resume` step in a running multi-action
re-enables remapping before the sequence continues. If remapping is already
active, the step leaves the state unchanged.

See [Pause, Resume, Exit](#pause-resume-exit) for details.

#### exit

Exit DvorakZ immediately with status 0.

```toml
[global.remaps]
'C-S-q' = 'exit'
```

```dvk
global {
    remaps {
        C-S-q: exit
    }
}
```

See [Pause, Resume, Exit](#pause-resume-exit) for details.

#### clipboard

Writes a text string to the system clipboard as-is (without newline conversion) on key press, ignoring auto-repeat. A macro that uses the clipboard after sending keys does not repeat. Passing an empty string `""` clears the clipboard.

```toml
[global.remaps]
a = { clipboard = "hello" }
b = { clipboard = "" }
```

```dvk
global {
    remaps {
        a: clipboard hello
        b: clipboard ""
    }
}
```

#### clipboard-clear

Clears the system clipboard on key press. Takes no arguments.

```toml
[global.remaps]
c = "clipboard-clear"
```

```dvk
global {
    remaps {
        c: clipboard-clear
    }
}
```

#### clipboard-save / clipboard-restore

`clipboard-save` saves the current clipboard content, including images and files, into an optional named slot (default slot when omitted). `clipboard-restore` restores the saved slot without consuming it; restoring an unsaved slot does nothing. Saved slots are cleared on exit.

- Content that only the source application can provide is not saved, such as attachments copied from some mail applications. If nothing can be saved, the macro stops before changing the clipboard.
- Content excluded from clipboard history stays excluded when restored.
- When a macro saves and later restores a slot, the restore also runs if the macro is interrupted. If such macros overlap, even with different slots, the last one restores the original content. If you use another clipboard action in the meantime, the macro restores its result instead.
- The restore also replaces anything you copy in an application before it runs, so keep the delay short.
- Use `send-keys` to paste. A held `ctrl` stays down until the macro ends and also affects keys typed in the meantime.
- Another application can delay clipboard actions. Like `delay`, this also delays later steps and layer changes in the same macro.

```toml
[global.actions]
paste-hello = [
  "clipboard-save",
  { clipboard = "hello" },
  { send-keys = "C-v" },
  "100ms",
  "clipboard-restore",
]
save-one = { clipboard-save = "slot1" }
restore-one = { clipboard-restore = "slot1" }
```

```dvk
global {
    actions {
        paste-hello {
            clipboard-save
            clipboard hello
            send-keys C-v
            100ms
            clipboard-restore
        }
        save-one: clipboard-save slot1
        restore-one: clipboard-restore slot1
    }
}
```

#### clipboard-swap

Swaps clipboard content on key press:
- Zero or one ID (`clipboard-swap`, `{ clipboard-swap = "slot1" }` / `clipboard-swap slot1`): swaps the system clipboard with the named slot (default slot when omitted).
- Two IDs (`{ clipboard-swap = ["slot1", "slot2"] }` / `clipboard-swap slot1 slot2`): swaps two saved slots without modifying the system clipboard.

See also [/examples/clipboard.toml](/examples/clipboard.toml).

## Application

### Layer switching

Switching base layer for a specific application with `app` entries.

In `.dvk`, write an `app` block for each entry:

```dvk
app { exe: firefox.exe, layer: firefox }
app { exe: C:\Program Files\Microsoft VS Code\Code.exe, layer: code }
app { class: Chrome_WidgetWin_1, layer: chromium }  // Chromium-based applications

app {
  exe: msedge.exe
  title: \bgithub\b
  ignore-case: true
  layer: github
}
```

In `.toml`, use the `app` array:

```toml
[[app]]
exe = "firefox.exe"
layer = "firefox"

[[app]]
exe = 'C:\Program Files\Microsoft VS Code\Code.exe'
layer = "code"

[[app]]
class = "Chrome_WidgetWin_1" # Chromium-based applications
layer = "chromium"

[[app]]
exe = "msedge.exe"
title = '\bgithub\b'
ignore-case = true
layer = "github"
```

- `exe`: Executable file name or absolute path, or an [array](#several-executables) of them. The direction of slashes is ignored. `bin` is an alias.
- `class`: Class name of the focused top-level window.
- `title`: Title of the focused top-level window.
- `layer` (required): Layer used as the [base layer](#base-layer-and-layer-stack) while the application has the focus.
- `regex`: Whether `exe`, `class`, and `title` are [regular expressions](#regular-expressions).
- `ignore-case`: Whether `exe`, `class`, and `title` ignore case.
- `not`: Conditions that [must not match](#negation).

`regex` and `ignore-case` apply to all conditions of the entry. Without them, each condition uses its own default:

| Condition | Default `regex` | Default `ignore-case` | Matches with `regex = false` | Matches with `regex = true`                          |
| --------- | --------------- | --------------------- | ---------------------------- | ---------------------------------------------------- |
| `exe`     | `false`         | `true`                | File name or absolute path   | Any part of the full path, with `\` as the separator |
| `class`   | `false`         | `true`                | Whole class name             | Any part of the class name                           |
| `title`   | `true`          | `false`               | Any part of the title        | Any part of the title                                |

Specify at least one of `exe`, `class`, `title`, and `not`. An entry matches only when all of its conditions match.
If several entries match, the one with the most conditions is used. Among entries with the same number of conditions, `title` takes precedence over `exe`, and `exe` over `class`. For `exe`, a full path takes precedence over a file name, and a file name over a regular expression. For `class`, a name takes precedence over a regular expression. If entries are still equal, the first one is used.

The layer follows title changes while the window keeps the focus, such as switching browser tabs.

Run `dvorakz --debug` to print the `exe`, `class`, and `title` of the focused window.

Leaving the application restores the previous base layer.
A [`layer-switch`](#layer-switch) in the application takes effect immediately, and the selected layer remains the base layer after leaving it.
The `layer` of an entry is selected again when the focus returns from a window that the entry does not match. Moving between windows or applications that match the same entry keeps the manually selected layer.

`app` is a reserved name. In `.dvk`, define a layer with this name with `layer app { ... }`. In `.toml`, it cannot be used as a layer name.

In `.dvk`, text without quotes may contain spaces. Quote it if it contains `,`, `{`, `}`, `//`, or `/*`, and write `\` as `\\` within quotes.

For Microsoft Store apps, use the file name of the app itself, such as `CalculatorApp.exe`, not `ApplicationFrameHost.exe`, which never matches.
Avoid full paths for these apps because the path contains the version number and changes on updates.
While such an app is starting, the previous layer stays active until the app is identified, for up to five seconds.
The `class` of these apps is that of the surrounding frame, usually `ApplicationFrameWindow`.

See also [/examples/application-layer.toml](/examples/application-layer.toml).

#### Several executables

Use a list to match any of several executables:

```dvk
app { exe { chrome.exe, firefox.exe }, layer: browser }
```

```toml
[[app]]
exe = ["chrome.exe", "firefox.exe"]
layer = "browser"
```

- `exe` and its alias `bin` are merged if both are used, so `exe = "chrome.exe"` with `bin = "firefox.exe"` has the same meaning.
- Each executable has its own precedence, so a full path in the list still takes precedence over a file name in another entry.

#### Negation

An entry does not match windows that match `not`.

```dvk
app {
  class: Chrome_WidgetWin_1
  not { exe: Code.exe }
  layer: chromium
}
```

```toml
[[app]]
class = "Chrome_WidgetWin_1"
not = { exe = "Code.exe" }
layer = "chromium"
```

Omit `exe`, `class`, and `title` to use the layer in every other window. Repeat `not` in `.dvk`, or use an array in `.toml`, to list several conditions:

```dvk
app {
  not { exe: game.exe }
  not { exe: slack.exe, title: ^Huddle }
  layer: typing
}
```

```toml
[[app]]
not = [
    { exe = "game.exe" },
    { exe = "slack.exe", title = "^Huddle" },
]
layer = "typing"
```

- Each `not` takes `exe`, `class`, `title`, `regex`, and `ignore-case`. The flags of the entry do not apply to `not`.
- With several `not`, the entry matches only windows that match none of them. A `not` matches when all of its conditions match.
- A window rejected by `not` can still match other entries. If none match, the previous base layer is used.
- If Windows does not let DvorakZ identify the executable, as with some protected games, `exe` conditions in `not` are assumed to match.
- `not` does not affect which entry takes precedence. An entry with only `not` comes after all entries with `exe`, `class`, or `title`.

See also [/examples/application-layer-not.toml](/examples/application-layer-not.toml).

#### Regular expressions

With `regex = true`, `exe`, `class`, and `title` are all regular expressions in [Go syntax](https://pkg.go.dev/regexp/syntax).
With `regex = false`, they are all taken literally.

```dvk
app { exe: \\(chrome|msedge)\.exe$, regex: true, layer: browser }
app { title: C++ (draft), regex: false, layer: draft }
```

```toml
[[app]]
exe = '\\(chrome|msedge)\.exe$'
regex = true
layer = "browser"

[[app]]
title = "C++ (draft)"
regex = false
layer = "draft"
```

Use `^` and `$` to match the whole value. In `.toml`, use literal strings (`'...'`) to avoid escaping backslashes.

## Environment conditional configuration

Apply settings only when an environment variable matches.

In `.dvk`, put them in an `env <condition> { ... }` block, at the top level or inside `global`, a layer, or tables such as `remaps`:

```dvk
src { 1 2 3 }
env LAYOUT=alt {
  src { 4 5 6 }
}

global {
  remaps {
    a: b
    env LAYOUT=alt { a: c }
  }
}
```

In `.toml`, add `"env:<condition>"` as a table segment, or append `:env:<condition>` to a key:

```toml
[src]
def = '1 2 3'
"def:env:LAYOUT=alt" = '4 5 6'

[global.remaps]
a = "b"
[global.remaps."env:LAYOUT=alt"]
a = "c"
```

| `.dvk`           | `.toml`          | Matches when         |
| ---------------- | ---------------- | -------------------- |
| `env VAR`        | `env:VAR`        | `VAR` is not empty   |
| `env VAR=value`  | `env:VAR=value`  | `VAR` is `value`     |
| `env VAR!=value` | `env:VAR!=value` | `VAR` is not `value` |

Unset variables are treated as empty. To require several conditions, nest the blocks or tables, or list them together, as in `env A=1 B!=2 { ... }` or `"a:env:A=1:env:B!=2"`.

When several definitions of the same setting match, the one with more conditions wins, then the later one in the file. Actions, taps, and other entries are replaced as a whole, and conditions inside an entry only affect that entry. A matching `include` also replaces the others instead of adding to them. This applies within one file. Included files are then [merged](#include) as usual.

In `.dvk`, `app` blocks in an `env` block, and `not` blocks in an `env` block of an `app`, are added to the others instead of replacing them:

```dvk
env WORK=1 {
  app { exe: slack.exe, layer: chat }
}
```

In `.toml`, an [`[[app]]`](#layer-switching) entry, or a table in the array of its `not`, is ignored if none of its settings match. If every entry is ignored, the array does not replace the `app` of included files:

```toml
[[app]]
"env:WORK=1" = { exe = "slack.exe", layer = "chat" }
```

Problems that would occur with other values of the variables are printed as warnings. Run `dvorakz --print-config` to see the resolved configuration.

See also [/examples/env-conditional.toml](/examples/env-conditional.toml).

## Non-US keyboards

Key names follow the US layout, so on non-US keyboards a key's printed label can differ from its config name (for example, JIS `:` is `quote`). To find a key's config name on Windows, run:

```powershell
.\dvorakz.exe --config empty.toml --debug=trace
```

Press the key and read `key=...` from the `input` log line (`unsupported` keys cannot be used):

```text
dvorakz: debug: input sc=0x28 vk=0xBA key=quote (down)
```

Shifted symbol shorthands (`!`, `@`, `?`, etc.) also follow the US layout; use `S-<key>` instead.

## Tips

### One-shot layer

Combine a key output step with [`layer-switch`](#layer-switch) in a [multi-action](#multi) to return to the base layer automatically after one press:

```toml
default = 'symbols'

[base]

[symbols.actions]
send-one = [{ send-keys = '1' }, { layer-switch = 'base' }]
copy = ['ctrl c', { layer-switch = 'base' }]

[symbols.remaps]
a = '@send-one'
c = '@copy'
```

```dvk
default: symbols

base {}

symbols {
    actions {
        send-one: (send-keys 1, layer-switch base)
        copy: ((ctrl c), layer-switch base)
    }
    remaps {
        a: @send-one
        c: @copy
    }
}
```

See the runnable example in [/examples/tips/one-shot-layer.toml](/examples/tips/one-shot-layer.toml).

See also [/tests/actions/multi-action.toml](/tests/actions/multi-action.toml).

### Keep key behavior while toggling a layer

Combine [`layer-toggle`](#layer-toggle) with `_` ([`passthrough`](#passthrough)) in a multi-action to keep the trigger key's normal behavior while also activating a layer for as long as the key is held:

```toml
default = 'base'

[base]

[nav]

[global.actions]
nav-while-held = [{ layer-toggle = 'nav' }, '_']

[global.remaps]
# Keep Left Ctrl working normally while activating `nav` while held.
lctl = '@nav-while-held'
```

```dvk
default: base

base {}

nav {}

global {
    actions {
        nav-while-held: (layer-toggle nav, _)
    }
    remaps {
        // Keep Left Ctrl working normally while activating `nav` while held.
        lctl: @nav-while-held
    }
}
```

See the runnable example in [/examples/tips/toggle-layer-with-passthrough.toml](/examples/tips/toggle-layer-with-passthrough.toml).

See also [/tests/layers/layer-toggle-multi.toml](/tests/layers/layer-toggle-multi.toml).

### Lock in a key and skip later stages

Because [`passthrough`](#passthrough) skips all remaining stages, you can use it in an earlier stage (such as `[global.remaps]` or `[<layer>].def`) to prevent later stages from remapping a key:

```toml
[global.actions]
keep-key = 'passthrough'

[global.remaps]
# Keep `esc` unchanged across every layer, even if a layer remaps it.
esc = '@keep-key'
# Remap `a` -> `b` globally; `[layer].def` below locks it in as `b`.
a = 'b'

[src]
def = 'a b'

[layer]
def = ['_', '@keep-key'] # `b` skips `[layer.remaps]`
remaps = { esc = 'x', b = 'y' }
```

```dvk
global {
    actions {
        keep-key: passthrough
    }
    remaps {
        // Keep `esc` unchanged across every layer, even if a layer remaps it.
        esc: @keep-key
        // Remap `a` -> `b` globally; `def` in `layer` below locks it in as `b`.
        a: b
    }
}

src { a b }

layer {
    def { _ @keep-key } // `b` skips `remaps`
    remaps {
        esc: x
        b: y
    }
}
```

See the runnable example in [/examples/tips/skip-later-stages.toml](/examples/tips/skip-later-stages.toml).

See also [/tests/actions/passthrough-stages.toml](/tests/actions/passthrough-stages.toml).

### Dedicated modifier trigger without OS output

Bind a modifier key to [`noop`](#noop) (or a non-output action such as `layer-toggle`) to suppress sending that modifier to the OS while still matching modifier chords internally:

```toml
[global.actions]
block = 'noop'

[global.remaps]
# Suppress Right Alt to the OS and use it strictly as a `RM-*` chord trigger.
ralt = '@block'
RM-h = 'left'
RM-j = 'down'
RM-k = 'up'
RM-l = 'right'
```

```dvk
global {
    actions {
        block: noop
    }
    remaps {
        // Suppress Right Alt to the OS and use it strictly as a `RM-*` chord trigger.
        ralt: @block
        RM-h: left
        RM-j: down
        RM-k: up
        RM-l: right
    }
}
```

See the runnable example in [/examples/tips/dedicated-modifier.toml](/examples/tips/dedicated-modifier.toml).

### Delayed macros and hold-delayed layer toggles

Use [`delay`](#delay) in a multi-action to pause between `send-keys` sequences, or place a delay before [`layer-toggle`](#layer-toggle) so the layer only activates when the key is held longer than the delay (releasing early skips the toggle):

```toml
default = 'base'

[base]

[nav]

[global.actions]
quit = [{ send-keys = 'esc' }, '50ms', { send-keys = 'w q ret' }]
nav-after-hold = ['200ms', { layer-toggle = 'nav' }]

[global.remaps]
# Pause between key sequences while an application responds.
f13 = '@quit'
# Activate `nav` only when held for at least 200ms.
f14 = '@nav-after-hold'
```

```dvk
default: base

base {}

nav {}

global {
    actions {
        quit: (send-keys esc, 50ms, send-keys w q ret)
        nav-after-hold: (200ms, layer-toggle nav)
    }
    remaps {
        // Pause between key sequences while an application responds.
        f13: @quit
        // Activate `nav` only when held for at least 200ms.
        f14: @nav-after-hold
    }
}
```

See the runnable example in [/examples/tips/delayed-actions.toml](/examples/tips/delayed-actions.toml).

See also [/tests/delay/delay-basic.toml](/tests/delay/delay-basic.toml) and [/tests/delay/delay-keys-and-layers.toml](/tests/delay/delay-keys-and-layers.toml).

### Side-specific modifier overrides

Modifier chords match more specific bindings first (more modifiers, then side-specific over side-agnostic), so a general rule and a side-specific override can coexist:

```toml
[global.remaps]
C-a = 'home'  # Matches either Ctrl + a
RC-a = 'end'  # Takes precedence for Right Ctrl + a
```

```dvk
global {
    remaps {
        C-a: home  // Matches either Ctrl + a
        RC-a: end  // Takes precedence for Right Ctrl + a
    }
}
```

See the runnable example in [/examples/tips/side-specific-modifiers.toml](/examples/tips/side-specific-modifiers.toml).

### Minimal config without `src` or `def`

If you only need targeted remaps or modifier shortcuts rather than a full layout, omit `src` and `def` and define only `remaps`:

```toml
[global.remaps]
caps = 'ctrl'
C-a = 'home'
C-e = 'end'
```

```dvk
global {
    remaps {
        caps: ctrl
        C-a: home
        C-e: end
    }
}
```

See the runnable example in [/examples/tips/minimal-config.toml](/examples/tips/minimal-config.toml).

See also [/examples/no-def.toml](/examples/no-def.toml).

### Modular configs and per-machine overrides

Split shared layouts and keybinds into separate files with
[`include`](#include), then override or reset individual bindings in the root
file.

```toml
include = ["base-dvorak.toml", "emacs-nav.toml"]

[global.actions]
keep-caps = "passthrough"

# Override a single binding on this machine to pass through unchanged.
[global.remaps]
caps = '@keep-caps'
```

```dvk
include { base-dvorak.dvk, emacs-nav.dvk }

global {
    actions {
        keep-caps: passthrough
    }
    // Override a single binding on this machine to pass through unchanged.
    remaps {
        caps: @keep-caps
    }
}
```

See the runnable example in [/examples/tips/modular-config.toml](/examples/tips/modular-config.toml).
