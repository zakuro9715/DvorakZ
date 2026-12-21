# SimulatedKeyboard

## Overview

`SimulatedKeyboard` ([/keyboard](/keyboard)) is DvorakZ's platform-independent keyboard remapping engine. It sits between OS-level or simulated input sources (such as `internal/windows` and `testing/env`) and an `Output` sink, deciding whether each physical key event should pass through to the operating system or be consumed and replaced with synthetic key events.

### Public API

Selected public methods and constructor options are listed below.

- `NewSimulatedKeyboard(cfg config.Config, output Output, opts ...OptionFunc) *SimulatedKeyboard` — constructs an engine, applies any `OptionFunc` values, and installs the compiled initial configuration snapshot.
- `Handle(event Event) (Disposition, error)` — processes a physical `Press` or `Release` transition and returns `Consume` (`true`) or `PassThrough` (`false`).
- `ReplaceConfig(cfg config.Config)` — compiles and atomically installs a new `config.Config` snapshot.
- `ReleaseAll() error` — cancels any pending delayed timers, clears physical, layer-toggle, in-flight, and suppression state, and emits `Release` for all un-released synthetic keys.
- `Reset() error` — restores the configured default layer and performs the same cleanup as `ReleaseAll()`. Returns any errors from releasing synthetic keys.
- `State() State` — returns a read-only snapshot (`DefaultLayer`, `BaseLayer`, `ActiveLayer`, `ToggledLayers`, `Layers`, `Paused`, `Exited`, `ActiveModifiers`) of the engine's current runtime state.
- `Preview(key keys.Key) BindingPreview` — resolves what pressing `key` would do under the current layer, active modifiers, and pause/exit state without mutating state.

Core public types and options defined in [/keyboard/event.go](/keyboard/event.go), [/keyboard/options.go](/keyboard/options.go), and [/keyboard/state.go](/keyboard/state.go):

| Type / Function | Definition |
| --- | --- |
| `EventKind` | `Press` or `Release` (no separate repeat kind; repeated `Press` events while a key is held are handled internally as repeats). |
| `Event` | `{Key keys.Key, Kind EventKind}` representing both incoming physical transitions and outgoing synthetic transitions. |
| `Output` | Single-method interface `Send(Event) error` for emitting synthetic key events. |
| `Disposition` | `PassThrough` (`false`) lets the backend forward the original input; `Consume` (`true`) suppresses it. |
| `Timer` | Interface `{Stop() bool}` representing a scheduled delayed callback that can be canceled. |
| `AfterFunc` | `func(d time.Duration, f func()) Timer` scheduling delayed step resumption without synchronously invoking `f` before returning. |
| `NowFunc` | `func() time.Time` returning the current clock timestamp used to measure multi-tap press-to-press intervals. |
| `OptionFunc` | `func(*SimulatedKeyboard)` configuration option function passed to `NewSimulatedKeyboard`. |
| `WithAfterFunc(fn)` | Overrides the timer scheduler (defaults to `time.AfterFunc`). |
| `WithNowFunc(fn)` | Overrides the timestamp source for multi-tap timeouts (defaults to `time.Now`). |
| `WithErrorHandler(fn)` | Registers a callback invoked when delayed step execution, deferred release, or tap timeout flushing fails. |
| `State` | Read-only snapshot of active/base/default/toggled layers, pause/exit flags, and active modifiers. |
| `StepPreview` | Summarized compiled step (`Keys`, `Tap`, `Delay`, `Control`) returned inside `BindingPreview`. |
| `BindingPreview` | Read-only preview of a key's resolved binding (`Passthrough`, `Steps`, `SwitchLayer`, `ToggleLayer`). |

## Code Organization and Pipeline

The [/keyboard](/keyboard) package separates concerns across eight implementation files (plus [/keyboard/event.go](/keyboard/event.go), [/keyboard/options.go](/keyboard/options.go), and [/keyboard/state.go](/keyboard/state.go)):

| File | Stage | Responsibility |
| --- | --- | --- |
| [/keyboard/config.go](/keyboard/config.go) | Stage 0: Config Compiler | `compileConfig`, `ReplaceConfig`, immutable `compiledConfig` with pre-sorted per-key chord lists, pre-built `ActionScope`, and compiled tap tries. |
| [/keyboard/layers.go](/keyboard/layers.go) | Layer Stack | `layerStack` and `toggledLayer` managing base/toggled layer priority, pruning on reload, and reset. |
| [/keyboard/resolver.go](/keyboard/resolver.go) | Stage 1: Pure Resolver | Side-effect-free `resolvePlan`, `resolveLayer`, `resolveBindingPlan`, `compileAction`, and `computeSuppressMods`. |
| [/keyboard/tap_trie.go](/keyboard/tap_trie.go) | Multi-Tap Trie | `compileTaps`, `tapNode` prefix trie, exact chord edge matching, and modifier transparency checks. |
| [/keyboard/taps.go](/keyboard/taps.go) | Multi-Tap Tracker | `tapTracker` state machine (`taps [2]tapTracker`), timeout scheduling, and backtracking/replay. |
| [/keyboard/steps.go](/keyboard/steps.go) | Step & Timer Executor | `keyPress`, `executeLivePlan`/`executeSyntheticPlan`, `runStepsFrom`, `resumePress`, `releasePress`, and rollover auto-release. |
| [/keyboard/simulated.go](/keyboard/simulated.go) | Stage 2: Lifecycle Orchestrator | `SimulatedKeyboard` mutex synchronization, `Handle`, 6-stage press pipeline (`global.def` -> `global.remaps` -> `global.taps` -> `layer.def` -> `layer.remaps` -> `layer.taps`), `repeat`/`release`, `ReleaseAll`, and `Reset`. |
| [/keyboard/output.go](/keyboard/output.go) | Stage 3: Output State & Modifier Guard | `outputState` managing OS-visible key state, `physicalMods`, `syntheticHeld`, `suppressed`, `emitted`, and `Output.Send` error rollback. |

See [/docs/internal/multi-tap.md](/docs/internal/multi-tap.md) for detailed `tapTracker` and 6-stage multi-tap runtime mechanics.

### Internal State

`SimulatedKeyboard` maintains the following fields guarded by `mu` (`sync.Mutex`):

| Field | Type | Purpose |
| --- | --- | --- |
| `mu` | `sync.Mutex` | Serializes `Handle`, `ReplaceConfig`, `ReleaseAll`, `Reset`, and delayed timer callbacks. |
| `config` | `compiledConfig` | Compiled immutable snapshot of the active configuration. |
| `layers` | `layerStack` | Base layer name (`base`) and stack of `{trigger keys.Key, layer string}` `toggled` entries ordered by priority (top is last). |
| `pressed` | `map[keys.Key]*keyPress` | Active physical presses mapped by trigger key. |
| `inFlight` | `map[*keyPress]keys.Key` | Presses with an active pending delay timer mapped to their trigger key (including already-released presses finishing asynchronously). |
| `out` | `outputState` | Stage 3 output sink, physical modifier mask, synthetic reference counts, suppression counts, and emitted key tracking. |
| `afterFunc` | `AfterFunc` | Timer scheduler for `delay` steps (defaults to `defaultAfterFunc`, wrapping `time.AfterFunc`). |
| `onError` | `func(error)` | Optional callback invoked (outside `mu`) when an asynchronous delayed step or deferred release fails. |

Each active entry in `pressed` or `inFlight` is a `keyPress`:

| Field | Type | Purpose |
| --- | --- | --- |
| `passthrough` | `bool` | When true, repeats and release delegate to `outputState` passthrough handlers without re-resolving. |
| `steps` | `[]actionStep` | Compiled sequence of `{keys []keys.Key, tap bool, delay time.Duration}` steps replayed on repeat. |
| `held` | `[]keys.Key` | Synthetic keys acquired on initial press, released in reverse order on key-up. |
| `suppressed` | `[]keys.Key` | Modifier keys suppressed on initial press, restored in reverse order on key-up. |
| `switchLayer` | `string` | Pending `layer-switch` target committed once initial steps finish. |
| `toggleLayer` | `string` | Pending `layer-toggle` target committed once initial steps finish if still physically held. |
| `toggled` | `bool` | Whether this trigger owns an entry in `toggledLayers`. |
| `released` | `bool` | Whether this press was released or invalidated (`ReleaseAll` / rollover); prevents stale timer callbacks from executing. |
| `releasePending` | `bool` | Set when the physical key is released during an initial press delay so `releasePress` runs upon sequence completion. |
| `repeating` | `bool` | True while executing a repeat cycle so physical release cancels any pending repeat delay immediately. |
| `timer` | `managedTimer` | Active timer handle and monotonic generation counter guarding against stale timer callbacks. |

Resolved presses are represented transiently by `pressPlan` (`passthrough bool`, `steps []actionStep`, `suppressMods keys.Modifiers`, `switchLayer string`, `toggleLayer string`).

## High-Level Processing Flow

```mermaid
flowchart TD
    Handle["Handle(Event{Key, Kind})"] --> Lock["Acquire k.mu"]
    Lock --> Kind{"Event.Kind"}

    Kind -->|Press| PressedCheck{"Already in k.pressed?"}
    PressedCheck -->|Yes| RepeatPT{"p.passthrough?"}
    RepeatPT -->|Yes| PassRep["out.passThroughRepeat(key)"]
    RepeatPT -->|No| RepeatBusy{"p.timer != nil?"}
    RepeatBusy -->|Yes| RetConsume["Return Consume, nil"]
    RepeatBusy -->|No| RunRep["runStepsFrom(..., repeat=true), prioritizeToggle if finished"]

    PressedCheck -->|No| Resolve["resolvePlan(cfg, k.activeLayerName(), key, k.activeModifiers(), k.activeShiftKeys())"]
    Resolve --> Rollover{"shouldReleaseSuppressed?"}
    Rollover -->|Yes| AutoRel["releaseSuppressedPresses()"]
    AutoRel -->|Error| RetPT
    AutoRel -->|OK| PlanKind{"plan.passthrough?"}
    Rollover -->|No| PlanKind
    PlanKind -->|Yes| SavePT["Store passthrough keyPress, return out.passThroughPress(key)"]
    PlanKind -->|No| Suppress["out.suppressModifiers(plan.suppressMods)"]
    Suppress -->|Error| RollbackSup["unsuppressModifiers(partial), return PassThrough + errors"]
    Suppress -->|OK| RunPress["runStepsFrom(key, p, 0, false): sync steps until delay or end"]
    RunPress -->|Error| Rollback["cancelTimer + releaseKeys(p.held) + unsuppressModifiers(p.suppressed), return PassThrough + errors"]
    RunPress -->|Paused on delay| Sched["scheduleResume via afterFunc, store k.pressed[key], return Consume"]
    RunPress -->|Completed| Commit["commitLayers, store k.pressed[key], return Consume"]

    Kind -->|Release| FindRel{"In k.pressed?"}
    FindRel -->|No| RetPT["Return PassThrough"]
    FindRel -->|Yes| DelPressed["Delete from k.pressed"]
    DelPressed --> RelPT{"p.passthrough?"}
    RelPT -->|Yes| PassRel["Return out.passThroughRelease(key)"]
    RelPT -->|No| RelDelay{"p.timer != nil && !p.repeating?"}
    RelDelay -->|Yes| DeferRel["Set p.releasePending = true, return Consume"]
    RelDelay -->|No| DeactToggle["cancelTimer, remove toggle, best-effort releaseKeys + unsuppressModifiers, return Consume"]

    Kind -->|Other| RetPT
```

In summary:

1. **Initial press** reads logical active modifiers via `k.activeModifiers()` and active non-modifier shift keys via `k.activeShiftKeys()`, resolves the trigger through the pure 4-stage `resolvePlan` pipeline, auto-releases any earlier suppressing presses via `releaseSuppressedPresses` if the new key is a non-modifier passthrough or key-output-producing action (`hasKeyOutput(plan.steps)`), suppresses conflicting consumed modifiers, executes leading steps via `runStepsFrom`, schedules resumption if a `delay` step is reached (or commits layer changes immediately if completed), and records the `keyPress`.
2. **Repeat** (a `Press` for a key already in `k.pressed`) returns `Consume, nil` if already auto-released (`p.released`) or if a delay timer is active (`p.timer != nil`), returns `Consume` if the key is a currently suppressed passthrough modifier; otherwise passthrough keys return `PassThrough`, and mapped keys set `p.repeating = true` and replay `p.steps` via `runStepsFrom`, clearing `p.repeating` and promoting any active `layer-toggle` entry to the top of `toggledLayers` on completion.
3. **Release** removes the `keyPress`; if `p.timer != nil && !p.repeating` (physical release during an initial delayed sequence), it marks `p.releasePending = true` so the remaining steps complete before `releasePress` runs. Otherwise, it cancels any repeat timer, removes any `layer-toggle` entry, releases acquired synthetic keys in reverse order, and restores suppressed modifiers in reverse order if still logically held.

---

## Event Lifecycle

### Initial `Press`

When `event.Kind == Press` and `event.Key` is not present in `k.pressed`:

1. `resolvePlan(k.config, k.activeLayerName(), key, k.activeModifiers(), k.activeShiftKeys())` compiles the binding under the current active layer, logical modifiers, and active non-modifier shift keys.
2. **Rollover auto-release (`shouldReleaseSuppressed`)**: If the new press is a non-modifier passthrough key or produces key output (`hasKeyOutput(plan.steps)`), `k.releaseSuppressedPresses()` calls `releasePress` on any suppressing press (`len(p.suppressed) > 0`) in `k.pressed` or `k.inFlight`, canceling its timer if running, releasing its held output keys, restoring suppressed modifiers, deactivating any toggle, and marking `p.released = true` before the new press executes. (Non-suppressing `inFlight` macros continue finishing asynchronously.) If `releaseSuppressedPresses` returns an error, `press` records the new key as passthrough via `pressPassthrough(key)` and returns that disposition (`PassThrough` unless the key is a suppressed modifier) with `err`.
3. **Passthrough plan (`plan.passthrough == true`)**: `k.pressed[key]` stores `&keyPress{passthrough: true}` and `k.out.passThroughPress(key)` updates `physicalMods` if `key` is a modifier. If that modifier is currently suppressed (`suppressed[key] > 0`), it returns `Consume`; otherwise `PassThrough`.
4. **Action or remap plan**:
   - `k.out.suppressModifiers(plan.suppressMods)` releases any OS-pressed modifiers in `plan.suppressMods` and increments `suppressed[key]`.
   - `runStepsFrom(key, p, 0, false)` executes each `actionStep` in order (`sendSequence` for `send-keys` tap steps; `unsuppressForKeys` followed by `acquireKeys` for hold steps, restoring any suppressed modifier requested by that hold step before acquiring its keys). If it encounters a `step.delay > 0`, `scheduleResume` increments `p.timerGen`, registers `p` in `k.inFlight`, schedules `resumePress` via `k.afterFunc`, and returns `paused = true`.
5. Only when `runStepsFrom` completes without error and without pausing does `press` call `commitLayers` (updating `k.activeLayer` or `k.toggledLayers`); when paused, `commitLayers` is deferred until `resumePress` finishes all remaining steps. `k.pressed[key] = p` is stored and `Consume, nil` is returned.

### Repeat (`Press` While Already Held)

When `event.Kind == Press` and `event.Key` is already in `k.pressed`:

- If `p.released` is true (auto-released earlier during a rollover), `repeat` immediately returns `Consume, nil`.
- If `p.passthrough` is true, `k.out.passThroughRepeat(key)` returns `Consume` when `suppressed[key] > 0` (preventing suppressed physical modifier repeats from leaking to the OS), and `PassThrough` otherwise.
- If `p.timer != nil` (a delayed sequence is currently running), `repeat` immediately returns `Consume, nil` to prevent repeat queueing.
- Otherwise, `p.repeating` is set to `true` and `runStepsFrom(key, p, 0, true)` replays `p.steps` (`sendSequence` for tap steps; `repeatKeys` sending `Press` for each key in hold steps, skipping any key currently suppressed via `suppressed[key] > 0` so synthetic modifier holds such as `caps = "ctrl"` do not leak to the OS while suppressed; pausing at any `delay` step).
- Layer switches (`switchLayer`) are never re-applied on repeat.
- When `runStepsFrom` finishes synchronously (`!paused`), `p.repeating` is cleared; if `err == nil` and `p.toggled` is true, `prioritizeToggle(key)` moves the trigger's entry to the top of `k.toggledLayers`.
- Always returns `Consume` along with any `Output.Send` error.

### `Release`

When `event.Kind == Release`:

- If `event.Key` is not in `k.pressed`, `release` returns `PassThrough, nil`.
- Otherwise, `delete(k.pressed, key)` removes the entry immediately.
- If `p.passthrough` is true, `k.out.passThroughRelease(key)` delegates release handling:
  - Non-modifier keys return `PassThrough`.
  - Modifier keys clear their bit in `physicalMods`; if the key transitioned from OS-pressed to released, `emitted[key]` is cleared and `PassThrough` is returned. Otherwise (either still suppressed or held synthetically), `Consume` is returned (and if synthetic holds keep an OS-pressed key down, `emitted[key]` is marked so `ReleaseAll` can still release it).
- If `p.released` is true (already auto-released on rollover), `release` returns `Consume, nil`.
- If `p.timer != nil && !p.repeating`, the initial press is still waiting on a `delay` step; `p.releasePending = true` is set and `Consume, nil` is returned so the remaining steps finish before `releasePress` cleans up.
- Otherwise, `releasePress(key, p)` cancels any pending repeat timer, removes any `toggledLayers` entry, releases all keys acquired on press in reverse order (`releaseKeys`), and restores suppressed modifiers in reverse order (`unsuppressModifiers`), returning `Consume` and any joined errors.

### Delayed Step Resumption (`resumePress`)

When a timer scheduled by `scheduleResume` fires:

1. `resumePress` acquires `k.mu` and verifies `!p.released && p.timerGen == gen`; stale or canceled callbacks exit immediately.
2. Clears `p.timer` and removes `p` from `k.inFlight`, then resumes `runStepsFrom(trigger, p, next, repeat)`.
3. If another `delay` step is reached (`paused == true`), `scheduleResume` schedules the next timer and `resumePress` unlocks `k.mu`.
4. When all remaining steps complete:
   - On an initial press (`!repeat`), `commitLayers` applies `p.switchLayer` (if the layer still exists in `k.config.layers`) and applies `p.toggleLayer` only if `!p.releasePending` and the layer still exists.
   - On a repeat (`repeat`), `p.repeating` is cleared and `prioritizeToggle(trigger)` runs if `p.toggled`.
   - If `p.releasePending` is true, `releasePress(trigger, p)` runs to release held keys and restore suppressed modifiers. Any release error is passed to `k.onError` outside `k.mu`.

### Edge Inputs

- **Zero key (`keys.Key{}`)**: `resolvePlan` immediately returns `pressPlan{passthrough: true}` without consulting any binding stage.
- **Unknown `EventKind`**: `Handle` ignores unrecognized kinds and returns `PassThrough, nil` without mutating state.

## Binding Resolution and Action Compilation

### Pre-Compiled Remap and Shift Indexes (`compileConfig`)

`compileConfig` deep-clones actions, definitions, and shifted definitions, indexes each layer's `Remaps` (`config.Remaps`) by `chord.Key` into `[]chordBinding`, compiles each layer's `ShiftedDefinitions` into `compiledLayer.shiftedDefinitions`, and collects all non-modifier shift keys across all layers into `compiledConfig.shiftKeys` (leaving `shiftKeys == nil` when none are configured). Each key's `remaps` slice is sorted once at compile time by:

1. `modifiers.Count()` descending (more modifiers match before fewer-modifier or plain bindings).
2. `modifiers.SpecificCount()` descending (side-specific modifiers match before side-agnostic modifiers of equal total count, such as `RC-a` before `C-a`).
3. `modifiers` bitmask ascending (deterministic tie-break).

Each layer's `shiftedDefinitions` slice is similarly sorted once at compile time by `compareShiftCondition`:

1. Total condition key count descending (`modifiers.Count() + shiftKeyCount(key)`).
2. Side-specific/non-modifier key count descending (`modifiers.SpecificCount() + shiftKeyCount(key)`).
3. `modifiers` bitmask ascending.
4. `key` ascending (`ScanCode`, `Extended`, `VirtualKeyCode`).

### Active Logical Modifiers and Shift Keys

`SimulatedKeyboard.activeModifiers()` returns the bitwise OR of `outputState.activeModifiers()` and non-output consumed modifiers:

- `physicalMods`: physical modifier keys that passed through (`plan.passthrough == true`).
- Any modifier key whose `syntheticHeld[key] > 0` (for example, `caps = "ctrl"`).
- Physical modifier keys in `k.pressed` consumed by actions that emit no keys (`p.isPassiveHold()`, i.e. `!p.passthrough && !p.released && !hasKeyOutput(p.steps)`, such as `layer-toggle`, `layer-switch`, `noop`, or standalone `delay`), allowing bindings such as `ctrl = "@toggle-layer1"` and `C-1 = "@switch-layer1"` to coexist without emitting `ctrl` to the OS.

Physical modifier keys remapped to another key (for example, `alt = "b"` or `shift = "alt"`) do **not** retain their original physical modifier identity.

`SimulatedKeyboard.activeShiftKeys()` immediately returns `nil` with zero allocations when `len(k.config.shiftKeys) == 0`. Otherwise it checks each configured non-modifier shift key via `isLogicallyActive(key)`, returning true when `syntheticHeld[key] > 0` or `k.pressed[key]` is passthrough or an active non-output action.

### Four-Stage Resolution Pipeline

`resolvePlan(cfg, layerName, trigger, activeMods, activeKeys)` strips `trigger`'s own modifier bit (if `trigger` is a modifier) from `activeMods`, initializes a `keyResolution` cursor (`current := trigger`, `remainingMods := activeMods`, `consumedMods := 0`, `consumedKey := keys.Key{}`), and runs `resolveLayer` sequentially on `global` and then the active layer:

1. `global.definition` / `global.shiftedDefinitions` (action scope: global actions)
2. `global.remaps` (chord matching against `remainingMods`, action scope: global actions)
3. Active `layer.definition` / `layer.shiftedDefinitions` (action scope: layer local actions, then global actions)
4. Active `layer.remaps` (chord matching against `remainingMods`, action scope: layer local actions, then global actions)

Within each stage, at most one transformation applies:

- `lookupDefinition` first scans the pre-sorted `shiftedDefinitions` slice for the first entry whose non-modifier `condition.Key` (if non-zero) is active in `activeKeys`, not equal to `trigger`, and not equal to `consumedKey`, and whose `condition.Modifiers` matches `remainingMods`. When a shifting `def` matches, it replaces the base `definition` for that layer: if `current` is bound in `shifted.bindings`, that binding is returned and its matched modifiers and non-modifier shift key are consumed; if `current` is absent (for example `_`), `lookupDefinition` returns no match without falling back to `layer.definition` and without consuming modifiers. Otherwise `layer.definition[current]` is used.
- `lookupRemap` scans the pre-sorted `remaps[current]` slice for the first entry where `consumed, ok := remainingMods.Match(entry.modifiers)` returns `ok == true`. `Match` requires every side-specific bit in `entry.modifiers` and at least one physical side (`left | right`) for every side-agnostic bit, returning the actual held physical modifier bits that matched. When `consumed != 0`, those physical modifiers are added to `consumedMods` and cleared from `remainingMods` so later stages do not re-match already consumed modifiers, while unmatched extra modifiers remain in `remainingMods` (and stay un-suppressed for OS passthrough).
- **`config.RemapKey`**: if `binding.Destination.Key` is zero, immediately returns `pressPlan{passthrough: true}` before branching on `binding.Destination.Modifiers`. Otherwise, if `binding.Destination.Modifiers != 0`, `resolveChordDestination` compiles a single hold step `[dest.Modifiers.Keys()..., dest.Key]` (where side-agnostic destination bits resolve to the left physical modifier key via `Modifiers.Keys()`, paired with `computeSuppressMods`), **short-circuiting** all remaining stages; for plain destinations, it sets `current = binding.Destination.Key` and continues to the next stage.
- **`config.ActionReference`**: looks up `binding.ActionName` in `layer.scope` (local before global), compiles the action with `compileAction`, and **short-circuits** all remaining stages.

If no `ActionReference` or modifier-chord destination short-circuits across the stages, `consumedMods == 0 && current == trigger` yields `pressPlan{passthrough: true}`; otherwise it yields a single hold step for `current`.

### Modifier Suppression Calculation (`computeSuppressMods`)

`computeSuppressMods(consumedMods, steps)` determines which consumed modifiers must be temporarily released on press:

- If `consumedMods == 0` or `!hasKeyOutput(steps)` (for example `noop`, `layer-switch`, `layer-toggle`, or `delay`-only actions), `suppressMods` is `0`.
- Otherwise, `delay` steps (`step.delay > 0`) are skipped while inspecting leading non-tap steps (`len(step.taps) == 0`, stopping at the first step with `len(step.taps) > 0`), and modifier keys held by those leading hold steps are subtracted (`consumedMods &^ heldMods`). If no leading hold step holds modifiers and the sequence begins with (or only delays before) a tap step, `commonOutputMods(steps)` subtracts modifiers that every output step's chord modifiers require (for example, `Y = { send-keys = ["X"] }` keeps `shift` pressed). Consumed modifiers marked in `suppressMods` are stored in `keyPress.pendingSuppress` and suppressed lazily by `suppressPending` right before the first tap chord or hold step that does not require them, and restored by `unsuppressKeys` (with `requeue: false` for a hold step, or `requeue: true` inside `runTapStep` so any subsequent unshifted chord or step re-suppresses them). Standalone modifier keys listed inside `send-keys` (such as `send-keys = "ctrl c"`) are separate chords with `Modifiers == 0`, so `ctrl` is still suppressed before tapping `ctrl` and `c`.

### Action Compilation Rules

`compileAction` and `appendActionSteps` compile a `config.Action` into a `pressPlan`:

| `ActionKind` | Compilation Behavior |
| --- | --- |
| `NoopAction` | Adds no steps (`Consume` with no output). |
| `PassthroughAction` | Appends a hold step (`keys`) for `current`. Counts occurrences; more than one inside a `MultiAction` fails compilation. |
| `KeysAction` | Fails if `len(action.Keys) == 0`; otherwise appends a hold step (`keys`) for `action.Keys`, where `expandHoldChords` flattens each `keys.Chord` and adds each missing modifier once before the key that needs it (for example, `A B` becomes `shift a b`, and `shift A` does not press `shift` twice). |
| `SendKeysAction` | Appends a tap sequence step (`taps`) holding `action.Keys` as `keys.Chord` values. |
| `DelayAction` | Fails if `action.Delay <= 0`; otherwise appends a delay step (`delay: action.Delay`). |
| `LayerSwitchAction` | Fails if `action.Layer == ""` or missing from `config.Layers`; sets `plan.switchLayer = action.Layer` (last target wins). |
| `LayerToggleAction` | Fails if `action.Layer == ""` or missing from `config.Layers`; sets `plan.toggleLayer = action.Layer` (last target wins). |
| `MultiAction` | Fails if `len(action.Actions) == 0`; recursively compiles each sub-action into the same `pressPlan`. |

Two edge rules apply:

- **Identity-hold collapse (`isIdentityHold`)**: For non-`MultiAction` bindings with `consumedMods == 0`, if the compiled plan has no `switchLayer` or `toggleLayer` and consists of a single hold step (`delay == 0`, no `taps`) containing only `trigger` (for example, standalone `passthrough` on an un-remapped key, or `keys = "a"` bound to `a`), `resolveActionPlan` collapses it to `pressPlan{passthrough: true}`. When `consumedMods != 0` (such as `C-a = "a"` or `M-e = "@pass"`), it is not collapsed so the consumed modifier is suppressed and only the base key reaches the OS. Modifier-chord destinations resolved by `resolveChordDestination` (such as `C-a = "C-a"`) also do not collapse to `pressPlan{passthrough: true}`, so chords still emit their modifier keys when the source modifier came from a non-output action (while `outputState` avoids duplicate presses when already OS-pressed). For `MultiAction` (such as `["_"]` or `["_", "b"]`), this collapse is skipped so synthetic events are emitted in step order.
- **Invalid config fallback**: Missing `ActionReference` targets, unknown `BindingKind` or `ActionKind` values, or any `compileAction` failure safely fall back to `pressPlan{passthrough: true}`.

## Synthetic Output Ownership (`outputState`)

`outputState` tracks OS-visible key state across four fields:

- `physicalMods keys.Modifiers`: bitmask of physical passthrough modifiers currently held.
- `syntheticHeld map[keys.Key]int`: reference count of active synthetic holds per destination key.
- `suppressed map[keys.Key]int`: reference count of active temporary modifier suppressions.
- `emitted map[keys.Key]bool`: keys whose last OS-visible state was pressed and owned/retained by the engine, for `ReleaseAll` recovery.

For every key `k`, `outputState` maintains the single invariant:

- `isLogicallyHeld(k) == isPhysicalMod(k) || syntheticHeld[k] > 0`
- `isOSPressed(k) == isLogicallyHeld(k) && suppressed[k] == 0`

### Acquire, Release, Suppress, and Unsuppress Mechanics

- **`acquireOutput(key)`**: computes `wasOSPressed := isOSPressed(key)`, increments `syntheticHeld[key]`, and sends `Press` only when `!wasOSPressed && isOSPressed(key)` (setting `emitted[key] = true`; rolling back the increment if `Send` fails).
- **`releaseOutput(key)`**: computes `wasOSPressed := isOSPressed(key)`, decrements/deletes `syntheticHeld[key]`, and sends `Release` only when `wasOSPressed && !isOSPressed(key)`. On success, deletes `emitted[key]`; on error, `emitted[key]` stays set so `ReleaseAll()` can retry releasing it later.
- **`suppressModifiers(mods)`**: iterates `mods.Keys()` in deterministic bit order; for each key currently `isOSPressed(key)`, sends `Release` and clears `emitted[key]`, then increments `suppressed[key]`.
- **`unsuppressModifiers(list)`**: iterates `list` in reverse order, decrements/deletes `suppressed[key]`, and when `suppressed[key] == 0 && isLogicallyHeld(key)` sends `Press` and sets `emitted[key] = true` (continuing best-effort on errors).
- **`tapChord(chord)`**: called for each `keys.Chord` in `step.taps` by `runTapStep`, which first suppresses any `pendingSuppress` modifiers not required by `chord.Modifiers` and restores any already-suppressed modifiers required by `chord.Modifiers` via `unsuppressKeys(..., true)` (requeueing them into `pendingSuppress`). `tapChord` presses the chord's modifiers (`Modifiers.Keys()`), taps the main key, and releases the modifiers in reverse order. When a key is not suppressed (`suppressed[key] == 0`), it uses `acquireOutput`/`releaseOutput` so already-held keys (such as a physically held `shift`) remain pressed; when `suppressed[key] > 0`, it emits `Press` and `Release` directly without mutating suppression or hold counts (setting `emitted[key] = true` after `Press` and clearing it on a successful `Release`, so `ReleaseAll()` can recover a failed release). If a modifier press or the main key tap fails, the modifiers already pressed are released before the error is returned.

### Duplicate Keys Within One `keys` Action

`acquireKeys(target)` checks `slices.Contains(target[:i], key)` for prior occurrences in `target`:

- The first occurrence of a key in `target` calls `acquireOutput(key)`.
- Each subsequent occurrence of the same key within that `keys` action (e.g., `"a a a"`) emits an extra `Event{Key: key, Kind: Press}` before calling `acquireOutput(key)` and appending `key` to `held`.
- On key-up, `releaseKeys` releases the accumulated keys in reverse order, emitting `Release` once when the key leaves OS-pressed state.

### Passthrough Isolation

Non-modifier `passthrough` keys never enter `physicalMods`, `syntheticHeld`, `suppressed`, or `emitted`. Only physical modifier keys are tracked in `physicalMods` so chord detection and temporary suppression work uniformly.

## Layer Stack and Config Reload

### Base Layer and Toggle Stack

- `layers.base` holds the persistent base layer selected by `layer-switch`.
- `layers.toggled` holds temporary layer overrides for currently held `layer-toggle` keys:
  - **Press**: appends `{trigger: key, layer: plan.toggleLayer}` to the top (end) of `layers.toggled`.
  - **Repeat**: `prioritizeToggle` moves the trigger's entry to the end of `layers.toggled` if it is not already on top.
  - **Release**: removes the trigger's entry regardless of its position in the stack, allowing out-of-order toggle releases without disturbing other held toggles.

Because each `keyPress` stores its resolved `steps`, `held`, and `suppressed` slices (or `passthrough: true`), switching layers, toggling layers, or reloading the configuration never alters the repeat or release behavior of keys already held down. When a pending delayed press later completes in `resumePress`, `commitLayers` verifies that `p.switchLayer` / `p.toggleLayer` still exist in `k.config.layers` so layers removed by `ReplaceConfig` mid-delay are not activated.

### Atomic Config Reload (`ReplaceConfig`)

`ReplaceConfig(cfg)` safely updates the configuration concurrently with `Handle`:

1. **Compile outside lock**: `compileConfig(cfg)` clones actions/definitions and compiles sorted per-key chord lists before acquiring `k.mu`, preventing subsequent caller mutations from affecting the engine.
2. **Atomic swap and pruning under lock**: acquires `k.mu`, assigns `k.config = compiled`, and prunes removed layers via `k.layers.prune(compiled.layers)`:
   - If `layers.base` is non-empty and no longer exists in `compiled.layers`, `layers.base` is reset to `""`.
   - Any entry in `layers.toggled` whose `layer` no longer exists in `compiled.layers` is removed immediately.
3. **Immediate invalidation**: once a removed layer is pruned from `layers.base` or `layers.toggled`, re-adding a layer with the same name in a subsequent `ReplaceConfig` call does not reactivate it automatically.
4. **Default layer tracking**: when `layers.base == ""` (either never switched or cleared after removal), `activeLayerName()` falls back to `k.config.defaultLayer`, so changing `[meta].default` in a reloaded config takes effect immediately.

## Concurrency and Error Handling

### Synchronization

Every public method (`Handle`, `ReplaceConfig`, `ReleaseAll`, `Reset`) and delayed timer callback (`resumePress`) acquires `k.mu`. Because `Output.Send` is invoked while `k.mu` is held, `Output` implementations must not call back into `SimulatedKeyboard` methods synchronously. Custom `AfterFunc` implementations likewise must not invoke callbacks synchronously before returning, whereas `onError` handlers are invoked after `k.mu` is released.

### Failure Behavior

- **Rollover auto-release failure**: `releaseSuppressedPresses` continues best-effort across any suppressing presses and returns the joined errors. `press` records the incoming key via `pressPassthrough(key)` so repeats and release stay in passthrough mode, and returns `pressPassthrough(key), err`.
- **Suppression failure**: `suppressModifiers` stops at the first `Output.Send` error and returns the already-suppressed modifiers; `press` rolls them back via `unsuppressModifiers`, records `pressPassthrough(key)` so repeats and release match the forwarded key-down, and returns `pressPassthrough(key)` with `errors.Join(err, rollbackErr)`.
- **Press step failure**: `runStepsFrom(key, p, 0, false)` stops at the first `Output.Send` error before any `delay` step schedules a timer. `press` cancels any timer defensively, rolls back acquired keys via `releaseKeys(p.held)` and restores suppressed modifiers via `unsuppressModifiers(p.suppressed)`. `activeLayer`/`toggledLayers` remain unmodified, `k.pressed[key]` is recorded via `pressPassthrough(key)` so repeats and release remain in passthrough mode, and `Handle` returns that disposition with `errors.Join(err, releaseErr, restoreErr)`.
- **Repeat failure**: `runStepsFrom(key, p, 0, true)` stops at the first `Output.Send` error. `k.pressed[key]` and any `toggledLayers` entry are preserved (skipping `prioritizeToggle`) so the eventual physical release still releases all held outputs, restores suppressed modifiers, and deactivates the toggle. Returns `Consume` and the error.
- **Delayed step failure**: If `runStepsFrom` fails inside `resumePress` on an initial press (`!repeat`), `releasePress(trigger, p)` immediately runs best-effort cleanup (releasing any acquired holds, restoring suppressed modifiers, clearing pending layer changes, and marking `p.released = true` so subsequent repeats and release become no-op `Consume`), joining any cleanup error. On a repeat failure (`repeat`), `p.repeating` is cleared and existing holds stay active until physical release. The combined error is passed to `onError` (outside `k.mu`) if configured.
- **Release failure**: `k.pressed[key]` and any `toggledLayers` entry are already removed before releasing outputs. `releaseKeys(p.held)` and `unsuppressModifiers(p.suppressed)` continue best-effort for every remaining key in reverse order and return `Consume` with all errors joined via `errors.Join`.
- **`ReleaseAll()`**: stops all timers in `k.inFlight` and `k.pressed` and marks those presses `released = true`, clears `k.inFlight`, `k.pressed`, `k.toggledLayers`, `physicalMods`, `syntheticHeld`, and `suppressed`, then iterates over `k.out.emitted` sending `Release` for each key. Keys whose `Release` succeeds are deleted from `emitted`; keys that fail remain in `emitted` so a subsequent `ReleaseAll()` call can retry them. Returns any joined errors.
- **`Reset()`** calls `k.layers.reset()` before running the same cleanup as `ReleaseAll()`. The configured default layer takes effect even if a synthetic key release fails.
