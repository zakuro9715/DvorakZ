# Application Layer

## Focus tracking

On Windows, [/internal/windows/foreground_windows.go](/internal/windows/foreground_windows.go)
registers a `SetWinEventHook` callback for `EVENT_SYSTEM_FOREGROUND`. The hook
runs out of context, so Windows delivers events through the message loop that
also serves the keyboard hook. An event only signals a change: the current window
is always read with `GetForegroundWindow`, because a key press synchronizes the
window before handling the key and queued events may be older. An event can also
arrive before its window gets the focus, for example when a UWP application starts,
so the current window is read again every 100 ms for five seconds after each event. While no window has
the focus, which happens briefly during activation, the last window is kept.
If the hook cannot be installed, the error is written to the debug log and the window
is read only on key presses.
The last window is also kept while the task switcher (Alt+Tab) has the focus, so
switching between windows of one entry keeps a manual layer. The switcher is
recognized by its window class, which depends on the Windows version.

The window is resolved to the executable path of its process. If this fails,
the error is written to the debug log and the application is treated as
unknown, which matches no `exe` condition of an entry but every one in `not`, so
that an excluded application never gets the layer. The window class is read from the
focused top-level window and logged with the path when debug output is enabled.

UWP applications are shown in a frame window owned by `ApplicationFrameHost.exe`.
For these frames, the process that owns the `Windows.UI.Core.CoreWindow` child
is used instead. The child can be attached after the focus event, for example
while the application starts, so the lookup is repeated every 100 ms for up to
five seconds, and after that on each key event. Each retry is posted to the hook thread, and a new focus event
replaces pending retries. Until the child appears, the
application is treated as unknown and `config.Window.Pending` is set (see
[Starting applications](#starting-applications)). The lookup is also repeated if the
process of the child cannot be identified. After five seconds `Overdue` is also set, so
leaving a frame that never gets a child counts as leaving another application.

A second hook for `EVENT_OBJECT_NAMECHANGE` follows the title. These events are
frequent, so the hook covers only the thread of the focused window and is
replaced on every focus change. For a `ConsoleWindowClass` window, Windows reports
the attached process instead of the window owner, so the hook covers all threads
and the callback ignores other windows. If it cannot be installed, the title is still
read on focus changes. Each key event also compares the title before the key is
handled, because the notification may still be queued. `InternalGetWindowText` reads the title without sending
a message, so an unresponsive window cannot block the hook thread. Titles are
limited to 1,024 UTF-16 code units.

The focus hook is always installed because a config reload can add `app` entries.

## Layer selection

The parser turns each executable of an entry into one alternative in `config.App.Any`.
`compileApps` sorts the alternatives of all entries together, but those of one entry share
a `compiledApp`, so moving between them does not count as leaving the entry.

`SimulatedKeyboard.SetApplication` uses the first matching entry. `compileApps` ([/keyboard/apps.go](/keyboard/apps.go))
compiles every condition to a regular expression—quoting literal conditions
(`regex = false`) and anchoring literal `exe` and `class` conditions—and sorts the
entries by the number of conditions, then by title, exe, and class. Exact conditions precede regular expressions for exe and class, and
a full path precedes a file name. Equal entries keep their configuration order. The
parser resolves the default flags of each condition. An entry whose `not`
matches is skipped, so the search continues with less specific entries.
An entry with only `not` has no conditions, so it sorts last and matches any
window that `not` does not match. When no window has the focus, no entry matches. The layer of the entry is stored in
`layerStack.app`, which overrides `layerStack.base`:

| Event | `app` | `base` |
| --- | --- | --- |
| Focus a configured application | its layer | unchanged |
| Focus another application | cleared | unchanged |
| `layer-switch` | cleared | selected layer |
| `layer-switch` pressed before the focus change | unchanged | selected layer |

Clearing `app` restores the previous base layer without saving it separately.
A buffered tap or an action with a delay can run `layer-switch` after the focus
changed. `layerStack.seq` counts selections of `app`, and each key press
remembers its value, so such a switch does not clear a layer that was selected later.
Toggled layers stay above both. Focus and title changes have no
effect while the same entry matches, so a manual switch survives moving between
the windows and applications of one entry.

If the active layer changes, all buffered taps are flushed first, so keys pressed
before the focus change are resolved in the previous layer. Focus is also tracked while remapping is paused.

`ReplaceConfig` updates `app` only when the layer configured for the focused
application changes or the manually selected layer no longer exists, so unrelated
reloads keep a manual switch. Removing a base layer that `app` hides does not
select `app` again, so switches that are still delayed take effect.

### Starting applications

A pending window does not change `app`. Instead, `layerStack.starting` hides it and
holds the layer of the entry that matches without the executable, if any. If that is the
entry of the last identified window, a manual switch is kept. When the
window is identified, `starting` is removed and the entry is compared with that of
the last identified window, as if the focus had moved there directly. Reloads and
layer switches pressed before the focus change therefore apply to `app` as usual.
A switch pressed in the pending window is recorded in `starting` and applied to `app`
only if `config.Window.Handle` shows that the same window was identified, or if the
next window matches the same entry. Otherwise, switches that are still delayed or
buffered when the focus leaves the pending window change only `base`.

An identified window that becomes pending again keeps its entry and layer until it is
identified again or loses the focus.

If the window is still not identified after the retries, `config.Window.Overdue` makes it the
last identified window, with the entry that matches without the executable. `starting` remains,
so switches pressed in the window still apply if it is identified later.
