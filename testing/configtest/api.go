package configtest

import (
	"testing"
)

// RunValid runs valid configuration fixtures under dir, covering both
// single-file fixtures (<dir>/<category>/*.toml|*.dvk) and include suites (<dir>/<category>/<suite>/config.toml|config.dvk).
func RunValid(t *testing.T, dir string) error {
	t.Helper()
	return run(t, dir, false)
}

// RunErrors runs error configuration fixtures under dir, covering both
// single-file fixtures (<dir>/<category>/*.toml|*.dvk) and include suites (<dir>/<category>/<suite>/config.toml|config.dvk).
func RunErrors(t *testing.T, dir string) error {
	t.Helper()
	return run(t, dir, true)
}
