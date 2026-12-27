# Clipboard Actions

Clipboard actions execute as ordered steps inside the remapping engine via the `keyboard.Clipboard` interface. The engine side is in [/keyboard/clipboard.go](/keyboard/clipboard.go).

## Actions and Slots

`clipboardSlots` keeps `[]ClipboardItem` snapshots keyed by slot ID (`""` when omitted).

- `clipboard`: Writes UTF-16 text (`CF_UNICODETEXT` on Windows) without altering line endings. Empty strings normalize to `clipboard-clear` during parsing and compilation.
- `clipboard-clear`: Empties the clipboard.
- `clipboard-save` / `clipboard-restore`: Restores are non-destructive; unsaved slots are no-ops; `ReleaseAll()` clears all saved slots.
- `clipboard-swap`: With 0 or 1 ID, reads the current clipboard, applies the slot snapshot (writing or clearing), and stores the previous content only if applying succeeds. If applying fails with `ErrClipboardCleared`, it tries to write the previous content back. With 2 IDs, swaps the two slot entries in memory without touching the system clipboard.

A `ClipboardItem` holds the raw data of one clipboard format. The engine treats it as opaque, and an empty snapshot means an empty clipboard.

## Execution

Clipboard calls can wait for other applications, so they must not run on the hook thread or while `SimulatedKeyboard.mu` is held.

- With `WithClipboardQueue`, a clipboard step queues a job and suspends the press like a `delay` step without a deadline. The job records its result, and the next `Tick` resumes the press. Other keys are processed in the meantime.
- Only one job is queued at a time. `Tick` first resumes the press, which sends its keys up to the next delay, and then queues the next job. Clipboard steps of the resumed press run before waiting jobs of other presses. Thus, other presses do not change the clipboard before the keys that paste it are sent. The receiving application may still read the clipboard late, so macros need a delay before a restore.
- `ReleaseAll()` drops the waiting jobs and queues the final restore directly.
- Without a queue, steps run inline. The simulator and tests use this mode.

A clipboard error stops the macro and consumes the trigger key.

## Pending Restores

A `clipboard-save` step followed by a `clipboard-restore` step for the same slot takes a `clipboardLease`, unless the slot is saved again first. The last such restore returns the lease on success.

- While a press has a lease, the clipboard holds temporary content. The lease keeps the user's content in `userContent`, independent of the slot. Overlapping macros share it, for any slot.
- Steps of other presses act on `userContent` instead of the clipboard, so the pending restore applies their result. They also write to the clipboard if they send keys afterwards, because the keys may paste it.
- Steps of a press with its own lease write to the clipboard, because its content is temporary.
- The final restore writes only if no other press has a lease, or if the press sends keys afterwards.
- `clipboardSlots.written` is the `Clipboard.Sequence` after the last write. If the current sequence differs, something else changed the clipboard, such as `C-c`. A `clipboard-save` without a lease then reads the clipboard.
- A copy by the user and one by the keys of a macro look the same, so the first attempt to restore ignores such changes.
- `finishRestores` moves the leases of a cancelled or failed press to a scheduled clipboard restore task. After a cancelled delay, the restores keep their timing. After an error, they run on the next `Tick` and then every second until they succeed. A failed restore is dropped once something else changes the clipboard, so it does not replace newly copied content. Retries pass the expected sequence to `Clipboard.Write`, which compares it after opening the clipboard, because opening can wait for the application that copies.
- A press that waits for a clipboard job is not cancelled by the next key. `releaseSuppressedPress` only restores its suppressed modifiers, and they are suppressed again when its keys are sent.
- `ReleaseAll()` applies the content of the oldest lease and tries up to 4 times.

## Repeat Behavior

`runStepsFrom` executes `step.clipboard` only when `repeat` is `false`. Held auto-repeat presses skip clipboard steps while continuing to repeat any key steps in the same `multi-action`. If a clipboard step follows a key step, the plan does not repeat, because the keys would act on different clipboard content.

## Windows Backend

- `winClipboard` in [/internal/windows/clipboard_windows.go](/internal/windows/clipboard_windows.go) calls `user32.dll` and `kernel32.dll` clipboard/global memory APIs directly via `procedure` variables, retrying `OpenClipboard` for about 500ms when another application holds the clipboard lock. Debug logs record operation type and byte length without logging clipboard content.
- `clipboardWorker` in [/internal/windows/clipboard_worker_windows.go](/internal/windows/clipboard_worker_windows.go) runs the jobs on its own OS thread and posts `wmTimerCallback` after each one, so `Tick` runs on the hook thread. On exit, it waits up to 3 seconds for the final restore.
- `Read` copies every format stored in global memory, such as text, `CF_DIB`, `CF_HDROP`, and registered formats like HTML and PNG. This includes the formats that exclude content from clipboard history and cloud sync.
- `Read` skips GDI handles and owner-managed formats. Windows synthesizes `CF_DIB` for `CF_BITMAP`, so images are still saved. It also skips the OLE formats `DataObject` and `Ole Private Data`, which refer to a live object of the source application.
- `Read` skips formats that the source application fails to provide. It fails if only privacy or descriptor formats remain, such as `CF_LOCALE` or `FileGroupDescriptorW`, so a macro does not overwrite content that it cannot restore.
- `Write` publishes all formats or, on failure, none. Without items, it clears the clipboard.
