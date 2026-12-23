package behavior

import (
	"io/fs"
	"testing"
)

// Run discovers TOML fixtures in fixtures and runs each fixture as a subtest.
//
// Directories select where to look for fixtures. The default is the root.
//
// Fixtures must contain an "# Input:" marker followed by an "# Output:"
// marker. Non-empty lines in either section must start with "# ".
// Passing fixtures must detect a mismatch within five mutations each of the input and output.
func Run(t *testing.T, fixtures fs.FS, directories ...string) error {
	t.Helper()
	return run(t, fixtures, directories...)
}

// Bench discovers TOML fixtures in fixtures and benchmarks configuration parsing
// and keyboard event handling for each fixture as sub-benchmarks.
// Directories select where to look for fixtures. The default is the root.
func Bench(b *testing.B, fixtures fs.FS, directories ...string) error {
	b.Helper()
	return bench(b, fixtures, directories...)
}
