package examples

import (
	"testing"

	"github.com/zakuro9715/DvorakZ/testing/env"
)

func TestAllBehavior(t *testing.T) {
	input := `
# Layer remaps, direct global remaps, noop actions, send-keys actions, and layer-switch actions.
a b c d caps met x y z
# Switch to alternate, press keys, switch back to base via layer action, switch to symbols, and return to base.
2 a b 4 a 3 a b 1 a
`
	output := `
b c d ctrl alt
ctrl:down c v ctrl:up
ctrl:down c v ctrl:up
a b b , . b
`
	env.LoadConfig(t, "all.toml").
		Test(input, output)
}
