package env

import (
	"testing"

	"github.com/zakuro9715/DvorakZ/config/parser"
)

// BenchConfig benchmarks parsing and validating TOML configuration bytes.
// Path is used for diagnostics and resolving relative includes.
func BenchConfig(b *testing.B, path string, data []byte, opts ...parser.Option) {
	b.Helper()
	benchConfig(b, path, data, opts...)
}

// Config configures the environment from TOML text.
func Config(t testingT, text string) *Environment {
	t.Helper()
	return newConfiguredEnvironment(t, text)
}

// LoadConfig configures the environment from a file relative to the calling test source.
func LoadConfig(t testingT, path string) *Environment {
	t.Helper()
	return loadConfig(t, path)
}

// New returns a new testing environment with an empty configuration.
func New(t testingT) *Environment {
	return newEnvironment(t)
}
