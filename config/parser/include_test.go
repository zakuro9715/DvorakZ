package parser

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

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
