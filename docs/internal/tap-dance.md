# Tap-Dance

This document explains how tap-dance sequences (`[global.tap-dance]` and `[<layer>.tap-dance]`) are parsed, validated against prefix conflicts, compiled into the shared `taps` trie, executed step-by-step on each tap, and verified across [/config](/config), [/keyboard](/keyboard), and [/tests](/tests).

## Overview

`tap-dance` shares stages 3 (`global`) and 6 (`layer`) of DvorakZ's 6-stage pipeline with [`taps`](/docs/internal/multi-tap.md). Unlike `taps`, which buffers prefix keys until completion or timeout, `tap-dance` executes each step's target immediately on every consecutive tap within the press-to-press timeout.

---

## Configuration and Parsing

### Model ([/config/config.go](/config/config.go))

- `config.TapDanceBinding` holds `Sequence []keys.Chord`, `Targets []Binding`, and `Timeout time.Duration`.
- `config.TapDances` is `[]TapDanceBinding`, stored on `config.Layer.TapDances`.
- `config.NewTapDanceBinding(sequence, targets, timeout)` defaults non-positive `timeout` values to `config.DefaultTapTimeout` (`200ms`).

### Configuration Parsing and Validation ([/config/parser/dvk/taps.go](/config/parser/dvk/taps.go), [/config/parser/dvk/validate.go](/config/parser/dvk/validate.go))

`tap-dance` accepts a TOML table (`[global.tap-dance]` or `[<layer>.tap-dance]`).

1. **Sequence parsing (`parseChordSequence` & `expandTapDanceSequence`)**: Splits with `strings.Fields`; single-chord keys expand into `len(targets)` copies of that chord, while multi-chord keys must match `len(targets)`.
2. **Entry parsing (`parseTapDanceEntry`, `parseTapDanceOptions`, `parseTapDanceTargets`)**: Accepts arrays `[...]` or tables with `to` (required array of at least 2 elements) and `timeout` (optional positive duration string).
3. **Conflict detection**: Rejects any entry whose normalized first chord collides with a `taps` prefix or another `tap-dance` entry in the same stage.

---

## Trie Compilation and Runtime Execution ([/keyboard/tap_trie.go](/keyboard/tap_trie.go), [/keyboard/taps.go](/keyboard/taps.go))

### Compilation (`compileTaps`, `insertDanceRule`)

`compileTaps(taps, tapDances, layers, scope)` compiles both `taps` and `tap-dance` rules into one `*tapNode` trie per layer:

- `insertDanceRule` attaches a `compiledTapRule` at every depth `0 .. len(Sequence)-1` with pre-compiled `target = compileBinding(layers, scope, targets[i])`, `timeout = timeout`, and `immediate = true`.

### Runtime Lifecycle (`tryAdvanceTapTracker`)

```mermaid
flowchart TD
    Press["Key press matches tap-dance edge"] --> Terminal{"Terminal node?\n(!hasValidChild)"}
    Terminal -->|Yes| Reset["t.reset()"]
    Reset --> ExecLast["commitTapMatch -> Targets[N-1]"]
    Terminal -->|No| Arm{"!isReplay?"}
    Arm -->|Yes| Sched["setTapDeadline(t, entry.at, maxChildTimeout)"]
    Arm -->|No| ExecStep["executeMatchedTapTarget(Targets[i])"]
    Sched --> ExecStep
```

Key invariants:
- **`t.entries` remains `nil`**: immediate tap-dance steps advance `t.node`, `t.lastAt`, and `t.maxGap` without appending to `t.entries`.
- **Clean resets without replay**: Because `t.entries` is empty, `stepResolveTapTracker` (triggered by timeout, interrupting key, layer switch in `commitLayers`, or `PauseAction`) resets `t` without replaying already-executed steps.
- **OS auto-repeat cancellation**: Because `len(t.entries) == 0`, `cancelImmediateTapTrackers()` on key repeat automatically resets an active `tap-dance` tracker.
- **Backtracking safety**: When a `taps` sequence aborts and replays its buffered tail into a `tap-dance` rule, `executeMatchedTapTarget` executes the matched `tap-dance` step, and `resolvePendingTap` checks remaining time against `now` to keep or reset the tracker.

---

## Testing

- **[/config/tests/valid/tap-sequences/tap-dance.toml](/config/tests/valid/tap-sequences/tap-dance.toml)** — Parser fixture for valid `tap-dance` configurations
- **[/config/tests/errors/tap-sequences/invalid-tap-dance.toml](/config/tests/errors/tap-sequences/invalid-tap-dance.toml)** — Parser error diagnostics for `tap-dance` options, lengths, target validation, and conflicts
- **[/examples/tap-dance.toml](/examples/tap-dance.toml)** — Runnable example
- **[/tests/tap-dance/tap-dance-basic.toml](/tests/tap-dance/tap-dance-basic.toml)** — Single-key shorthand, multi-key sequences, wrap-around, timeouts, interrupts, and rollover
- **[/tests/tap-dance/tap-dance-actions.toml](/tests/tap-dance/tap-dance-actions.toml)** — `@action`, inline tables, nested multi-actions, `_` passthrough, `delay`, layer actions, `pause`/`resume`, and `exit`
- **[/tests/tap-dance/tap-dance-modifiers.toml](/tests/tap-dance/tap-dance-modifiers.toml)** — Modifier chords on source and destination, held/re-pressed modifiers, and exact modifier matching
- **[/tests/tap-dance/tap-dance-stages.toml](/tests/tap-dance/tap-dance-stages.toml)** — 6-stage pipeline propagation, backtracking from `taps`, non-replay on abort, and repeat cancellation
