# Configuration Reference

## Format

DvorakZ is configured by toml file.

## Summary

- One layer, One table.
- configure DvorakZ on the `[meta]` table
- There are some special string.
- String literals with prefixes have special meanings.
    - `&layer-name` is reference to other layer.
    - `#keyword` is pre-defined [keyword](#Keyword).

## Example

```toml
# -- global config --
[meta]
# configure DvorakZ itself

# table name of source definition. by default, `src`.
# To avoid key duplication, Don't write `src='src'`, just omit it.
# src='mysource'

# define default layer. it's startup layer.
# it can be referred as `#default`.
default="&qwerty"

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

## src

Define source layer.

### def

`def` is source definition for layer's `def`.

```
[src]
def = '1 2 3'
[layer]
def = 'a b c'
```

You can omit `[src]` when every layer omits `def`. Use `remaps` to define mappings directly.

```toml
[meta]
default = '&base'

[base.remaps]
a = 'b'
```

## Layers

Layer can be defined in `[layer-name]` table.

### def

`def` is remap definition for `src` def.

```
[src]
def = '1 2 3'
[layer]
def = 'a b c'
```

If `def` is not defined, it will be inherited from `src` layer.
If no layer defines `def`, the `[src]` table can also be omitted.

### remaps

`remaps` is another way to define remaps. It's simple key-value table. Key is source key, value is target key or action.

```
[layer]
remaps = { a = 'b', c = 'd' }
```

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
to-dvorak = { layer-switch = '&dvorak' }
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
Layer switches in a multi-action take effect after all key output succeeds.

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

Switch to another layer.

```toml
switch-to-layer1 = { layer-switch = ['&layer1'] }
switch-to-layer2 = { layer-switch = ['layer2'] } # & is optional
switch-to-layer3 = { layer-switch = '&layer3' }  # single argument shorthand
```

#### toggle-layer

toggle layer while pressing key. It is useful with `passthrough` action.

```
toggle-layer2 = [ { toggle-layer = ['layer2'] }, '_' ]
```

```
[src]
def = '1 2 3'
[global]
actions = { toggle-layer2 = [ { toggle-layer = ['layer2'] }, '_' ] }
remaps = { ctrl = '@toggle-layer2' }
[layer1]
def = '@src'
[layer2]
def = 'a b c'
```

In this example, `ctrl+1` on layer1 will be `ctrl+a`
