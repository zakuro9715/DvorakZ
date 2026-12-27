package configtest

import (
	"testing"
)

// RunValid runs valid configuration fixtures under dir, covering both
// single-file fixtures (<dir>/<category>/*.toml|*.dvk|*.dvorakz) and include suites (<dir>/<category>/<suite>/config.toml|config.dvk|config.dvorakz).
func RunValid(t *testing.T, dir string) error {
	t.Helper()
	return run(t, dir, validFixtures)
}

// RunErrors runs error configuration fixtures under dir, covering both
// single-file fixtures (<dir>/<category>/*.toml|*.dvk|*.dvorakz) and include suites (<dir>/<category>/<suite>/config.toml|config.dvk|config.dvorakz).
func RunErrors(t *testing.T, dir string) error {
	t.Helper()
	return run(t, dir, errorFixtures)
}

// RunWarnings runs fixtures under dir that are valid in their own environment but have
// problems in others. It covers the same layouts as RunErrors.
func RunWarnings(t *testing.T, dir string) error {
	t.Helper()
	return run(t, dir, warningFixtures)
}
