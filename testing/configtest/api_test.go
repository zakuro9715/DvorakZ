package configtest_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zakuro9715/DvorakZ/testing/configtest"
)

func TestRunners(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()

	writeFile(t, filepath.Join(dir, "valid", "cat", "a.toml"), "[global.remaps]\na = 'b'\n\n# Expected:\n# global:\r\n#   remaps:\n#     a -> b\n")
	writeFile(t, filepath.Join(dir, "valid", "cat", "b.dvorakz"), "global { remaps { a: b } }\n\n// Expected:\n// global:\n//   remaps:\n//     a -> b\n")
	writeFile(t, filepath.Join(dir, "valid", "includes", "merge", "child.toml"), "[global.remaps]\na = 'b'\n")
	writeFile(t, filepath.Join(dir, "valid", "includes", "merge", "config.toml"), "include = 'child.toml'\n\n# Expected:\n# global:\n#   remaps:\n#     a -> b\n")
	writeFile(t, filepath.Join(dir, "valid", "includes", "dvkmerge", "child.dvorakz"), "global { remaps { a: b } }\n")
	writeFile(t, filepath.Join(dir, "valid", "includes", "dvkmerge", "config.dvorakz"), "include { child.dvorakz }\n\n// Expected:\n// global:\n//   remaps:\n//     a -> b\n")
	if err := configtest.RunValid(t, filepath.Join(dir, "valid")); err != nil {
		t.Errorf("RunValid() error = %v", err)
	}

	writeFile(t, filepath.Join(dir, "errors", "cat", "bad.toml"), "[global]\nremaps = { '1' = 2 }\n\n# Expected:\n# [bad.toml:2, 18]: invalid remap destination: expected string, table, or array, got number\n#    2 | remaps = { '1' = 2 }\n#      |                  ^\n")
	writeFile(t, filepath.Join(dir, "errors", "cat", "bad.dvk"), "global { remaps { a: unknown } }\n\n// Expected:\n// [bad.dvk:1, 22]: unsupported remap destination key \"unknown\"\n//    1 | global { remaps { a: unknown } }\n//      |                      ^^^^^^^\n")
	incErrChild := writeFile(t, filepath.Join(dir, "errors", "includes", "syntax", "child.toml"), "[global.remaps]\na = ]\n")
	incErrCfg := filepath.Join(dir, "errors", "includes", "syntax", "config.toml")
	writeFile(t, incErrCfg, fmt.Sprintf("include = 'child.toml'\n\n# Expected:\n# [%s:2, 5]: unexpected character U+005D ']' at start of value\n#    2 | a = ]\n#      |     ^\n", filepath.ToSlash(incErrChild)))
	incErrDVKChild := writeFile(t, filepath.Join(dir, "errors", "includes", "dvksyntax", "child.dvk"), "global { remaps { a: \"unterminated } }\n")
	incErrDVKCfg := filepath.Join(dir, "errors", "includes", "dvksyntax", "config.dvk")
	writeFile(t, incErrDVKCfg, fmt.Sprintf("include { child.dvk }\n\n// Expected:\n// [%s:1, 22]: unterminated string\n//    1 | global { remaps { a: \"unterminated } }\n//      |                      ^\n", filepath.ToSlash(incErrDVKChild)))
	if err := configtest.RunErrors(t, filepath.Join(dir, "errors")); err != nil {
		t.Errorf("RunErrors() error = %v", err)
	}

	writeFile(t, filepath.Join(dir, "warnings", "cat", "other.toml"), "[global.remaps]\n'a:env:X=1' = 'bad'\n\n# Expected:\n# [other.toml:2, 16]: unsupported remap destination key \"bad\" (when X=1)\n#    2 | 'a:env:X=1' = 'bad'\n#      |                ^^^\n")
	if err := configtest.RunWarnings(t, filepath.Join(dir, "warnings")); err != nil {
		t.Errorf("RunWarnings() error = %v", err)
	}
}

func TestRunnerErrors(t *testing.T) {
	t.Parallel()
	empty := t.TempDir()

	for _, tc := range []struct {
		name string
		fn   func() error
		want string
	}{
		{"valid empty", func() error { return configtest.RunValid(t, empty) }, "no config fixtures found"},
		{"valid bad glob", func() error { return configtest.RunValid(t, "[") }, "find fixtures"},
		{"errors empty", func() error { return configtest.RunErrors(t, empty) }, "no config fixtures found"},
		{"errors bad glob", func() error { return configtest.RunErrors(t, "[") }, "find fixtures"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := tc.fn()
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error = %v, want %q", err, tc.want)
			}
		})
	}
}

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
