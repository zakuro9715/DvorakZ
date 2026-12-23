# DVK Configuration Parser

`[/config/parser/dvk](/config/parser/dvk)` is the parser for DvorakZ `.dvk` configuration files as documented in `[/docs/config.md](/docs/config.md)`. The facade `[/config/parser](/config/parser)` dispatches `.toml` paths to `[/config/parser/toml](/config/parser/toml)` and all other paths to `[/config/parser/dvk](/config/parser/dvk)`, and accepts an explicit `Format` in `Parse`.

## Package API

- `LoadFile(path string) (config.Config, error)` reads a `.dvk` file from disk and parses it.
- `Parse(data []byte) (config.Config, error)` parses `.dvk` bytes without a file path (disallowing `include`).
- `ParseFile(path string, data []byte) (config.Config, error)` parses `.dvk` bytes while attaching `path` to diagnostics and resolving relative includes against `filepath.Dir(path)`.

All diagnostics are returned using `[/config/diag](/config/diag)` (`*diag.SyntaxError` and `*diag.ValidationError` wrapping `*diag.FieldError`) with exact source locations.

## Parsing Pipeline

1. **Format-Independent AST (`ast.go`)**:
   - `document` keeps reserved top-level declarations (`include`, `meta`, `src`, `global`) separate from `layers`, allowing `layer <name> { ... }` to declare layers whose names match reserved sections.
   - `valueNode` represents scalars (`valueScalar`), arrays (`valueArray`), key-value tables (`valueTable`), definition blocks (`valueDefBlock`), parenthesized action calls (`valueCall`), and non-string TOML primitives (`valueOther`), with `fromTOML` tracking nodes loaded from included `.toml` files.
   - Every node, key, command argument, and definition token carries a `span` pointing into its originating `configSource`.

2. **DVK Lexer & Parser (`lexer.go`)**:
   - Handles `#` line comments and nestable `{# ... #}` block comments.
   - Requires `name { ... }` block syntax without `:` across all block declarations (top-level sections, `src`, `def`, shifting `def`, and child tables), rejecting `key: { ... }` and standalone `{ ... }` values.
   - Uses `parseDefBlock` for `src { ... }`, tokenizing by Unicode whitespace and `|` while keeping `,`, `'`, `\`, `[`, and `]` as literal key characters and `{...}` (not `{#`) as escaped keys.
   - Uses `parseLayerDefBlock` for `def { ... }` and shifting `def-* { ... }`, rejecting non-`{` definition values such as `def: [...]` and `def: { ... }`, and the TOML spelling `def:<cond>`. Brackets are ordinary key characters everywhere in `.dvk`.
   - Uses `parseParenthesized` in `def`, table values, and `tap-dance` targets to parse both single steps (`valueCall`, e.g. `(send-keys x)`, `(ctrl c)`, `(x)`) and comma-separated multi-actions (`valueArray`, e.g. `(step1, step2)`, `(step1,)`, `((ctrl c), 25ms)`). One-level nested `(...)` steps are allowed for calls/shorthands; nested multi-actions produce `valueArray` inside `valueArray` and fail multi-action validation. Newlines and comments inside `(...)` are whitespace.
   - Uses `parseIncludeBlock` and `parseIncludeItem` for `include { ... }`, separating paths by newlines or `,` (with optional trailing `,`), preserving internal spaces in unquoted paths, and supporting double-quoted paths. `[` and `]` have no array syntax anywhere in `.dvk`.
   - Uses `parseTapDanceBlock` and `parseTargetListValue` for `tap-dance { ... }` entries and `to:` fields, supporting whitespace/`|`-separated target lists containing keys, `@action` references, `(action args)` / `(k1 k2)` calls, and `(step1, step2)` multi-actions alongside option tables. The result is always a target list, so a sole `(a, b)` is one multi-action target and is rejected for having fewer than two targets.
   - Uses `parseTableEntries` for layer fields such as `remaps { ... }`, `taps { ... }`, and `actions { ... }`, which are always tables. `readKey` reads up to `:`, `{`, or `,`, so `[` and `]` are literal in keys (`[: a`, `C-[: a`) while `,` is always a separator outside `src` and `def`. `{ ... }` blocks nested in `actions`, `remaps`, and the `to` option of `taps` are step lists.
   - Uses `parseStepBlock` for these `name { step ... }` multi-actions, producing the same `valueArray` as `(step1, step2)`. Steps are parsed by `parseValue` and separated by newlines or `,`. `{` must be followed by whitespace so that `a {pause}` (a missing `:`) stays an error.
   - `include` blocks, tables, `(...)` multi-actions, and `tap-dance` target lists always treat `,` as a separator; use `comma`, `","`, or `{,}` (and `C-comma` or `"C-,"`) for the comma key.
   - Recognizes `{x}` key literals at the start of keys, values, arguments, and tap-dance targets with `escapedKeyLen` / `takeEscapedKey`. The raw text is kept and unescaped during validation by `unescapeKeyName`.
   - Splits unquoted values into `commandToken` slices by horizontal whitespace, recognizing double-quoted arguments after whitespace (`send-keys "a" b`) while keeping mid-token quotes literal and always treating `'` as a literal key character.

3. **Includes & TOML Interoperability (`include.go`, `toml_loader.go`, `definition.go`)**:
   - Dispatches included files by extension (`.toml` via `parseTOMLDocument`, all others via `parseDVKDocument`), enforcing the 256-include cap, symlink-resolved cycle detection, regular-file checks, and Windows namespace prefix rejection.
   - `parseTOMLDocument` converts decoded TOML values and `pelletier/go-toml/v2/unstable` source spans into the same `document` AST, preserving TOML's `,`/`|`/` ` definition string splitting in `splitTOMLDefString`.
   - `mergeDocument` recursively merges `meta`, `global`, `layers`, and table `src` entries, replacing scalars, arrays, and block nodes on conflict. `dropOverriddenShifts` first removes shifting definitions whose condition is redefined under another spelling.

4. **Validation & Resolution (`validate.go`, `actions.go`, `taps.go`)**:
   - Resolves `src`, `global`, layers, and `meta.default`.
   - Recognizes command-style unquoted actions (`noop`, `passthrough`, `_`, `pause`, `resume`, `exit`, `layer-switch`, `layer-toggle`, `delay`, `send-keys`, `keys`), parenthesized `(action args)` calls and `(k1 k2 ...)` multi-key `keys` shorthands (`valueCall`), string shorthands (`@action`, positive durations), and multi-actions (`valueArray`), while rejecting `.dvk` action tables (`valueTable` without `fromTOML`) and unparenthesized multi-key `keys` strings while keeping TOML action tables and `'ctrl c'` strings for included `.toml` files. Enforces action scope lookup, circular reference checks, passthrough uniqueness, and reference expansion limits (4,096 steps per action, 65,536 total steps and keys).
   - Validates `taps` and `tap-dance` sequences, option tables, target lists (built by `parseTargetListValue`, or arrays in included `.toml` files), and first-key conflicts.
