# Remaps with Modifiers

This document describes the runtime behavior of modifier chords on both the source and destination sides of `[global.remaps]` and `[<layer>.remaps]` (for example, `C-a = "home"`, `C-1 = "@switch-layer1"`, or `M-a = "C-a"`).

## Overview

When a modifier key such as `ctrl` is pressed, the remapper cannot yet tell whether the user intends to trigger a remapped chord (`C-a`), an unmapped OS/application shortcut (`C-c`), or a mouse-plus-modifier interaction (`Ctrl+click` or `Ctrl+wheel`).

To preserve normal shortcuts and mouse interactions, DvorakZ follows the standard remapper model (also used by AutoHotkey, Karabiner-Elements, xremap, and keyd):

1. **Modifiers pass through on initial press**: Pressing `ctrl` passes `ctrl:down` straight through to the OS and records it as an active logical modifier.
2. **Conflicting modifiers are temporarily suppressed on chord activation**: When a chord remap triggers and emits output keys that do not hold the consumed modifier, DvorakZ sends `ctrl:up` before emitting the remapped output so the OS does not see an unintended `Ctrl+<output>` combination.
3. **Suppressed modifiers are restored on trigger release**: When the trigger key is released, DvorakZ releases the remapped output and sends `ctrl:down` if `ctrl` is still logically held.

---

## Event Flow Examples

### Standard Hold, Repeat, and Release

```toml
[global.remaps]
C-a = "home"
```

```dvk
global {
  remaps { C-a: home }
}
```

Input: `ctrl:down a:down a:up ctrl:up`

| Physical Input | Disposition | Synthetic Output | Notes |
| --- | --- | --- | --- |
| `ctrl:down` | `PassThrough` | *(OS receives `ctrl:down`)* | `ctrl` is tracked in `physicalMods`. |
| `a:down` | `Consume` | `ctrl:up`, `home:down` | Consumed `ctrl` is temporarily released before `home:down`. |
| `a:up` | `Consume` | `home:up`, `ctrl:down` | `home` is released, then `ctrl` is restored because it is still held. |
| `ctrl:up` | `PassThrough` | *(OS receives `ctrl:up`)* | `ctrl` leaves `physicalMods`. |

- **Repeats of the trigger key (`a:down` while held)**: Replays `home:down` while keeping `ctrl` suppressed.
- **Repeats of the suppressed modifier (`ctrl:down` or a remapped key such as `caps:down` while `a` is held)**: Suppressed on both the physical passthrough repeat path and the synthetic hold repeat path (`repeatKeys`) so auto-repeat on the modifier does not leak `ctrl:down` back to the OS mid-chord.

### Out-of-Order Release

Input: `ctrl:down a:down ctrl:up a:up`

1. `ctrl:down` -> `PassThrough`
2. `a:down` -> `Consume`, emits `ctrl:up`, `home:down`
3. `ctrl:up` -> `Consume` (not `PassThrough`: `ctrl` was already released on the OS side during suppression, preventing a duplicate `ctrl:up`)
4. `a:up` -> `Consume`, emits `home:up` (`ctrl` is no longer logically held, so no `ctrl:down` restore is emitted)

### Consecutive and Overlapping Chords (Rollover Auto-Release)

Because suppressed modifiers are restored when each trigger key is released, holding `ctrl` across consecutive chords works seamlessly. When a subsequent non-modifier or output-producing key is pressed while an earlier chord is still suppressing modifiers (a rollover), DvorakZ automatically releases the earlier suppressing press and restores its modifiers before processing the new key:

- **Consecutive (`ctrl:down a b ctrl:up` with `C-a = "home"`, `C-b = "end"`)**:
  - `ctrl:down` -> `ctrl:up home:down home:up ctrl:down` -> `ctrl:up end:down end:up ctrl:down` -> `ctrl:up`
- **Overlapping (`ctrl:down a:down b:down a:up b:up ctrl:up`)**:
  - `a:down` suppresses `ctrl` (`suppressed[ctrl] == 1`) and sends `ctrl:up`, `home:down`.
  - `b:down` auto-releases `a` (`home:up`, restores `ctrl:down`), then executes `C-b` (`ctrl:up`, `end:down`).
  - Subsequent repeats of `a` (if any) and `a:up` are consumed with no output (`p.released == true`).
  - `b:up` sends `end:up` and restores `ctrl:down`.
  - `ctrl:up` -> `PassThrough`.
- **Overlapping into a destination chord or unmapped key (`C-a = "home"`, `C-b = "C-c"` or unmapped `c`)**:
  - Pressing `b:down` (or `c:down`) while `a` is still held auto-releases `a` and restores `ctrl:down` first, so the subsequent key reliably produces `Ctrl+C` rather than an unmodified `c`.

### Destination Modifier Chords (`M-a = "C-a"`, `a = "C-c"`)

A destination chord holds its modifiers followed by its main key while the trigger key is pressed, and releases them in reverse order when the trigger is released:

- **`M-a = "C-a"` (replacing modifiers)**:
  - `alt:down` -> `PassThrough`
  - `a:down` -> `Consume`, emits `alt:up`, `ctrl:down`, `a:down`
  - `a:up` -> `Consume`, emits `a:up`, `ctrl:up`, `alt:down` (restoring `alt`)
  - `alt:up` -> `PassThrough`
- **`a = "C-c"` (unmodified key to chord)**:
  - `a:down` -> `Consume`, emits `ctrl:down`, `c:down`
  - `a:up` -> `Consume`, emits `c:up`, `ctrl:up`
- **`C-a = "C-b"` and `C-S-a = "C-b"` (shared and partial suppression)**:
  - Common modifiers present in both the consumed source and the destination (`ctrl`) stay pressed without toggling (`ctrl:up` / `ctrl:down`).
  - Only consumed modifiers absent from the destination (`shift` in `C-S-a = "C-b"`) are suppressed (`shift:up`) and restored (`shift:down`).

When a remap matches a destination chord that has modifiers (`Modifiers != 0`), it short-circuits all remaining stages (for example, a `[global.remaps]` entry `M-a = "C-a"` skips `[<layer>].def` and `[<layer>].remaps`). Single-key destinations continue through subsequent stages as usual.

---

## Cases Where Modifiers Are Not Suppressed (or Kept Active)

### Destination Holds the Same Modifier (`keys` or Chord Destination)

```toml
[global.actions]
copy = { keys = "ctrl c" }

[global.remaps]
C-a = "@copy"
```

```dvk
global {
  actions { copy: keys ctrl c }
  remaps { C-a: @copy }
}
```

Because `copy` is a hold (`keys`) step that already includes `ctrl`, `computeSuppressMods` excludes `ctrl` from suppression. On `ctrl:down a:down a:up ctrl:up`:

- `ctrl:down` passes through.
- `a:down` keeps `ctrl` pressed without toggling (`ctrl:up` / `ctrl:down`) and emits only `c:down`.
- `a:up` emits `c:up` (while `ctrl` remains held).
- `ctrl:up` passes through.

> [!NOTE]
> Unlike `keys`, `send-keys` emits a tap sequence (`press` + `release` for each key) rather than holding keys across the trigger's lifetime. Consumed modifiers are kept active for `send-keys` chords whose chord modifiers require them (for example, `Y = { send-keys = ["X"] }` keeps `shift` pressed), are suppressed lazily only before a chord or step that does not hold them, and are restored via `unsuppressKeys(..., true)` when a later `send-keys` chord requires them again (requeueing them into `pendingSuppress` so, for example, `Y = { send-keys = ["X", "y", "Z"] }` emits `S-x y S-z` cleanly without a trailing `shift:up shift:down`). Any standalone modifier key explicitly listed inside `send-keys` (such as `send-keys = "ctrl c"`) still triggers suppression of the consumed modifier and emits its own `down`/`up` tap without releasing modifiers held by other active presses. Likewise, in a multi-action where `send-keys` precedes a `keys` hold step (such as `[{ send-keys = "x" }, "ctrl c"]`), consumed modifiers stay suppressed for the leading tap step and are restored when the subsequent hold step begins.

### Actions Without Key Output

Actions with no key steps—`noop`, `layer-switch`, and `layer-toggle`—emit no keys to the OS, so consumed modifiers are not suppressed or restored:

```toml
[global.actions]
to-layer1 = { layer-switch = "layer1" }

[global.remaps]
C-1 = "@to-layer1"
```

```dvk
global {
  actions { to-layer1: layer-switch layer1 }
  remaps { C-1: @to-layer1 }
}
```

On `ctrl:down 1:down 1:up ctrl:up`, `ctrl:down` and `ctrl:up` pass through unchanged, and `1` is consumed to switch the base layer.

### Extra Unmatched Modifiers (Partial Match Passthrough)

Chord matching is partial: any active modifiers not required by the matched chord remain pressed in the OS.

With `C-a = "home"`, pressing `C-S-a` (`ctrl:down shift:down a:down a:up shift:up ctrl:up`):

- `C-a` consumes only `ctrl`.
- `shift` is not consumed and stays pressed in the OS.
- Output becomes `ctrl:down shift:down ctrl:up home:down home:up ctrl:down shift:up ctrl:up` (`Shift+Home`).

### Self-Target Chords (`C-a = "a"`, `M-e = "@pass"`, `C-a = "C-a"`)

When a chord maps a key to itself (directly or via `passthrough`), at least one modifier was consumed (`consumedMods != 0`), so it does **not** collapse to `PassThrough`. The consumed modifier is temporarily suppressed so the unmodified key is delivered to the OS. Likewise, a self-chord destination such as `C-a = "C-a"` does not collapse to `PassThrough`, ensuring `C-a` is still emitted even when `ctrl` came from a non-output action (such as `ctrl = "@toggle-layer1"`), while `outputState` avoids duplicate `ctrl:down`/`ctrl:up` events when `ctrl` is already pressed in the OS.

---

## Matching Semantics

### Logical Active Modifiers

Chord matching inspects **logical active modifiers** (`SimulatedKeyboard.activeModifiers()`), which are the combination of:

1. **Passthrough physical modifiers** (`physicalMods`)
2. **Synthetically held modifiers** (`syntheticHeld`, such as `caps = "ctrl"`)
3. **Physical modifiers consumed by non-output actions** (`p.isPassiveHold()`, i.e. `!p.passthrough && !p.released && !hasKeyOutput(p.steps)`, such as `layer-toggle`, `layer-switch`, or `noop`): this allows bindings such as `ctrl = "@toggle-layer1"` and `C-1 = "@switch-layer1"` to coexist without emitting `ctrl` to the OS.

Physical modifier keys remapped to another key (for example, `alt = "b"` or `shift = "alt"`) do **not** retain their original physical modifier identity.

### Specificity and Tie-Breaking

When multiple chords for the same key match the active modifiers in the same stage:

1. The chord with **more modifiers** wins (e.g., `C-S-b` takes precedence over `C-b` and `RC-b`).
2. Among chords with the same modifier count, the chord with **more side-specific modifiers** wins (e.g., `RC-a` or `LC-a` takes precedence over `C-a`, and `LC-S-a` takes precedence over `C-S-a`).
3. Plain (unmodified) bindings have `0` modifiers and match only when no chord matches.
4. Remaining ties are broken deterministically by modifier bitmask order (`ModLeftCtrl < ModRightCtrl < ... < ModRightWin < ModCtrl < ModShift < ModAlt < ModWin`).

### Four-Stage Resolution

A physical key press passes through up to four stages:

1. `[global].def`
2. `[global].remaps`
3. Active `[<layer>].def`
4. Active `[<layer>].remaps`

Modifiers consumed in `[global].remaps` are removed from the remaining modifier set for later stages (so `[<layer>].remaps` does not re-match the same consumed modifier, while unconsumed modifiers remain available). If `[global].remaps` resolves to a modifier-chord destination (e.g., `M-a = "C-a"`), later stages are skipped immediately.

### Left and Right Modifier Distinction

- **Side-agnostic prefixes** (`C-`, `ctrl+`, `S-`, `shift+`, `M-`, `alt+`, `W-`, `win+`, `windows+`, `super+`, `meta+`, `met+`) match **either** the left or right physical modifier key on the source side. Whichever side is currently held is consumed and temporarily suppressed if needed (if both sides are held simultaneously, both are consumed and suppressed). On the destination side (such as `M-a = "C-a"`), side-agnostic prefixes emit the **left** modifier key (`LeftCtrl`, `LeftShift`, `LeftAlt`, `LeftWin`).
- **Side-specific prefixes** (`LC-`, `LS-`, `LM-`, `LW-`, `lctrl+`, ... for left; `RC-`, `RS-`, `RM-`, `RW-`, `rctl+`, `rctrl+`, `rshift+`, `ralt+`, `rwin+`, `rmet+`, ... for right) match only the specified side on the source side and emit that exact side on the destination side.
- Mixing a side-agnostic prefix and a side-specific prefix of the same modifier family in one chord (such as `C-LC-a`) is rejected as a duplicate modifier, while specifying both physical sides together (`LC-RC-a`) is allowed. Similarly, `C-ctrl` and `C-rctl` are rejected as self-modifying chords, while `LC-rctl` and `RC-ctrl` are allowed.

---

## Current Scope and Notes

- **`remaps` and shifting `def`**: Modifier chords are supported on both the source and destination sides of `remaps`. In TOML, individual `def` entries remain single keys, `@action` references, inline actions, or `_` (DVK also accepts destination chords there and in `keys` and `send-keys`), while `def-<key>` / `"def:<key>"` shifting definitions support modifier and key conditions with the same modifier consumption and suppression rules.
- **Windows `Alt` / `Win` menu activation**: On Windows (`WH_KEYBOARD_LL`), passing through `Alt` or `Win` and consuming the paired key (or suppressing/restoring `Alt`/`Win`) without emitting a non-modifier key can cause Windows to treat `Alt`/`Win` as a standalone tap and activate the menu bar or Start menu. `MenuMaskKey` mitigation is intentionally omitted from the platform-independent [/keyboard](/keyboard) engine for simplicity.

---

## Related Files

- [/docs/config.md](/docs/config.md) — TOML syntax and modifier prefix reference
- [/docs/internal/simulated-keyboard.md](/docs/internal/simulated-keyboard.md) — Internal 4-stage engine architecture and `outputState` invariant
- [/examples/remaps-with-modifiers.toml](/examples/remaps-with-modifiers.toml) — Working example configuration
- [/tests/modifiers/remap-modifiers-basic.toml](/tests/modifiers/remap-modifiers-basic.toml) — Basic chord, alias, and left/right tests
- [/tests/modifiers/remap-modifiers-extra-passthrough.toml](/tests/modifiers/remap-modifiers-extra-passthrough.toml) — Extra modifier passthrough and specificity tests
- [/tests/modifiers/remap-modifiers-logical.toml](/tests/modifiers/remap-modifiers-logical.toml) — Logical modifier tests
- [/tests/modifiers/remap-modifiers-release-order.toml](/tests/modifiers/remap-modifiers-release-order.toml) — Out-of-order release, consecutive, and overlapping chord tests
- [/tests/modifiers/remap-modifiers-actions.toml](/tests/modifiers/remap-modifiers-actions.toml) — Action targets, shared held modifiers, repeat, and self-targets
- [/tests/modifiers/remap-modifiers-stages.toml](/tests/modifiers/remap-modifiers-stages.toml) — Four-stage modifier consumption tests
- [/tests/modifiers/remap-modifiers-destination.toml](/tests/modifiers/remap-modifiers-destination.toml) — Destination modifier chords, shared/partial suppression, and short-circuit tests
