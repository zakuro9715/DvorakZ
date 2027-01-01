# Non-US keyboards

Key names follow the US layout, so on non-US keyboards a key's printed label can differ from its config name (for example, JIS `:` is `quote`). To find a key's config name on Windows, run:

```powershell
.\dvorakz.exe --config empty.toml --debug=trace
```

Press the key and read `key=...` from the `input` log line (`unsupported` keys cannot be used):

```text
dvorakz: debug: input sc=0x28 vk=0xBA key=quote (down)
```

Shifted symbol shorthands (`!`, `@`, `?`, etc.) also follow the US layout; use `S-<key>` instead.

## Key mappings

The tables below list keys that differ from US QWERTY, matching [/internal/simulator/ui/keyboard_layout.go](/internal/simulator/ui/keyboard_layout.go).

### Japanese JIS

| Config key | Unshifted | Shifted |
| ---------- | --------- | ------- |
| `2`        | `2`       | `"`     |
| `6`        | `6`       | `&`     |
| `7`        | `7`       | `'`     |
| `8`        | `8`       | `(`     |
| `9`        | `9`       | `)`     |
| `0`        | `0`       | —       |
| `-`        | `-`       | `=`     |
| `=`        | `^`       | `~`     |
| `yen`      | `¥`       | `\|`    |
| `[`        | `@`       | `` ` `` |
| `]`        | `[`       | `{`     |
| `;`        | `;`       | `+`     |
| `quote`    | `:`       | `*`     |
| `\`        | `]`       | `}`     |
| `intlro`   | `\`       | `_`     |

JIS-specific keys: `grv` (Half-width/Full-width, aliases `hankaku`, `zenkaku`), `muhenkan`, `henkan`, `kana` (`hiragana`, `katakana`).

### German QWERTZ

| Config key      | Unshifted | Shifted |
| --------------- | --------- | ------- |
| `grv`           | `^`       | `°`     |
| `2`             | `2`       | `"`     |
| `3`             | `3`       | `§`     |
| `6`             | `6`       | `&`     |
| `7`             | `7`       | `/`     |
| `8`             | `8`       | `(`     |
| `9`             | `9`       | `)`     |
| `0`             | `0`       | `=`     |
| `-`             | `ß`       | `?`     |
| `=`             | `´`       | `` ` `` |
| `y`             | `z`       | `Z`     |
| `[`             | `ü`       | `Ü`     |
| `]`             | `+`       | `*`     |
| `;`             | `ö`       | `Ö`     |
| `quote`         | `ä`       | `Ä`     |
| `\`             | `#`       | `'`     |
| `intlbackslash` | `<`       | `>`     |
| `z`             | `y`       | `Y`     |
| `,`             | `,`       | `;`     |
| `.`             | `.`       | `:`     |
| `/`             | `-`       | `_`     |

### French AZERTY (legacy)

| Config key      | Unshifted | Shifted |
| --------------- | --------- | ------- |
| `grv`           | `²`       | —       |
| `1`             | `&`       | `1`     |
| `2`             | `é`       | `2`     |
| `3`             | `"`       | `3`     |
| `4`             | `'`       | `4`     |
| `5`             | `(`       | `5`     |
| `6`             | `-`       | `6`     |
| `7`             | `è`       | `7`     |
| `8`             | `_`       | `8`     |
| `9`             | `ç`       | `9`     |
| `0`             | `à`       | `0`     |
| `-`             | `)`       | `°`     |
| `=`             | `=`       | `+`     |
| `q`             | `a`       | `A`     |
| `w`             | `z`       | `Z`     |
| `[`             | `^`       | `¨`     |
| `]`             | `$`       | `£`     |
| `a`             | `q`       | `Q`     |
| `;`             | `m`       | `M`     |
| `quote`         | `ù`       | `%`     |
| `\`             | `*`       | `µ`     |
| `intlbackslash` | `<`       | `>`     |
| `z`             | `w`       | `W`     |
| `m`             | `,`       | `?`     |
| `,`             | `;`       | `.`     |
| `.`             | `:`       | `/`     |
| `/`             | `!`       | `§`     |
