# Configuration Parser

`[/config/parser](/config/parser)` parses DvorakZ `.dvk` and `.toml` configuration files as documented in `[/docs/config.md](/docs/config.md)`. Both formats load into the same `document`, which shares include merging, validation, and resolution.

## Package API

- `LoadFile(path string) (config.Config, error)` reads and parses a file. Paths ending in `.toml` are parsed as TOML, known unsupported formats such as `.yaml` are rejected, and all others are parsed as DVK.
- `LoadFileAs` and `WriteResolvedFileAs` take a `Format` for the root file instead of selecting it from the extension. `WriteResolvedFileAs` also takes the output `Format`.
- `Parse(data []byte, format Format) (config.Config, error)` parses bytes without a file path (disallowing `include`).
- `ParseFile(path string, data []byte) (config.Config, error)` parses bytes while attaching `path` to diagnostics and resolving relative includes against `filepath.Dir(path)`.
- `WriteResolvedFile(w io.Writer, path string) error` validates a configuration and writes the merged `document` in the format of the root file. `dvk_writer.go` and `toml_writer.go` convert nodes from the other format and keep action names and references. `toml_writer.go` reports settings that TOML cannot express.

All diagnostics are returned using `[/config/diag](/config/diag)` (`*diag.SyntaxError` and `*diag.ValidationError` wrapping `*diag.FieldError`) with exact source locations.

## Parsing Pipeline

1. **Format-Independent AST (`ast.go`)**:
   - `document` keeps reserved top-level declarations (`include`, `src`, `global`) and the `default: <layer>` setting (`startup`) separate from `layers`, allowing `layer <name> { ... }` to declare layers whose names match reserved sections.
   - `valueNode` represents scalars (`valueScalar`), arrays (`valueArray`), key-value tables (`valueTable`), definition blocks (`valueDefBlock`), parenthesized action calls (`valueCall`), and non-string TOML primitives (`valueOther`), with `fromTOML` tracking nodes loaded from TOML. `syntaxTerm` uses it to word diagnostics for the source format.
   - Every node, key, command argument, and definition token carries a `span` pointing into its originating `configSource`.

2. **DVK Lexer & Parser (`lexer.go`)**:
   - Handles `//` line comments and nestable `/* ... */` block comments.
   - Requires `name { ... }` block syntax without `:` across all block declarations (top-level sections, `src`, `def`, shifting `def`, and child tables), rejecting `key: { ... }` and standalone `{ ... }` values.
   - Uses `parseDefBlock(openOffset, allowParens)` for both `src { ... }` (`allowParens: false`) and `def { ... }` / `def-* { ... }` (`allowParens: true`), tokenizing by Unicode whitespace and `|` while keeping `,`, `'`, `\`, `[`, and `]` as literal key characters, supporting `"..."` quoted tokens and `{...}` escaped keys with strict trailing token boundaries.
   - Uses `parseParenthesized` in `def`, table values, and `tap-dance` targets to parse single steps (`valueCall`, e.g. `(send-keys x)`, `(ctrl c)`, `(x)`) and comma-separated multi-actions (`valueArray`, e.g. `(step1, step2)`, `(step1,)`, `((ctrl c), 25ms)`), rejecting comma-less nested `((x))` and nested multi-actions. Newlines and comments inside `(...)` are whitespace.
   - Uses `parseIncludeBlock` and `parseIncludeItem` for `include { ... }`, separating paths by newlines or `,` (with optional trailing `,`), preserving internal spaces in unquoted paths, and supporting double-quoted paths. `[` and `]` have no array syntax anywhere in `.dvk`.
   - Uses `parseTapDanceBlock` and `parseTargetListValue` for `tap-dance { ... }` entries and `to:` fields, supporting whitespace/`|`-separated target lists alongside option tables and `to { ... }` step blocks.
   - Uses `readSequenceKeyAndSep` / `readSequenceKeyTokens` for `taps` and `tap-dance` left-hand keys, supporting `{x}` escaped keys, `"..."` quoted keys, and inline block comments at any position in a sequence.
   - Uses `parseTableEntries` for layer fields such as `remaps { ... }` and `actions { ... }`, keeping `"..."` strictly for syntax escaping (not unescaping `{x}`) and `{x}` strictly for key literals (including shifted symbols such as `{_}` and `{:}`).
   - Uses `parseStepBlock` for these `name { step ... }` multi-actions, producing the same `valueArray` as `(step1, step2)`. Steps are parsed by `parseValue` and separated by newlines or `,`. `{` must be followed by whitespace so that `a {pause}` (a missing `:`) stays an error.
   - `include` blocks, tables, `(...)` multi-actions, and `tap-dance` target lists always treat `,` as a separator; use `comma`, `","`, or `{,}` (and `C-comma` or `"C-,"`) for the comma key.
   - Recognizes `{x}` key literals at the start of keys, values, arguments, and tap-dance targets with `escapedKeyLen` / `takeEscapedKey`. The raw text is kept and unescaped during validation by `unescapeKeyName`.
   - Splits unquoted values into `commandToken` slices by horizontal whitespace, recognizing double-quoted arguments after whitespace (`send-keys "a" b`) while keeping mid-token quotes literal and always treating `'` as a literal key character.

3. **Includes & TOML Loading (`include.go`, `toml_loader.go`, `definition.go`)**:
   - Dispatches included files by extension (`.toml` via `parseTOMLDocument`, all others via `parseDVKDocument`, except extensions listed in `[/config/ext/ext.go](/config/ext/ext.go)`, which are errors for both root and included files), enforcing the 256-include cap, symlink-resolved cycle detection, regular-file checks, and Windows namespace prefix rejection.
   - `parseTOMLDocument` converts decoded TOML values and `pelletier/go-toml/v2/unstable` source spans into the same `document` AST, preserving TOML's whitespace/`|` definition string splitting in `splitTOMLDefString`.
   - `mergeDocument` recursively merges `global`, `layers`, and table `src` entries, replacing scalars, arrays, and block nodes on conflict. `startup` and a layer named `default` replace each other. `alignLayerKeys` first removes shifting definitions whose condition is redefined under another spelling, and renames `remaps`, `taps`, and `tap-dance` keys to the overriding spelling.

4. **Validation & Resolution (`validate.go`, `actions.go`, `taps.go`)**:
   - Resolves `src`, `global`, layers, and the startup layer.
   - Recognizes command-style unquoted actions (`noop`, `passthrough`, `_`, `pause`, `resume`, `exit`, `layer-switch`, `layer-toggle`, `delay`, `send-keys`, `keys`), parenthesized `(action args)` calls and `(k1 k2 ...)` multi-key `keys` shorthands (`valueCall`), string shorthands (`@action`, positive durations), and multi-actions (`valueArray`), while rejecting `.dvk` action tables (`valueTable` without `fromTOML`) and unparenthesized multi-key `keys` strings while keeping TOML action tables and `'ctrl c'` strings for TOML. Enforces action scope lookup, circular reference checks, passthrough uniqueness, and reference expansion limits (4,096 steps per action, 65,536 total steps and keys).
   - Validates `taps` and `tap-dance` sequences, option tables, target lists (built by `parseTargetListValue`, or arrays in TOML), and first-key conflicts.
