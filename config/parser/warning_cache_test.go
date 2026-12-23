package parser

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zakuro9715/DvorakZ/config/diag"
)

func TestWarningCache(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	child := filepath.Join(dir, "child.toml")
	root := writeIncludeFixture(t, dir, "config.toml", "'include:env:X=1' = 'child.toml'\n[global.remaps]\na = 'b'\n")

	var cache WarningCache
	load := func() string {
		t.Helper()
		var warnings error
		_, err := LoadFile(root, lookupEnvOption(nil), WithWarningCache(&cache), WithWarnings(func(found error) { warnings = found }))
		if err != nil {
			t.Fatalf("LoadFile() error = %v", err)
		}
		if warnings == nil {
			return ""
		}
		return diag.Issues(warnings)[0].Error()
	}
	expect := func(step string, wantCached bool, want string) {
		t.Helper()
		data, err := os.ReadFile(root)
		if err != nil {
			t.Fatal(err)
		}
		if cached := cache.fresh(root, data); cached != wantCached {
			t.Errorf("%s: cached = %v, want %v", step, cached, wantCached)
		}
		if got := load(); got != want {
			t.Errorf("%s: warning = %q, want %q", step, got, want)
		}
	}

	const badKey = `unsupported remap destination key "bad" (when X=1)`
	expect("first load", false, "")
	expect("missing include", true, "")
	writeIncludeFixture(t, dir, "child.toml", "[global.remaps]\nc = 'bad'\n")
	expect("include created", false, badKey)
	expect("unchanged", true, badKey)
	writeIncludeFixture(t, dir, "child.toml", "[global.remaps]\nc = 'd'\n")
	expect("include fixed", false, "")
	writeIncludeFixture(t, dir, "config.toml", "[global.remaps]\n'a:env:X=1' = 'bad'\n")
	expect("root changed", false, badKey)

	if got := readRegularFile(dir); got != nil {
		t.Errorf("readRegularFile(directory) = %q, want nil", got)
	}
	if err := os.Remove(child); err != nil {
		t.Fatal(err)
	}
	expect("include no longer used", true, badKey)
}

func TestWarningCacheWithIncludeCycle(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	const source = "'include:env:X=1' = 'child.toml'\n[global.remaps]\na = 'b'\n"
	root := writeIncludeFixture(t, dir, "config.toml", source)
	writeIncludeFixture(t, dir, "child.toml", "include = 'nested.toml'\n")
	for _, target := range []string{"config.toml", "child.toml"} {
		writeIncludeFixture(t, dir, "nested.toml", "include = '"+target+"'\n")
		var cache WarningCache
		var warnings error
		_, err := LoadFile(root, lookupEnvOption(nil), WithWarningCache(&cache), WithWarnings(func(found error) { warnings = found }))
		if err != nil || !strings.Contains(diag.FormatError(warnings, false), "include cycle") {
			t.Fatalf("%s: LoadFile() = %v, warnings = %v, want a cycle warning", target, err, warnings)
		}
		if !cache.fresh(root, []byte(source)) {
			t.Errorf("%s: cache is stale although no file changed", target)
		}
		writeIncludeFixture(t, dir, "nested.toml", "[global.remaps]\nc = 'd'\n")
		if cache.fresh(root, []byte(source)) {
			t.Errorf("%s: cache is fresh although the cycle was removed", target)
		}
	}
}

func TestWarningCacheDetectsReusedBuffer(t *testing.T) {
	t.Parallel()
	const before = "[global.remaps]\n'a:env:X=1' = 'bad'\n"
	buffer := []byte(before)
	var cache WarningCache
	parse := func() error {
		t.Helper()
		var warnings error
		_, err := Parse(buffer, lookupEnvOption(nil), WithWarningCache(&cache), WithWarnings(func(found error) { warnings = found }))
		if err != nil {
			t.Fatalf("Parse() error = %v", err)
		}
		return warnings
	}
	if parse() == nil {
		t.Fatal("expected a warning for the invalid key")
	}
	copy(buffer, strings.Replace(before, "bad", "esc", 1))
	if warnings := parse(); warnings != nil {
		t.Fatalf("stale warnings after the buffer changed: %v", warnings)
	}
}

func TestWarningCacheDetectsRetargetedLink(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	const source = "'include:env:X=1' = 'sub/child.toml'\n"
	root := writeIncludeFixture(t, dir, "config.toml", source)
	copied := writeIncludeFixture(t, dir, "copy.toml", source)
	link := filepath.Join(dir, "sub", "child.toml")
	if err := os.Mkdir(filepath.Dir(link), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(copied, link); err != nil {
		t.Skipf("symbolic links unavailable: %v", err)
	}
	var cache WarningCache
	load := func() error {
		t.Helper()
		var warnings error
		_, err := LoadFile(root, lookupEnvOption(nil), WithWarningCache(&cache), WithWarnings(func(found error) { warnings = found }))
		if err != nil {
			t.Fatalf("LoadFile() error = %v", err)
		}
		return warnings
	}
	if warnings := load(); warnings != nil {
		t.Fatalf("unexpected warnings: %v", warnings)
	}
	if !cache.fresh(root, []byte(source)) {
		t.Fatal("cache is stale although nothing changed")
	}
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(root, link); err != nil {
		t.Fatal(err)
	}
	if warnings := load(); warnings == nil || !strings.Contains(warnings.Error(), "include cycle") {
		t.Fatalf("warnings = %v, want an include cycle", warnings)
	}
}
