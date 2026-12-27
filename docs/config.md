# Configuration Reference

## Format

DvorakZ is configured by toml file.

## Summary

- One layer, One table.
- Choose the starting layer with the top-level `default` key.
- There are some special string.
- String literals with prefixes have special meanings.
    - `#keyword` is pre-defined [keyword](#Keyword).

## Example

```toml
# Select the startup layer by its table name.
default = "qwerty"

[global]
remaps={ caps = 'ctrl', "0" = "@dv" }

[global.actions]
dv= { layer-switch = ['dvorak'] }

[src]
# define source layer. This layer is used as source of remapping.
def=[
    'grv', '1', '2', '3', '4', '5', '6', '7', '8', '9', '0', '-', '=', 'bspc',
    'tab', 'q', 'w', 'e', 'r', 't', 'y', 'u', 'i', 'o', 'p', '[', ']', '\',
    'caps', 'a', 's', 'd', 'f', 'g', 'h', 'j', 'k', 'l', ';', "{'}", 'ret',
    'lsft', 'z', 'x', 'c', 'v', 'b', 'n', 'm', ',', '.', '/', 'rsft',
    'lctl', 'lmet', 'lalt', 'spc', 'ralt', 'rmet', 'rctl',
]

[qwerty]
# No remaps, just inherit from `src`.

[dvorak]
# Define a layer with a string literal.
def='''
# Separate keys with `|` or whitespace.
_ 1 2 3 4 5 6 7 8 9 0 [ ] _
_|'|,|.|p|y|f|g|c|r|l|/|=|\
_|a|o|e|u|i|d|h|t|n|s|-|`|_
_|;|q|j|k|x|b|m|w|v|z|_
_ _ _ _ _ _ _
'''
```

## Test and Edit Config with the simulator

You can test and edit a configuration with `dvorakz simulator` without remapping your real
keyboard.

```sh
dvorakz simulator --config config.toml
```

Set `--keyboard=` to match the active input layout when you use the terminal:

| Value | Layout |
| --- | --- |
| `us` | US QWERTY (default) |
| `jis` | Japanese JIS |
| `de` | German QWERTZ |
| `fr` | French AZERTY (legacy) |

```sh
dvorakz simulator --keyboard=jis --config config.toml
```

The simulator uses the layout for both terminal input and the output text
preview. For example, on JIS the `:` key is read as `quote`, and an output
`quote` appears as `:` or `*` depending on Shift. The event log uses physical
key names. Keys that send the same character can still be indistinguishable.
The preview covers ordinary and shifted characters. AltGr and dead key
sequences depend on what the terminal reports.

## Print the resolved configuration

Run `dvorakz --print-config`

Terminal output uses syntax highlighting. Pipes and redirects receive plain
TOML. Set `NO_COLOR=1` to disable highlighting in a terminal. Highlighting is
also disabled when `TERM=dumb`.

## Include

Include other files by `include` key. It can be a string or an array of strings.

```toml
include = "base.toml"
# or
include = [
    "base1.toml",
    "base2.toml",
]
```

Declare `include` at the top level. Relative paths are resolved from the
directory of the file that declares them. Absolute paths and nested includes
are supported.

Files are merged in the listed order, followed by the file that declares
`include`. Tables merge recursively. When values conflict, the later value
wins. Arrays are replaced as a whole.

Includes must refer to regular files. Each configuration load can read up to
256 includes, counting repeated references. Configuration diagnostics can show
source lines from included files. Use include declarations and files you trust.

Included files are read sequentially on each load and reload rather than as a
single cross-file snapshot. To publish several configuration files as one
update, prepare the new includes under new paths, then atomically replace the
root file that references them.

### Example

```toml
# base1.toml
default = "base"
[src]
def = "1 2 3"
[base]
def = "a b c"
```

```toml
# base2.toml
[base.remaps]
a = "b"
```

```toml
# config.toml
include = ["base1.toml", "base2.toml"]
[base.remaps]
x = "y"
```

will be:

```toml
default = 'base'
[src]
def = '1 2 3'
[base]
def = 'a b c'
[base.remaps]
a = "b"
x = "y"
```

See also

- [/tests/include/include-single.toml](/tests/include/include-single.toml)
- [/tests/include/include-multi.toml](/tests/include/include-multi.toml).
- [/tests/include/include-override.toml](/tests/include/include-override.toml).

## Resolve Flow.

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
def = '1 2 3'
[global]
def = 'a _ _'
remaps = { a = '2' }
[layer]
def = 'x y z'
remaps = { y = '0' }
```

When this config, `1` will be mappend to `0`.

- `1` -> `a` by global `def`.
- `a` -> `2` by global `remaps`.
- `2` -> `y` by layer `def`.
- `y` -> `0` by layer `remaps`.

See also [/tests/remaps/remaps-flow.toml](/tests/remaps/remaps-flow.toml).

## default

Set `default` to the starting layer name before the first table header.

```
default = "default-layer"
```

To define the starting layer directly, use a `[default]` table. Its layer name
is `default`, so actions can switch to it by name.

```toml
[default.remaps]
caps = "ctrl"

[nav.remaps]
h = "left"
```

You can omit `default` if you define zero or one layer and no [`[[app]]`](#layer-switching).
If you define only one layer and omit `default`, that layer becomes the default.

## src

Define source layer.

### def

`[src].def` defines the input keys for global and layer `def`.

```toml
[src]
def = '1 2 3'
[layer]
def = 'a b c'
```

You can omit `[src]` when both `[global]` and all layers omit `def` (including shifting `def`). See [Minimal config without `[src]` or `def`](#minimal-config-without-src-or-def).

## Global

`[global]` is layer-independent mechanism. It has same config as a layer: `def`, `remaps`, `taps`, `tap-dance`, `actions` and others. It works layer-independently so affects all layers.

See [Layers](#layers) for config.

See [Resolve Flow](#resolve-flow) for details of how global config works.

## Layers

Layer can be defined in `[layer-name]` table.

If you don't need layer, you can omit it. If you don't define any layer, only global config is used.

### def

`def` is remap definition for `src` def. Each entry can be a target key, a `_` placeholder, an `@action-name` reference, or an [inline action](#inline-actions).

```toml
[src]
def = '1 2 3'
[layer]
def = 'a b c'
```

If `def` is not defined, `def` stage will be skipped (unless a matching shifting `def` is active).

#### shifting

Use `def-<condition>` or `"def:<condition>"` to select another definition while a key or modifier is held. You can define it in `[global]` or any layer:

```toml
[src]
def = '1 2 3'

[layer]
def = 'a b c'
def-0 = '0 1 2'
"def:ctrl" = 'x y z'
def-ctrl-shift = 'p _ r'
```

- The condition uses the same key names and modifier syntax as [`remaps`](#with-modifiers).
- `_` leaves that source key unchanged. It does not fall back to the base `def`.
- If multiple conditions match, the most specific one wins. A key cannot activate its own condition.
- Matching modifiers are consumed while the shifted definition emits its output.

See also [/examples/shifting-def.toml](/examples/shifting-def.toml), [/tests/definitions/def-shifting-basic.toml](/tests/definitions/def-shifting-basic.toml), [/tests/definitions/def-shifting-modifiers.toml](/tests/definitions/def-shifting-modifiers.toml), and [/tests/definitions/def-shifting-stages.toml](/tests/definitions/def-shifting-stages.toml).

### remaps

`remaps` is another way to define remaps. It's simple key-value table. Key is source key, value is target key or action.

```
[layer]
remaps = { a = 'b', c = 'd' }
```

#### With modifiers

`remaps` supports modifier chords on both the source and destination sides
Join one or more modifier prefixes and a main key with `-` or `+` (case-insensitive).

| Modifier    | Short | Key names | Side |
| ----------- | ----- | --------- | ---- |
| Ctrl        | `C`   | `ctrl` | Left or Right (Left on destination) |
| Left Ctrl   | `LC`  | `lctl`, `lctrl`, `leftctrl` | Left |
| Right Ctrl  | `RC`  | `rctl`, `rctrl`, `rightctrl` | Right |
| Shift       | `S`   | `shift` | Left or Right (Left on destination) |
| Left Shift  | `LS`  | `lsft`, `lshift`, `leftshift` | Left |
| Right Shift | `RS`  | `rsft`, `rshift`, `rightshift` | Right |
| Alt         | `M`   | `alt` | Left or Right (Left on destination) |
| Left Alt    | `LM`  | `lalt`, `leftalt` | Left |
| Right Alt   | `RM`  | `ralt`, `rightalt` | Right |
| Win         | `W`   | `win`, `windows`, `super`, `meta`, `met` | Left or Right (Left on destination) |
| Left Win    | `LW`  | `lmet`, `lwin`, `leftwin` | Left |
| Right Win   | `RW`  | `rmet`, `rwin`, `rightwin` | Right |

consumed modifiers are temporarily released while emitting remapped output (unless the destination also holds them)
and restored when the trigger key is released.

```toml
[global.remaps]
C-a = "home"
C-S-b = "end"
M-c = "C-c"
"ctrl+1" = "@to-layer1"
```

See also [/examples/remaps-with-modifiers.toml](/examples/remaps-with-modifiers.toml).

See [/docs/internal/remaps-with-modifiers.md](/docs/internal/remaps-with-modifiers.md) for runtime details

#### Capital Letter

`remaps` supports capital letters. You can use capital letters as source and destination keys.

```toml
[global.remaps]
A = "B"
```

US shifted symbols can also appear on either side of a remap. Quote TOML
keys that contain symbols. For example, `"%" = "@"` maps Shift+5 to Shift+2,
and `"C-%" = "RS-?"` maps Ctrl+Shift+5 to Right Shift+Slash. A source such
as `"%"` and `"S-5"` refers to the same chord, so defining both is a duplicate.
Use `"{_}"` as a destination to emit an underscore.

### Key names

Letter key names (`a` through `z`) are case-sensitive.
All other key names are case-insensitive. For example, `esc` and `Esc` refer to the same key.

An uppercase letter (`A` through `Z`) means `Shift` plus the corresponding lowercase letter, so `A` is the same as `S-a`.
Uppercase letters can be used in `[global].def`, `[<layer>].def`, `remaps`, [`keys`](#keys), and [`send-keys`](#send-keys).
`[src].def` defines physical keys, so it accepts only lowercase letters.

In `remaps`, an uppercase letter combines with modifier prefixes: `C-A` is the same as `C-S-a`, while `S-A`, `LS-A`, and `RS-A` keep the specified side of `Shift` (`S-a`, `LS-a`, and `RS-a`).
A remap source such as `A` and `S-a` refers to the same chord, so defining both is a duplicate.

US keyboard symbols can be used as shorthand for Shift plus the corresponding key. For example,
`def = '% ! ?'` emits Shift+5, Shift+1, and Shift+Slash.

The supported symbols are `! @ # $ % ^ & * ( ) ~ _ + { } | : " < > ?`.
String definitions separate keys with whitespace or `|`.
Use `{#}` and `{|}` to avoid comment and separator syntax.
Use `{_}` for an underscore, since `_` is a placeholder in either form.
Use `lbrace` and `rbrace` for braces in string definitions.
Array definitions also accept literal brace entries such as `['{', '}']`.
A standalone `@` is a symbol, while `@name` refers to an action.


```toml
[src]
def = "a b c 1 2 3"
[layer-caps]
def = "A B C ! @ {#}"
[layer-caps.remaps]
x = "X"
y = "Y"
z = "Z"
5 = "%"
```

See also [/examples/shifted-letters.toml](/examples/shifted-letters.toml).

### Multi-tap

`taps` maps a sequence of two or more space-separated keys (or modifier chords) entered within a timeout to a key or action.
Define rules in `[global.taps]` or `[<layer>.taps]`.

```toml
[layer.taps]
"a a a" = "3"                                              # default: timeout = "200ms"
"j k" = "esc"
"b b b" = { to = "3", timeout = "300ms" }                  # b b b -> 3
"C-x C-s" = { to = "@save", timeout = "500ms" }
```

- `to` (required in option tables): Target key, modifier chord, `@action`, or inline action (same syntax as `remaps`).
- `timeout` (default `"200ms"`): Maximum press-to-press interval between consecutive taps (`d > 0`).

Prefix keys are always buffered until the sequence completes, times out, or is interrupted. For immediate per-tap output (for example emitting prefix keys and transforming only the final tap), use `tap-dance` with `"_"`.

See also [/examples/multi-tap.toml](/examples/multi-tap.toml).

See [/docs/internal/multi-tap.md](/docs/internal/multi-tap.md) for runtime details.

### Tap-dance

`tap-dance` runs one target per tap for a sequence of two or more taps within a timeout.
Define rules in `[global.tap-dance]` or `[<layer>.tap-dance]`.

```toml
[layer.tap-dance]
a = ["x", "y", "z"]                                               # a -> x, a a -> x y, a a a -> x y z
"1 2 3" = ["x", "y", "z"]                                         # 1 -> x, 1 2 -> x y, 1 2 3 -> x y z
"q w e" = { to = ["@act1", "@act2", "@act3"], timeout = "300ms" }
"C-a" = ["_", "C-b", { send-keys = "c d" }]
```

- Key: A single key/chord (repeated to match the array length) or space-separated keys/chords of the same length. Cannot share its first key with `taps` or another `tap-dance` in the same stage.
- `to` (required in option tables): Array of two or more targets (same syntax as `remaps`).
- `timeout` (default `"200ms"`): Maximum press-to-press interval between consecutive taps (`d > 0`).

See also [/examples/tap-dance.toml](/examples/tap-dance.toml).

See [/docs/internal/tap-dance.md](/docs/internal/tap-dance.md) for runtime details.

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

Define named actions in `[global.actions]` or `[layer.actions]`, and reference them as `@action-name` in `def`, `remaps`, or [multi-actions](#multi).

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

### Inline Actions

Actions can also be written inline in `[global.remaps]`, `[<layer>.remaps]`, `[global].def`, and `[<layer>].def`, without defining a named entry in `actions`.

- In `remaps` and array-form `def` (`def = [...]`), inline tables, [multi-action](#multi) arrays, and action string [shorthand](#shorthand) (`'noop'`, `'passthrough'`, `'pause'`, `'resume'`, `'exit'`, `'_'`, positive durations such as `'100ms'`, and space-separated multi-key strings such as `'ctrl c'`) are supported.
- In string-form `def` (`def = '...'`), single-token shorthand (`'noop'`, `'passthrough'`, `'pause'`, `'resume'`, `'exit'`, and positive durations) are supported.
- Single-key strings (e.g., `'b'`) remain regular key remaps, and modifier chords (e.g., `'C-c'`) in `remaps` remain chord remaps.

In `def`, a top-level `'_'` remains a placeholder that passes the key to the next stage. To write an inline [`passthrough`](#passthrough) action directly in `def`, use `'passthrough'`, `{ passthrough = [] }`, or `{ _ = [] }` (`'_'` inside a multi-action array still means `passthrough`).

`@action-name` references inside an inline multi-action follow the [lookup](#lookup) rules of the enclosing table, and matching an inline action short-circuits all remaining remap stages.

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

See also [/tests/actions/inline-actions.toml](/tests/actions/inline-actions.toml) and [/tests/actions/def-inline-actions.toml](/tests/actions/def-inline-actions.toml).

### Lookup

Action references (`@action-name`) are resolved by where they are declared, not by runtime state such as the active layer or layer stack.

- In `[global]` (`def`, `remaps`, `taps`, `tap-dance`, and `actions`), lookup searches only `[global.actions]`.
- In a layer (`def`, `remaps`, `taps`, `tap-dance`, and `actions`), lookup searches that layer's `actions` first, then `[global.actions]`.

If a layer and `[global]` define an action with the same name, the layer's action takes precedence for references declared in that layer. Actions defined in other layers are never searched.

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

While `layer1` is active:

- `0` sends `1` because `0 = '@act'` is declared in `[global]`, which only searches `[global.actions]`.
- `a` sends `b` because `a = '@act'` is declared in `[layer1]`, where `[layer1.actions]` takes precedence over `[global.actions]`.
- `b` sends `0` because `act0` is not in `[layer1.actions]`, so lookup falls back to `[global.actions]`.

See also [/tests/actions/action-lookup.toml](/tests/actions/action-lookup.toml).

### Syntax

Action is defined following syntax:

```toml
{ action = ["arg1", "arg2", ...] } # full form
{ action = "arg" }                 # single-argument shorthand
"action"                           # zero-argument shorthand
[step1, step2, ...]                # multi-action
```

#### Shorthand

##### Single and zero arguments

- *Single argument*: `{ action = "arg" }` is shorthand for `{ action = ["arg"] }`.
- *Zero arguments*:
    an action that takes no arguments (`noop`, `passthrough`, `pause`, `resume`, `exit`, `_`, `@layer-action`)
    can be written as its name string instead of `{ action = [] }`.

```toml
[global.actions]
single = { send-keys = ["a b c"] }
single-shorthand = { send-keys = "a b c" }
zero = { noop = [] }
zero-shorthand = "noop"
alias = "@single"
```

##### Keys shorthand

A [`keys`](#keys) action can be written directly as a key-names string.

```toml
[global.actions]
abc = 'a b c'
explicit = { keys = ['a', 'b', 'c'] }
```

##### Delay shorthand

A [`delay`](#delay) action can be written directly as a positive duration string (using Go duration syntax such as `'100ms'`, `'1s'`, or `'1.5s'`).

```toml
[global.actions]
wait = '100ms'
explicit = { delay = ['100ms'] }
seq = [{ send-keys = 'a' }, '10ms', { send-keys = 'b' }]
```

#### Multi

Use an array to run multiple actions in sequence.
Each element can be an inline action table, an `@action-name` reference in scope, or other shorthand like [`keys`](#keys), or [`delay`](#delay).


```toml
[main.actions]
ab = [{ send-keys = "a" }, { send-keys = "b" }]
abcd = ["@ab", { send-keys = "c d" }]
copy-and-nav = ["ctrl c", { layer-switch = "nav" }]
```

```toml
[global.actions]
toggle-and-send = [{ layer-toggle = "layer" }, '_']
```

Limitations:
- Layer switches and toggles in a multi-action take effect after all key output succeeds.
- A multi-action can expand up to 4,096 steps from references (repeated references count each time they appear).
- Across the configuration, referenced steps and their individual keys count toward a shared limit of 65,536.

See also [/examples/multi.toml](/examples/multi.toml).

### Pause / Resume / Exit

Use [`pause`](#pause), [`resume`](#resume), and [`exit`](#exit) to control DvorakZ.

```toml
[global.remaps]
'C-S-p' = 'pause'
'C-S-r' = 'resume'
'C-S-q' = 'exit'
```

While paused, DvorakZ passes through normal input. It matches standalone
`pause`, `resume`, and `exit` actions in `[global.remaps]` against the
physical key and modifiers. These bindings can be written inline or refer to
named actions in `[global.actions]`. Among matching control bindings, the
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

#### keys

Presses and holds one or more keys, similar to `remaps`. Accepts a space-separated string or an array of key names.

With multiple keys, pressing the trigger presses and holds all keys in order, auto-repeat repeats all keys in order, and releasing the trigger releases them in reverse order.

```toml
[global.actions]
copy = 'ctrl c'                            # ctrl:down c:down c:up ctrl:up
abc = { keys = 'a b c' }                   # a:down b:down c:down c:up b:up a:up
hyper = { keys = ['ctrl', 'shift', 'alt'] }
```

See also [/examples/keys.toml](/examples/keys.toml).

#### send-keys

Presses and releases each key in order, including modifiers. Accepts a space-separated string or an array of key names. Use [`keys`](#keys) instead when you want to hold a key combination.

```toml
[global.actions]
send-abc1 = { send-keys = 'a b c' }
send-abc2 = { send-keys = ['a', 'b', 'c'] }
modifier = { send-keys = ['ctrl', 'c'] } # ctrl:down ctrl:up c:down c:up
```

While the trigger key is held down, the sequence repeats until the key is released:

```toml
[global.actions]
abc = { send-keys = "a b c" }
[global.remaps]
a = "@abc"

# Holding `a` sends `a:down a:up b:down b:up c:down c:up a:down a:up ...` until `a` is released.
```

#### passthrough

Keeps the current key, including any remap applied by an earlier stage, and skips all subsequent stages.
Use `_` as an alias for `passthrough`. Both names support the zero-argument string shorthand.

```toml
[global.actions]
pass1 = { passthrough = [] }
pass2 = { _ = [] }
pass3 = 'passthrough'
pass4 = '_'
```

A multi-action can contain at most one `passthrough` step, including one expanded from an action reference.
A tap emits the current key at that step, a physical press holds the key until physical release, and a repeat emits a repeat of that key at the same step.

```toml
[global.actions]
keep-and-send = ['_', { send-keys = 'a b c' }]

[global.remaps]
0 = '@keep-and-send'
```

#### layer-switch

Switches the base layer by its table name. While any `layer-toggle` keys are
held, the highest-priority toggle remains active. The new base layer becomes
active when the last toggle key is released.

```toml
[global.actions]
switch-to-layer1 = { layer-switch = ['layer1'] }
switch-to-layer2 = { layer-switch = ['layer2'] }
switch-to-layer3 = { layer-switch = 'layer3' } # single-argument shorthand
```

#### layer-toggle

Pushes a layer by its table name onto the [layer stack](#base-layer-and-layer-stack) while the trigger key is held.

```toml
[global.actions]
toggle-layer = { layer-toggle = "layer" } # toggle layer while the trigger key is held
```

See also [/examples/layer-toggle.toml](/examples/layer-toggle.toml).

#### delay

Pauses execution before continuing to the next step in a multi-action.
`delay` takes a single positive duration string parsed with Go's `time.ParseDuration` (supported units: `ns`, `us`/`µs`, `ms`, `s`, `m`, `h`, such as `'100ms'` or `'1.5s'`, strictly greater than `0`).
It can be written as `{ delay = ['100ms'] }`, `{ delay = '100ms' }`, or as the string shorthand `'100ms'`.

```toml
[global.actions]
wait = '100ms'
with-delay = [{ send-keys = 'a' }, { delay = ['100ms'] }, { send-keys = 'b' }]
shorthand = [{ send-keys = 'c' }, '10ms', { send-keys = 'd' }]
```

See also [/examples/delay.toml](/examples/delay.toml).

#### pause

Suspends remapping until resumed. It takes no arguments and can be written
as `'pause'` or `{ pause = [] }`. Pressing it again while paused leaves
remapping suspended.

Pause stops remapping new key presses and suppresses repeats from held
remaps. Running multi-actions continue through any remaining steps and delays,
including when one of their steps is `pause`. Held keys and temporary layers
keep their usual release behavior.

See [Pause / Resume / Exit](#pause--resume--exit) for details.

#### resume

Resumes remapping for new key presses. It takes no arguments and can be
written as `'resume'` or `{ resume = [] }`. Keys already held keep their
press-time handling through release. A `resume` step in a running multi-action
re-enables remapping before the sequence continues. If remapping is already
active, the step leaves the state unchanged.

See [Pause / Resume / Exit](#pause--resume--exit) for details.

#### exit

Exit DvorakZ immediately with status 0.

```toml
[global.remaps]
'C-S-q' = 'exit'
```

See [Pause / Resume / Exit](#pause--resume--exit) for details.

## Application

### Layer switching

Switching base layer for a specific application with `app` array.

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
- `not`: Table or array of tables with conditions that [must not match](#negation).

`regex` and `ignore-case` apply to all conditions of the entry. Without them, each condition uses its own default:

| Condition | Default `regex` | Default `ignore-case` | Matches with `regex = false` | Matches with `regex = true` |
| --------- | --------------- | --------------------- | ---------------------------- | --------------------------- |
| `exe`     | `false`         | `true`    | File name or absolute path | Any part of the full path, with `\` as the separator |
| `class`   | `false`         | `true`    | Whole class name           | Any part of the class name |
| `title`   | `true`          | `false`   | Any part of the title      | Any part of the title |

Specify at least one of `exe`, `class`, `title`, and `not`. An entry matches only when all of its conditions match.
If several entries match, the one with the most conditions is used. Among entries with the same number of conditions, `title` takes precedence over `exe`, and `exe` over `class`. For `exe`, a full path takes precedence over a file name, and a file name over a regular expression. For `class`, a name takes precedence over a regular expression. If entries are still equal, the first one is used.

The layer follows title changes while the window keeps the focus, such as switching browser tabs.

Run `dvorakz --debug` to print the `exe`, `class`, and `title` of the focused window.

Leaving the application restores the previous base layer.
A [`layer-switch`](#layer-switch) in the application takes effect immediately, and the selected layer remains the base layer after leaving it.
The `layer` of an entry is selected again when the focus returns from a window that the entry does not match. Moving between windows or applications that match the same entry keeps the manually selected layer.

`app` is a reserved name and cannot be used as a layer name.

For Microsoft Store apps, use the file name of the app itself, such as `CalculatorApp.exe`, not `ApplicationFrameHost.exe`, which never matches.
Avoid full paths for these apps because the path contains the version number and changes on updates.
While such an app is starting, the previous layer stays active until the app is identified, for up to five seconds.
The `class` of these apps is that of the surrounding frame, usually `ApplicationFrameWindow`.

See also [/examples/application-layer.toml](/examples/application-layer.toml).

#### Several executables

Use an array to match any of several executables:

```toml
[[app]]
exe = ["chrome.exe", "firefox.exe"]
layer = "browser"
```

- `exe` and its alias `bin` are merged if both are used, so `exe = "chrome.exe"` with `bin = "firefox.exe"` has the same meaning.
- Each executable has its own precedence, so a full path in the array still takes precedence over a file name in another entry.

#### Negation

An entry does not match windows that match `not`.

```toml
[[app]]
class = "Chrome_WidgetWin_1"
not = { exe = "Code.exe" }
layer = "chromium"
```

Omit `exe`, `class`, and `title` to use the layer in every other window. Use an array to list several conditions:

```toml
[[app]]
not = [
    { exe = "game.exe" },
    { exe = "slack.exe", title = "^Huddle" },
]
layer = "typing"
```

- Each table takes `exe`, `class`, `title`, `regex`, and `ignore-case`. The flags of the entry do not apply to `not`.
- With an array, the entry matches only windows that match none of the tables. A table matches when all of its conditions match.
- A window rejected by `not` can still match other entries. If none match, the previous base layer is used.
- If Windows does not let DvorakZ identify the executable, as with some protected games, `exe` conditions in `not` are assumed to match.
- `not` does not affect which entry takes precedence. An entry with only `not` comes after all entries with `exe`, `class`, or `title`.

See also [/examples/application-layer-not.toml](/examples/application-layer-not.toml).

#### Regular expressions

With `regex = true`, `exe`, `class`, and `title` are all regular expressions in [Go syntax](https://pkg.go.dev/regexp/syntax).
With `regex = false`, they are all taken literally.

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

Use `^` and `$` to match the whole value, and TOML literal strings (`'...'`) to avoid escaping backslashes.

## Environment conditional configuration

Add `"env:<condition>"` as a table segment, or append `:env:<condition>` to a key, to apply settings only when an environment variable matches:

```toml
[src]
def = '1 2 3'
"def:env:LAYOUT=alt" = '4 5 6'

[global.remaps]
a = "b"
[global.remaps."env:LAYOUT=alt"]
a = "c"
```

| Condition | Matches when |
| --- | --- |
| `env:VAR` | `VAR` is not empty |
| `env:VAR=value` | `VAR` is `value` |
| `env:VAR!=value` | `VAR` is not `value` |

Unset variables are treated as empty. To require several conditions, nest the tables or chain the suffixes, as in `"a:env:A=1:env:B!=2"`.

When several definitions of the same setting match, the one with more conditions wins, then the later one in the file. Actions, taps, and other entries are replaced as a whole, and conditions inside an entry only affect that entry. This applies within one file. Included files are then [merged](#include) as usual.

An [`[[app]]`](#layer-switching) entry, or a table in the array of its `not`, is ignored if none of its settings match. If every entry is ignored, the array does not replace the `app` of included files:

```toml
[[app]]
"env:WORK=1" = { exe = "slack.exe", layer = "chat" }
```

Problems that would occur with other values of the variables are printed as warnings. Run `dvorakz --print-config` to see the resolved configuration.

See also [/examples/env-conditional.toml](/examples/env-conditional.toml) and [/docs/internal/env-conditional.md](/docs/internal/env-conditional.md).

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

See the runnable example in [/examples/tips/dedicated-modifier.toml](/examples/tips/dedicated-modifier.toml).

See also [/docs/internal/remaps-with-modifiers.md](/docs/internal/remaps-with-modifiers.md).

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

See the runnable example in [/examples/tips/delayed-actions.toml](/examples/tips/delayed-actions.toml).

See also [/tests/delay/delay-basic.toml](/tests/delay/delay-basic.toml) and [/tests/delay/delay-keys-and-layers.toml](/tests/delay/delay-keys-and-layers.toml).

### Side-specific modifier overrides

Modifier chords match more specific bindings first (more modifiers, then side-specific over side-agnostic), so a general rule and a side-specific override can coexist:

```toml
[global.remaps]
C-a = 'home'  # Matches either Ctrl + a
RC-a = 'end'  # Takes precedence for Right Ctrl + a
```

See the runnable example in [/examples/tips/side-specific-modifiers.toml](/examples/tips/side-specific-modifiers.toml).

### Minimal config without `[src]` or `def`

If you only need targeted remaps or modifier shortcuts rather than a full layout, omit `[src]` and `def` and define only `remaps`:

```toml
[global.remaps]
caps = 'ctrl'
C-a = 'home'
C-e = 'end'
```

See the runnable example in [/examples/tips/minimal-config.toml](/examples/tips/minimal-config.toml).

See also [/examples/no-def.toml](/examples/no-def.toml).

### Modular configs and per-machine overrides

Split shared layouts and keybinds into separate files with [`include`](#include), then override or reset individual bindings in the root file. Run `dvorakz --print-config` to inspect the merged result:

```toml
include = ["base-dvorak.toml", "emacs-nav.toml"]

[global.actions]
keep-caps = "passthrough"

# Override a single binding on this machine to pass through unchanged.
[global.remaps]
caps = '@keep-caps'
```

See the runnable example in [/examples/tips/modular-config.toml](/examples/tips/modular-config.toml).
