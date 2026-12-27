# DVK Parser (`[/config/parser/internal/dvk](/config/parser/internal/dvk)`)

`[/config/parser/internal/dvk](/config/parser/internal/dvk)` implements the `.dvk` lexer, parser (`Parse`), and formatter (`Write`) over the shared AST in `[/config/parser/internal/ast](/config/parser/internal/ast)`. For the overall parsing pipeline, public API, AST types, and TOML frontend, see `[/docs/internal/config-parser.md](/docs/internal/config-parser.md)` and `[/docs/internal/config-ast.md](/docs/internal/config-ast.md)`.

## Lexer & Parser (`[/config/parser/internal/dvk/lexer.go](/config/parser/internal/dvk/lexer.go)`, `[/config/parser/internal/dvk/parser.go](/config/parser/internal/dvk/parser.go)`, `[/config/parser/internal/dvk/env.go](/config/parser/internal/dvk/env.go)`, `[/config/parser/internal/dvk/app.go](/config/parser/internal/dvk/app.go)`)

- **Comments**: Supports `//` line comments and nestable `/* ... */` block comments.
- **Env Blocks (`[/config/parser/internal/dvk/env.go](/config/parser/internal/dvk/env.go)`)**: `parseEnvBlock` parses `env <condition>... { ... }` at top level and inside tables, recording entries in `Conditionals` while preserving enclosing conditions in `envConds`. Without conditions, `env` is treated as an ordinary identifier.
- **App Blocks (`[/config/parser/internal/dvk/app.go](/config/parser/internal/dvk/app.go)`)**: `parseAppSection` collects repeated `app { ... }` (and nested `not { ... }`) blocks into a single `ValueArray` (wrapping entries inside `env` blocks in a conditional table so they append rather than replace). `parseAppText` preserves unquoted spaces and parentheses while rejecting unquoted `{`.
- **Blocks & Top-Level Sections**: Requires `name { ... }` block syntax without `:` across top-level sections, `src`, `def`, shifting `def`, and child tables, rejecting `key: { ... }` and standalone `{ ... }` values. `layer <name> { ... }` allows layers whose names match reserved sections.
- **Definitions**: `parseDefBlock(openOffset, allowParens)` parses both `src { ... }` (`allowParens: false`) and `def { ... }` / `def-* { ... }` (`allowParens: true`), splitting on Unicode whitespace and `|` while keeping `,`, `'`, `\`, `[`, and `]` literal, and supporting `"..."` quoted tokens and `{...}` escaped keys.
- **Parenthesized Steps & Multi-Actions**: `parseParenthesized` parses single steps (`ValueCall`, e.g. `(send-keys x)`, `(ctrl c)`, `(x)`) and comma-separated multi-actions (`ValueArray`, e.g. `(step1, step2)`, `(step1,)`, `((ctrl c), 25ms)`), rejecting comma-less nested `((x))` and nested multi-actions. Newlines and comments inside `(...)` act as whitespace.
- **Include Blocks**: `parseIncludeBlock` and `parseIncludeItem` separate paths by newlines or `,` (with optional trailing `,`), preserve internal spaces in unquoted paths, and support double-quoted paths. `[` and `]` have no array syntax anywhere in `.dvk`.
- **Bindings, Taps & Tap-Dance**:
  - `parseTableEntries` handles layer tables with configurable separators, sequence keys, value parsers, and block parsers.
  - `parseStepBlock` parses `name { step ... }` multi-actions (requiring whitespace after `{` so `a {pause}` fails as a missing `:`).
  - `parseTapDanceBlock` and `parseTargetListValue` support whitespace/`|`-separated target lists alongside option blocks and `to { ... }` step blocks.
  - `readSequenceKeyAndSep` / `readSequenceKeyTokens` parse `taps` and `tap-dance` left-hand keys, supporting `{x}` escaped keys, `"..."` quoted keys, and inline block comments.
- **Escaping & Tokens**:
  - `include` blocks, tables, `(...)` multi-actions, and `tap-dance` target lists always treat `,` as a separator; use `comma`, `","`, or `{,}` (and `C-comma` or `"C-,"`) for the comma key.
  - `escapedKeyLen` / `takeEscapedKey` recognize `{x}` key literals at the start of keys, values, arguments, and tap-dance targets; `ast.UnescapeKeyName` unescapes them during validation.
  - `readCommandTokens` splits unquoted values into `CommandToken` slices by horizontal whitespace, recognizing double-quoted arguments after whitespace (`send-keys "a" b`) while keeping mid-token quotes and `'` literal.

## Writer (`[/config/parser/internal/dvk/writer.go](/config/parser/internal/dvk/writer.go)`)

- `Write` formats a validated `ast.Document` as `.dvk` syntax, converting TOML-originated nodes (`ValueTable` actions, `FromTOML` multi-key scalars, and cached `DefTokens` on string definitions) without importing the TOML package.
