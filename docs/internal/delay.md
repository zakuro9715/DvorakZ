# Delay Action

This document explains how the `delay` action is parsed, compiled, scheduled via the Sans-IO `NextDeadline`/`Tick` model, and tested across [/config](/config), [/keyboard](/keyboard), `internal/windows`, `internal/simulator`, and `testing/env`.

## Overview

In Windows (`WH_KEYBOARD_LL`), low-level keyboard hook callbacks run synchronously on the OS hook thread and must return promptly to avoid hook timeouts and frozen input. Blocking inside `SimulatedKeyboard.Handle` (for example with `time.Sleep`) would stall unrelated key presses and repeats.

Instead, `SimulatedKeyboard` remains a Sans-IO, mutex-guarded state machine:

- Leading steps before the first `delay` execute synchronously inside `Handle(event, now)`.
- When a `delay` step is reached, `runStepsFrom` records a pending resume time (`resumeAt = at.Add(d)`, sequence `resumeSeq`, and step index `resumeStep`) on the `keyPress`, registers it in `k.inFlight`, and returns `Consume, nil`.
- Callers query `NextDeadline() (time.Time, bool)` to schedule a single timer and invoke `Tick(now) error` when the deadline arrives.
- Other keys continue to be processed normally while delays are pending, and a physical release during an initial press delay sets `p.releasePending = true` so the macro finishes before releasing held keys and restoring suppressed modifiers.

---

## Configuration and Parsing

### Model ([/config/config.go](/config/config.go))

- `config.DelayAction` is an `ActionKind` whose `Action.Delay` stores `time.Duration`, constructed via `config.NewDelayAction(delay)`.

### Configuration Parsing and Validation ([/config/parser/dvk/actions.go](/config/parser/dvk/actions.go))

`delay` supports three syntactic forms:

- Explicit array: `{ delay = ["100ms"] }`
- Single-argument shorthand: `{ delay = "100ms" }`
- Duration string shorthand: `"100ms"` (matched by `isDelayShorthand`)

Validation requires one string argument parsed via `time.ParseDuration` with `d > 0`. `@action` references expand `DelayAction` steps inline toward the existing reference limits.

---

## Compilation and Modifier Semantics

At Stage 0 (`compileConfig` in [/keyboard/config.go](/keyboard/config.go)), `appendActionSteps` rejects `action.Delay <= 0` and emits `actionStep{delay: action.Delay}`.

- `hasKeyOutput(steps)` returns `false` for delay-only steps so `computeSuppressMods` skips leading `delay` steps, `shouldReleaseSuppressed` does not treat a pure delay as key-producing, and `activeModifiers()` preserves passive held modifiers across `delay` steps.

---

## Runtime Execution (`NextDeadline` & `Tick`)

1. **Scheduling (`scheduleResume`)**: Increments `k.nextSeq`, sets `p.pending = true`, `p.resumeAt = at.Add(d)`, `p.resumeSeq = k.nextSeq`, `p.resumeStep = next`, and inserts `p` into `k.inFlight`.
2. **Querying (`NextDeadline`)**: Scans `k.inFlight` and both tap trackers (`k.taps`) for the earliest `(deadline, seq)`. Returns `(time.Time{}, false)` if `k.exiting()` is true or nothing is pending.
3. **Executing (`Tick(now)`)**: Loops while `!k.exiting()` and the earliest pending item satisfies `!deadline.After(now)`. Pops the item and invokes `resumePressLocked(trigger, p, deadline)` (using `deadline` as the base timestamp so batched `Tick` calls behave identically to incremental ticks when chaining multiple delays).
4. **Release during delay**:
   - Initial press (`p.isDelayingInitial()`, i.e. `p.pending && !p.repeating`): `release` deletes the key from `k.pressed`, sets `p.releasePending = true`, and lets `resumePressLocked` finish and call `releasePress`.
   - Repeat cycle (`p.repeating == true`): `release` cancels the pending delay immediately via `releasePress`.
5. **Cancellation & errors**: Rollover (`releaseSuppressedPresses`) and `ReleaseAll()` clear `p.pending` and `k.inFlight`. `ExitAction` cancels tap trackers and closes `k.exitRequested` so `k.exiting()` guards prevent further scheduled execution. Errors inside `resumePressLocked` clean up initial holds/layers (`releasePress`), clear `p.repeating` on repeat failures, and are returned directly by `Tick`.

---

## Caller Integration & Deterministic Testing

- **Windows ([/internal/windows/hook_windows.go](/internal/windows/hook_windows.go))**: `hookTimer` owns a single `time.Timer` synchronized with `simulated.NextDeadline()` after each `Handle` and `Tick`. When the timer expires, it posts `wmTimerCallback` (`WM_APP`) to the hook thread's `GetMessageW` loop, which runs `simulated.Tick(time.Now())` on the hook thread and re-syncs `hookTimer`.
- **Browser Simulator ([/internal/simulator/session.go](/internal/simulator/session.go))**: `Session.syncTimer` maintains a single timer via `kb.NextDeadline()` and runs `kb.Tick` + `onUpdate` outside `Session.mu`.
- **Deterministic Tests ([/testing/env/env.go](/testing/env/env.go))**: `Environment` tracks a simulated `now time.Duration` (checking `int64` overflow in `addDuration`) and drives `Handle(ev, now)` and `Tick(now)` synchronously inside `Advance(d)`.
