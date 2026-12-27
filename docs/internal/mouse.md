# Mouse Buttons and Wheel

DvorakZ models the five Windows mouse buttons (`mouseleft`, `mouseright`, `mousemiddle`, `mouseback`, `mouseforward`) and four wheel directions (`wheelup`, `wheeldown`, `wheelleft`, `wheelright`) as `keys.Key` values, alongside a dedicated `wheel` action for custom scroll amounts.

## Key Representation and Repeat Behavior

In [/keys/keys.go](/keys/keys.go):

- **Buttons** use Windows virtual-key constants (`VirtualKeyMouseLeft` through `VirtualKeyMouseForward`, `0x01`–`0x06` excluding `0x03`). They are omitted from `virtualKeyCodes` so `keys.New` does not interpret keyboard hook events as mouse buttons.
- **Wheel directions** use the `WheelDirection` (`uint8`) field (`WheelUp`, `WheelDown`, `WheelLeft`, `WheelRight`) on `keys.Key`, since Windows defines no virtual-key codes for wheel events. `keys.IsWheel` identifies wheel keys and `keys.IsMouse` matches both mouse buttons and wheel directions.

When a keyboard key remapped to a mouse key is held down, the OS emits keyboard auto-repeat events. In [/keyboard/output.go](/keyboard/output.go), `repeatKeys` skips mouse buttons (`keys.IsMouse(key) && !keys.IsWheel(key)`) so dragging keeps the button held without emitting repeated `down` events, while wheel keys continue repeating for smooth held scrolling.

## Custom Wheel Amounts (`wheel` Action)

The `wheel` action (`config.WheelAction` in [/config/config.go](/config/config.go)) stores a wheel direction key and a `WheelDelta` in Windows wheel units (`1` notch = `config.DefaultWheelDelta = 120`, supporting sub-notch positive values down to `1`). At runtime, `keyboard.Event.Delta` carries this value through `Output.Send`, and `runWheelStep` in [/keyboard/steps.go](/keyboard/steps.go) suppresses active physical modifiers before emitting the scroll event on both initial press and repeat.

## Windows Hook and Output

In [/internal/windows/mouse_windows.go](/internal/windows/mouse_windows.go):

- **Dynamic `WH_MOUSE_LL` hook**: Because `WH_MOUSE_LL` receives every `WM_MOUSEMOVE`, `mouseHookManager` installs the low-level mouse hook only when `usesMouseInput(cfg)` finds a mouse button or wheel key in an input position (`Definition`, `ShiftedDefinitions`, `Remaps`, `Taps`, or `TapDances`). On every configuration reload, `watchUpdates` posts `wmSyncMouseHook` to install or uninstall the hook on the hook thread as needed. If an install fails on reload, `syncOrRetry` reports it once to standard error and retries every second until it succeeds or the hook is no longer needed. If a mouse button is still held, `sync` keeps the hook so the release reaches `SimulatedKeyboard`; the hook callback posts `wmSyncMouseHook` again once no mouse press remains.
- **Event filtering and wheel impulses**: `handleMouseHookEvent` forwards events with `code < 0`, `ExtraInfo == injectionMarker`, non-button/non-wheel messages such as `WM_MOUSEMOVE`, zero-delta wheel messages, and unknown XButtons immediately via `CallNextHookEx`. Button events are dispatched as `Press` or `Release`. `WM_MOUSEWHEEL` and `WM_MOUSEHWHEEL` messages have no separate release event, so each notch is dispatched as `Press` followed by `Release`. `wheelNotches` counts a notch as soon as it starts and consumes the rest of its 120 units, so high-resolution input triggers a binding once per notch; a change of direction or of the resolved binding (modifiers, layer, pause, or configuration) starts a new notch. If the first `Press` returns `PassThrough`, the original message is forwarded untouched and the count is reset, so unmapped smooth/high-resolution scrolling passes through unchanged.
- **Output (`INPUT_MOUSE`)**: `output.Send` routes `keys.IsMouse` events to `sendMouse`, which sends `mouseEventInput` (`INPUT_MOUSE` + `MOUSEINPUT`) with `ExtraInfo = injectionMarker`. Windows applies the primary button setting to injected buttons, so `physicalMouseButton` exchanges left and right when `SM_SWAPBUTTON` is set to keep `mouseleft` the primary button. Wheel `Release` events are no-ops, while `Press` emits `MOUSEEVENTF_WHEEL` or `MOUSEEVENTF_HWHEEL` using `event.Delta` (defaulting `0` to `120`). Both [/internal/windows/input_64_windows.go](/internal/windows/input_64_windows.go) and [/internal/windows/input_32_windows.go](/internal/windows/input_32_windows.go) verify the `INPUT` struct sizes (`40` and `28` bytes) at compile time.
