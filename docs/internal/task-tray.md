# Windows Notification Area

The Windows backend creates a hidden top-level window on a dedicated OS
thread. The window receives notification area clicks and the Explorer
`TaskbarCreated` broadcast. The latter triggers icon registration again.

The menu reads the pause state from the keyboard engine each time it opens
and shows **Running** while remapping is enabled or **Paused** while
remapping is paused.
Pause and resume update the same state as the configured keyboard actions.
Exit signals the engine's existing shutdown channel.

The tray owns its window, icon registration, and popup menus. The keyboard
hook and delayed output keep their own message loop while the menu is open.
Shutdown posts a message to the tray window to dismiss any open menu and
remove the icon. If tray startup fails, the keyboard hook can still run.
