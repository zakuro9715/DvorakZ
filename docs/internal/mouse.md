# Mouse Buttons

DvorakZ models the five Windows mouse buttons (`mouseleft`, `mouseright`, `mousemiddle`, `mouseback`, `mouseforward`) as virtual-key values on `keys.Key` rather than a separate action type. This allows mouse buttons to share `remaps`, `def`, shifting `def-<key>`, `taps`, `tap-dance`, modifier chords, layer actions, and `ReleaseAll` with keyboard keys.

## Key Representation and Repeat Suppression

In [/keys/keys.go](/keys/keys.go), mouse buttons use Windows virtual-key constants (`VirtualKeyMouseLeft` through `VirtualKeyMouseForward`, `0x01`–`0x06` excluding `0x03`). Unlike keyboard virtual keys, they are omitted from `virtualKeyCodes` so `keys.New` does not interpret keyboard hook events as mouse buttons. `keys.IsMouse` checks `ScanCode == 0`, `!Extended`, and one of the five mouse virtual-key codes.

When a keyboard key remapped to a mouse button is held down, the OS emits keyboard auto-repeat events. In [/keyboard/output.go](/keyboard/output.go), `repeatKeys` skips keys where `keys.IsMouse(key)` is true so dragging keeps the button held without emitting repeated `down` events. Explicit tap actions (`send-keys`) use `runTapStep` and still repeat clicks while held.

## Windows Hook and Output

In [/internal/windows/mouse_windows.go](/internal/windows/mouse_windows.go):

- **Dynamic `WH_MOUSE_LL` hook**: Because `WH_MOUSE_LL` receives every `WM_MOUSEMOVE`, `mouseHookManager` installs the low-level mouse hook only when `usesMouseInput(cfg)` finds a mouse button in an input position (`Definition`, `ShiftedDefinitions`, `Remaps`, `Taps`, or `TapDances`). When configuration reloads change whether mouse input is needed, `watchUpdates` posts `wmSyncMouseHook` to install or uninstall the hook on the hook thread.
- **Event filtering**: `handleMouseHookEvent` forwards events with `code < 0`, `ExtraInfo == injectionMarker`, non-button messages such as `WM_MOUSEMOVE`, and unknown XButtons immediately via `CallNextHookEx`. Button events are dispatched through `SimulatedKeyboard.Handle`.
- **Output (`INPUT_MOUSE`)**: `output.Send` routes `keys.IsMouse` events to `sendMouse`, which sends `mouseEventInput` (`INPUT_MOUSE` + `MOUSEINPUT`) with `ExtraInfo = injectionMarker` (`MOUSEEVENTF_XDOWN`/`UP` with `XBUTTON1`/`XBUTTON2` in `MouseData` for back/forward). Both [/internal/windows/input_64_windows.go](/internal/windows/input_64_windows.go) and [/internal/windows/input_32_windows.go](/internal/windows/input_32_windows.go) verify the `INPUT` struct sizes (`40` and `28` bytes) at compile time.
