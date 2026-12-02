//go:build darwin

package macos

import (
	"reflect"
	"testing"

	"github.com/zakuro9715/DvorakZ/internal/config"
	"github.com/zakuro9715/DvorakZ/internal/config/parser"
	"github.com/zakuro9715/DvorakZ/internal/keys"
)

func key(t *testing.T, name string) keys.Key {
	t.Helper()
	result, ok := keys.Lookup(name)
	if !ok {
		t.Fatalf("unknown test key %q", name)
	}
	return result
}

func TestNativeKeyNames(t *testing.T) {
	r := newRemapper(config.Config{}, nil)
	for code, name := range names {
		key(t, name)
		if code == mediaBase+19 || code == mediaBase+20 {
			continue
		}
		if got, ok := r.Resolve(key(t, name)); !ok || got.Native != code {
			t.Errorf("%s maps to %d, want %d", name, got.Native, code)
		}
	}
}

func TestRemapper(t *testing.T) {
	type event struct {
		code       int
		up, repeat bool
	}
	var got []event
	cfg := parseConfig(t, `[global.remaps]
a="b"
s="b"
volumeup="a"`)
	r := newRemapper(cfg, func(code int, up, repeat bool) error {
		got = append(got, event{code, up, repeat})
		return nil
	})

	// Hold two sources for the same output and reload before releasing them.
	r.handle(0, false, false) // A
	r.handle(1, false, false) // S
	r.handle(1, false, true)  // S repeat
	r.keyboard.ReplaceConfig(parseConfig(t, `[global.remaps]
a="volumeup"`))
	r.handle(0, true, false) // A
	r.handle(1, true, false) // S

	// A fresh press uses the new volume mapping. Shutdown releases it.
	r.handle(0, false, false) // A
	if err := r.keyboard.ReleaseAll(); err != nil {
		t.Fatal(err)
	}
	want := []event{{11, false, false}, {11, false, true}, {11, true, false}, {mediaBase, false, false}, {mediaBase, true, false}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("events = %+v, want %+v", got, want)
	}
}

func TestActions(t *testing.T) {
	cfg := parseConfig(t, `[global.remaps]
a="@ignore"
s="@copy"
d="@unsupported"
[global.actions]
ignore={noop=[]}
copy={send-keys="lmet c"}
unsupported={send-keys="c f24"}`)
	var got []int
	r := newRemapper(cfg, func(code int, up, _ bool) error {
		if up {
			code = -code
		}
		got = append(got, code)

		return nil
	})

	// Consume a disabled key and emit a Command+C chord for S.
	if !r.handle(0, false, false) || !r.handle(0, true, false) ||
		!r.handle(1, false, false) || !r.handle(1, true, false) {
		t.Fatal("expected configured actions to consume the source")
	}
	// Pass through D and emit nothing for its unsupported sequence.
	if r.handle(2, false, false) || r.handle(2, true, false) {
		t.Fatal("expected unsupported sequence to pass through")
	}
	if want := []int{55, 8, -8, -55}; !reflect.DeepEqual(got, want) {
		t.Fatalf("events = %v, want %v", got, want)
	}
}

func TestModifierFlags(t *testing.T) {
	cfg := parseConfig(t, `[global.remaps]
lctl="rmet"`)
	r := newRemapper(cfg, func(int, bool, bool) error {
		return nil
	})
	const ctrl, command = 1 << 18, 1 << 20

	// Hold both Controls with only Left Control mapped to Right Command.
	r.handle(59, false, false) // Left Control
	r.handle(62, false, false) // Right Control
	input := ctrl | modifierSide(59) | modifierSide(62)
	want := ctrl | command | modifierSide(62) | modifierSide(54)
	if got := r.outputFlags(input, false, false); got != want {
		t.Fatalf("flags = %#x, want %#x", got, want)
	}

	// Releasing Left Control also releases the synthetic Right Command.
	r.handle(59, true, false) // Left Control
	want = ctrl | modifierSide(62)
	if got := r.outputFlags(want, false, false); got != want {
		t.Fatalf("flags after release = %#x, want %#x", got, want)
	}
}

func TestMediaKey(t *testing.T) {
	// Decode volume up (native code zero), media repeat, and track release.
	for _, test := range []struct {
		data           uint32
		code           int
		up, repeat, ok bool
	}{
		{0x00000a00, mediaBase, false, false, true},      // Volume Up
		{0x00100a01, mediaBase + 16, false, true, true},  // Play/Pause
		{0x00140b00, mediaBase + 20, true, false, true},  // Rewind
		{0x00020a00, mediaBase + 2, false, false, false}, // Brightness Up
		{0x00000000, mediaBase, false, false, false},     // Invalid transition
	} {
		code, up, repeat, ok := mediaKey(test.data)
		if code != test.code || up != test.up || repeat != test.repeat || ok != test.ok {
			t.Errorf("payload %#x decoded to (%d, %v, %v, %v)", test.data, code, up, repeat, ok)
		}
	}
}

func parseConfig(t *testing.T, text string) config.Config {
	t.Helper()
	cfg, err := parser.Parse([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func TestMediaAliasesReleaseIndependently(t *testing.T) {
	cfg := parseConfig(t, `[global.remaps]
medianext = "b"`)
	var releases []bool
	r := newRemapper(cfg, func(_ int, up, _ bool) error {
		releases = append(releases, up)
		return nil
	})

	// Both native Next Track codes hold B until the last physical release.
	for _, code := range []int{mediaBase + 17, mediaBase + 19} {
		if !r.handle(code, false, false) {
			t.Fatalf("press %d passed through", code)
		}
	}
	r.keyboard.ReplaceConfig(config.Config{})
	for _, code := range []int{mediaBase + 17, mediaBase + 19} {
		if !r.handle(code, true, false) {
			t.Fatalf("release %d passed through", code)
		}
	}
	if !reflect.DeepEqual(releases, []bool{false, true}) {
		t.Errorf("output key-up flags = %v, want [false true]", releases)
	}
}
