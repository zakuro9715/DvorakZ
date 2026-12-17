# Pause and Resume

The remapping engine stores the pause state under the keyboard mutex.
`pause` and `resume` update that state as ordered action steps. The executor
continues the current sequence, and scheduled callbacks continue through
the same timer and release paths. Held synthetic keys, suppressed modifiers,
and temporary layers retain their usual lifetimes.

While paused, the engine consumes repeats of already remapped presses and
looks up standalone control actions for new presses in global remaps using
physical modifiers. The resolver walks candidates in the usual chord order
and skips ordinary bindings. Config replacement updates the bindings used to
resume without clearing the pause state. Passthrough presses stay recorded
through release, even if remapping resumes in between.

A standalone exit binding still uses the usual
[/docs/internal/exit.md](/docs/internal/exit.md) shutdown flow.
