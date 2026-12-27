# Configuration Parser (`config/parser`)

`[/config/parser](/config/parser)` loads, merges, validates, resolves, and formats DvorakZ configurations in `.dvk` and `.toml` formats. Format-specific lexing/loading and writing live in `[/config/parser/internal/dvk](/config/parser/internal/dvk)` and `[/config/parser/internal/toml](/config/parser/internal/toml)`, connected through the shared AST in `[/config/parser/internal/ast](/config/parser/internal/ast)` (see `[/docs/internal/config-ast.md](/docs/internal/config-ast.md)` and `[/docs/internal/dvk-parser.md](/docs/internal/dvk-parser.md)`).

## Architecture Overview

```mermaid
flowchart LR
    Input["File or Bytes"] --> Dispatch["Format Dispatch\n(ext.go / Format)"]
    Dispatch -->|"DVK"| DVK["dvk.Parse"]
    Dispatch -->|"TOML"| TOML["toml.Parse"]
    DVK --> Env
    TOML --> Env["env.go\nResolve env conditions"]
    Env --> AST["ast.Document"]
    AST --> Include["include.go\nExpand & Merge"]
    Include --> Validate["validate.go / definition.go\nactions.go / taps.go"]
    Validate -->|"Loaded"| Config["config.Config"]
    Validate -->|"Errors"| Diag["diag.ValidationError"]
    Include -->|"WriteResolvedFile*"| Writer["dvk.Write / toml.Write"]
```

---

## Package API ([/config/parser/api.go](/config/parser/api.go), [/config/parser/parser.go](/config/parser/parser.go))

- **`formats.Format` (`[/config/formats](/config/formats)`)**: `formats.Auto` (`""`), `formats.DVK` (`"dvk"`), `formats.DvorakZ` (`"dvorakz"`, alias for `DVK`), `formats.TOML` (`"toml"`).
  - `formats.FromPath` (`[/config/formats/formats.go](/config/formats/formats.go)`) selects `formats.TOML` for `.toml` (case-insensitive), rejects known unsupported extensions (e.g. `.yaml`), and defaults all other extensions to `formats.DVK`; `formats.Parse` validates explicit format names and `formats.Resolve` handles `formats.Auto` fallback.
- **`LoadFile(path string, opts ...Option) (config.Config, error)`** / **`LoadFileAs(path string, format Format, opts ...Option) (config.Config, error)`**: Read from disk and parse/validate into `config.Config` (`[/config](/config)`). `LoadFileAs` overrides only the root file's format; included files still dispatch by extension.
- **`Parse(data []byte, format Format, opts ...Option) (config.Config, error)`**: Parses in-memory bytes without a file path (disallowing `include`).
- **`ParseFile(path string, data []byte, opts ...Option) (config.Config, error)`**: Parses in-memory bytes while attaching `path` to diagnostics and resolving relative includes against `filepath.Dir(path)`.
- **`WriteResolvedFile(w io.Writer, path string, opts ...Option) error`** / **`WriteResolvedFileAs(w io.Writer, path string, input, output Format, opts ...Option) error`**: Load, expand includes, validate, and write the merged `ast.Document` in the target format (`dvk.Write` or `toml.Write`). Writing as TOML reports settings that TOML cannot express (such as reserved layer names) with source locations.
- **`Option`**: `WithLookupEnv` replaces `os.LookupEnv`, and `WithWarnings` / `WithWarningCheck` report problems in other environments. See [/docs/internal/env-conditional.md](/docs/internal/env-conditional.md).

---

## Include Resolution & Merging ([/config/parser/include.go](/config/parser/include.go))

### Loading and Security Guards

`loadDocument` strips any leading UTF-8 BOM (`\uFEFF`), dispatches to `toml.Parse` or `dvk.Parse`, resolves environment conditions, and expands `include` if present:

- `includePaths` accepts a non-empty scalar string or an array of non-empty strings.
- Including from `Parse` (no file path) fails with an `include` validation error.
- `resolveAndLoadInclude` enforces:
  - A total include read limit of `maxIncludeReads` (`256`).
  - Relative path resolution against `filepath.Dir(basePath)`.
  - Rejection of Windows namespace prefixes (`//` or `\\`) when `runtime.GOOS == "windows"`.
  - Extension validation via `formats.FromPath`.
  - Symlink resolution (`canonicalPath` via `filepath.EvalSymlinks` + `filepath.Abs`) for cycle detection (`traversal.active`).
  - Regular-file checks (`os.Stat` and `file.Stat` on the opened descriptor) before reading.

### Document Merging

Included documents are merged in order, followed by the including document so the parent overrides included entries:

- `mergeDocument` merges `Src`, `Global`, `App`, and `Layers`. `App` is an array, so a later one replaces it. `Startup` (`default: <name>`) and a `default` layer replace each other.
- `mergeEntry` merges sections (below `bindingDepth`) and tap option tables by key (`mergesByKey`), while scalars, arrays, block nodes, and action tables replace prior definitions as a whole.
- `alignLayerKeys` normalizes keys in `Global` and each layer before merging so overrides work across equivalent spellings:
  - `dropOverriddenShifts` removes shifting definitions from the target if the incoming layer redefines the same modifier chord under another field name (e.g., `def:ctrl` in TOML vs `def-ctrl` in DVK).
  - `alignKeySpellings` renames `remaps`, `taps`, and `tap-dance` entries whose parsed key identity matches an incoming entry under a different spelling (e.g., `comma` vs `{,}`), carrying over the incoming `FromTOML` flag for value interpretation.

---

## Validation & Resolution

`validator` collects all `*diag.FieldError` issues across the merged `ast.Document` and returns `ast.NewValidationError(v.issues)` when non-empty.

### Layer & Startup Resolution ([/config/parser/validate.go](/config/parser/validate.go))

`resolve` executes in this order:

1. Collect valid layer names (`validLayerNames`, checking entries whose value is `ValueTable`).
2. Parse `src` if `doc.Src != nil` or any layer/`global` defines `def` or `def-*`/`def:*`.
3. Parse `global` (`layerTable` + `parseLayer`).
4. Parse each layer in sorted key order, passing `global.Actions` as the parent action scope.
5. Resolve `DefaultLayer` (`defaultLayer`): a layer named `default` takes precedence; otherwise an explicit `default: <name>` is validated; if omitted, a single defined layer is chosen automatically (multiple layers, or `app`, without `default` produce an error).
6. Resolve `app` (`apps`, [/config/parser/apps.go](/config/parser/apps.go)). See [/docs/internal/application-layer.md](/docs/internal/application-layer.md).

### Source & Layer Definitions ([/config/parser/definition.go](/config/parser/definition.go), [/config/parser/validate.go](/config/parser/validate.go))

- `parseSource` accepts `ValueDefBlock` (`.dvk` `src { ... }`) or a `ValueTable` with `def` (`.toml` `[src] def = ...`), rejecting unsupported or duplicate `keys.Lookup` keys.
- `definitionTokens` normalizes `ValueDefBlock`, `ValueArray`, and TOML `ValueScalar` (via `toml.SplitDefinition`, caching tokens on `node.DefTokens`).
- `layerDefinition` checks length alignment against `v.source`, treats unescaped `_` as a skip/passthrough placeholder, and parses each element as a binding (`defEntryBinding`, supporting key chords, `@action` references, inline actions, and multi-actions). When `def` is omitted on a layer (except `global`), keys default to identity mappings of `src`.
- `shiftedDefinitions` validates `def-*` / `def:*` fields with `keys.ParseShift`, rejecting invalid, duplicate-modifier, or duplicate shift conditions.

### Actions ([/config/parser/actions.go](/config/parser/actions.go))

- Supports named actions (`actions`) and inline actions across `def`, `remaps`, `taps`, and `tap-dance`:
  - **No-arg actions**: `noop`, `exit`, `pause`, `resume`, `passthrough`, `_`.
  - **Command / call actions**: `keys`, `send-keys`, `unicode`, `delay`, `layer-switch`, `layer-toggle` in unquoted command scalars, parenthesized `ValueCall` (including `(k1 k2 ...)` multi-key shorthands and `(x)` single-step unwrapping), or TOML `ValueTable` entries (`.dvk` action tables are rejected).
  - **Shorthands & references**: `@<name>` action references, positive duration strings (`IsDelayShorthand`, parsed with `time.ParseDuration`), and `ValueArray` multi-actions (array / list / step block).
- `resolveRawActions` resolves `@<name>` references across local and `global` `ActionScope`:
  - Detects undefined actions and circular references.
  - Enforces that `passthrough` (`_`) cannot be combined with other steps in a multi-action.
  - Bounds reference expansion (`maxReferencedActionSteps = 4096` steps per action, `maxConfigReferenceCost = 65536` total steps and keys across the config).

### Remaps, Taps & Tap-Dance ([/config/parser/validate.go](/config/parser/validate.go), [/config/parser/taps.go](/config/parser/taps.go))

- **`remaps`**: Parses source chords (`remapSource`, detecting duplicates) and resolves destinations via `parseTargetBinding` / `parseTokenBinding` / `parseChordToken`.
- **`taps`**: Parses chord sequences of length `>= 2` (`parseChordSequence`), supports either a direct target binding or a `{ to, timeout }` option table, detects duplicate sequences, and records first-key prefixes.
- **`tap-dance`**: Parses sequences of length `>= 1` (single-key sequences are repeated to match target count; multi-key sequences must match target count), requires `>= 2` targets (direct target list or `{ to, timeout }` option table), and rejects duplicate sequences or first-key conflicts with `taps` or other `tap-dance` entries.

---

## Format Subpackages

- **`[/config/parser/internal/dvk](/config/parser/internal/dvk)`**:
  - `Parse` (`[/config/parser/internal/dvk/parser.go](/config/parser/internal/dvk/parser.go)`) and `Write` (`[/config/parser/internal/dvk/writer.go](/config/parser/internal/dvk/writer.go)`). See `[/docs/internal/dvk-parser.md](/docs/internal/dvk-parser.md)` for lexer and syntax details.
- **`[/config/parser/internal/toml](/config/parser/internal/toml)`**:
  - `Parse` (`[/config/parser/internal/toml/loader.go](/config/parser/internal/toml/loader.go)`) returns the top-level table with its conditions unresolved. It unmarshals TOML with `pelletier/go-toml/v2` and walks `pelletier/go-toml/v2/unstable` expressions to attach exact key, value, and inner content spans (`collectSpans`).
  - `SplitDefinition` (`[/config/parser/internal/toml/definition.go](/config/parser/internal/toml/definition.go)`) splits TOML definition strings on whitespace and `|` while computing per-token source spans across escape sequences and quotes.
  - `Write` (`[/config/parser/internal/toml/writer.go](/config/parser/internal/toml/writer.go)`) encodes a validated `ast.Document` back to TOML, reporting features TOML cannot represent (reserved layer names `src`/`global`/`app`, and names read as `env:` conditions) via `ast.NewValidationError`.
