# Environment Conditional Configuration

This document explains how environment variable conditions (`env:...`) are parsed, evaluated, merged by priority, and validated across active and inactive branches in [/config/parser](/config/parser).

## Overview

Environment conditional resolution runs per file immediately after TOML decoding and source-position indexing, before `include` resolution and semantic validation. This lets conditional `include` entries work naturally and keeps resolved output from `WriteResolvedFile` (`--print-config`) free of `env:` keys.

```mermaid
flowchart TD
    Decode["toml.Unmarshal + collectSourcePositions\n(records explicitTables)"] --> Env["resolveEnvDocument\n(/config/parser/env.go)"]
    Env -->|"Active tree + positions"| Include["include expansion & mergeTables\n(/config/parser/include.go)"]
    Env -->|"Inactive & shadowed branches"| Include
    Include --> Symbols["collectKnownSymbols\n(allLayers, allActions, hasSkippedInclude)\n(/config/parser/env_inactive.go)"]
    Symbols --> ActiveVal["validator.resolve\n(active configuration)"]
    Symbols --> InactiveVal["validator.validateInactive\n(inactive & shadowed branches)\n(/config/parser/env_inactive.go)"]
    ActiveVal --> Sort["Sort issues by (Path, Line, Column)"]
    InactiveVal --> Sort
```

---

## Condition Parsing and Matching ([/config/parser/env.go](/config/parser/env.go))

`parseEnvKey` classifies every TOML key into one of three forms:
- **Table condition** (`"env:<expr>"`, chained with `":env:"`): `isTableCond = true`, requires a TOML table value.
- **Key suffix** (`"<base>:env:<expr>"`, chained with `":env:"`): `isTableCond = false`, attaches conditions to `baseKey`.
- **Unconditional key**: passed through unchanged.

`parseSingleEnvCondition` supports:
- `env:VAR` (`envOpNonEmpty`): `val != ""`
- `env:VAR=value` (`envOpEqual`): `val == value`
- `env:VAR!=value` (`envOpNotEqual`): `val != value`

Whitespace around `=` and `!=` is trimmed. Variable names must be non-empty and cannot contain whitespace, `=`, or `!`. By default, `WithLookupEnv` defaults to `os.LookupEnv`, treating unset variables as `""`.

---

## Priority Resolution and Merging

### Priority Model (`envPriority`)

Each leaf assignment records `envPriority{condCount, offset}`:
1. Higher `condCount` (more nested or chained `env:` conditions) always beats lower `condCount`, regardless of file order.
2. When `condCount` is equal, a larger byte `offset` in the source file wins (later declaration wins).

### Depth Rules (`applyEntry`)

- **Logical depths 0–2** (root, sections/layers, and `remaps` / `actions` / `taps` / `tap-dance` tables): tables merge recursively. Implicit parent tables whose conditional children all fail to match are pruned, while explicitly declared tables tracked via `explicitTables` are preserved when active.
- **Logical depth 3+** (individual action tables, tap/tap-dance option tables): values replace earlier values as a whole rather than merging keys across overrides, while still resolving any `env:` conditions within each table via `resolveSubTable`.

---

## Inactive Branch Validation ([/config/parser/env_inactive.go](/config/parser/env_inactive.go))

Every unmatched branch and every active-loser value shadowed by a higher-priority entry is preserved as an `inactiveBranch` with its own remapped `sourcePositions` and `*configSource`.

1. `collectKnownSymbols` gathers `allLayers`, `allActions` per section, `inactiveActions`, and `hasSkippedInclude` across both the active tree and all inactive branches.
2. `resolveUniqueInactiveActions` resolves unambiguous single-definition actions (across active and inactive branches when no `include` was skipped) per section before branch-by-branch validation so cross-branch cycles and duplicate passthrough steps are diagnosed without false positives on overridden actions.
3. `validateInactive` validates array element action entries via `validateInactiveArrayAction`, or wraps non-array branches by `logicalPath` into `validateInactiveRoot` and reuses existing `validator` methods with `p.inactive = true`.
4. Definition length mismatches (`def` vs `[src].def`), missing required `[meta].default` / `[src].def`, missing `to` on partial depth-4 tap overrides (`p.partialTapOptions`), and file-existence checks for skipped `include` paths are bypassed, while syntax, key names, duplicates, action definitions, circular action references, and invalid `include` value types are still diagnosed with their original file locations.

---

## Testing

- **[/config/parser/env_test.go](/config/parser/env_test.go)** — Unit tests for `os.LookupEnv` (`t.Setenv`), `WithLookupEnv`, and `WriteResolvedFile` (`--print-config`)
- **[/config/tests/valid/env](/config/tests/valid/env)** — Valid parser fixtures covering forms, operators, AND conditions, precedence, pruning, and partial depth-3 overrides
- **[/config/tests/valid/includes/env-override](/config/tests/valid/includes/env-override)** & **[/config/tests/valid/includes/env-conditional-include](/config/tests/valid/includes/env-conditional-include)** — Include + environment interaction fixtures
- **[/config/tests/errors/env](/config/tests/errors/env)** — Diagnostics for invalid `env:` syntax, active errors, inactive branches, undefined cross-references, and shadowed base values
- **[/tests/env](/tests/env)** — Behavior tests verifying runtime remapping, definitions, and operators
- **[/examples/env-conditional.toml](/examples/env-conditional.toml)** — Runnable example
