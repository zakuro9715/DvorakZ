package parser

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestIncludeMergesBeforeValidation(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	root := writeIncludeFixture(t, dir, "config.toml", `
include = ["nested/base.toml", "override.toml"]

[base.remaps]
x = "y"
`)
	writeIncludeFixture(t, dir, "nested/base.toml", `
include = "../source.toml"

[base]
def = ["1", "2", "3", "4"]

[base.remaps]
a = "b"
z = "b"
`)
	writeIncludeFixture(t, dir, "source.toml", `
[meta]
default = "base"

[src]
def = "1 2 3"

[global.actions]
send = "a"
`)
	writeIncludeFixture(t, dir, "override.toml", `
[base]
def = ["a", "b", "@send"]

[base.remaps]
z = "c"
x = "a"
`)

	cfg, err := LoadFile(root)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DefaultLayer != "base" {
		t.Fatalf("default layer = %q", cfg.DefaultLayer)
	}
	base := cfg.Layers["base"]
	assertDestination(t, base.Definition, "1", "a")
	assertRemapDestination(t, base.Remaps, "a", "b")
	assertRemapDestination(t, base.Remaps, "x", "y")
	assertRemapDestination(t, base.Remaps, "z", "c")
}

func TestIncludeErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		root  string
		child string
		want  string
		path  string
		line  int
	}{
		{"wrong type", "include = true", "", "array of strings", "config.toml", 1},
		{"wrong array element", "include = [\n  1\n]", "", "non-empty string", "config.toml", 2},
		{"empty path", `include = ""`, "", "non-empty string", "config.toml", 1},
		{"missing", `include = "child.toml"`, "", "child.toml", "config.toml", 1},
		{"cycle", `include = "child.toml"`, `include = "./config.toml"`, "cycle", "child.toml", 1},
		{"syntax", `include = "child.toml"`, "\ninclude = ]", "", "child.toml", 2},
		{"validation", `include = "child.toml"`, "[global.remaps]\na = 42", "expected string", "child.toml", 2},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			root := writeIncludeFixture(t, dir, "config.toml", test.root)
			if test.child != "" {
				writeIncludeFixture(t, dir, "child.toml", test.child)
			}
			_, err := LoadFile(root)
			var located interface {
				error
				Location() Location
			}
			if !errors.As(err, &located) || !strings.Contains(located.Error(), test.want) {
				t.Fatalf("LoadFile() error = %v, want a location and %q", err, test.want)
			}
			if at := located.Location(); at.Path != filepath.Join(dir, test.path) || at.Line != test.line || at.Column < 1 {
				t.Fatalf("unexpected location: %+v", at)
			}
		})
	}
}

func TestIncludeReadLimit(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeIncludeFixture(t, dir, "child.toml", "[global.remaps]\na = 'b'")
	root := filepath.Join(dir, "config.toml")
	entries := strings.Repeat(`"child.toml",`, maxIncludeReads)
	if _, err := ParseFile(root, []byte("include = ["+entries+"]")); err != nil {
		t.Fatalf("include at the limit: %v", err)
	}
	_, err := ParseFile(root, []byte("include = ["+entries+`"child.toml"]`))
	if err == nil || !strings.Contains(err.Error(), "exceeds the limit") {
		t.Fatalf("include above the limit: %v", err)
	}
}

func TestIncludeRequiresRegularFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	root := writeIncludeFixture(t, dir, "config.toml", `include = "."`)
	_, err := LoadFile(root)
	if err == nil || !strings.Contains(err.Error(), "must be a regular file") {
		t.Fatalf("include directory: %v", err)
	}
}

func TestReadIncludeRejectsInvalidPathAfterPreflight(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	doc := document{source: &configSource{path: filepath.Join(dir, "config.toml")}}
	tests := []struct {
		name string
		path string
		want string
	}{
		{"directory", dir, "must be a regular file"},
		{"removed file", filepath.Join(dir, "missing.toml"), "open include"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			data, err := doc.readInclude("include", test.path, test.path)
			if data != nil || err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("readInclude() = %q, %v, want no data and %q", data, err, test.want)
			}
		})
	}
}

func TestIsWindowsNamespacePath(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		path string
		want bool
	}{
		{"UNC", `\\server\share\config.toml`, true},
		{"forward slashes", "//server/share/config.toml", true},
		{"mixed separators", `/\server/share/config.toml`, true},
		{"extended UNC", `\\?\UNC\server\share\config.toml`, true},
		{"device namespace", `\\.\C:\config.toml`, true},
		{"local drive", `C:\configs\config.toml`, false},
		{"relative path", `configs\config.toml`, false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := isWindowsNamespacePath(test.path); got != test.want {
				t.Errorf("isWindowsNamespacePath(%q) = %t, want %t", test.path, got, test.want)
			}
		})
	}
}

func TestWindowsIncludeRejectsNamespacePaths(t *testing.T) {
	t.Parallel()
	if runtime.GOOS != "windows" {
		t.Skip("Windows include path policy")
	}
	root := filepath.Join(t.TempDir(), "config.toml")
	for _, path := range []string{`\\server\share\child.toml`, `//server/share/child.toml`, `\\?\UNC\server\share\child.toml`, `\\.\C:\child.toml`} {
		t.Run(path, func(t *testing.T) {
			_, err := ParseFile(root, []byte("include = '"+path+"'"))
			if err == nil || !strings.Contains(err.Error(), "without a Windows namespace prefix") {
				t.Fatalf("ParseFile() error = %v", err)
			}
		})
	}
}

func TestIncludeWithoutSourcePath(t *testing.T) {
	t.Parallel()
	if _, err := Parse([]byte(`include = "base.toml"`)); err == nil || !strings.Contains(err.Error(), "requires a configuration file path") {
		t.Fatalf("Parse() error = %v", err)
	}
	if _, err := Parse([]byte("include = []\n[global.remaps]\na = 'b'")); err != nil {
		t.Fatal(err)
	}
}

func writeIncludeFixture(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}
