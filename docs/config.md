# Configuration Reference

## Format

DvorakZ is configured by toml file.

## Summary

- One layer, One table.
- configure DvorakZ on the `[meta]` table
- There are some special string.
- String literals with prefixes have special meanings.
    - `#keyword` is pre-defined [keyword](#Keyword).

## Example

```toml
# -- global config --
[meta]
# configure DvorakZ itself

# table name of source definition. by default, `src`.
# To avoid key duplication, Don't write `src='src'`, just omit it.
# src='mysource'

# Select the startup layer by its table name.
default="qwerty"

# define layer order. This is used for `#next` and `#prev` keyword.
#order=['qwerty', 'dvorak']

[global]
remaps=[{ caps = 'ctrl', "0" = "@dv" }]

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
# define layer by string literal. separator is `|`, space or comma.
def='''
# separator is `|` or space.
_ 1 2 3 4 5 6 7 8 9 0 [ ] _
_|'|,|.|p|y|f|g|c|r|l|/|=|\
_|a|o|e|u|i|d|h|t|n|s|-|`|_
_|;|q|j|k|x|b|m|w|v|z|_
_, _, _, _, _, _, _,
'''
```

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

To publish several configuration files as one update, prepare the new includes
under new paths, then atomically replace the root file that references them.

### Example

```toml
# base1.toml
[meta]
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
[meta]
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

- [tests/include-single.toml](../tests/include-single.toml)
- [tests/include-multi.toml](../tests/include-multi.toml).
- [tests/include-override.toml](../tests/include-override.toml).

## Resolve Flow.

### Remaps

Each remap stage uses the key produced by the previous stage.

1. Global `def`
2. Global `remaps`
3. Layer `def`
4. Layer `remaps`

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

See also [tests/remaps-flow.toml](../tests/remaps-flow.toml).

### Actions

In Global config, Only global actions can be used.

In Layer config, actions are searched in the following order.

1. Current layer actions
2. Global actions

If layer action and global action have same name, layer action is used. Non-current layer actions are not searched.

```
[global]
remaps = { 0 = '@act' }
[layer1]
remaps = { a = '@act' }
[global.actions]
act = { send-keys = '1' }
[layer1.actios]
act = { send-keys = 'b' }
```

on Layer1, `0` sends `1` by global config. `1` sends `b` by layer1 config.

See also [tests/actions-lookuptoml](../tests/actions-lookup.toml).

## meta

`[meta]` is a special table for DvorakZ itself.

### Default

`default` is the default layer name.

```
[meta]
default = "default-layer"
```

You can omit `default` if you define zero or one layer.
If you define only one layer and omit `default`, that layer becomes the default.

## src

Define source layer.

### def

`[src].def` defines the input keys for global and layer `def`.

```
[src]
def = '1 2 3'
[layer]
def = 'a b c'
```

You can omit `[src]` when both `[global]` and all layers omit `def`. Use `remaps` to define mappings directly.

```toml
[meta]
default = 'base'

[base.remaps]
a = 'b'
```

## Global

`[global]` is layer-independent mechanism. It has same config as a layer: `def` `remaps` `actions` and others. It works layer-independently so affects all layers.

See [Layers](#layers) for config.

See [Resolve Flow](#resolve-flow) for details of how global config works.

## Layers

Layer can be defined in `[layer-name]` table.

If you don't need layer, you can omit it. If you don't define any layer, only global config is used.

### def

`def` is remap definition for `src` def.

```
[src]
def = '1 2 3'
[layer]
def = 'a b c'
```

If `def` is not defined, `def` stage will be skipped.

### remaps

`remaps` is another way to define remaps. It's simple key-value table. Key is source key, value is target key or action.

```toml
[layer]
remaps = { a = 'b', c = 'd' }
```

#### With modifiers

`remaps` supports modifier chords on both source and destination keys (case-insensitive, separated by `-` or `+`).

```toml
[main.actions]
switch-layer1 = { layer-switch = 'layer1' }
switch-layer2 = { layer-switch = 'layer2' }

[main.remaps]
C-1 = "@switch-layer1"
"ctrl+2" = "@switch-layer2"
M-c = "C-c"
```

See also [examples/remaps-with-modifiers.toml](../examples/remaps-with-modifiers.toml).

Supported modifier names and prefixes:

| Modifier | Side-independent | Left only | Right only |
| --- | --- | --- | --- |
| Ctrl | `C`, `ctrl` | `LC`, `lctl`, `lctrl`, `leftctrl` | `RC`, `rctl`, `rctrl`, `rightctrl` |
| Shift | `S`, `shift` | `LS`, `lsft`, `lshift`, `leftshift` | `RS`, `rsft`, `rshift`, `rightshift` |
| Alt | `A`, `M`, `alt` | `LA`, `LM`, `lalt`, `leftalt` | `RA`, `RM`, `ralt`, `rightalt` |
| Win / Super | `W`, `win`, `windows`, `super`, `met`, `meta` | `LW`, `lwin`, `lmet`, `leftwin`, `lsuper` | `RW`, `rwin`, `rmet`, `rightwin`, `rsuper` |

- **Exact modifier matching**: Source chords match only when the exact set of modifier families is held. For example, `C-1` matches `Ctrl+1` but not `Ctrl+Shift+1` (which falls back to any plain `1` binding).
- **Side-specific precedence**: Side-specific bindings such as `LC-1` or `lctrl+1` take precedence over generic `C-1` when that side is held. On the destination side, generic modifiers emit the left modifier key (`LeftCtrl`, `LeftShift`, `LeftAlt`, `LeftWin`).
- **Logical modifier state**: Active modifiers reflect remapped keys as well as physical modifier keys (for example, `caps = "ctrl"` allows `C-h` to trigger when `caps` is held). Physical modifier keys bound to non-holding actions (such as `layer-toggle` or `noop`) are also recognized as active modifiers for modified `remaps`.
- **Suppression and consumption**: Modifiers used in modified `remaps` are deferred until matched or needed by a non-matching key. When a modified remap triggers (including `layer-switch`, `layer-toggle`, and `noop`), matched modifiers not required by the output are consumed and suppressed without emitting stray modifier presses; standalone `passthrough` (`_`) leaves held modifiers untouched. If the modifier is tapped alone or followed by an unmapped key, it is emitted normally.
- **Literals**: Wrap a key name in braces (such as `"{C-1}"`) to treat it as a literal key name without modifier parsing. Note that `def` accepts single keys, `_`, and `@action` references only.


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

See also [examples/base-layer-and-layer-stack.toml](../examples/base-layer-and-layer-stack.toml).

## Actions

### Basics

Actions are defined in `[layer.actions]`. Defined action can be use by `@action-name` in remaps and def.

```
[src]
def = '1 2 3'
[layer]
def = '@abc 2 3'
remaps = { x = '@abc' }
[layer.actions]
# name = { action = [arg1, arg2, ...] }
abc = { send-keys = ['abc'] }
# single argument shorthand
ab = { send-keys = 'ab' }
# no-argument shorthand
disable-key = 'noop'
# multi
abc-efg = [ { send-keys = ['abc'] }, { send-keys = ['efg'] } ]
disable-and-send = [ 'noop', { send-keys = ['a', 'b', 'c'] } ]
# delay
abc-100ms-efg = [ { send-keys = ['abc'] }, { delay = [100] }, { send-keys = ['efg'] } ]
# delay shorthand
abc-10ms-efg = [ { send-keys = ['abc'] }, 10, { send-keys = ['efg'] } ]
```

### Features

#### Single-argument shorthand

When an action takes a single non-array argument, `{ action = arg }` is shorthand for `{ action = [arg] }`.

```toml
[global.actions]
send-abc = { send-keys = 'a b c' }
to-dvorak = { layer-switch = 'dvorak' }
```

#### No-argument shorthand

An action that takes no arguments can be written as its action name. The explicit empty-array form remains supported.

```toml
[global.actions]
disable-key = 'noop'
also-disable = { noop = [] }
disable-and-send = ['noop', { send-keys = 'a' }]
```

Only action kinds that accept no arguments can use this shorthand.

#### Keys shorthand

A [`keys`](#keys) action can be written as a string.

```toml
[global.actions]
abc = 'a b c'
explicit = { keys = ['a', 'b', 'c'] }
```

#### Multi

Call multiple actions in one action with an array.
Each element can be an inline action table, an `@action-name` reference to another action in scope, a no-argument action name, or a shorthand string for a `keys` action.
A multi-action can expand up to 4,096 steps from references. Repeated references count each time they appear.
Across the configuration, referenced steps and their individual keys count toward a shared limit of 65,536.
Layer switches and toggles in a multi-action take effect after all key output succeeds.

See [examples/multi.toml](../examples/multi.toml).

```toml
[main.actions]
ab = [{ send-keys = "a" }, { send-keys = "b" }]
abcd = ["@ab", { send-keys = "c d" }]
copy-and-nav = ["ctrl c", { layer-switch = "nav" }]
```

#### Interval

Insert interval between actions with `delay` action.

```
abc-100ms-efg = [ send-keys = 'a b c', delay = [100], send-keys = 'e f g' ]
```

### Pre-defined Actions

### noop

It does nothing. Useful for disabling key

```
# disable `a` key.
remaps = { a = '@disable-key' }
actions { disable-key = { noop = [] } }
```

#### keys

The `keys` action is similar to remaps and can also use multiple keys. It accepts a space-separated string or an array of key names.

With multiple keys, pressing the trigger presses and holds all keys in order, auto-repeat repeats all keys in order, and releasing the trigger releases them in reverse order.

```toml
[global.actions]
copy = 'ctrl c'                           # ctrl:down c:down c:up ctrl:up
abc = { keys = 'a b c' }                   # a:down b:down c:down c:up b:up a:up
hyper = { keys = ['ctrl', 'shift', 'alt'] }
```

See also [examples/keys.toml](../examples/keys.toml)

#### send-keys

Use [`keys`](#keys) to hold a key combination.

`send-keys` accepts a space-separated string or an array of key names. It presses and releases each key in order, including modifiers.

```
actions = { send-abc1 = { send-keys = 'a b c' } }
actions = { send-abc2 = { send-keys = ['a', 'b', 'c'] } }
modifier = { send-keys = ['ctrl', 'c'] } # ctrl:down ctrl:up c:down c:up
```

When a key assigned to `send-keys` is held down, the press and release events continue to be sent repeatedly until the key is released.

```
[global.actions]
abc = { send-keys = "a b c" }
[global.remap]
a = "@abc"

# When you hold down `a`, it will send `a:down a:up b:down b:up c:down c:up a:down a:up ...` until you release `a`.
```


#### passthrough

A `passthrough` action keeps the current key, including any remap applied by an earlier stage, and skips all subsequent stages.
Use `_` as an alias for `passthrough`. Both names support the no-argument string shorthand.

```toml
pass1 = { passthrough = [] }
pass2 = { _ = [] }
pass3 = 'passthrough'
pass4 = '_'
```

A multi-action can contain one `passthrough` step, including one expanded from an action reference.
A tap emits the current key at that step. A physical press holds the key until the physical release.
A repeat emits a repeat of that key at the same step.

```toml
[global.actions]
keep-and-send = ['_', { send-keys = 'a b c' }]

[global.remaps]
0 = '@keep-and-send'
```

#### layer-switch

Switch the base layer by its table name. While any `layer-toggle` keys are
held, the highest-priority toggle remains active. The new base layer becomes
active when the last toggle key is released.

```toml
switch-to-layer1 = { layer-switch = ['layer1'] }
switch-to-layer2 = { layer-switch = ['layer2'] }
switch-to-layer3 = { layer-switch = 'layer3' }  # single argument shorthand
```

#### layer-toggle

Push a layer by its table name to the [layer stack](#base-layer-and-layer-stack) while the trigger key is held.


```toml
toggle-layer = { layer-toggle = "layer" } # toggle layer while the trigger key is held
```

See also [examples/layer-toggle.toml](../examples/layer-toggle.toml).
