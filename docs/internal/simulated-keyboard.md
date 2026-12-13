# SimulatedKeyboard

## Overview

`SimulatedKeyboard` (`internal/keyboard`) is DvorakZ's platform-independent keyboard remapping engine. It sits between OS-level or simulated input sources (such as `internal/windows` and `testing/env`) and an `Output` sink, deciding whether each physical key event should pass through to the operating system or be consumed and replaced with synthetic key events.

### Public API

`SimulatedKeyboard` exposes four methods:

- `NewSimulatedKeyboard(cfg config.Config, output Output) *SimulatedKeyboard` — constructs an engine and installs the compiled initial configuration snapshot.
- `Handle(event Event) (Disposition, error)` — processes a physical `Press` or `Release` transition and returns `Consume` (`true`) or `PassThrough` (`false`).
- `ReplaceConfig(cfg config.Config)` — compiles and atomically installs a new `config.Config` snapshot.
- `ReleaseAll() error` — clears physical, layer-toggle, and suppression state and emits `Release` for all un-released synthetic keys.

Core public types defined in [event.go](../../internal/keyboard/event.go):

| Type | Definition |
| --- | --- |
| `EventKind` | `Press` or `Release` (no separate repeat kind; repeated `Press` events while a key is held are handled internally as repeats). |
| `Event` | `{Key keys.Key, Kind EventKind}` representing both incoming physical transitions and outgoing synthetic transitions. |
| `Output` | Single-method interface `Send(Event) error` for emitting synthetic key events. |
| `Disposition` | `PassThrough` (`false`) lets the backend forward the original input; `Consume` (`true`) suppresses it. |

## Code Organization and Four-Stage Pipeline

The `internal/keyboard` package separates concerns across four implementation files (plus [event.go](../../internal/keyboard/event.go)):

| File | Stage | Responsibility |
| --- | --- | --- |
| [config.go](../../internal/keyboard/config.go) | Stage 0: Config Compiler | `compileConfig`, `ReplaceConfig`, immutable `compiledConfig` with pre-sorted per-key chord lists, and `effectiveLayer`. |
| [resolver.go](../../internal/keyboard/resolver.go) | Stage 1: Pure Resolver | Side-effect-free `resolvePlan`, 4-stage chord/binding lookup, `resolveChordDestination`, `compileAction`, and `computeSuppressMods`. |
| [simulated.go](../../internal/keyboard/simulated.go) | Stage 2: Lifecycle Orchestrator | `SimulatedKeyboard` mutex synchronization, `Handle`, `press`/`repeat`/`release`, `ReleaseAll`, and layer stack management. |
| [output.go](../../internal/keyboard/output.go) | Stage 3: Output State & Modifier Guard | `outputState` managing OS-visible key state, `physicalMods`, `syntheticHeld`, `suppressed`, `emitted`, and `Output.Send` error rollback. |

### Internal State

`SimulatedKeyboard` maintains the following fields guarded by `mu` (`sync.Mutex`):

| Field | Type | Purpose |
| --- | --- | --- |
| `mu` | `sync.Mutex` | Serializes `Handle`, `ReplaceConfig`, and `ReleaseAll`. |
| `config` | `compiledConfig` | Compiled immutable snapshot of the active configuration. |
| `activeLayer` | `string` | Explicitly switched base layer name; empty means fall back to `config.defaultLayer`. |
| `toggledLayers` | `[]toggledLayer` | Stack of `{trigger keys.Key, layer string}` entries ordered by priority (top is last). |
| `pressed` | `map[keys.Key]*keyPress` | Active physical presses mapped by trigger key. |
| `out` | `outputState` | Stage 3 output sink, physical modifier mask, synthetic reference counts, suppression counts, and emitted key tracking. |

Each active entry in `pressed` is a `keyPress`:

| Field | Type | Purpose |
| --- | --- | --- |
| `passthrough` | `bool` | When true, repeats and release delegate to `outputState` passthrough handlers without re-resolving. |
| `steps` | `[]actionStep` | Compiled sequence of `{keys []keys.Key, tap bool}` steps replayed on repeat. |
| `held` | `[]keys.Key` | Synthetic keys acquired on initial press, released in reverse order on key-up. |
| `suppressed` | `[]keys.Key` | Modifier keys suppressed on initial press, restored in reverse order on key-up. |
| `toggled` | `bool` | Whether this trigger owns an entry in `toggledLayers`. |
| `released` | `bool` | Whether this press was auto-released early on rollover; subsequent repeats and physical release return `Consume, nil`. |

Resolved presses are represented transiently by `pressPlan` (`passthrough bool`, `steps []actionStep`, `suppressMods keys.Modifiers`, `switchLayer string`, `toggleLayer string`).

## High-Level Processing Flow

```mermaid
flowchart TD
    Handle["Handle(Event{Key, Kind})"] --> Lock["Acquire k.mu"]
    Lock --> Kind{"Event.Kind"}

    Kind -->|Press| PressedCheck{"Already in k.pressed?"}
    PressedCheck -->|Yes| RepeatPT{"p.passthrough?"}
    RepeatPT -->|Yes| PassRep["out.passThroughRepeat(key)"]
    RepeatPT -->|No| RunRep["runSteps(p, repeat=true), prioritizeToggle if OK, return Consume"]

    PressedCheck -->|No| Resolve["resolvePlan(cfg, effectiveLayer, key, k.activeModifiers())"]
    Resolve --> Rollover{"shouldReleaseSuppressed?"}
    Rollover -->|Yes| AutoRel["releaseSuppressedPresses()"]
    AutoRel -->|Error| RetPT
    AutoRel -->|OK| PlanKind{"plan.passthrough?"}
    Rollover -->|No| PlanKind
    PlanKind -->|Yes| SavePT["Store passthrough keyPress, return out.passThroughPress(key)"]
    PlanKind -->|No| Suppress["out.suppressModifiers(plan.suppressMods)"]
    Suppress -->|Error| RollbackSup["unsuppressModifiers(partial), return PassThrough + errors"]
    Suppress -->|OK| RunPress["runSteps(p, repeat=false): acquireKeys / sendSequence"]
    RunPress -->|Error| Rollback["Best-effort releaseKeys(p.held) + unsuppressModifiers(p.suppressed), return PassThrough + errors"]
    RunPress -->|OK| Commit["Commit switchLayer / toggleLayer, store keyPress, return Consume"]

    Kind -->|Release| FindRel{"In k.pressed?"}
    FindRel -->|No| RetPT["Return PassThrough"]
    FindRel -->|Yes| DelPressed["Delete from k.pressed"]
    DelPressed --> RelPT{"p.passthrough?"}
    RelPT -->|Yes| PassRel["Return out.passThroughRelease(key)"]
    RelPT -->|No| DeactToggle["Remove toggle if toggled, best-effort releaseKeys + unsuppressModifiers, return Consume"]

    Kind -->|Other| RetPT
```

In summary:

1. **Initial press** reads logical active modifiers via `k.activeModifiers()`, resolves the trigger through the pure 4-stage `resolvePlan` pipeline, auto-releases any earlier suppressing presses via `releaseSuppressedPresses` if the new key is a non-modifier passthrough or output-producing action, suppresses conflicting consumed modifiers, executes output steps, commits layer changes only if all output succeeds, and records the `keyPress`.
2. **Repeat** (a `Press` for a key already in `k.pressed`) returns `Consume, nil` if already auto-released (`p.released`), returns `Consume` if the key is a currently suppressed passthrough modifier; otherwise passthrough keys return `PassThrough`, and mapped keys replay their recorded `steps` and promote any active `layer-toggle` entry to the top of `toggledLayers`.
3. **Release** removes the `keyPress`, returns `Consume, nil` if already auto-released (`p.released`), removes any `layer-toggle` entry, releases acquired synthetic keys in reverse order, and restores suppressed modifiers in reverse order if still logically held.

---

## Event Lifecycle

### Initial `Press`

When `event.Kind == Press` and `event.Key` is not present in `k.pressed`:

1. `resolvePlan(k.config, k.effectiveLayer(), key, k.activeModifiers())` compiles the binding under the current effective layer and logical modifiers.
2. **Rollover auto-release (`shouldReleaseSuppressed`)**: If the new press is a non-modifier passthrough key or produces key output (`len(plan.steps) > 0`), `k.releaseSuppressedPresses()` calls `releasePress` on any active `keyPress` in `k.pressed` that currently holds suppressed modifiers (`len(p.suppressed) > 0`), releasing its held output keys, restoring suppressed modifiers, deactivating any toggle, and marking `p.released = true` before the new press executes. If `releaseSuppressedPresses` returns an error, `press` records the new key as passthrough via `pressPassthrough(key)` and returns that disposition (`PassThrough` unless the key is a suppressed modifier) with `err`.
3. **Passthrough plan (`plan.passthrough == true`)**: `k.pressed[key]` stores `&keyPress{passthrough: true}` and `k.out.passThroughPress(key)` updates `physicalMods` if `key` is a modifier. If that modifier is currently suppressed (`suppressed[key] > 0`), it returns `Consume`; otherwise `PassThrough`.
4. **Action or remap plan**:
   - `k.out.suppressModifiers(plan.suppressMods)` releases any OS-pressed modifiers in `plan.suppressMods` and increments `suppressed[key]`.
   - `runSteps(p, false)` executes each `actionStep` in order (`sendSequence` for `send-keys` tap steps; `unsuppressForKeys` followed by `acquireKeys` for hold steps, restoring any suppressed modifier requested by that hold step before acquiring its keys).
5. Only after both suppression and `runSteps` succeed does `press` commit `plan.switchLayer` (updating `k.activeLayer`) and `plan.toggleLayer` (appending to `k.toggledLayers` and setting `p.toggled = true`), store `k.pressed[key] = p`, and return `Consume, nil`.

### Repeat (`Press` While Already Held)

When `event.Kind == Press` and `event.Key` is already in `k.pressed`:

- If `p.released` is true (auto-released earlier during a rollover), `repeat` immediately returns `Consume, nil`.
- If `p.passthrough` is true, `k.out.passThroughRepeat(key)` returns `Consume` when `suppressed[key] > 0` (preventing suppressed physical modifier repeats from leaking to the OS), and `PassThrough` otherwise.
- Otherwise, `runSteps(p, true)` replays `p.steps` (`sendSequence` for tap steps; `repeatKeys` sending `Press` for each key in hold steps, skipping any key currently suppressed via `suppressed[key] > 0` so synthetic modifier holds such as `caps = "ctrl"` do not leak to the OS while suppressed).
- Layer switches (`switchLayer`) are never re-applied on repeat.
- If `runSteps` returns `nil` and `p.toggled` is true, `prioritizeToggle(key)` moves the trigger's entry to the top of `k.toggledLayers`.
- Always returns `Consume` along with any `Output.Send` error.

### `Release`

When `event.Kind == Release`:

- If `event.Key` is not in `k.pressed`, `release` returns `PassThrough, nil`.
- Otherwise, `delete(k.pressed, key)` removes the entry immediately.
- If `p.passthrough` is true, `k.out.passThroughRelease(key)` delegates release handling:
  - Non-modifier keys return `PassThrough`.
  - Modifier keys clear their bit in `physicalMods`; if the key transitioned from OS-pressed to released, `emitted[key]` is cleared and `PassThrough` is returned. Otherwise (either still suppressed or held synthetically), `Consume` is returned (and if synthetic holds keep an OS-pressed key down, `emitted[key]` is marked so `ReleaseAll` can still release it).
- If `p.released` is true (already auto-released on rollover), `release` returns `Consume, nil`.
- Otherwise, `releasePress(key, p)` removes any `toggledLayers` entry, releases all keys acquired on press in reverse order (`releaseKeys`), and restores suppressed modifiers in reverse order (`unsuppressModifiers`), returning `Consume` and any joined errors.

### Edge Inputs

- **Zero key (`keys.Key{}`)**: `resolvePlan` immediately returns `pressPlan{passthrough: true}` without consulting any binding stage.
- **Unknown `EventKind`**: `Handle` ignores unrecognized kinds and returns `PassThrough, nil` without mutating state.

## Binding Resolution and Action Compilation

### Pre-Compiled Remap Index (`compileConfig`)

`compileConfig` deep-clones actions and definitions and indexes each layer's `Remaps` (`config.Remaps`) by `chord.Key` into `[]chordBinding`. Each key's slice is sorted once at compile time by:

1. `modifiers.Count()` descending (more modifiers match before fewer-modifier or plain bindings).
2. `modifiers.SpecificCount()` descending (side-specific modifiers match before side-agnostic modifiers of equal total count, such as `RC-a` before `C-a`).
3. `modifiers` bitmask ascending (deterministic tie-break).

### Active Logical Modifiers

`SimulatedKeyboard.activeModifiers()` returns the bitwise OR of `outputState.activeModifiers()` and non-output consumed modifiers:

- `physicalMods`: physical modifier keys that passed through (`plan.passthrough == true`).
- Any modifier key whose `syntheticHeld[key] > 0` (for example, `caps = "ctrl"`).
- Physical modifier keys in `k.pressed` consumed by actions that emit no keys (`!p.passthrough && !p.released && len(p.steps) == 0`, such as `layer-toggle`, `layer-switch`, or `noop`), allowing bindings such as `ctrl = "@toggle-layer1"` and `C-1 = "@switch-layer1"` to coexist without emitting `ctrl` to the OS.

Physical modifier keys remapped to another key (for example, `alt = "b"` or `shift = "alt"`) do **not** retain their original physical modifier identity.

### Four-Stage Resolution Pipeline

`resolvePlan(cfg, layerName, trigger, activeMods)` strips `trigger`'s own modifier bit (if `trigger` is a modifier) from `activeMods`, builds up to 4 stages, and walks them sequentially with `current := trigger`, `remainingMods := activeMods`, and `consumedMods := 0`:

1. `global.definition` (action scope: global actions)
2. `global.remaps` (chord matching against `remainingMods`, action scope: global actions)
3. Active `layer.definition` (action scope: layer local actions, then global actions)
4. Active `layer.remaps` (chord matching against `remainingMods`, action scope: layer local actions, then global actions)

Within each stage, at most one transformation applies:

- In `remaps` stages, the pre-sorted `remaps[current]` slice is scanned for the first entry where `consumed, ok := remainingMods.Match(entry.modifiers)` returns `ok == true`. `Match` requires every side-specific bit in `entry.modifiers` and at least one physical side (`left | right`) for every side-agnostic bit, returning the actual held physical modifier bits that matched. When `consumed != 0`, those physical modifiers are added to `consumedMods` and cleared from `remainingMods` so later stages do not re-match already consumed modifiers, while unmatched extra modifiers remain in `remainingMods` (and stay un-suppressed for OS passthrough).
- **`config.RemapKey`**: if `binding.Destination.Key` is zero, immediately returns `pressPlan{passthrough: true}` before branching on `binding.Destination.Modifiers`. Otherwise, if `binding.Destination.Modifiers != 0`, `resolveChordDestination` compiles a single hold step `[dest.Modifiers.Keys()..., dest.Key]` (where side-agnostic destination bits resolve to the left physical modifier key via `Modifiers.Keys()`, paired with `computeSuppressMods`), **short-circuiting** all remaining stages; for plain destinations, it sets `current = binding.Destination.Key` and continues to the next stage.
- **`config.ActionReference`**: looks up `binding.ActionName` in `stage.actions` (local before global), compiles the action with `compileAction`, and **short-circuits** all remaining stages.

If no `ActionReference` or modifier-chord destination short-circuits across the stages, `consumedMods == 0 && current == trigger` yields `pressPlan{passthrough: true}`; otherwise it yields a single hold step for `current`.

### Modifier Suppression Calculation (`computeSuppressMods`)

`computeSuppressMods(consumedMods, steps)` determines which consumed modifiers must be temporarily released on press:

- If `consumedMods == 0` or `len(steps) == 0` (for example `noop`, `layer-switch`, `layer-toggle`), `suppressMods` is `0`.
- Otherwise, only modifier keys held by leading non-tap steps (`!step.tap`, stopping at the first `step.tap`) are subtracted (`consumedMods &^ heldMods`), so bindings like `C-c = "@copy"` (`keys = "ctrl c"`) keep `ctrl` pressed without toggling it. Tap steps (`send-keys`) do not exempt modifiers from suppression, and in a multi-action where a `send-keys` tap precedes a `keys` hold step, consumed modifiers stay suppressed for the tap and are restored by `unsuppressForKeys` right before the hold step acquires them.

### Action Compilation Rules

`compileAction` and `appendActionSteps` compile a `config.Action` into a `pressPlan`:

| `ActionKind` | Compilation Behavior |
| --- | --- |
| `NoopAction` | Adds no steps (`Consume` with no output). |
| `PassthroughAction` | Appends a hold step (`tap: false`) for `current`. Counts occurrences; more than one inside a `MultiAction` fails compilation. |
| `KeysAction` | Fails if `len(action.Keys) == 0`; otherwise appends a hold step (`tap: false`) for `action.Keys`. |
| `SendKeysAction` | Appends a tap sequence step (`tap: true`) for `action.Keys`. |
| `LayerSwitchAction` | Fails if `action.Layer == ""` or missing from `config.Layers`; sets `plan.switchLayer = action.Layer` (last target wins). |
| `LayerToggleAction` | Fails if `action.Layer == ""` or missing from `config.Layers`; sets `plan.toggleLayer = action.Layer` (last target wins). |
| `MultiAction` | Fails if `len(action.Actions) == 0`; recursively compiles each sub-action into the same `pressPlan`. |

Two edge rules apply:

- **Identity-hold collapse (`isIdentityHold`)**: For non-`MultiAction` bindings with `consumedMods == 0`, if the compiled plan has no `switchLayer` or `toggleLayer` and consists of a single hold step containing only `trigger` (for example, standalone `passthrough` on an un-remapped key, or `keys = "a"` bound to `a`), `resolveActionPlan` collapses it to `pressPlan{passthrough: true}`. When `consumedMods != 0` (such as `C-a = "a"` or `M-e = "@pass"`), it is not collapsed so the consumed modifier is suppressed and only the base key reaches the OS. Modifier-chord destinations resolved by `resolveChordDestination` (such as `C-a = "C-a"`) also do not collapse to `pressPlan{passthrough: true}`, so chords still emit their modifier keys when the source modifier came from a non-output action (while `outputState` avoids duplicate presses when already OS-pressed). For `MultiAction` (such as `["_"]` or `["_", "b"]`), this collapse is skipped so synthetic events are emitted in step order.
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
- **`sendSequence(sequence)`**: taps each key in `sequence` sequentially. When `suppressed[key] == 0`, it uses `acquireOutput`/`releaseOutput` so already-held keys remain pressed; when `suppressed[key] > 0`, it emits `Press` then `Release` directly without mutating suppression or hold counts (setting `emitted[key] = true` if `Release` fails so `ReleaseAll()` can recover).

### Duplicate Keys Within One `keys` Action

`acquireKeys(target)` maintains a per-step `seen` map:

- The first occurrence of a key in `target` calls `acquireOutput(key)`.
- Each subsequent occurrence of the same key within that `keys` action (e.g., `"a a a"`) emits an extra `Event{Key: key, Kind: Press}` before calling `acquireOutput(key)` and appending `key` to `held`.
- On key-up, `releaseKeys` releases the accumulated keys in reverse order, emitting `Release` once when the key leaves OS-pressed state.

### Passthrough Isolation

Non-modifier `passthrough` keys never enter `physicalMods`, `syntheticHeld`, `suppressed`, or `emitted`. Only physical modifier keys are tracked in `physicalMods` so chord detection and temporary suppression work uniformly.

## Layer Stack and Config Reload

### Base Layer and Toggle Stack

- `activeLayer` holds the persistent base layer selected by `layer-switch`.
- `toggledLayers` holds temporary layer overrides for currently held `layer-toggle` keys:
  - **Press**: appends `{trigger: key, layer: plan.toggleLayer}` to the top (end) of `toggledLayers`.
  - **Repeat**: `prioritizeToggle` moves the trigger's entry to the end of `toggledLayers` if it is not already on top.
  - **Release**: removes the trigger's entry regardless of its position in the stack, allowing out-of-order toggle releases without disturbing other held toggles.

Because each `keyPress` stores its resolved `steps`, `held`, and `suppressed` slices (or `passthrough: true`), switching layers, toggling layers, or reloading the configuration never alters the repeat or release behavior of keys already held down.

### Atomic Config Reload (`ReplaceConfig`)

`ReplaceConfig(cfg)` safely updates the configuration concurrently with `Handle`:

1. **Compile outside lock**: `compileConfig(cfg)` clones actions/definitions and compiles sorted per-key chord lists before acquiring `k.mu`, preventing subsequent caller mutations from affecting the engine.
2. **Atomic swap and pruning under lock**: acquires `k.mu`, assigns `k.config = compiled`, and prunes removed layers:
   - If `k.activeLayer` is non-empty and no longer exists in `compiled.layers`, `k.activeLayer` is reset to `""`.
   - Any entry in `k.toggledLayers` whose `layer` no longer exists in `compiled.layers` is removed immediately.
3. **Immediate invalidation**: once a removed layer is pruned from `activeLayer` or `toggledLayers`, re-adding a layer with the same name in a subsequent `ReplaceConfig` call does not reactivate it automatically.
4. **Default layer tracking**: when `k.activeLayer == ""` (either never switched or cleared after removal), `buildStages` reads `k.config.defaultLayer`, so changing `[meta].default` in a reloaded config takes effect immediately.

## Concurrency and Error Handling

### Synchronization

Every public method (`Handle`, `ReplaceConfig`, `ReleaseAll`) acquires `k.mu`. Because `Output.Send` is invoked while `k.mu` is held, `Output` implementations must not call back into `SimulatedKeyboard` methods synchronously.

### Failure Behavior

- **Rollover auto-release failure**: `releaseSuppressedPresses` continues best-effort across any suppressing presses and returns the joined errors. `press` records the incoming key via `pressPassthrough(key)` so repeats and release stay in passthrough mode, and returns `pressPassthrough(key), err`.
- **Suppression failure**: `suppressModifiers` stops at the first `Output.Send` error and returns the already-suppressed modifiers; `press` rolls them back via `unsuppressModifiers`, records `pressPassthrough(key)` so repeats and release match the forwarded key-down, and returns `pressPassthrough(key)` with `errors.Join(err, rollbackErr)`.
- **Press step failure**: `runSteps(p, false)` stops at the first `Output.Send` error. `press` rolls back acquired keys via `releaseKeys(p.held)` and restores suppressed modifiers via `unsuppressModifiers(p.suppressed)`. `activeLayer`/`toggledLayers` remain unmodified, `k.pressed[key]` is recorded via `pressPassthrough(key)` so repeats and release remain in passthrough mode, and `Handle` returns that disposition with `errors.Join(err, releaseErr, restoreErr)`.
- **Repeat failure**: `runSteps(p, true)` stops at the first `Output.Send` error. `k.pressed[key]` and any `toggledLayers` entry are preserved (skipping `prioritizeToggle`) so the eventual physical release still releases all held outputs, restores suppressed modifiers, and deactivates the toggle. Returns `Consume` and the error.
- **Release failure**: `k.pressed[key]` and any `toggledLayers` entry are already removed before releasing outputs. `releaseKeys(p.held)` and `unsuppressModifiers(p.suppressed)` continue best-effort for every remaining key in reverse order and return `Consume` with all errors joined via `errors.Join`.
- **`ReleaseAll()`**: clears `k.pressed`, `k.toggledLayers`, `physicalMods`, `syntheticHeld`, and `suppressed`, then iterates over `k.out.emitted` sending `Release` for each key. Keys whose `Release` succeeds are deleted from `emitted`; keys that fail remain in `emitted` so a subsequent `ReleaseAll()` call can retry them. Returns any joined errors.
