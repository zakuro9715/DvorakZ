package configtest

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type recordingT struct {
	fatals []string
	errors []string
}

func (r *recordingT) Helper() {}

func (r *recordingT) Fatalf(format string, args ...any) {
	r.fatals = append(r.fatals, fmt.Sprintf(format, args...))
}

func (r *recordingT) Errorf(format string, args ...any) {
	r.errors = append(r.errors, fmt.Sprintf(format, args...))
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

	if _, err := readFixture(filepath.Join(dir, "missing.toml")); err == nil {
		t.Error("readFixture(missing) succeeded, want error")
	}

	invalidCases := []struct {
		name    string
		content string
		want    string
	}{
		{"missing marker", "[global]\n", `missing "# Expected:" marker`},
		{"duplicate marker", "# Expected:\n# a\n# Expected:\n# b\n", `duplicate "# Expected:" marker`},
		{"missing prefix", "# Expected:\nbad\n", `expected line must start with "# "`},
		{"empty expected", "# Expected:\n#   \n", "expected output is empty"},
	}
	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := writeFile(t, filepath.Join(dir, tc.name+".toml"), tc.content)
			_, err := readFixture(p)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("readFixture() error = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestRunners(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()

	writeFile(t, filepath.Join(dir, "valid", "cat", "a.toml"), "[global.remaps]\na = 'b'\n\n# Expected:\n# global:\r\n#   remaps:\n#     a -> b\n")
	writeFile(t, filepath.Join(dir, "valid", "includes", "merge", "child.toml"), "[global.remaps]\na = 'b'\n")
	writeFile(t, filepath.Join(dir, "valid", "includes", "merge", "config.toml"), "include = 'child.toml'\n\n# Expected:\n# global:\n#   remaps:\n#     a -> b\n")
	if err := RunValid(t, filepath.Join(dir, "valid")); err != nil {
		t.Errorf("RunValid() error = %v", err)
	}

	writeFile(t, filepath.Join(dir, "errors", "cat", "bad.toml"), "[global]\nremaps = { '1' = 2 }\n\n# Expected:\n# [bad.toml:2, 18]: invalid remap destination: expected string, table, or array, got number\n#    2 | remaps = { '1' = 2 }\n#      |                  ^\n")
	incErrChild := writeFile(t, filepath.Join(dir, "errors", "includes", "syntax", "child.toml"), "[global.remaps]\na = ]\n")
	incErrCfg := filepath.Join(dir, "errors", "includes", "syntax", "config.toml")
	writeFile(t, incErrCfg, fmt.Sprintf("include = 'child.toml'\n\n# Expected:\n# [%s:2, 5]: unexpected character U+005D ']' at start of value\n#    2 | a = ]\n#      |     ^\n", filepath.ToSlash(incErrChild)))
	if err := RunErrors(t, filepath.Join(dir, "errors")); err != nil {
		t.Errorf("RunErrors() error = %v", err)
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
		{"valid empty", func() error { return RunValid(t, empty) }, "no TOML fixtures found"},
		{"valid bad glob", func() error { return RunValid(t, "[") }, "find fixtures"},
		{"errors empty", func() error { return RunErrors(t, empty) }, "no TOML fixtures found"},
		{"errors bad glob", func() error { return RunErrors(t, "[") }, "find fixtures"},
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

func TestFailurePaths(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()

	t.Run("runValidCase read error", func(t *testing.T) {
		t.Parallel()
		rec := &recordingT{}
		runValidCase(rec, filepath.Join(dir, "missing.toml"), false)
		if len(rec.fatals) != 1 {
			t.Fatalf("fatals = %v, want 1", rec.fatals)
		}
	})

	t.Run("runValidCase parse error", func(t *testing.T) {
		t.Parallel()
		p := writeFile(t, filepath.Join(dir, "bad.toml"), "[global]\nunknown = true\n# Expected:\n# (empty)\n")
		rec := &recordingT{}
		runValidCase(rec, p, false)
		if len(rec.fatals) != 1 || !strings.Contains(rec.fatals[0], "parse failed") {
			t.Fatalf("fatals = %v, want parse failed", rec.fatals)
		}
	})

	t.Run("runValidCase output mismatch", func(t *testing.T) {
		t.Parallel()
		p := writeFile(t, filepath.Join(dir, "mismatch.toml"), "[global.remaps]\na = 'b'\n# Expected:\n# (empty)\n")
		rec := &recordingT{}
		runValidCase(rec, p, false)
		if len(rec.errors) != 1 || !strings.Contains(rec.errors[0], "unexpected parsed config") {
			t.Fatalf("errors = %v, want mismatch", rec.errors)
		}
	})

	t.Run("runSingleErrorCase read error", func(t *testing.T) {
		t.Parallel()
		rec := &recordingT{}
		runSingleErrorCase(rec, filepath.Join(dir, "missing.toml"), dir)
		if len(rec.fatals) != 1 {
			t.Fatalf("fatals = %v, want 1", rec.fatals)
		}
	})

	t.Run("runSingleErrorCase write error", func(t *testing.T) {
		t.Parallel()
		p := writeFile(t, filepath.Join(dir, "err.toml"), "[global]\n# Expected:\n# err\n")
		rec := &recordingT{}
		runSingleErrorCase(rec, p, filepath.Join(dir, "no-such-dir"))
		if len(rec.fatals) != 1 || !strings.Contains(rec.fatals[0], "write temp fixture") {
			t.Fatalf("fatals = %v, want write temp fixture", rec.fatals)
		}
	})

	t.Run("runIncludeErrorCase read error", func(t *testing.T) {
		t.Parallel()
		rec := &recordingT{}
		runIncludeErrorCase(rec, filepath.Join(dir, "missing.toml"))
		if len(rec.fatals) != 1 {
			t.Fatalf("fatals = %v, want 1", rec.fatals)
		}
	})

	t.Run("assertError valid config", func(t *testing.T) {
		t.Parallel()
		p := writeFile(t, filepath.Join(dir, "ok.toml"), "[global.remaps]\na = 'b'\n")
		rec := &recordingT{}
		assertError(rec, p, "want")
		if len(rec.fatals) != 2 {
			t.Fatalf("fatals = %v, want 2 (runner called + accepted)", rec.fatals)
		}
	})

	t.Run("assertError mismatch", func(t *testing.T) {
		t.Parallel()
		p := writeFile(t, filepath.Join(dir, "invalid.toml"), "[global]\nunknown = true\n")
		rec := &recordingT{}
		assertError(rec, p, "wrong expected")
		if len(rec.errors) != 1 || !strings.Contains(rec.errors[0], "unexpected error output") {
			t.Fatalf("errors = %v, want mismatch", rec.errors)
		}
	})
}
