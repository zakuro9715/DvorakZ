# Clipboard Actions

Clipboard actions execute as ordered steps inside the remapping engine via the `keyboard.Clipboard` interface. The engine side is in [/keyboard/clipboard.go](/keyboard/clipboard.go).

## Actions and Slots

`clipboardSlots` keeps `[]ClipboardItem` snapshots keyed by slot ID (`""` when omitted).

- `clipboard`: Writes UTF-16 text (`CF_UNICODETEXT` on Windows) without altering line endings. Empty strings normalize to `clipboard-clear` during parsing and compilation.
- `clipboard-clear`: Empties the clipboard.
- `clipboard-save` / `clipboard-restore`: Restores are non-destructive; unsaved slots are no-ops; `ReleaseAll()` clears all saved slots.
- `clipboard-swap`: With 0 or 1 ID, reads the current clipboard, applies the slot snapshot (writing or clearing), and stores the previous content only if applying succeeds. If applying fails, it tries to write the previous content back. With 2 IDs, swaps the two slot entries in memory without touching the system clipboard.

A `ClipboardItem` holds the raw data of one clipboard format. The engine treats it as opaque, and an empty snapshot means an empty clipboard.

## Execution

Clipboard calls can wait for other applications, so they must not run on the hook thread or while `SimulatedKeyboard.mu` is held.

- With `WithClipboardQueue`, a clipboard step queues a job and suspends the press like a `delay` step without a deadline. The job records its result, and the next `Tick` resumes the press. Other keys are processed in the meantime.
- Without a queue, steps run inline. The simulator and tests use this mode.

A clipboard error stops the macro and consumes the trigger key.

## Pending Restores

A `clipboard-save` step with a later `clipboard-restore` step for the same slot in the same plan takes a `clipboardLease`.

- While another press has a lease, the clipboard holds temporary content. `clipboard-save` then copies the content of the oldest lease instead of reading the clipboard, for any slot. A press that saves again under only its own lease reads the clipboard.
- A leased restore writes only if no other press has a lease. A lease is returned only on success.
- `finishRestores` moves the leases of a cancelled or failed press to a detached press. After a cancelled delay, the restores keep their timing. After an error, they run on the next `Tick` and then every second until they succeed.
- A press that waits for a clipboard job is not cancelled by the next key. `releaseSuppressedPress` only restores its suppressed modifiers, and they are suppressed again when its keys are sent.
- `ReleaseAll()` applies the content of the oldest lease.

## Repeat Behavior

`runStepsFrom` executes `step.clipboard` only when `repeat` is `false`. Held auto-repeat presses skip clipboard steps while continuing to repeat any key steps in the same `multi-action`. If a clipboard step follows a key step, the plan does not repeat, because the keys would act on different clipboard content.

## Windows Backend

- `winClipboard` in [/internal/windows/clipboard_windows.go](/internal/windows/clipboard_windows.go) calls `user32.dll` and `kernel32.dll` clipboard/global memory APIs directly via `procedure` variables, retrying `OpenClipboard` for about 500ms when another application holds the clipboard lock. Debug logs record operation type and byte length without logging clipboard content.
- `clipboardWorker` in [/internal/windows/clipboard_worker_windows.go](/internal/windows/clipboard_worker_windows.go) runs the jobs on its own OS thread and posts `wmTimerCallback` after each one, so `Tick` runs on the hook thread. On exit, it waits up to 2 seconds for the final restore.
- `Read` copies every format stored in global memory, such as text, `CF_DIB`, `CF_HDROP`, and registered formats like HTML and PNG. This includes the formats that exclude content from clipboard history and cloud sync.
- `Read` skips GDI handles and owner-managed formats. Windows synthesizes `CF_DIB` for `CF_BITMAP`, so images are still saved. It also skips the OLE formats `DataObject` and `Ole Private Data`, which refer to a live object of the source application.
- `Read` skips formats that the source application fails to provide. It fails if no format remains, so a macro does not overwrite content that it cannot restore.
- `Write` publishes all formats or, on failure, none.
