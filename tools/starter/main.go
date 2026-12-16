//go:build js && wasm

// Command starter runs the same Go renderer as Studio, inside a web worker.
package main

import (
	"context"
	"encoding/json"
	"syscall/js"

	"github.com/drblury/hatch/internal/studio"
)

func render(_ js.Value, args []js.Value) any {
	var modules []studio.SourceModule
	if len(args) != 2 || json.Unmarshal([]byte(args[1].String()), &modules) != nil || len(modules) == 0 {
		return map[string]any{"issue": "This copy of the builder is incomplete. Use local Studio."}
	}
	plan, src, err := studio.Source(context.Background(), []byte(args[0].String()), modules)
	if err != nil {
		return map[string]any{"issue": err.Error()}
	}
	buf := js.Global().Get("Uint8Array").New(len(src))
	js.CopyBytesToJS(buf, src)
	return map[string]any{"plan": plan, "archive": buf}
}

func main() {
	js.Global().Set("hatchRender", js.FuncOf(render))
	select {}
}
