package parser

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/zakuro9715/DvorakZ/config/diag"
	"github.com/zakuro9715/DvorakZ/config/formats"
)

func TestWarningCheck(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	root := writeIncludeFixture(t, dir, "config.toml", "include = 'active.toml'\n'include:env:X=1' = ['active.toml', 'inactive.toml']\n")
	writeIncludeFixture(t, dir, "active.toml", "[global.remaps]\na = 'b'\n")

	var check WarningCheck
	if check.Next() != nil {
		t.Fatal("Next() before loading returned a check")
	}
	expect := func(step string, wantRun bool, want string) {
		t.Helper()
		if _, err := LoadFile(root, lookupEnvOption(nil), WithWarningCheck(&check)); err != nil {
			t.Fatalf("%s: LoadFile() error = %v", step, err)
		}
		next := check.Next()
		if (next != nil) != wantRun {
			t.Fatalf("%s: has check = %v, want %v", step, next != nil, wantRun)
		}
		if !wantRun {
			return
		}
		got := ""
		if warnings := next(); warnings != nil {
			got = diag.Issues(warnings)[0].Error()
		}
		if got != want {
			t.Errorf("%s: warning = %q, want %q", step, got, want)
		}
	}

	const badKey = `unsupported remap destination key "bad" (when X=1)`
	expect("first load", true, "")
	writeIncludeFixture(t, dir, "inactive.toml", "[global.remaps]\nc = 'bad'\n")
	expect("inactive include created", false, "")
	writeIncludeFixture(t, dir, "active.toml", "[global.remaps]\na = 'c'\n")
	expect("active include changed", true, badKey)
	expect("unchanged", false, "")
	writeIncludeFixture(t, dir, "config.toml", "include = 'active.toml'\n")
	expect("root changed", true, "")
}

func TestWarningCheckKeepsReusedBuffer(t *testing.T) {
	t.Parallel()
	const before = "[global.remaps]\n'a:env:X=1' = 'bad'\n"
	buffer := []byte(before)
	var check WarningCheck
	parse := func() {
		t.Helper()
		if _, err := Parse(buffer, formats.TOML, lookupEnvOption(nil), WithWarningCheck(&check)); err != nil {
			t.Fatalf("Parse() error = %v", err)
		}
	}
	parse()
	copy(buffer, strings.Replace(before, "bad", "esc", 1))
	if check.Next()() == nil {
		t.Fatal("expected a warning for the buffer as it was parsed")
	}
	parse()
	if warnings := check.Next()(); warnings != nil {
		t.Fatalf("stale warnings after the buffer changed: %v", warnings)
	}
}

func TestWarningCheckInvalidatesRetargetedRoot(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	const data = "'include:env:X=1' = 'sub/child.toml'\n"
	first := writeIncludeFixture(t, dir, "a.toml", data)
	second := writeIncludeFixture(t, dir, "b.toml", data)
	sub := filepath.Join(dir, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	link := func(target, name string) {
		t.Helper()
		if err := os.Symlink(target, name); err != nil {
			if runtime.GOOS == "windows" {
				t.Skipf("cannot create symlink: %v", err)
			}
			t.Fatal(err)
		}
	}
	link(second, filepath.Join(sub, "child.toml"))
	root := filepath.Join(dir, "config.toml")
	link(first, root)

	var check WarningCheck
	load := func() {
		t.Helper()
		if _, err := LoadFile(root, lookupEnvOption(nil), WithWarningCheck(&check)); err != nil {
			t.Fatalf("LoadFile() error = %v", err)
		}
	}
	load()
	if next := check.Next(); next == nil || next() != nil {
		t.Fatal("expected initial check without warnings")
	}

	if err := os.Remove(root); err != nil {
		t.Fatal(err)
	}
	link(second, root)
	load()
	next := check.Next()
	if next == nil {
		t.Fatal("retargeted root did not schedule a new check")
	}
	warnings := next()
	if warnings == nil || !strings.Contains(diag.FormatError(warnings, false), "include cycle") {
		t.Fatalf("expected a cycle warning, got %v", warnings)
	}

	load()
	if check.Next() != nil {
		t.Fatal("unchanged root scheduled a new check")
	}
}

func TestWarningCheckTracksUnresolvedRoot(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	root := filepath.Join(dir, "config.toml")
	const data = "[global.remaps]\na = 'b'\n"
	var check WarningCheck
	parse := func() {
		t.Helper()
		if _, err := ParseFile(root, []byte(data), WithWarningCheck(&check)); err != nil {
			t.Fatalf("ParseFile() error = %v", err)
		}
	}
	parse()
	if check.Next() == nil {
		t.Fatal("expected a check for the unresolved root")
	}
	parse()
	if check.Next() != nil {
		t.Fatal("unchanged unresolved root scheduled a new check")
	}
	writeIncludeFixture(t, dir, "config.toml", data)
	parse()
	if check.Next() == nil {
		t.Fatal("newly resolved root did not schedule a check")
	}
}

func TestWarningCheckUsesLoadedIncludes(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	root := writeIncludeFixture(t, dir, "config.toml", "include = 'active.toml'\n'include:env:X=1' = ['active.toml', 'alternate.toml']\n")
	writeIncludeFixture(t, dir, "active.toml", "[global.remaps]\nc = 'd'\n")

	var check WarningCheck
	if _, err := LoadFile(root, lookupEnvOption(nil), WithWarningCheck(&check)); err != nil {
		t.Fatalf("LoadFile() error = %v", err)
	}
	next := check.Next()
	if next == nil {
		t.Fatal("expected a deferred check")
	}
	writeIncludeFixture(t, dir, "active.toml", "[global.remaps]\nc = 'badactive'\n")
	writeIncludeFixture(t, dir, "alternate.toml", "[global.remaps]\ne = 'badalternate'\n")

	warnings := diag.Issues(next())
	const want = `unsupported remap destination key "badalternate" (when X=1)`
	if len(warnings) != 1 || warnings[0].Error() != want {
		t.Fatalf("warnings = %v, want only %q", warnings, want)
	}
}

func TestLoadIncludeLinkFromLinkedDirectory(t *testing.T) {
	dir := t.TempDir()
	for _, sub := range []string{"deep/config", "deep/shared"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeIncludeFixture(t, dir, "deep/shared/child.toml", "[global.remaps]\na = 'b'\n")
	writeIncludeFixture(t, dir, "deep/config/config.toml", "include = ['child.toml']\n")
	for name, target := range map[string]string{
		"linked":                 "deep/config",
		"deep/config/child.toml": "../shared/child.toml",
	} {
		if err := os.Symlink(filepath.FromSlash(target), filepath.Join(dir, name)); err != nil {
			if runtime.GOOS == "windows" {
				t.Skipf("cannot create symlink: %v", err)
			}
			t.Fatal(err)
		}
	}
	t.Chdir(filepath.Join(dir, "linked"))
	if _, err := LoadFile("config.toml", lookupEnvOption(nil)); err != nil {
		t.Fatalf("LoadFile() error = %v", err)
	}
}
