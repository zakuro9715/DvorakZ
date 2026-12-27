# Configuration AST (`config/parser/internal/ast`)

`[/config/parser/internal/ast](/config/parser/internal/ast)` defines the format-independent Abstract Syntax Tree, source span tracking, and shared helper functions used across `[/config/parser/internal/dvk](/config/parser/internal/dvk)`, `[/config/parser/internal/toml](/config/parser/internal/toml)`, and `[/config/parser](/config/parser)`.

## Overview

Both `.dvk` and `.toml` frontends parse configuration files into `ast.Document` trees whose nodes retain exact byte ranges (`Span`) into their originating `Source`. Downstream include merging, cross-format writing, and semantic validation operate solely on this AST without depending on format-specific syntax details, while still tailoring diagnostic phrasing to the source format via `FromTOML`.

---

## Source and Spans ([/config/parser/internal/ast/ast.go](/config/parser/internal/ast/ast.go))

- **`Source`**: Holds `Path`, raw `Data []byte`, and a lazily split line slice (`Lines()`), stripping trailing `\r` from each line.
  - `Location(offset, length)` converts a byte range into a `diag.Location` (`[/config/diag](/config/diag)`) with 1-indexed line/column numbers, clamped length (`>= 1`), and source line text.
- **`Span`**: Identifies a byte range (`Source *Source`, `Offset`, `Length`).
  - `Valid()` checks `Source != nil`.
  - `Location()` delegates to `Source.Location(Offset, Length)`.

---

## AST Nodes ([/config/parser/internal/ast/ast.go](/config/parser/internal/ast/ast.go))

### `Document`

Represents a single parsed configuration file prior to include expansion and merging:

- `Source *Source`: The originating source buffer.
- `Include *EntryNode`, `Startup *EntryNode`, `Src *EntryNode`, `Global *EntryNode`, `App *EntryNode`: Reserved top-level entries.
- `Layers map[string]*EntryNode`: Declared layers. Separating `Layers` from the reserved fields allows `.dvk` configs to declare layers named after reserved sections via `layer <name> { ... }`.
- `Startup` stores the `default: <layer>` setting and is `nil` if `Layers` defines a layer named `default` (which becomes the startup layer).

### `EntryNode`

Represents a key-value entry in a table or top-level section:

- `Key string`, `KeySpan Span`, `KeyQuoted bool`
- `KeyTokens []CommandToken`: Tokenized multi-word sequence keys (used by `taps` and `tap-dance`).
- `Conditions []EnvCondition`: Environment conditions that must all match. An entry with conditions and an empty `Key` is an env block.
- `Value *ValueNode`

### `ValueNode` and `ValueKind`

`ValueNode` represents any parsed configuration value:

| `ValueKind` | Meaning |
| --- | --- |
| `ValueScalar` | Single string / unquoted scalar value |
| `ValueArray` | List / array / multi-action sequence (`Items`) |
| `ValueTable` | Key-value table or block (`Entries`) |
| `ValueDefBlock` | `.dvk` key definition block (`src { ... }`, `def { ... }`, `def-* { ... }`) |
| `ValueCall` | Parenthesized action call or multi-key shorthand (`CmdTokens`) |
| `ValueOther` | Non-string TOML primitive (number, boolean, datetime, etc.) |

Key fields and methods on `ValueNode`:

- **Spans & format flags**: `Span` (outer token/container), `Content` (inner value span, e.g. without quotes), `Quoted`, `Escaped`, `FromTOML`, `Explicit` (a table with its own header or braces, rather than implied by a dotted TOML key), `Unmatched` (an array element left empty because none of its conditions match).
- **Payloads**: `Scalar`, `Bool`, `TypeName`, `CmdTokens []CommandToken`, `DefTokens []DefToken`, `Items []*ValueNode`, `Entries map[string]*EntryNode`, `Conditionals []*EntryNode` (entries with conditions). Conditions only exist before they are resolved; see [/docs/internal/env-conditional.md](/docs/internal/env-conditional.md).
  - When validating a TOML string definition (`ValueScalar` with `FromTOML`), the validator caches tokenized definitions in `DefTokens` so writers (`[/config/parser/internal/dvk](/config/parser/internal/dvk)`) can emit formatted tokens without importing the TOML package.
- **`ContentSpan()`**: Returns `Content` if valid, otherwise `Span`.
- **`SyntaxTerm(toml, dvk string)`**: Returns `toml` when `FromTOML` is true, or `dvk` otherwise, keeping error messages aligned with the user's source syntax.
- **`DescribeType()`**: Returns a human-readable type name (`"string"`, `"array"`/`"list"`, `"table"`/`"block"`, `"action"`, `TypeName`, or `"unknown"`).

### Token Types

- **`CommandToken`** (`Value`, `Quoted`, `Span`): A single token inside an unquoted command, parenthesized call, or key sequence.
- **`DefToken`** (`Value`, `Escaped`, `Span`): A key token inside a key definition block or TOML definition string.

---

## Constants and Shared Helpers ([/config/parser/internal/ast/api.go](/config/parser/internal/ast/api.go), [/config/parser/internal/ast/helpers.go](/config/parser/internal/ast/helpers.go))

- **Shared Identifiers**:
  - Sections & keywords: `DefaultName` (`"default"`), `SrcSection` (`"src"`), `GlobalSection` (`"global"`), `IncludeSection` (`"include"`), `AppSection` (`"app"`), `LayerKeyword` (`"layer"`).
  - Layer fields (`LayerFields`): `DefField` (`"def"`), `ActionsField` (`"actions"`), `RemapsField` (`"remaps"`), `TapsField` (`"taps"`), `TapDanceField` (`"tap-dance"`).
  - Tap options: `TapOptionTo` (`"to"`), `TapOptionTimeout` (`"timeout"`).
  - Action names: `KeysActionName`, `SendKeysActionName`, `DelayActionName`, `LayerSwitchActionName`, `LayerToggleActionName`, `PassthroughActionName`.
- **Constructors & Diagnostic Path Formatting**:
  - `NewDocument(source *Source) Document`: Initializes `Document` with an empty `Layers` map.
  - `DocumentFromTable(source *Source, table *ValueNode) Document`: Assigns the entries of a top-level table to the reserved fields and `Layers`. `include` and `default` are layers if they are tables.
  - `LayerKey(name string) string`: Key of a layer in a top-level table, kept apart from the sections if the name is reserved (`layer src { ... }`).
  - `LineText(lines []string, line int) string`: 1-indexed safe line lookup.
  - `JoinPath(parent, key string) string`: Appends `.key` (quoting `key` if empty or containing `.`, `[`, `]`, or `"`).
  - `IndexPath(path string, index int) string`: Formats `path[index]`.
- **Syntax Predicates**:
  - `IsShiftingDefinitionField(name string) bool`: Matches `def-*` and `def:*`.
  - `IsTapOptionsTable(entries map[string]*EntryNode) bool`: Reports whether a table has `to` or `timeout`.
  - `IsNoArgAction(name string) bool`: Matches `noop`, `exit`, `pause`, `resume`, `passthrough`, and `_`.
  - `IsDelayShorthand(s string) bool`: Checks compact positive/signed duration shorthands ending in `s`, `m`, or `h` (e.g. `10ms`, `.5s`).
  - `IsActionWord(word string) bool`: Matches no-arg actions, delay shorthands, and `@<name>` references.
- **Key Unescaping**:
  - `UnescapeKeyName(name string) (string, error)`: Strips a single enclosing `{...}` pair and rejects malformed or nested braces.
  - `UnescapeRemapKey(name string) (string, error)`: Like `UnescapeKeyName`, but preserves a trailing literal `{` or `}` such as `{` or `C-{`.
- **Validation Error Aggregation**:
  - `NewValidationError(fields []*diag.FieldError) error`: Stably sorts `FieldError` entries by `(Path, Line, Column)` and wraps them in `*diag.ValidationError`.
