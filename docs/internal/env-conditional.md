# Environment Conditional Configuration

This document explains how environment conditions are resolved and validated in [/config/parser](/config/parser).

## Overview

Conditions are resolved per file, after parsing and before `include` expansion. This allows conditional `include` entries, and later steps never see conditions.

`toml.Parse` and `dvk.Parse` convert `env:` keys and `env` blocks to the same form: entries with `Conditions` in the `Conditionals` of a table ([/config/parser/internal/ast/env.go](/config/parser/internal/ast/env.go)). An entry without a key is a block whose contents belong to the enclosing table. `ast.DocumentFromTable` builds the `ast.Document` once the conditions are resolved.

Malformed conditions are syntax errors in `.dvk`. `toml.Parse` returns them as validation errors, so that they are reported together with other problems.

```mermaid
flowchart TD
    Decode["toml.Parse / dvk.Parse\n(ast.ValueNode table)"] --> Scan["envScanner\n(conditional definitions)"]
    Scan --> Env["envResolver + ast.DocumentFromTable"]
    Env --> Include["include expansion & mergeDocument"]
    Include --> Validate["validator.resolve"]
    Validate --> Errors["Errors"]
    Validate -->|"Valid, and WithWarnings is set"| States["validateEnvStates\n(other environment states, then each definition)"]
    States --> Warnings["Warnings"]
```

## Resolution

[/config/parser/env.go](/config/parser/env.go) builds a table that contains only the matching settings.

When several definitions of a setting match, `envPriority` picks the one with more conditions, then the later one in the file.

- Down to the `remaps`, `actions`, `taps`, and `tap-dance` tables, tables are merged. When a non-table value competes with the merged table, the table takes the priority of its strongest matching definition.
- Entries below them are replaced as a whole. Conditions inside an entry are resolved separately and do not raise its priority.
- This applies within a file. `mergeDocument` later merges entries across includes recursively, with or without conditions.
- A layer exists when the conditions up to its name match, even if everything in it is inactive.
- An entry or `[src]` left empty because none of its conditions match is dropped. Array elements are kept, since dropping one would shift the others. The validator ignores such elements in `app` and its `not`. An `app` array with only such elements is dropped, so it does not replace another one.

[/config/parser/env_aliases.go](/config/parser/env_aliases.go) then handles different spellings of the same key, such as `esc` and `escape`. The same priority applies, except that entries in the same table with the same conditions are left for the validator to report as duplicates. TOML rejects them if they are spelled the same.

## Validating Other Environments

[/config/parser/env_states.go](/config/parser/env_states.go) finds mistakes in settings that are inactive in the current environment. It loads the configuration again with other variable values and runs the normal validator on each result.

Trying every combination would grow exponentially, so it only tries:

1. The current environment with one variable changed, once per distinguishable value.
2. One state for each set of AND-ed conditions.

Conditions in a file that is included only in one of these states are explored from that state. For an invalid standalone definition that matches none of the loading states, the parser tries satisfying the definition's conditions from each loading state and checks whether the file is still included.

Some settings are overridden in every state tried. [/config/parser/env_definitions.go](/config/parser/env_definitions.go) therefore also validates each conditional definition on its own, and all unconditional settings together. This always finds mistakes such as wrong types, invalid keys, and unsupported options, even in a state whose include cannot be read. The validator's `standalone` flag ignores problems that depend on other definitions: references, conflicting keys, and definition lengths. Those are only found in the states above, so some interactions between unrelated conditions are missed.

The problems found are passed to `WithWarnings` and never make loading fail. Missing required settings and unreadable includes are ignored, because the state may never occur in practice.

The check reuses includes from the successful load and may read additional includes on a slow or disconnected drive. The CLI therefore uses `WithWarningCheck` to run it in the background after applying the configuration, and only repeats it when a file used in the current environment changes. Reloading and exiting do not wait for it.

## Testing

- **[/config/parser/env_test.go](/config/parser/env_test.go)** — Unit tests for `os.LookupEnv` (`t.Setenv`), `WithLookupEnv`, and `WriteResolvedFile` (`--print-config`)
- **[/config/parser/env_states_test.go](/config/parser/env_states_test.go)** — Unit tests for state generation and validation of other environments
- **[/config/tests/valid/env](/config/tests/valid/env)** — Valid parser fixtures covering forms, operators, AND conditions, precedence, pruning, and partial depth-3 overrides
- **[/config/tests/valid/includes/env-override](/config/tests/valid/includes/env-override)** & **[/config/tests/valid/includes/env-conditional-include](/config/tests/valid/includes/env-conditional-include)** — Include + environment interaction fixtures
- **[/config/tests/errors/env](/config/tests/errors/env)** — Diagnostics for invalid `env:` syntax and active errors
- **[/config/tests/warnings/env](/config/tests/warnings/env)** — Problems in other environments, including undefined references and overridden values
- **[/tests/env](/tests/env)** — Behavior tests verifying runtime remapping, definitions, and operators
- **[/examples/env-conditional.toml](/examples/env-conditional.toml)** — Runnable example
