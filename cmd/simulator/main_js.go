//go:build js && wasm

// Command simulator exposes the DvorakZ keyboard engine to WebAssembly.
package main

import (
	"encoding/json"
	"maps"
	"sync"
	"syscall/js"

	"github.com/zakuro9715/DvorakZ/config/formats"
	"github.com/zakuro9715/DvorakZ/internal/simulator"
	"github.com/zakuro9715/DvorakZ/internal/simulator/ui"
	"github.com/zakuro9715/DvorakZ/keyboard"
)

type textBufferSnapshot struct {
	Text     string `json:"text"`
	Cursor   int    `json:"cursor"`
	CapsLock bool   `json:"capsLock"`
}

type wasmUpdate struct {
	simulator.Update
	TextBuffer textBufferSnapshot `json:"textBuffer"`
}

type wasmConfigResult struct {
	OK          bool                   `json:"ok"`
	Error       string                 `json:"error,omitempty"`
	Diagnostics []simulator.Diagnostic `json:"diagnostics,omitempty"`
	Update      *wasmUpdate            `json:"update,omitempty"`
}

type keyboardLayoutData struct {
	MainRows [][]ui.KeySpec `json:"mainRows"`
	NavRows  [][]ui.KeySpec `json:"navRows"`
}

type wasmSession struct {
	session       *simulator.Session
	mu            sync.Mutex
	textBuf       ui.TextBuffer
	outputPressed map[string]bool
	layout        ui.KeyboardLayout
}

func newWasmSession() *wasmSession {
	session := simulator.NewSession()
	session.SetPreviewKeys(ui.AllPreviewKeys())
	return &wasmSession{
		session:       session,
		outputPressed: make(map[string]bool),
	}
}

func (w *wasmSession) textBufferSnapshotLocked() textBufferSnapshot {
	return textBufferSnapshot{
		Text:     w.textBuf.Text(),
		Cursor:   w.textBuf.CursorUTF16(),
		CapsLock: w.textBuf.CapsLock(),
	}
}

func (w *wasmSession) textBufferSnapshot() textBufferSnapshot {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.textBufferSnapshotLocked()
}

func (w *wasmSession) applyUpdate(update simulator.Update) wasmUpdate {
	w.mu.Lock()
	defer w.mu.Unlock()

	replayOutput := maps.Clone(w.outputPressed)
	if replayOutput == nil {
		replayOutput = make(map[string]bool)
	}
	w.outputPressed = make(map[string]bool, len(update.OutputPressed))
	for _, key := range update.OutputPressed {
		w.outputPressed[key] = true
	}
	for _, ev := range update.Events {
		w.textBuf.ApplyOutputEvent(ev, replayOutput, w.layout)
	}
	return wasmUpdate{
		Update:     update,
		TextBuffer: w.textBufferSnapshotLocked(),
	}
}

func (w *wasmSession) clearText() textBufferSnapshot {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.textBuf.Clear()
	return w.textBufferSnapshotLocked()
}

func main() {
	ws := newWasmSession()

	bridge := js.ValueOf(map[string]any{
		"keyboardLayout": js.FuncOf(func(_ js.Value, _ []js.Value) any {
			return mustJSON(keyboardLayoutData{
				MainRows: ui.MainKeyboardRows(),
				NavRows:  ui.NavKeyboardRows(),
			})
		}),
		"loadConfig": js.FuncOf(func(_ js.Value, args []js.Value) any {
			source := ""
			if len(args) > 0 && args[0].Type() == js.TypeString {
				source = args[0].String()
			}
			format := formats.DVK
			if len(args) > 1 && args[1].Type() == js.TypeString {
				format = formats.Format(args[1].String())
			}
			res := ws.session.LoadConfigAs("", format, source)
			out := wasmConfigResult{
				OK:          res.OK,
				Error:       res.Error,
				Diagnostics: res.Diagnostics,
			}
			if res.Update != nil {
				u := ws.applyUpdate(*res.Update)
				out.Update = &u
			}
			return mustJSON(out)
		}),
		"handleKey": js.FuncOf(func(_ js.Value, args []js.Value) any {
			if len(args) < 2 {
				return errorJSON("handleKey requires (keyName, pressed)")
			}
			kind := keyboard.Release
			if args[1].Bool() {
				kind = keyboard.Press
			}
			update, err := ws.session.HandleKey(args[0].String(), kind)
			if err != nil {
				return errorJSON(err.Error())
			}
			return mustJSON(ws.applyUpdate(update))
		}),
		"releaseAll": js.FuncOf(func(_ js.Value, _ []js.Value) any {
			return mustJSON(ws.applyUpdate(ws.session.ReleaseAll()))
		}),
		"reset": js.FuncOf(func(_ js.Value, _ []js.Value) any {
			return mustJSON(ws.applyUpdate(ws.session.Reset()))
		}),
		"snapshot": js.FuncOf(func(_ js.Value, _ []js.Value) any {
			return mustJSON(wasmUpdate{
				Update:     ws.session.Snapshot(),
				TextBuffer: ws.textBufferSnapshot(),
			})
		}),
		"clearText": js.FuncOf(func(_ js.Value, _ []js.Value) any {
			return mustJSON(ws.clearText())
		}),
		"setOnUpdate": js.FuncOf(func(_ js.Value, args []js.Value) any {
			if len(args) > 0 && args[0].Type() == js.TypeFunction {
				cb := args[0]
				ws.session.SetOnUpdate(func() {
					cb.Invoke(mustJSON(ws.applyUpdate(ws.session.Drain())))
				})
			} else {
				ws.session.SetOnUpdate(nil)
			}
			return nil
		}),
	})

	js.Global().Set("__dvorakzSimulator", bridge)
	if ready := js.Global().Get("__dvorakzSimulatorReady"); ready.Type() == js.TypeFunction {
		ready.Invoke()
	}

	select {}
}

func mustJSON(v any) string {
	data, err := json.Marshal(v)
	if err != nil {
		return errorJSON(err.Error())
	}
	return string(data)
}

func errorJSON(message string) string {
	data, _ := json.Marshal(struct {
		Error string `json:"error"`
	}{Error: message})
	return string(data)
}
