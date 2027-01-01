# Simulator

Use the simulator to test a DvorakZ configuration without installing a Windows
keyboard hook or sending keystrokes to other applications. It runs in a terminal,
as a standalone native GUI window (`cmd/simulator`), or in the
[browser simulator](https://zakuro9715.github.io/DvorakZ/simulator.html).

## What you can test

All modes use the DvorakZ configuration parser and remapping engine. You
can test remaps, layers, modifier combinations, tap and hold behavior, delayed
actions, and the pause, resume, and exit actions. Use **Reset** to restart the
simulation after an exit action.

The event log shows input and output events by physical key name. The text
preview renders common printable keys and basic text editing. Use the event log
to inspect shortcuts and other output that does not produce text.

Foreground application and window matching is available in the Windows
remapper. The simulator can parse configurations with application rules, but
it does not simulate foreground window changes. Test app-specific layers and
Windows input behavior such as IME composition in the remapper itself.

## Terminal and GUI

```sh
dvorakz simulator --config config.toml
go run ./cmd/simulator --config config.toml
```

A positional path also works. Without a path, the simulator starts with an empty
configuration. Build the standalone GUI binary with `go build ./cmd/simulator`.
Both `dvorakz simulator` and the GUI `simulator` share the same `--config`,
`--format`, and `--keyboard` flags, plus config switching, inline and external
editing, saving, virtual key holds, event logging, and output text preview. In
the GUI window, **Edit** opens an inline editor, **Open Editor** launches
`VISUAL` or `EDITOR` in the background, and physical press and release events
are captured directly from the window.

The file extension selects the format. Use `--format dvk` or `--format toml` to
override it, or to choose the format of a new configuration. Saving does not
convert between formats.

```sh
dvorakz simulator --format dvk
```

Set `--keyboard` to the active layout for character-based input and the text
preview.

| Value | Layout |
| --- | --- |
| `us` | US QWERTY (default) |
| `jis` | Japanese JIS |
| `de` | German QWERTZ |
| `fr` | French AZERTY (legacy) |

```sh
dvorakz simulator --keyboard=jis --config config.toml
```

For example, the JIS `:` key maps to the physical key `quote`. An output
`quote` appears as `:` or `*` depending on Shift. The preview covers ordinary
and shifted characters. AltGr, dead keys, and keys that produce identical
terminal input have limited support.

Terminals that report individual press and release events can simulate physical
key holds. The simulator can use physical key positions when the terminal
reports them. When the terminal only reports characters, the simulator treats
typing as taps and infers modifiers where possible. Use the virtual keyboard to
test holds and key combinations if your terminal cannot report them. Right-click
a key to keep it held, then right-click it again or use **Release All** to
release it.

## Browser

Choose a preset or paste a self-contained configuration into
**Configuration**. Select **TOML** or **DVK** under **Format**. Edits are validated and applied automatically when
valid. The browser editor cannot resolve includes from your local filesystem.
Use the terminal simulator for configurations split across local files.

Click the output preview to capture keyboard input, or use the virtual
keyboard. Physical key positions come from the browser's keyboard events and
the text preview uses US QWERTY. The browser or operating system can intercept
shortcuts before the simulator receives them.

See [/docs/config.md](/docs/config.md) for configuration syntax.
