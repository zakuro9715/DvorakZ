package configtest

import (
	"testing"
)

// RunValid runs valid configuration fixtures under dir, covering both
// single-file fixtures (<dir>/<category>/*.toml) and include suites (<dir>/<category>/<suite>/config.toml).
func RunValid(t *testing.T, dir string) error {
	t.Helper()
	return run(t, dir, false)
}

// RunErrors runs error configuration fixtures under dir, covering both
// single-file fixtures (<dir>/<category>/*.toml) and include suites (<dir>/<category>/<suite>/config.toml).
func RunErrors(t *testing.T, dir string) error {
	t.Helper()
	return run(t, dir, true)
}
