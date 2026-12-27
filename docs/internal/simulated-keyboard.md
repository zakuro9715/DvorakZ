# SimulatedKeyboard

## Overview

`SimulatedKeyboard` ([/keyboard](/keyboard)) is DvorakZ's platform-independent keyboard remapping engine. It uses a Sans-IO time model between OS-level or simulated input sources (such as `internal/windows`, `internal/simulator`, and `testing/env`) and an `Output` sink: callers supply timestamps to `Handle` and drive scheduled delays and tap timeouts via `NextDeadline` and `Tick`.

### Public API

- `NewSimulatedKeyboard(cfg config.Config, output Output, opts ...Option) *SimulatedKeyboard` — constructs an engine and compiles the initial configuration snapshot.
- `Handle(event Event, now time.Time) (Disposition, error)` — processes a physical `Press` or `Release` transition at timestamp `now` and returns `Consume` (`true`) or `PassThrough` (`false`).
- `NextDeadline() (time.Time, bool)` — returns the earliest scheduled delay or multi-tap timeout deadline, or `false` when nothing is pending or exit has been requested.
- `Tick(now time.Time) error` — resumes presses whose queued clipboard jobs finished, then executes all pending delayed steps and multi-tap timeouts due at or before `now` in `(deadline, sequence)` order.
- `ReplaceConfig(cfg config.Config)` — cancels active tap trackers, compiles and atomically installs a new `config.Config` snapshot, and prunes removed layers.
- `SetApplication(window config.Window, now time.Time) error` — selects the base layer configured for the focused window (see [/docs/internal/application-layer.md](/docs/internal/application-layer.md)).
- `ReleaseAll() error` — cancels pending delayed steps and tap trackers, clears physical, layer-toggle, in-flight, and suppression state, and emits `Release` for all un-released synthetic keys.
- `State() State` — returns a read-only snapshot (`DefaultLayer`, `BaseLayer`, `ActiveLayer`, `ToggledLayers`, `Layers`, `Paused`, `Exited`, `ActiveModifiers`) of the engine's current runtime state.
- `Preview(key keys.Key) BindingPreview` — resolves what pressing `key` would do under the current layer, active modifiers, and pause/exit state without mutating state.
- `SetPaused(paused bool)` / `PauseChanged() <-chan struct{}` — updates pause state and notifies a consumer on change.
- `RequestExit()` / `ExitRequested() <-chan struct{}` — requests shutdown and closes the notification channel.

Core public types defined in [/keyboard/event.go](/keyboard/event.go) and [/keyboard/state.go](/keyboard/state.go):

| Type | Definition |
| --- | --- |
| `EventKind` | `Press` or `Release` (repeated `Press` events while a key is held are handled internally as repeats). |
| `Event` | `{Key keys.Key, Kind EventKind, Text string}` representing incoming physical transitions, outgoing synthetic transitions, and outgoing text (see [/docs/internal/unicode.md](/docs/internal/unicode.md)). |
| `Output` | Single-method interface `Send(Event) error` for emitting synthetic key and text events. |
| `Disposition` | `PassThrough` (`false`) lets the backend forward the original input; `Consume` (`true`) suppresses it. |
| `State` | Read-only snapshot of active/base/default/toggled layers, pause/exit flags, and active modifiers. |
| `StepPreview` | Summarized compiled step (`Keys`, `Taps`, `Text`, `Delay`, `Control`) returned inside `BindingPreview`. |
| `BindingPreview` | Read-only preview of a key's resolved binding (`Passthrough`, `Steps`, `SwitchLayer`, `ToggleLayer`). |

## Code Organization and Pipeline

The [/keyboard](/keyboard) package separates concerns across eleven implementation files:

| File | Stage | Responsibility |
| --- | --- | --- |
| [/keyboard/event.go](/keyboard/event.go) | Public Event Types | `EventKind`, `Event`, `Output`, `Disposition`. |
| [/keyboard/state.go](/keyboard/state.go) | Read-Only State & Preview | `State()`, `Preview()`, and snapshot types. |
| [/keyboard/config.go](/keyboard/config.go) | Stage 0: Config Compiler | `compileConfig`, `ReplaceConfig`, pre-compiled `compiledPlan`/`compiledBinding` steps, sorted remap/shift indexes, and `hasTaps` flag. |
| [/keyboard/apps.go](/keyboard/apps.go) | Application Matching | `compileApps` and `matchApp` selecting the most specific `app` entry for a window. |
| [/keyboard/layers.go](/keyboard/layers.go) | Layer Stack | `layerStack` and `toggledLayer` managing base/toggled layer priority and pruning on reload. |
| [/keyboard/resolver.go](/keyboard/resolver.go) | Stage 1: Pure Resolver | Side-effect-free `resolvePlan`, `resolveLayer`, `materializePlan`, `pausedAction`, and `computeSuppressMods`. |
| [/keyboard/tap_trie.go](/keyboard/tap_trie.go) | Multi-Tap Trie | `compileTaps`, `tapNode` prefix trie, exact chord edge matching, and modifier transparency checks. |
| [/keyboard/taps.go](/keyboard/taps.go) | Multi-Tap Tracker | `tapTracker` state machine (`taps [2]tapTracker`), Sans-IO deadline tracking, and backtracking/replay. |
| [/keyboard/steps.go](/keyboard/steps.go) | Step & Pending Executor | `keyPress`, unified `startPlan`/`executeLivePlan`/`executeSyntheticPlan`, `runStepsFrom`, `resumePressLocked`, `releasePress`, and rollover auto-release. |
| [/keyboard/clipboard.go](/keyboard/clipboard.go) | Clipboard Steps | Slots, pending restores, and queued jobs (see [/docs/internal/clipboard.md](/docs/internal/clipboard.md)). |
| [/keyboard/simulated.go](/keyboard/simulated.go) | Stage 2: Lifecycle Orchestrator | `SimulatedKeyboard` mutex synchronization, `Handle`, `NextDeadline`, `Tick`, non-tap fast path (`!hasTaps`), 6-stage press pipeline, `repeat`/`release`, and `ReleaseAll`. |
| [/keyboard/output.go](/keyboard/output.go) | Stage 3: Output State & Modifier Guard | `outputState` managing OS-visible key state, `physicalMods`, `syntheticHeld`, `suppressed`, `emitted`, and `Output.Send` error rollback. |

See [/docs/internal/multi-tap.md](/docs/internal/multi-tap.md) for detailed `tapTracker` and 6-stage multi-tap runtime mechanics.

### Internal State

`SimulatedKeyboard` guards all mutable fields with `mu` (`sync.Mutex`):

- `config` (`compiledConfig`): Pre-compiled immutable snapshot of the active configuration, including `hasTaps`.
- `focused` (`config.Window`): Executable path, class, and title of the focused window.
- `layers` (`layerStack`): Base layer name, application layer override, and stack of `{trigger keys.Key, layer string}` toggled entries ordered by priority.
- `pressed` (`map[keys.Key]*keyPress`): Active physical presses mapped by trigger key.
- `inFlight` (`map[*keyPress]keys.Key`): Presses with a pending delay step or clipboard job (`p.pending == true`), including already-released presses finishing on `Tick`.
- `out` (`outputState`): Stage 3 output sink, physical modifier mask, synthetic hold counts, suppression counts, and emitted key tracking.
- `taps` (`[2]tapTracker`): Global and layer multi-tap / tap-dance trackers with Sans-IO deadlines.
- `nextSeq` (`uint64`): Monotonic registration counter used by `Tick` to break equal-deadline ties deterministically.

## High-Level Processing Flow

```mermaid
flowchart TD
    Handle["Handle(Event{Key, Kind}, now)"] --> Lock["Acquire k.mu"]
    Lock --> Kind{"Event.Kind"}

    Kind -->|Press| PressedCheck{"Already in k.pressed?"}
    PressedCheck -->|Yes| Repeat["repeat: passthrough, flush buffered tap, or replay steps"]
    PressedCheck -->|No| HasTaps{"!hasTaps && !hasActiveTap()?"}
    HasTaps -->|Yes| FastPath["resolvePlan (4-stage) -> executeLivePlan"]
    HasTaps -->|No| Pipeline["6-stage pipeline (pressFromGlobal -> taps -> continueToLayerStage)"]

    FastPath --> Rollover{"shouldReleaseSuppressed?"}
    Rollover -->|Yes| AutoRel["releaseSuppressedPresses()"]
    AutoRel -->|Error| RetPT["pressPassthrough + errors"]
    AutoRel -->|OK| ExecPlan["startPlan: lazy pendingSuppress + runStepsFrom"]
    Rollover -->|No| ExecPlan
    ExecPlan -->|Delay step| Pending["Schedule p.resumeAt, store in k.pressed & k.inFlight"]
    ExecPlan -->|Completed| Commit["commitLayers, store in k.pressed"]

    Kind -->|Release| Rel["release: discard tapEntry, passthrough, defer if delaying initial, or releasePress"]
    Kind -->|Other| Pass["Return PassThrough"]
```

## Binding Resolution and Action Compilation

### Stage 0 Pre-Compilation (`compileConfig`)

`compileConfig` compiles actions, definitions, shifted definitions, remaps, `taps`, and `tap-dance` rules up front into `compiledBinding` values (`nextKey` for single-key remaps that continue to subsequent stages, or `terminal *compiledPlan` for short-circuiting actions and modifier chords):

- Single-key remaps chain across stages (`global.def` -> `global.remaps` -> `global.taps` -> `layer.def` -> `layer.remaps` -> `layer.taps`).
- `@action` references, inline actions, and destination modifier chords (`Modifiers != 0`) are resolved and expanded once at compile time (`expandHoldChords`, `ActionScope` lookup, layer target validation, and `SendKeysAction` slice cloning), eliminating per-press allocations and action-scope lookups.
- `PassthroughAction` records a placeholder step (`passthroughKey: true`) so `materializePlan` clones `steps` only when substituting `res.current` at resolution time.
- Invalid targets (missing action references, unknown kinds, empty keys/unicode/multi actions, non-positive delays, missing layer targets, or duplicate `passthrough` in a `MultiAction`) compile to passthrough.

Definition destinations and remap chords resolve US shifted symbols to a base key and
`ModShift` using the symbol table in [/keys/keys.go](/keys/keys.go). The compiler handles these chords
like uppercase letter destinations, using the existing terminal hold plan.
The definition tokenizer and placeholder checks apply before symbol
resolution, so `{_}` reaches the resolver while `_` passes through.

### Active Logical Modifiers and Shift Keys

`SimulatedKeyboard.activeModifiers()` returns the bitwise OR of `outputState.activeModifiers()` (`physicalMods | syntheticHeld`) and physical modifiers consumed by passive holds (`p.isPassiveHold()`, i.e. `!p.passthrough && !p.released && !hasKeyOutput(p.steps)` such as `noop`, `layer-switch`, `layer-toggle`, or standalone `delay`).

`SimulatedKeyboard.activeShiftKeys()` immediately returns `nil` when no non-modifier shift keys are configured, and otherwise checks `isLogicallyActive(key)` (`syntheticHeld[key] > 0` or passthrough/passive hold in `k.pressed`).

### Suppression Calculation (`computeSuppressMods`)

`computeSuppressMods(consumedMods, steps)` determines which consumed modifiers must be temporarily suppressed:

- Returns `0` when `consumedMods == 0` or `!hasKeyOutput(steps)`.
- Otherwise skips leading `delay` steps, collects modifiers held by leading hold steps before any tap or text step, or uses `commonOutputMods(steps)` when a tap or text step comes first.
- Both live (`executeLivePlan`) and flushed (`executeSyntheticPlan`) execution paths store `suppressMods` in `keyPress.pendingSuppress` and suppress/restore modifiers lazily via `suppressPendingExcept` and `unsuppressKeys`.

## Synthetic Output Ownership (`outputState`)

For every key `k`, `outputState` maintains the single invariant:

- `isLogicallyHeld(k) == isPhysicalMod(k) || syntheticHeld[k] > 0`
- `isOSPressed(k) == isLogicallyHeld(k) && suppressed[k] == 0`

`acquireOutput`, `releaseOutput`, `suppressModifiers`, `unsuppressModifiers`, `tapChord`, and `releaseAll` all preserve this invariant and track OS-pressed keys in `emitted` so failed `Release` events can be retried by `ReleaseAll()`.

## Layer Stack and Config Reload

`layerStack` tracks the persistent `base` layer (`layer-switch`), the `app` override for the focused application, and priority-ordered `toggled` entries (`layer-toggle`). Repeating an active toggle promotes it to the top (`prioritizeToggle`), and releasing a toggle removes its entry regardless of stack position. `ReplaceConfig` compiles outside `k.mu`, cancels active tap trackers, swaps `k.config`, and prunes removed layers from `layers`. Whenever a layer change alters `activeLayerName()`, active layer tap trackers are flushed immediately.

## Concurrency and Error Handling

Every public method (`Handle`, `NextDeadline`, `Tick`, `ReplaceConfig`, `SetApplication`, `ReleaseAll`, `SetPaused`, `RequestExit`, `State`, `Preview`) acquires `k.mu`. Because `Output.Send` is called while `k.mu` is held, `Output` implementations must not synchronously call back into `SimulatedKeyboard`. Errors from synchronous events are returned directly by `Handle`, and errors from delayed steps or tap timeouts are returned directly by `Tick`.
