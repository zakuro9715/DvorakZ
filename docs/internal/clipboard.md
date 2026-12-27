# Clipboard Actions

Clipboard actions execute as ordered steps inside the remapping engine via the `keyboard.Clipboard` interface.

## Actions and Slots

- `clipboard`: Writes UTF-16 text (`CF_UNICODETEXT` on Windows) without altering line endings. Empty strings normalize to `clipboard-clear` during parsing and compilation.
- `clipboard-clear`: Empties the clipboard.
- `clipboard-save` / `clipboard-restore`: Stores and restores `(text, has)` snapshots in `SimulatedKeyboard.savedClipboard` keyed by slot ID (`""` when omitted). Restores are non-destructive; unsaved slots are no-ops; `ReleaseAll()` clears all saved slots.
- `clipboard-swap`: With 0 or 1 ID, reads the current clipboard, applies the slot snapshot (writing or clearing), and stores the previous clipboard state only if applying succeeds. With 2 IDs, swaps the two slot entries in memory without touching the system clipboard.

## Repeat Behavior

`runStepsFrom` executes `step.clipboard` only when `repeat` is `false`. Held auto-repeat presses skip clipboard steps while continuing to repeat any key steps in the same `multi-action`.

## Windows Backend

`winClipboard` in [/internal/windows/clipboard_windows.go](/internal/windows/clipboard_windows.go) calls `user32.dll` and `kernel32.dll` clipboard/global memory APIs directly via `procedure` variables, retrying `OpenClipboard` up to 5 times at 5ms intervals when another application holds the clipboard lock. Debug logs record operation type and byte length without logging clipboard text.
