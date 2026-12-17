# Exit Action

The parser represents `exit` as a zero-argument action in
[/config/config.go](/config/config.go). The resolver compiles it as the final
step of a press plan and clears deferred layer changes. A preceding delay
resumes the plan through the same step executor.

When the exit step runs, the keyboard engine closes `ExitRequested()` while
holding its mutex. Further input and timer callbacks cannot start or resume
actions. The application owns shutdown and can wait for the notification from
any goroutine.

The Windows backend observes the notification in its configuration watcher and
posts `WM_QUIT` to the hook thread. The message loop returns successfully,
unhooks the keyboard, closes the timer dispatcher, and calls `ReleaseAll` to
cancel timers and release synthetic keys.

The test environment in [/testing/env](/testing/env) checks the notification
after each input event and simulated clock advance. It calls `ReleaseAll`,
sorts the final releases by canonical key name for deterministic fixtures, and
compares the shutdown state with the optional `exit` token in the expected
output.
