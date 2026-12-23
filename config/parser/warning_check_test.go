package parser

import (
	"strings"
	"testing"

	"github.com/zakuro9715/DvorakZ/config/diag"
)

func TestWarningCheck(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	root := writeIncludeFixture(t, dir, "config.toml", "include = 'active.toml'\n'include:env:X=1' = ['active.toml', 'inactive.toml']\n")
	writeIncludeFixture(t, dir, "active.toml", "[global.remaps]\na = 'b'\n")

	var check WarningCheck
	if err := check.Warnings(); err != nil {
		t.Fatalf("Warnings() before loading = %v", err)
	}
	expect := func(step string, wantRun bool, want string) {
		t.Helper()
		if _, err := LoadFile(root, lookupEnvOption(nil), WithWarningCheck(&check)); err != nil {
			t.Fatalf("%s: LoadFile() error = %v", step, err)
		}
		if run := check.run != nil; run != wantRun {
			t.Errorf("%s: check pending = %v, want %v", step, run, wantRun)
		}
		got := ""
		if warnings := check.Warnings(); warnings != nil {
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
	expect("unchanged", false, badKey)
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
		if _, err := Parse(buffer, lookupEnvOption(nil), WithWarningCheck(&check)); err != nil {
			t.Fatalf("Parse() error = %v", err)
		}
	}
	parse()
	copy(buffer, strings.Replace(before, "bad", "esc", 1))
	if check.Warnings() == nil {
		t.Fatal("expected a warning for the buffer as it was parsed")
	}
	parse()
	if warnings := check.Warnings(); warnings != nil {
		t.Fatalf("stale warnings after the buffer changed: %v", warnings)
	}
}
