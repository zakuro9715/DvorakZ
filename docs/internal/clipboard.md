# Clipboard Actions

Clipboard actions execute as ordered steps inside the remapping engine via the `keyboard.Clipboard` interface. The engine side is in [/keyboard/clipboard.go](/keyboard/clipboard.go).

## Actions and Slots

`clipboardSlots` keeps `ClipboardContent` snapshots keyed by slot ID (`""` when omitted).

- `clipboard`: Writes UTF-16 text (`CF_UNICODETEXT` on Windows) without altering line endings. Empty strings normalize to `clipboard-clear` during parsing and compilation.
- `clipboard-clear`: Empties the clipboard.
- `clipboard-save` / `clipboard-restore`: Restores are non-destructive; unsaved slots are no-ops; `ReleaseAll()` clears all saved slots.
- `clipboard-swap`: With 0 or 1 ID, reads the current clipboard, applies the slot snapshot (writing or clearing), and stores the previous content only if applying succeeds. If applying fails, it tries to write the previous content back. With 2 IDs, swaps the two slot entries in memory without touching the system clipboard.

Content without text is `ClipboardOther`. It cannot be saved, so restoring such a snapshot and swapping it in either direction are no-ops instead of clearing the clipboard.

## Execution

Clipboard calls can wait for other applications, so they must not run on the hook thread or while `SimulatedKeyboard.mu` is held.

- With `WithClipboardQueue`, a clipboard step queues a job and suspends the press like a `delay` step without a deadline. The job records its result, and the next `Tick` resumes the press. Other keys are processed in the meantime.
- Without a queue, steps run inline. The simulator and tests use this mode.

A clipboard error stops the macro and consumes the trigger key.

## Pending Restores

A `clipboard-save` step with a later `clipboard-restore` step for the same slot in the same plan takes a `clipboardLease`.

- While a slot is leased, `clipboard-save` keeps the existing snapshot, because the clipboard holds temporary content.
- A leased restore writes only when it returns the last lease of the slot.
- When a press is cancelled during a delay or a queued job, `finishRestores` moves its remaining delays and leased restores to a detached press, so the restore keeps its timing. After an error, the restore runs immediately.
- `ReleaseAll()` applies the snapshot of the oldest lease.

## Repeat Behavior

`runStepsFrom` executes `step.clipboard` only when `repeat` is `false`. Held auto-repeat presses skip clipboard steps while continuing to repeat any key steps in the same `multi-action`. If a clipboard step follows a key step, the plan does not repeat, because the keys would act on different clipboard content.

## Windows Backend

- `winClipboard` in [/internal/windows/clipboard_windows.go](/internal/windows/clipboard_windows.go) calls `user32.dll` and `kernel32.dll` clipboard/global memory APIs directly via `procedure` variables, retrying `OpenClipboard` for about 500ms when another application holds the clipboard lock. Debug logs record operation type and byte length without logging clipboard text.
- `clipboardWorker` in [/internal/windows/clipboard_worker_windows.go](/internal/windows/clipboard_worker_windows.go) runs the jobs on its own OS thread and posts `wmTimerCallback` after each one, so `Tick` runs on the hook thread. On exit, it waits up to 2 seconds for the final restore.
- Text is `Private` if its owner set `ExcludeClipboardContentFromMonitorProcessing`, or set `CanIncludeInClipboardHistory` or `CanUploadToCloudClipboard` to zero. Private text is written back with `ExcludeClipboardContentFromMonitorProcessing`, which excludes it from both history and cloud sync.
