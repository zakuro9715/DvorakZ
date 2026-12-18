package tests

import (
	"embed"
	"testing"
	"testing/fstest"

	"github.com/zakuro9715/DvorakZ/testing/behavior"
)

//go:embed *.toml
var fixtures embed.FS

func TestBehavior(t *testing.T) {
	if err := behavior.Run(t, fixtures); err != nil {
		t.Fatal(err)
	}
}

func BenchmarkBehavior(b *testing.B) {
	if err := behavior.Bench(b, fixtures); err != nil {
		b.Fatal(err)
	}
}

func TestExitWhileFlushingMultiTap(t *testing.T) {
	const taps = `
"a a" = "exit"
"a a b c" = "d"
`
	const base = `
[meta]
default = "base"
[base.taps]
`
	if err := behavior.Run(t, fstest.MapFS{
		"global-remap.toml": {Data: []byte("[global.taps]\n" + taps + `
[global.remaps]
x = "exit"
# Input:
# a a x
# Output:
# exit
`)},
		"global-mismatch.toml": {Data: []byte("[global.taps]\n" + taps + `
# Input:
# a a b x
# Output:
# exit
`)},
		"replay-mismatch.toml": {Data: []byte(`
[global.taps]
"a b b c d" = "e"
"b b" = "exit"
"b b y" = "z"
# Input:
# a b b c x
# Output:
# a exit
`)},
		"layer-remap.toml": {Data: []byte(base + taps + `
[base.remaps]
x = "exit"
# Input:
# a a x
# Output:
# exit
`)},
		"layer-mismatch.toml": {Data: []byte(base + taps + `
# Input:
# a a x
# Output:
# exit
`)},
		"global-tap.toml": {Data: []byte(base + taps + `
[global.taps]
"x x" = "exit"
# Input:
# a a x x
# Output:
# exit
`)},
		"repeat.toml": {Data: []byte("[global.taps]\n" + taps + `
# Input:
# a a:down a:down
# Output:
# exit
`)},
	}); err != nil {
		t.Fatal(err)
	}
}
