package env_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/zakuro9715/DvorakZ/testing/env"
)

func TestBenchConfig(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	includedPath := filepath.Join(dir, "included.toml")
	if err := os.WriteFile(includedPath, []byte("[global]\nremaps = { a = \"b\" }\n"), 0o600); err != nil {
		t.Fatalf("write included config: %v", err)
	}
	configPath := filepath.Join(dir, "config.toml")

	tests := []struct {
		name     string
		path     string
		data     []byte
		wantFail bool
	}{
		{
			name: "valid",
			path: "case.toml",
			data: []byte("[global]\nremaps = { a = \"b\" }\n"),
		},
		{
			name: "include",
			path: configPath,
			data: []byte("include = \"included.toml\"\n"),
		},
		{
			name:     "invalid syntax",
			path:     "case.toml",
			data:     []byte("[global\n"),
			wantFail: true,
		},
		{
			name:     "invalid config",
			path:     "case.toml",
			data:     []byte("[global]\nremaps = { a = 2 }\n"),
			wantFail: true,
		},
		{
			name:     "missing include",
			path:     configPath,
			data:     []byte("include = \"missing.toml\"\n"),
			wantFail: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			gotFail := runBench(t, func(b *testing.B) {
				b.Helper()
				env.BenchConfig(b, tt.path, tt.data)
			})
			if gotFail != tt.wantFail {
				t.Fatalf("failed = %t, want %t", gotFail, tt.wantFail)
			}
		})
	}
}

func TestConfig(t *testing.T) {
	env.Config(t, `
[global]
remaps = { a = "b" }
`).Test("a", "b")
}

func TestLoadConfig(t *testing.T) {
	env.LoadConfig(t, "testdata/config.toml").Test("a", "b")
}

func TestNewPassesKeysThroughWithEmptyConfig(t *testing.T) {
	env.New(t).Test("a b", "a b")
}

func TestEnvironmentSimulatesRemapsAndDSL(t *testing.T) {
	env.New(t).
		Config(`
[global]
remaps = { a = "b", "0" = "c" }
`).
		Simulate(`
# ordinary keys expand to down and up
a 0x0B:down 0x0B:up
`).
		Expect("b c:down c:up")
}

func TestEnvironmentEnvOverrides(t *testing.T) {
	const cfg = `
[global.remaps]
a = "b"
[global.remaps."env:MODE=dvorak"]
a = "c"
`
	env.New(t).Env("MODE", "dvorak").Config(cfg).Test("a", "c")
	env.New(t).EnvMap(map[string]string{"MODE": "qwerty"}).Config(cfg).Test("a", "b")
	t.Setenv("MODE", "dvorak")
	env.New(t).EnvMap(nil).Config(cfg).Test("a", "b")
}

func runBench(t *testing.T, fn func(*testing.B)) bool {
	t.Helper()
	var failed bool
	testing.Benchmark(func(b *testing.B) {
		b.Helper()
		defer func() {
			failed = b.Failed()
		}()
		fn(b)
	})
	return failed
}

func TestConfigSourceParsesDVK(t *testing.T) {
	t.Parallel()

	env.New(t).ConfigSource("config.dvk", "global { remaps { a: b } }").Test("a", "b")
}
