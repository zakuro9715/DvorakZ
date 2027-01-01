# Simulator

Use the simulator to test a DvorakZ configuration without installing a Windows
keyboard hook or sending keystrokes to other applications. It runs as a native
GUI window (default), in a terminal (`--tui`), or in the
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

## GUI and Terminal

```sh
dvorakz simulator --config config.dvk
dvorakz simulator --tui --config config.dvk
```

`dvorakz simulator` runs the companion `simulator` executable from the same
directory or `PATH` (build both with `task build`, or run `go run ./cmd/simulator`).

A positional path also works, and `-` reads from standard input. Without a path or with
`--no-config`, the simulator starts with an empty configuration. `--no-config` cannot be combined with a path,
`--config`, or `--format`. Both `dvorakz simulator` and `simulator` share the same `--tui`,
`--config`, `--no-config`, `--format`, and `--keyboard` flags, plus config switching, inline and
external editing, saving, virtual key holds, event logging, and output text
preview. By default, it opens a native GUI window where **Edit** opens an inline
editor, **Open Editor** launches `VISUAL` or `EDITOR` (running terminal editors in `TERMINAL` or a detected terminal emulator), and
physical press and release events are captured directly from the window. Pass
`--tui` to run the terminal UI instead.

The GUI window cannot capture some physical keys correctly:

- Caps Lock, Insert, Menu, Pause, and Print Screen are not detected.
- Left and right modifiers are not distinguished.
- Numpad digits act as the number row.
- With `jis`, `de`, or `fr`, some symbol keys are ignored or act as another key.

Use the virtual keyboard for these keys, or `--tui` in a terminal that reports
individual key events. The virtual keyboard has no numpad.

The file extension selects the format, defaulting to DVK when no file is
specified. Use **Format** in the simulator or `--format toml` / `--format dvk`
to switch formats without changing the file name. Saving does not convert
between formats.

```sh
dvorakz simulator --format toml
```

Set `--keyboard` to the active layout for character-based input and the text
preview.

| Value | Layout                 |
| ----- | ---------------------- |
| `us`  | US QWERTY (default)    |
| `jis` | Japanese JIS           |
| `de`  | German QWERTZ          |
| `fr`  | French AZERTY (legacy) |

```sh
dvorakz simulator --keyboard=jis --config config.dvk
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

Choose a **Preset** or click **Edit** to paste a self-contained configuration.
Click **Format** to switch between **DVK** and **TOML**. Edits are validated
and applied automatically when valid. The browser editor cannot resolve
includes from your local filesystem. Use the terminal simulator for
configurations split across local files.

Click the output preview to capture keyboard input, or use the virtual
keyboard. Physical key positions come from the browser's keyboard events and
the text preview uses US QWERTY. The browser or operating system can intercept
shortcuts before the simulator receives them.

See [/docs/config.md](/docs/config.md) for configuration syntax.
