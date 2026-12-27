package configtest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFile(t *testing.T, path, content string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestReadFixture(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()

	valid := writeFile(t, filepath.Join(dir, "valid.toml"), "[global.remaps]\r\na = 'b'\r\n\r\n# Expected:\r\n# global:\r\n#   remaps:\r\n#     a -> b\r\n")
	f, err := readFixture(valid)
	if err != nil {
		t.Fatalf("readFixture(valid) error = %v", err)
	}
	if f.input != "[global.remaps]\na = 'b'\n\n" {
		t.Errorf("input = %q", f.input)
	}
	if f.expected != "global:\n  remaps:\n    a -> b" {
		t.Errorf("expected = %q", f.expected)
	}

	emptyInput := writeFile(t, filepath.Join(dir, "empty-input.toml"), "# Expected:\n# (empty)\n")
	f, err = readFixture(emptyInput)
	if err != nil {
		t.Fatalf("readFixture(emptyInput) error = %v", err)
	}
	if f.input != "" || f.expected != "(empty)" {
		t.Errorf("got = %#v", f)
	}

	withEnv := writeFile(t, filepath.Join(dir, "env.toml"), "[global.remaps.\"env:MODE=1\"]\na = 'b'\n\n# Env:\n\n# MODE=1\n\n# Expected:\n# global:\n#   remaps:\n#     a -> b\n")
	f, err = readFixture(withEnv)
	if err != nil {
		t.Fatalf("readFixture(withEnv) error = %v", err)
	}
	if f.env["MODE"] != "1" {
		t.Errorf("env = %#v", f.env)
	}

	if _, err := readFixture(filepath.Join(dir, "missing.toml")); err == nil {
		t.Error("readFixture(missing) succeeded, want error")
	}

	invalidCases := []struct {
		name    string
		ext     string
		content string
		want    string
	}{
		{"missing marker", ".toml", "[global]\n", `missing "# Expected:" marker`},
		{"duplicate marker", ".toml", "# Expected:\n# a\n# Expected:\n# b\n", `duplicate "# Expected:" marker`},
		{"duplicate env marker", ".toml", "# Env:\n# A=1\n# Env:\n# B=2\n# Expected:\n# (empty)\n", `duplicate "# Env:" marker`},
		{"env missing prefix", ".toml", "# Env:\nA=1\n# Expected:\n# (empty)\n", `env line must start with "# "`},
		{"env missing equals", ".toml", "# Env:\n# A\n# Expected:\n# (empty)\n", `env line must be KEY=VALUE`},
		{"missing prefix", ".toml", "# Expected:\nbad\n", `expected line must start with "# "`},
		{"empty expected", ".toml", "# Expected:\n#   \n", "expected output is empty"},
		{"dvk missing marker", ".dvk", "global {}\n", `missing "// Expected:" marker`},
		{"dvk missing prefix", ".dvk", "// Expected:\nbad\n", `expected line must start with "// "`},
		{"dvk env missing prefix", ".dvk", "// Env:\n# A=1\n// Expected:\n// (empty)\n", `env line must start with "// "`},
	}
	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := writeFile(t, filepath.Join(dir, tc.name+tc.ext), tc.content)
			_, err := readFixture(p)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("readFixture() error = %v, want %q", err, tc.want)
			}
		})
	}

	dvkValid := writeFile(t, filepath.Join(dir, "valid.dvk"), "global { remaps { a: b } }\n\n// Expected:\n// global:\n//   remaps:\n//     a -> b\n")
	f, err = readFixture(dvkValid)
	if err != nil {
		t.Fatalf("readFixture(dvkValid) error = %v", err)
	}
	if f.input != "global { remaps { a: b } }\n\n" || f.expected != "global:\n  remaps:\n    a -> b" {
		t.Errorf("dvk got = %#v", f)
	}
}

func TestCheckFailures(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	valid := "[global.remaps]\na = 'b'\n"
	invalid := "[global]\nunknown = true\n"
	validPath := writeFile(t, filepath.Join(dir, "ok.toml"), valid)
	invalidPath := writeFile(t, filepath.Join(dir, "invalid.toml"), invalid)

	for _, tc := range []struct {
		name  string
		check func() error
		want  string
	}{
		{"parse error", func() error {
			return checkValid(discoveredFixture{path: "invalid.toml"}, fixture{input: invalid})
		}, "parse failed"},
		{"parsed output mismatch", func() error {
			return checkValid(discoveredFixture{path: "ok.toml"}, fixture{input: valid, expected: "(empty)"})
		}, "unexpected parsed config"},
		{"temp fixture write error", func() error {
			return checkSingleError("fixture.toml", fixture{}, filepath.Join(dir, "missing"), errorFixtures)
		}, "write temp fixture"},
		{"accepted invalid fixture", func() error {
			return checkError(validPath, "want", nil, errorFixtures)
		}, "parser accepted an invalid configuration"},
		{"unexpected warnings", func() error {
			return checkValid(discoveredFixture{path: "warning.toml"}, fixture{input: "[global.remaps]\n'a:env:X=1' = 'badkey'\n"})
		}, "unexpected warnings"},
		{"invalid warning fixture", func() error {
			return checkError(invalidPath, "want", nil, warningFixtures)
		}, "parse failed"},
		{"missing warnings", func() error {
			return checkError(validPath, "want", nil, warningFixtures)
		}, "parser reported no warnings"},
		{"diagnostic mismatch", func() error {
			return checkError(invalidPath, "want", nil, errorFixtures)
		}, "unexpected error output"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if err := tc.check(); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error = %v, want %q", err, tc.want)
			}
		})
	}
}
