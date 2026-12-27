# Multi-Tap

This document explains how multi-tap sequences (`[global.taps]` and `[<layer>.taps]`) are parsed, compiled into tries, executed across the 6-stage pipeline, and deterministically tested across [/config](/config), [/keyboard](/keyboard), and `testing/env`.

## Overview

When `taps` or `tap-dance` rules are present (`compiledConfig.hasTaps == true`), DvorakZ runs a **6-stage** pipeline by inserting `global.taps` after `global.remaps` and `layer.taps` after `layer.remaps`:

1. `global.def`
2. `global.remaps`
3. `global.taps`
4. `layer.def`
5. `layer.remaps`
6. `layer.taps`

(When `hasTaps == false` and no tap tracker is active, `SimulatedKeyboard.press` takes a fast path directly through 4-stage `resolvePlan`.)

Each `taps` stage maintains a `tapTracker` (`taps[tapStageGlobal]` and `taps[tapStageLayer]` on `SimulatedKeyboard`) using press timestamps passed to `Handle(event, now)` and Sans-IO deadlines driven by `NextDeadline()` / `Tick(now)`. Prefix keys in `taps` are always buffered until the sequence completes, times out, or is interrupted. A single-key destination in `global.taps` propagates into stages 4–6, while `@action`, inline actions, and modifier chords short-circuit all remaining stages.

---

## Configuration and Parsing

### Model ([/config/config.go](/config/config.go))

- `config.DefaultTapTimeout` is `200 * time.Millisecond`.
- `config.TapBinding` holds `Sequence []keys.Chord`, `Target Binding`, and `Timeout time.Duration`.
- `config.Taps` is `[]TapBinding`, stored on `config.Layer.Taps`.
- `config.NewTapBinding(sequence, target, timeout)` defaults non-positive `timeout` values to `DefaultTapTimeout`.

### Configuration Parsing and Validation ([/config/parser/taps.go](/config/parser/taps.go))

`taps` accepts a TOML table (`[global.taps]` or `[<layer>.taps]`).

1. **Sequence parsing (`parseChordSequence`)**: Splits with `strings.Fields`, rejects sequences shorter than 2 elements, unescapes `{...}`, parses chords via `parseChordToken`, and rejects duplicate normalized sequences.
2. **Entry parsing (`tapEntry`, `parseTapOptions`)**: Accepts strings, multi-action arrays, action tables, or option tables containing only `to` (required) and `timeout` (optional positive duration string).

---

## Trie Compilation ([/keyboard/tap_trie.go](/keyboard/tap_trie.go))

`compileTaps(taps, tapDances, layers, scope)` builds one `*tapNode` trie per layer at `compileConfig` time (see [/docs/internal/tap-dance.md](/docs/internal/tap-dance.md) for `tap-dance` rules):

- Targets are pre-compiled to `compiledBinding` via `compileBinding`.
- `finalize` sorts each node's edges via `compareModifiers` and computes `maxChildTimeout` and `maxSubtreeTimeout` for $O(1)$ timeout pruning.
- `matchExactModifiers` ensures extra unconsumed modifiers do not trigger a tap rule, and `isModifierForNextEdge` lets physical modifier presses pass through without interrupting an in-progress sequence when they cover a live child edge (unless they match a direct child edge such as `"lctl lctl"`).

---

## Runtime Execution Model ([/keyboard/taps.go](/keyboard/taps.go))

### State (`tapTracker` and `bufferedTap`)

Each `tapTracker` stores:

- `node *tapNode`, `ctx tapContext` (`trie`, `layerName`)
- `lastAt time.Time`, `maxGap time.Duration`
- `entries []*bufferedTap` (`res`, `at`, `layerSeq`, `press *keyPress`)
- `lastMatch tapMatch` (`length`, `rule`, `mods`)
- `hasDeadline bool`, `deadline time.Time`, `deadlineSeq uint64`

### Lifecycle Behaviors

1. **Advancing (`tryAdvanceTapTracker`)**:
   - Computes `newMaxGap = max(t.maxGap, entry.at.Sub(t.lastAt))` and searches `node.matchChild(key, mods, newMaxGap)`.
   - **Terminal match (`hasValidRule && !hasValidChild`)**: resets the tracker, discards buffered prefix presses, and runs `executeMatchedTapTarget`.
   - **Non-terminal match (`hasValidChild`)**: records `lastMatch` if `hasValidRule`, attaches a `keyPress` (`tapEntry = entry`) for live presses, appends `entry` to `t.entries`, and arms the tracker's Sans-IO deadline (`at.Add(child.maxChildTimeout)`).
2. **Mismatch, timeout, and backtracking (`stepResolveTapTracker`, `resolvePendingTap`)**:
   - Saves tracker state, calls `t.reset()`, commits `entries[:match.length]` if `match.length > 0` (or forwards `entries[0]` with `tapFeedForwarded`), and replays the remaining tail from the trie root preserving each entry's original `at`.
   - If replay reaches an entry from a layer that is no longer active, it forwards that entry directly.
   - After replaying buffered successors, `resolvePendingTap` checks remaining time against `now` (`t.node.maxChildTimeout - max(0, now.Sub(t.lastAt))`), resolving expired prefixes immediately or setting a new deadline for the remainder.
3. **Hold, repeat, layer changes, and cancellation**:
   - Releasing a buffered key clears `p.tapEntry.press = nil` and returns `Consume, nil`.
   - Flushing an entry via `executeSyntheticPlan` either upgrades a still-held press into a normal `keyPress` or emits press+release (temporarily holding any missing non-suppressed modifiers), using the same lazy `pendingSuppress` model as live presses.
   - OS auto-repeat on a buffered key flushes its tracker first; repeating any non-buffered key cancels immediate `tap-dance` trackers (`cancelImmediateTapTrackers()`).
   - Layer transitions flush `taps[tapStageLayer]`; `PauseAction` flushes all trackers; `ExitAction`, `ReleaseAll()`, and `ReplaceConfig()` cancel all trackers.

---

## Testing

- **[/examples/multi-tap.toml](/examples/multi-tap.toml)** — Runnable example
- **[/tests/multi-tap/multi-tap-basic.toml](/tests/multi-tap/multi-tap-basic.toml)** — Basic sequences, timeouts, interrupts, and rollover
- **[/tests/multi-tap/multi-tap-mute.toml](/tests/multi-tap/multi-tap-mute.toml)** — Overlapping prefixes and mixed timeouts
- **[/tests/multi-tap/multi-tap-actions.toml](/tests/multi-tap/multi-tap-actions.toml)** — `@action`, inline actions, multi-actions, `delay`, layer actions, `pause`/`resume`/`exit`
- **[/tests/multi-tap/multi-tap-modifiers.toml](/tests/multi-tap/multi-tap-modifiers.toml)** — Chord sequences, modifier re-presses, exact modifier matching, and timeout modifier restoration
- **[/tests/multi-tap/multi-tap-stages.toml](/tests/multi-tap/multi-tap-stages.toml)** — Full 6-stage pipeline, stage propagation, backtracking, and layer transitions
- **[/tests/multi-tap/multi-tap-repeat-and-hold.toml](/tests/multi-tap/multi-tap-repeat-and-hold.toml)** — Hold/repeat transition and target repeat behavior
- **[/config/tests/valid/tap-sequences/taps.toml](/config/tests/valid/tap-sequences/taps.toml)** — Parser fixture for valid `taps` configurations
- **[/config/tests/errors/tap-sequences/invalid-taps.toml](/config/tests/errors/tap-sequences/invalid-taps.toml)** — Parser diagnostic fixtures for invalid `taps` configurations
