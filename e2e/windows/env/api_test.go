//go:build windows && e2e

package env_test

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/zakuro9715/DvorakZ/e2e/windows/env"
	"github.com/zakuro9715/DvorakZ/keys"
)

const applicationLayerConfig = `
[meta]
default = 'base'
[base]
[app-layer]
remaps = { a = 'b', d = [{ layer-switch = 'manual-layer' }, '_'] }
[manual-layer]
remaps = { a = 'c' }
[[app]]
%s = %q
layer = 'app-layer'
`

func TestWindowsRemap(t *testing.T) {
	exe := env.BuildRemapper(t)
	window := env.NewReceiver(t)

	// Confirm that Windows delivers unmodified input before installing the hook.
	env.AssertKey(t, window, keys.C, keys.C)

	env.StartRemapper(t, exe, "[global]\nremaps = { a = 'b' }\n")

	// The window must receive both edges of B without any original A events.
	env.AssertKey(t, window, keys.A, keys.B)

	// C has no mapping and must reach the window unchanged.
	env.AssertKey(t, window, keys.C, keys.C)
}

func TestWindowsApplicationLayer(t *testing.T) {
	exe := env.BuildRemapper(t)
	path, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	// The window belongs to the test process.
	for _, tc := range []struct{ name, field, value string }{
		{"file name", "exe", filepath.Base(path)},
		{"full path", "exe", path},
		{"window class", "class", "EDIT"},
		{"window title", "title", `DvorakZ\s`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			window := env.NewReceiver(t)
			env.StartRemapper(t, exe, fmt.Sprintf(applicationLayerConfig, tc.field, tc.value))
			env.AssertKeyAfterFocus(t, window, keys.A, keys.B, keys.A)
		})
	}
}

func TestWindowsApplicationLayerSwitch(t *testing.T) {
	remapper := env.BuildRemapper(t)
	path, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	other := env.CopyExecutable(t, path)
	window := env.NewReceiver(t)
	env.StartRemapper(t, remapper, fmt.Sprintf(applicationLayerConfig, "exe", filepath.Base(path)))

	env.AssertKeyAfterFocus(t, window, keys.A, keys.B, keys.A)
	env.RunOtherWindow(t, other, "TestWindowsApplicationLayerOtherWindow")
	env.FocusWindow(t, window)
	env.AssertKeyAfterFocus(t, window, keys.A, keys.B, keys.A)

	env.AssertKey(t, window, keys.D, keys.D)
	env.AssertKey(t, window, keys.A, keys.C)
}

func TestWindowsApplicationLayerOtherWindow(t *testing.T) {
	window := env.NewOtherWindow(t)

	env.AssertKeyAfterFocus(t, window, keys.A, keys.A, keys.B)
}
