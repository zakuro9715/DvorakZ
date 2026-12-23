# Environment Conditional Configuration

This document explains how environment variable conditions (`env:...`) are parsed, evaluated, merged by priority, and validated across environments in [/config/parser](/config/parser).

## Overview

Environment conditional resolution runs per file immediately after TOML decoding and source-position indexing, before `include` resolution and semantic validation. This lets conditional `include` entries work naturally and keeps resolved output from `WriteResolvedFile` (`--print-config`) free of `env:` keys.

```mermaid
flowchart TD
    Decode["toml.Unmarshal + collectSourcePositions"] --> Scan["envKeyScanner\n(syntax errors + condition sets)"]
    Scan --> Env["envResolver\n(active tree + positions)"]
    Env --> Include["include expansion & mergeTables"]
    Include --> Validate["validator.resolve"]
    Validate --> Errors["Errors"]
    Validate -->|"Valid, and WithWarnings is set"| States["validateEnvStates\n(repeat for other environment states)"]
    States --> Warnings["Warnings"]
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

An entry at depth 3 competes with the conditions on its key and its parents. Conditions inside it are resolved separately and do not raise its priority.

Priorities are compared by TOML key. `dropOverriddenAliases` then removes entries that name the same remap source, tap sequence, or shifting definition with fewer conditions than another spelling. Equal condition counts are left for the validator to report as duplicates.

### Depth Rules (`applyEntry`)

- **Logical depths 0–2** (root, sections/layers, and `remaps` / `actions` / `taps` / `tap-dance` tables): tables merge recursively. Implicit parent tables whose conditional children all fail to match are pruned, while explicitly declared tables tracked via `explicitTables` are preserved when active.
- **Logical depth 3+** (individual action tables, tap/tap-dance option tables): values replace earlier values as a whole rather than merging keys across overrides, while still resolving any `env:` conditions within each table via `resolveSubTable`. A non-empty table that resolves to an empty one is dropped before it competes for priority, except inside arrays, where dropping an element would shift the others.

---

## Validating Other Environments ([/config/parser/env_states.go](/config/parser/env_states.go))

Mistakes in settings that do not apply to the current environment are found by loading the configuration again under other environment states and running the normal validator on each result.

These problems are warnings and never make loading fail. They are passed to the function given to `WithWarnings`, and only when the configuration is valid in the current environment. Without that option, other environments are not checked. Malformed `env:` keys in loaded files are always errors.

Each problem is reported once, with the first state that causes it, such as `(when MODE=on)`. Variables that are not named keep their current values. The CLI prints warnings to standard error and does not repeat unchanged warnings when it reloads the configuration.

The CLI polls the configuration while running, so it uses `WithWarningCache` to check other environments again only when the root file or an included file changes, including files that are included only in other environments.

A condition only distinguishes values that are empty, equal to a compared literal, or anything else, so each variable has a small set of values to try. Values that give the same result for every condition are tried once. `envStates` starts from the current environment and generates:

1. Each variable changed to each of its other values.
2. One state satisfying each set of AND-ed conditions, unless the set contradicts itself.

The number of states grows linearly with the number of conditions. Interactions between unrelated conditions are not all covered, such as an entry that is always overridden in the generated states.

When a state includes a file that was not loaded before, the conditions in that file are explored starting from that state.

Some errors are ignored outside the current environment, because the state may never occur in practice:

- Missing required settings (`reportRequiredf`), such as `[src].def` or a tap entry's `to`
- Includes that cannot be read, which skip the state

Everything else is reported, including undefined references, circular references, and definition length mismatches.

---

## Testing

- **[/config/parser/env_test.go](/config/parser/env_test.go)** — Unit tests for `os.LookupEnv` (`t.Setenv`), `WithLookupEnv`, and `WriteResolvedFile` (`--print-config`)
- **[/config/parser/env_states_test.go](/config/parser/env_states_test.go)** — Unit tests for state generation and validation of other environments
- **[/config/tests/valid/env](/config/tests/valid/env)** — Valid parser fixtures covering forms, operators, AND conditions, precedence, pruning, and partial depth-3 overrides
- **[/config/tests/valid/includes/env-override](/config/tests/valid/includes/env-override)** & **[/config/tests/valid/includes/env-conditional-include](/config/tests/valid/includes/env-conditional-include)** — Include + environment interaction fixtures
- **[/config/tests/errors/env](/config/tests/errors/env)** — Diagnostics for invalid `env:` syntax and active errors
- **[/config/tests/warnings/env](/config/tests/warnings/env)** — Problems in other environments, including undefined references and overridden values
- **[/tests/env](/tests/env)** — Behavior tests verifying runtime remapping, definitions, and operators
- **[/examples/env-conditional.toml](/examples/env-conditional.toml)** — Runnable example
