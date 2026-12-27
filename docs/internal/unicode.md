# Unicode Action

This document explains how the `unicode` action is parsed, executed, and sent to the operating system.

## Parsing ([/config/parser/actions.go](/config/parser/actions.go))

`buildUnicodeAction` joins the arguments of a TOML table or DVK command into one string stored in `Action.Text`.
`decodeCodePoint` converts an argument that consists only of `U+` and hexadecimal digits. Other arguments are used as written.

Empty text, invalid code points (including surrogates), and control characters are rejected. Applications handle injected control characters inconsistently, so Enter and Tab belong to `send-keys`.

## Execution ([/keyboard](/keyboard))

The action compiles to `actionStep{text: ...}`, and `runTextStep` emits one `Event{Text: ...}` per step.
The event has no press or release state, so `outputState` does not track it.

A text step counts as key output (`hasKeyOutput`) and behaves like a tap without modifiers:

- Modifiers consumed by the remap are released before the text and restored when the trigger is released.
- Modifiers held by an earlier `keys` step, and physical modifiers the remap did not match, stay held.
- Trigger repeats send the text again.

## Windows Output ([/internal/windows/hook_windows.go](/internal/windows/hook_windows.go))

`sendText` encodes the text as UTF-16 and creates a `KEYEVENTF_UNICODE` press and release for each code unit.
All events go to a single `SendInput` call, so other input cannot split a surrogate pair.
They carry `injectionMarker`, so the hook ignores them.

`SendInput` returning fewer events than requested is reported as an error.

## Simulator and Tests

- [/internal/simulator/session.go](/internal/simulator/session.go) logs text as an event of kind `text`, and the website inserts it into the output preview.
- The test DSL writes text output as `unicode:é`. See [/docs/testing.md](/docs/testing.md).
