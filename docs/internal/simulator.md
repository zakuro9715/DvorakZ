# Website Simulator

## Overview

The website simulator runs the DvorakZ configuration parser ([/config/parser](/config/parser)) and remapping engine ([/keyboard](/keyboard)) directly in the browser using Go's `js/wasm` target.

```mermaid
flowchart LR
    UI["VitePress / Vue 3 UI\n(/website/simulator)"] <-->|"JSON + onUpdate"| WASM["cmd/simulator\n(/cmd/simulator/main_js.go)"]
    WASM --> Session["internal/simulator\n(/internal/simulator/session.go)"]
    Session --> KB["keyboard.SimulatedKeyboard\n(/keyboard/simulated.go)"]
    Session --> Parser["config/parser\n(/config/parser/parser.go)"]
```

## Components

| Package / Directory | Role |
| --- | --- |
| [/internal/simulator](/internal/simulator) | Platform-independent simulation session managing config loading, physical/output key tracking, event logging, binding previews, and structured diagnostics without importing `syscall/js` or `internal/cli`. |
| [/cmd/simulator](/cmd/simulator) | `//go:build js && wasm` entrypoint registering `globalThis.__dvorakzSimulator` methods and invoking `__dvorakzSimulatorReady` before keeping the Go runtime alive. |
| [/website/build-wasm.mjs](/website/build-wasm.mjs) | Copies `wasm_exec.js` from `GOROOT` and builds `website/public/simulator/dvorakz.wasm`. |
| [/website/simulator](/website/simulator) | VitePress/Vue 3 frontend: singleton SSR-safe WASM loader, ANSI TKL virtual keyboard, output text preview, TOML editor with live diagnostics, and event log. |

## Concurrency and Delayed Actions

`SimulatedKeyboard` invokes `Output.Send` synchronously while holding its internal mutex (`k.mu`). To prevent deadlocks:

1. `Session.mu` in [/internal/simulator/session.go](/internal/simulator/session.go) is strictly a leaf lock; `Session` never calls any `SimulatedKeyboard` method while holding `Session.mu`.
2. `Session.syncTimer` schedules at most one active timer from `kb.NextDeadline()`. When the timer fires, `Session.onTimer` runs `kb.Tick(now)`, checks exit, re-syncs the timer, and notifies `onUpdate` outside `Session.mu`.
3. Every `sessionOutput` and `onTimer` callback binds its originating `*keyboard.SimulatedKeyboard` pointer (and timer generation `timerSeq`) so stale callbacks from before `Reset()` or superseded schedules are ignored cleanly.

## Build and Development

- Build the WASM assets: `task build.wasm` (or `pnpm --dir website run build:wasm`).
- Generated files under `website/public/simulator/` (`dvorakz.wasm` and `wasm_exec.js`) are ignored by Git and Prettier.
- The website CI workflow ([/.github/workflows/website.yaml](/.github/workflows/website.yaml)) sets up Go via [/.github/actions/setup](/.github/actions/setup) so `pnpm build` compiles the WASM binary automatically during deployment.
