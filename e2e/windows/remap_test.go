//go:build windows && e2e

package windows_test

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
exe = %q
layer = 'app-layer'
`

func TestWindowsRemap(t *testing.T) {
	exe := env.BuildRemapper(t)
	window := env.NewWindow(t)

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
	for name, app := range map[string]string{"file name": filepath.Base(path), "full path": path} {
		t.Run(name, func(t *testing.T) {
			window := env.NewWindow(t)
			env.StartRemapper(t, exe, fmt.Sprintf(applicationLayerConfig, app))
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
	window := env.NewWindow(t)
	env.StartRemapper(t, remapper, fmt.Sprintf(applicationLayerConfig, filepath.Base(path)))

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
