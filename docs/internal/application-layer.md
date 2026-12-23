# Application Layer

## Focus tracking

On Windows, [/internal/windows/foreground_windows.go](/internal/windows/foreground_windows.go)
registers a `SetWinEventHook` callback for `EVENT_SYSTEM_FOREGROUND`. The hook
runs out of context, so Windows delivers events through the message loop that
also serves the keyboard hook. The focused window is read once at startup.

The window is resolved to the executable path of its process. If this fails,
the error is written to the debug log and the application is treated as
unknown, which matches no `exe` condition. The window class is read from the
focused top-level window and logged with the path when debug output is enabled.

UWP applications are shown in a frame window owned by `ApplicationFrameHost.exe`.
For these frames, the process that owns the `Windows.UI.Core.CoreWindow` child
is used instead. The child can be attached after the focus event, for example
while the application starts, so the lookup is repeated every 100 ms for up to
five seconds. Each retry is posted to the hook thread, and a new focus event
replaces pending retries. Until the child appears, the host's path is used.

The hook is always installed because a config reload can add `app` entries.

## Layer selection

`SimulatedKeyboard.SetApplication` normalizes the path and class, then looks up
these conditions in order: path and class, file name and class, path, file name,
class. The layer of the first match is stored in `layerStack.app`, which overrides
`layerStack.base`:

| Event | `app` | `base` |
| --- | --- | --- |
| Focus a configured application | its layer | unchanged |
| Focus another application | cleared | unchanged |
| `layer-switch` | cleared | selected layer |

Clearing `app` restores the previous base layer without saving it separately.
Toggled layers stay above both. Focus changes within one executable
have no effect while the same condition matches, so a manual switch survives
opening a dialog.

If the active layer changes, buffered layer taps are flushed as with other
layer changes. Focus is also tracked while remapping is paused.

`ReplaceConfig` updates `app` only when the layer configured for the focused
application changes, so unrelated reloads keep a manual switch.
