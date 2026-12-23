# Application Layer

## Focus tracking

On Windows, [/internal/windows/foreground_windows.go](/internal/windows/foreground_windows.go)
registers a `SetWinEventHook` callback for `EVENT_SYSTEM_FOREGROUND`. The hook
runs out of context, so Windows delivers events through the message loop that
also serves the keyboard hook. The focused window is read once at startup.

The window is resolved to the executable path of its process. If this fails,
the error is written to the debug log and the application is treated as
unknown, which matches no `app` entry.

The hook is always installed because a config reload can add `app` entries.

## Layer selection

`SimulatedKeyboard.SetApplication` normalizes the path and looks up the full
path, then the file name. The result is stored in `layerStack.app`, which
overrides `layerStack.base`:

| Event | `app` | `base` |
| --- | --- | --- |
| Focus a configured application | its layer | unchanged |
| Focus another application | cleared | unchanged |
| `layer-switch` | cleared | selected layer |

Clearing `app` restores the previous base layer without saving it separately.
Toggled layers stay above both. Reporting the same path again has no effect,
so a manual switch survives moving between windows of one executable.

If the active layer changes, buffered layer taps are flushed as with other
layer changes. Focus is also tracked while remapping is paused.

`ReplaceConfig` updates `app` only when the layer configured for the focused
application changes, so unrelated reloads keep a manual switch.
