# Simulator

## Overview

The simulator runs the DvorakZ configuration parser ([/config/parser](/config/parser)) and remapping engine ([/keyboard](/keyboard)) in both the browser (`js/wasm`) and the terminal (`dvorakz simulator`).

```mermaid
flowchart LR
    WebUI["VitePress / Vue 3 UI\n(/website/simulator)"] <-->|"JSON + onUpdate"| WASM["cmd/simulator\n(/cmd/simulator/main_js.go)"]
    CLI["internal/cli\n(dvorakz simulator)"] --> TUI["internal/simulator/tui\n(Bubble Tea v2 TUI)"]
    WASM --> Session["internal/simulator\n(/internal/simulator/session.go)"]
    TUI --> Session
    Session --> KB["keyboard.SimulatedKeyboard\n(/keyboard/simulated.go)"]
    Session --> Parser["config/parser\n(/config/parser/parser.go)"]
```

## Components

| Package / Directory | Role |
| --- | --- |
| [/internal/simulator](/internal/simulator) | Platform-independent simulation session managing config loading, physical/output key tracking, event logging, binding previews, and structured diagnostics without importing `syscall/js`, `internal/cli`, or Bubble Tea. |
| [/internal/simulator/tui](/internal/simulator/tui) | Cross-platform terminal UI built with Bubble Tea v2, Bubbles v2, and Lip Gloss v2, featuring `--config` loading, interactive `.toml` / `.dvk` / `.dvorakz` switching (`Config: <path>` button / `Ctrl+O`), layer/modifier status, clickable/latchable ANSI TKL virtual keyboard at the top, event log, and bottom-pinned output text preview & capture box. |
| [/cmd/simulator](/cmd/simulator) | `//go:build js && wasm` entrypoint registering `globalThis.__dvorakzSimulator` methods and invoking `__dvorakzSimulatorReady` before keeping the Go runtime alive. |
| [/website/build-wasm.mjs](/website/build-wasm.mjs) | Copies `wasm_exec.js` from `GOROOT` and builds `website/public/simulator/dvorakz.wasm`. |
| [/website/simulator](/website/simulator) | VitePress/Vue 3 frontend: singleton SSR-safe WASM loader, ANSI TKL virtual keyboard, output text preview, TOML / DVK editor with live diagnostics, and event log. |

## CLI Simulator (`dvorakz simulator`)

The terminal simulator reuses `internal/simulator.Session` through `internal/simulator/tui`.

[/internal/simulator/tui/keyboard_layout.go](/internal/simulator/tui/keyboard_layout.go)
maps terminal characters that differ from US QWERTY to physical key names and
records whether the character implies Shift. The TUI consults the selected map
before falling back to its regular terminal key decoder. When a terminal reports
individual key events, Shift is tracked through those events. With character-only
input, the decoder synthesizes a Shift tap around characters that require it. The same layout
definitions map output key positions to preview characters. The text cursor uses
UTF-8 byte offsets and moves across complete runes.

- **Declarative View & Input Modes**: `View()` enables alt-screen, cell-motion mouse tracking, and progressive keyboard enhancements (`ReportEventTypes`, plus `ReportAllKeysAsEscapeCodes` and `ReportAlternateKeys` while no dialog or editor needs text input). `ReportAlternateKeys` provides the US layout key at the pressed position, matching the scan codes used on Windows.
- **Adaptive Layout**: `planLayout` picks the tallest virtual keys (4, 3, or 1 rows) that leave room for the event log, and hides the log when even 1-row keys do not fit. Terminals too narrow for the smallest keyboard show a notice instead of wrapping its rows. The output preview shows at most 3 rows. `fitDialog` sizes the file picker and the editor to the remaining rows, including any error shown above them.
- **Always-On Input Capture**: Key presses are forwarded directly to the remapping engine without needing to focus a specific panel (`Ctrl+Q` or `Ctrl+C` exits). When the terminal confirms both enhancements in `KeyboardEnhancementsMsg` (Kitty Keyboard Protocol), press and release events—including standalone modifiers—are forwarded individually. On other terminals, `teaKeyToTapSteps` synthesizes a press/release tap sequence (wrapping any active modifiers), virtual keys flash briefly on press, and right-clicking keys on the virtual keyboard provides latchable hold testing. Held keys other than latched ones are released when a dialog opens or the terminal loses focus, because their real releases would not arrive.
- **Configuration Format**: The file extension selects the format. `--format` overrides it only for the initial file, so `formatFor` drops the override when another file is opened or saved to. `Save As` rejects a destination whose extension selects another format because the text is not converted.
- **Configuration Loading & Editing**: `Session.LoadConfigWithPath` preserves `--config` file paths so relative `include` directives and diagnostic locations match the edited file. Clicking `Edit` opens an in-TUI editor (`bubbles/v2/textarea`, applied via `Apply` or `Ctrl+S`), while `Open Editor` writes the active configuration to a temporary file and suspends the TUI to launch `$VISUAL` / `$EDITOR` (with platform fallbacks) via `tea.ExecProcess`. Known GUI editors (`isGUIEditor`) run alongside the TUI instead. If the externally edited configuration is invalid, it reopens in the in-TUI editor with the error. `importTempEdit` does the same for text that an editor saved after its command had returned, before saving, quitting, or opening another file. Both paths validate and reload changes immediately without touching the original file, and enable a `Save` button to overwrite the original file (or `Save As` to write to a chosen file path, asking before it overwrites another existing file and rejecting a location where relative `include` paths do not resolve) once satisfied. Quitting or opening another configuration while unsaved changes exist prompts a warning to save, discard, or cancel.

## Concurrency and Delayed Actions

`SimulatedKeyboard` invokes `Output.Send` synchronously while holding its internal mutex (`k.mu`). To prevent deadlocks:

1. `Session.mu` in [/internal/simulator/session.go](/internal/simulator/session.go) is strictly a leaf lock; `Session` never calls any `SimulatedKeyboard` method while holding `Session.mu`.
2. `Session.syncTimer` schedules at most one active timer from `kb.NextDeadline()`. When the timer fires, `Session.onTimer` runs `kb.Tick(now)`, checks exit, re-syncs the timer, and notifies `onUpdate` outside `Session.mu`. The events stay pending until the UI calls `Session.Drain` or handles more input, so they are always delivered in order.
3. Every `sessionOutput` and `onTimer` callback binds its originating `*keyboard.SimulatedKeyboard` pointer (and timer generation `timerSeq`) so stale callbacks from before `Reset()` or superseded schedules are ignored cleanly.

## Build and Development

- Build the WASM assets: `task build.wasm` (or `pnpm --dir website run build:wasm`).
- Generated files under `website/public/simulator/` (`dvorakz.wasm` and `wasm_exec.js`) are ignored by Git and Prettier.
- The website CI workflow ([/.github/workflows/website.yaml](/.github/workflows/website.yaml)) sets up Go via [/.github/actions/setup](/.github/actions/setup) so `pnpm build` compiles the WASM binary automatically during deployment.
