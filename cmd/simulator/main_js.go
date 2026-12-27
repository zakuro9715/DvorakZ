//go:build js && wasm

// Command simulator exposes the DvorakZ keyboard engine to WebAssembly.
package main

import (
	"encoding/json"
	"syscall/js"

	"github.com/zakuro9715/DvorakZ/config/formats"
	"github.com/zakuro9715/DvorakZ/internal/simulator"
	"github.com/zakuro9715/DvorakZ/keyboard"
)

func main() {
	session := simulator.NewSession()

	bridge := js.ValueOf(map[string]any{
		"setPreviewKeys": js.FuncOf(func(_ js.Value, args []js.Value) any {
			var names []string
			if len(args) > 0 && args[0].Type() == js.TypeString {
				_ = json.Unmarshal([]byte(args[0].String()), &names)
			}
			return mustJSON(session.SetPreviewKeys(names))
		}),
		"loadConfig": js.FuncOf(func(_ js.Value, args []js.Value) any {
			source := ""
			if len(args) > 0 && args[0].Type() == js.TypeString {
				source = args[0].String()
			}
			format := formats.TOML
			if len(args) > 1 && args[1].Type() == js.TypeString {
				format = formats.Format(args[1].String())
			}
			return mustJSON(session.LoadConfigAs("", format, source))
		}),
		"handleKey": js.FuncOf(func(_ js.Value, args []js.Value) any {
			if len(args) < 2 {
				return errorJSON("handleKey requires (keyName, pressed)")
			}
			kind := keyboard.Release
			if args[1].Bool() {
				kind = keyboard.Press
			}
			update, err := session.HandleKey(args[0].String(), kind)
			if err != nil {
				return errorJSON(err.Error())
			}
			return mustJSON(update)
		}),
		"releaseAll": js.FuncOf(func(_ js.Value, _ []js.Value) any {
			return mustJSON(session.ReleaseAll())
		}),
		"reset": js.FuncOf(func(_ js.Value, _ []js.Value) any {
			return mustJSON(session.Reset())
		}),
		"snapshot": js.FuncOf(func(_ js.Value, _ []js.Value) any {
			return mustJSON(session.Snapshot())
		}),
		"setOnUpdate": js.FuncOf(func(_ js.Value, args []js.Value) any {
			if len(args) > 0 && args[0].Type() == js.TypeFunction {
				cb := args[0]
				session.SetOnUpdate(func() {
					cb.Invoke(mustJSON(session.Drain()))
				})
			} else {
				session.SetOnUpdate(nil)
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
