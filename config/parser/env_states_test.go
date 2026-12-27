package parser

import (
	"fmt"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/zakuro9715/DvorakZ/config/diag"
	"github.com/zakuro9715/DvorakZ/config/formats"
	"github.com/zakuro9715/DvorakZ/config/parser/internal/ast"
)

func TestEnvStates(t *testing.T) {
	t.Parallel()
	a1 := ast.EnvCondition{Name: "A", Op: ast.EnvEqual, Value: "1"}
	a2 := ast.EnvCondition{Name: "A", Op: ast.EnvEqual, Value: "2"}
	notA1 := ast.EnvCondition{Name: "A", Op: ast.EnvNotEqual, Value: "1"}
	hasB := ast.EnvCondition{Name: "B"}
	files := envConditionSets{"config.toml": {{a1}, {a1, hasB}, {notA1, hasB}, {a1, a2}}}
	current := func(name string) (string, bool) {
		if name == "A" {
			return "1", true
		}
		return "", false
	}
	want := []envState{
		{"A": ""},
		{"A": "2"},
		{"B": unlistedValue},
		{},
		{"B": unlistedValue},
		{"A": "", "B": unlistedValue},
	}
	if got := envStates(files, current); !reflect.DeepEqual(got, want) {
		t.Fatalf("envStates() = %v, want %v", got, want)
	}
}

func TestEnvStateString(t *testing.T) {
	t.Parallel()
	state := envState{"C": unlistedValue, "A": "", "B": "1"}
	if got, want := state.String(), "A is empty and B=1 and C has another value"; got != want {
		t.Fatalf("String() = %q, want %q", got, want)
	}
}

func TestEnvStateDefinitionLengths(t *testing.T) {
	t.Parallel()
	const matching = `
[src]
def = "1 2"
"def:env:KB=a" = "1 2 3"
[base]
def = "a b"
"def:env:KB=a" = "a b c"
`
	const forgotten = `
[src]
def = "1 2"
"def:env:KB=a" = "1 2 3"
[base]
def = "a b"
`
	const withoutDefault = `
[src]
"def:env:KB=a" = "1 2 3"
"def:env:KB=b" = "1 2"
[base]
"def:env:KB=a" = "a b c"
"def:env:KB=b" = "a b"
`
	for _, vars := range []map[string]string{nil, {"KB": "a"}} {
		if _, err := parseWithWarnings([]byte(matching), lookupEnvOption(vars)); err != nil {
			t.Errorf("Parse(matching, %v) error = %v", vars, err)
		}
		_, err := parseWithWarnings([]byte(forgotten), lookupEnvOption(vars))
		if text := diag.FormatError(err, false); strings.Count(text, "different lengths: 3 and 2") != 1 {
			t.Errorf("Parse(forgotten, %v) unexpected diagnostics:\n%s", vars, text)
		}
	}
	if _, err := parseWithWarnings([]byte(withoutDefault), lookupEnvOption(map[string]string{"KB": "a"})); err != nil {
		t.Errorf("Parse(withoutDefault, KB=a) error = %v", err)
	}
	if _, err := parseWithWarnings([]byte(withoutDefault), lookupEnvOption(nil)); err != nil {
		t.Errorf("Parse(withoutDefault, unset) error = %v, want no definitions", err)
	}
}

func TestEnvStateIgnoresArrayElementsEmptyOnlyInOtherStates(t *testing.T) {
	t.Parallel()
	const src = `
[global.actions]
act = [{ "keys:env:X=1" = "a" }]
multi = ["@act", "10ms"]
[global.remaps]
k = "@act"
m = ["@act", "10ms"]
`
	if _, err := parseWithWarnings([]byte(src), lookupEnvOption(map[string]string{"X": "1"})); err != nil {
		t.Fatalf("Parse(X=1) error = %v", err)
	}
	if _, err := Parse([]byte(src), formats.TOML, lookupEnvOption(nil)); err == nil {
		t.Fatal("Parse(unset) expected empty action error")
	}
}

func TestEnvEntryWithOnlyUnmatchedConditions(t *testing.T) {
	t.Parallel()
	const referenced = `
[global.actions.act]
"keys:env:X=1" = "a"
[global.remaps]
k = "@act"
`
	_, err := Parse([]byte(referenced), formats.TOML, lookupEnvOption(nil))
	if text := diag.FormatError(err, false); !strings.Contains(text, `undefined action "act"`) {
		t.Errorf("reference to dropped entry: unexpected diagnostics:\n%s", text)
	}
	const empty = `
[global.actions]
act = {}
`
	_, err = Parse([]byte(empty), formats.TOML, lookupEnvOption(nil))
	if text := diag.FormatError(err, false); !strings.Contains(text, `action "act" must contain exactly one action`) {
		t.Errorf("empty entry: unexpected diagnostics:\n%s", text)
	}
}

func TestEnvStateIncludes(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		child string
		want  string
	}{
		{"nested condition", "[global.remaps]\n'a:env:INNER=1' = 'badkey'", `unsupported remap destination key "badkey"`},
		{"syntax error", "[broken", "expected"},
		{"unreadable nested include", "'include:env:INNER=1' = 'missing.toml'", ""},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			writeIncludeFixture(t, dir, "child.toml", test.child)
			root := writeIncludeFixture(t, dir, "config.toml", "'include:env:OUTER=1' = 'child.toml'")
			var err error
			if _, loadErr := LoadFile(root, lookupEnvOption(nil), WithWarnings(func(found error) { err = found })); loadErr != nil {
				t.Fatalf("LoadFile() error = %v", loadErr)
			}
			if test.want == "" {
				if err != nil {
					t.Fatalf("LoadFile() warnings = %v", err)
				}
				return
			}
			if err == nil {
				t.Fatal("LoadFile() expected warnings")
			}
			text := diag.FormatError(err, false)
			if !strings.Contains(text, test.want) || !strings.Contains(text, filepath.Join(dir, "child.toml")) {
				t.Fatalf("LoadFile() diagnostics = %s, want %q in child.toml", text, test.want)
			}
		})
	}
}

func TestEnvStatesGrowLinearly(t *testing.T) {
	t.Parallel()
	const pairs = 40
	sets := make([][]ast.EnvCondition, 0, pairs)
	for i := range pairs {
		sets = append(sets, []ast.EnvCondition{
			{Name: fmt.Sprintf("A%d", i), Op: ast.EnvEqual, Value: "1"},
			{Name: fmt.Sprintf("B%d", i)},
		})
	}
	unset := func(string) (string, bool) { return "", false }
	// A and B each have one other outcome, and each pair adds one combined state.
	if got := len(envStates(envConditionSets{"": sets}, unset)); got != pairs*3 {
		t.Fatalf("len(envStates()) = %d, want %d", got, pairs*3)
	}
}

func TestEnvStatesWithSameDescription(t *testing.T) {
	t.Parallel()
	const src = `
[global.remaps]
"a:env:X=1 and Y=2" = "b"
"c:env:X=1:env:Y=2" = "badkey"
`
	_, err := parseWithWarnings([]byte(src), lookupEnvOption(nil))
	if text := diag.FormatError(err, false); !strings.Contains(text, `unsupported remap destination key "badkey" (when X=1 and Y=2)`) {
		t.Fatalf("unexpected diagnostics:\n%s", text)
	}
}

func TestEnvStateKeepsConditionsOfFilesWithUnreadableIncludes(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	root := writeIncludeFixture(t, dir, "config.toml", "'include:env:OUTER=1' = 'child.toml'\n")
	writeIncludeFixture(t, dir, "child.toml", "'include:env:INNER!=1' = 'missing.toml'\n[global.remaps]\n'a:env:INNER=1' = 'badkey'\n")
	var warnings error
	if _, err := LoadFile(root, lookupEnvOption(nil), WithWarnings(func(found error) { warnings = found })); err != nil {
		t.Fatalf("LoadFile() error = %v", err)
	}
	if warnings == nil {
		t.Fatal("expected warnings")
	}
	if text := diag.FormatError(warnings, false); !strings.Contains(text, `unsupported remap destination key "badkey" (when INNER=1 and OUTER=1)`) {
		t.Fatalf("unexpected warnings:\n%s", text)
	}
}

func TestDefinitionsOfUnreadableStatesAreValidated(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	root := writeIncludeFixture(t, dir, "config.toml", "'include:env:X=1' = ['child.toml', 'missing.toml']\n[global.remaps]\n'a:env:X=1' = 'badroot'\n'b:env:X=1' = '@inMissingFile'\n")
	writeIncludeFixture(t, dir, "child.toml", "[global.remaps]\nc = 'badchild'\n'd:env:Y=1' = 'badnested'\n'e:env:' = 'f'\n")
	var warnings error
	if _, err := LoadFile(root, lookupEnvOption(nil), WithWarnings(func(found error) { warnings = found })); err != nil {
		t.Fatalf("LoadFile() error = %v", err)
	}
	if warnings == nil {
		t.Fatal("expected warnings")
	}
	text := diag.FormatError(warnings, false)
	for _, want := range []string{
		`unsupported remap destination key "badroot" (when X=1)`,
		`unsupported remap destination key "badchild" (when X=1 and not overridden)`,
		`unsupported remap destination key "badnested" (when X=1 and Y=1)`,
		`invalid env condition in key "e:env:": missing variable name (when X=1)`,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in:\n%s", want, text)
		}
	}
	if strings.Contains(text, "inMissingFile") {
		t.Errorf("reported an action that the missing file may define:\n%s", text)
	}
}

func TestDecodedFileIsReused(t *testing.T) {
	t.Parallel()
	const source = "[global]\n'def:env:X=1' = ['a', { 'keys:env:X=1' = 'b' }]\n[global.remaps]\na = 'b'\n'a:env:X=1' = 'c'\n"
	traversal := newIncludeTraversal(nil, make(map[string]envFile))
	first, err := traversal.decode("config.toml", []byte(source), formats.TOML)
	if err != nil {
		t.Fatal(err)
	}
	fresh, err := decodeFile(&ast.Source{Path: "config.toml", Data: []byte(source)}, formats.TOML)
	if err != nil {
		t.Fatal(err)
	}
	// Sources split their lines on first use.
	first.source.Lines()
	fresh.source.Lines()
	for _, x := range []string{"1", "", "1"} {
		lookup := func(string) (string, bool) { return x, true }
		doc := first.resolve(lookup)
		(&validator{rootSource: doc.Source}).resolve(doc)
		if !reflect.DeepEqual(first.table, fresh.table) {
			t.Fatalf("resolving with X=%q changed the decoded file", x)
		}
	}
	if again, err := traversal.decode("config.toml", []byte(source), formats.TOML); err != nil || again.source != first.source {
		t.Fatalf("decode() did not reuse the file: %v", err)
	}
	if changed, err := traversal.decode("config.toml", []byte("[global]\n"), formats.TOML); err != nil || changed.source == first.source {
		t.Fatalf("decode() reused a file with other contents: %v", err)
	}
}

func TestEnvNameKey(t *testing.T) {
	t.Parallel()
	if got := envNameKey("windows", "Foo"); got != "FOO" {
		t.Errorf("windows key = %q, want FOO", got)
	}
	if got := envNameKey("linux", "Foo"); got != "Foo" {
		t.Errorf("linux key = %q, want Foo", got)
	}
}

func TestEnvStatesFollowVariableNameCase(t *testing.T) {
	t.Parallel()
	// These are the same variable on Windows, so the entry can never be active there.
	const src = "[global.remaps]\n'a:env:Foo=1:env:FOO=2' = 'badkey'\n"
	_, err := parseWithWarnings([]byte(src), lookupEnvOption(nil))
	if windows := runtime.GOOS == "windows"; (err == nil) != windows {
		t.Fatalf("warnings = %v, windows = %v", err, windows)
	}
}

func TestDefinitionsInConditionalIncludes(t *testing.T) {
	t.Parallel()
	const child = "[global.remaps]\n'a:env:M=b' = 'badb'\n'c:env:K=1' = 'badk'\n'c:env:K=1:env:L!=2' = 'd'\n"
	for name, tt := range map[string]struct {
		root string
		env  map[string]string
		want []string
	}{
		"inactive":        {"'include:env:M=a' = 'child.toml'\n", map[string]string{"L": "1"}, []string{`"badk" (when K=1 and M=a)`}},
		"active":          {"'include:env:M=a' = 'child.toml'\n", map[string]string{"M": "a"}, []string{`"badk" (when K=1)`}},
		"two conditions":  {"[\"env:M=a\"]\ninclude = 'child.toml'\n[\"env:M=b\"]\ninclude = 'child.toml'\n", nil, []string{`"badb" (when M=b)`, `"badk"`}},
		"other condition": {"'include:env:M!=c' = 'child.toml'\n", map[string]string{"M": "c"}, []string{`"badb" (when M=b)`, `"badk"`}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			root := writeIncludeFixture(t, dir, "config.toml", tt.root)
			writeIncludeFixture(t, dir, "child.toml", child)
			var warnings error
			if _, err := LoadFile(root, lookupEnvOption(tt.env), WithWarnings(func(found error) { warnings = found })); err != nil {
				t.Fatalf("LoadFile() error = %v", err)
			}
			issues := diag.Issues(warnings)
			if len(issues) != len(tt.want) {
				t.Fatalf("warnings = %v, want %q", issues, tt.want)
			}
			for i, issue := range issues {
				if !strings.Contains(issue.Error(), tt.want[i]) {
					t.Errorf("warning %d = %q, want %q", i, issue, tt.want[i])
				}
			}
		})
	}
}

func TestIncludesAfterUnreadableOneAreValidated(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	root := writeIncludeFixture(t, dir, "config.toml", "include = 'common.toml'\n'include:env:X=1' = ['missing.toml', 'broken.toml', 'common.toml']\n'include:env:Y=1' = ['nested.toml', 'common.toml', 'syntax.toml']\n")
	writeIncludeFixture(t, dir, "common.toml", "[global.remaps]\n'a:env:X=1' = 'badx'\n'b:env:Y=1' = 'bady'\n'c:env:X=1' = '@inMissingFile'\n")
	writeIncludeFixture(t, dir, "broken.toml", "[global.remaps]\nd = 'badd'\n")
	writeIncludeFixture(t, dir, "nested.toml", "include = 'missing.toml'\n")
	writeIncludeFixture(t, dir, "syntax.toml", "a = ]\n")
	var warnings error
	if _, err := LoadFile(root, lookupEnvOption(nil), WithWarnings(func(found error) { warnings = found })); err != nil {
		t.Fatalf("LoadFile() error = %v", err)
	}
	issues := diag.Issues(warnings)
	want := []string{`"badd" (when X=1`, `"badx" (when X=1)`, `"bady" (when Y=1)`, `(when Y=1)`}
	if len(issues) != len(want) {
		t.Fatalf("warnings = %v, want %q", issues, want)
	}
	for i, issue := range issues {
		if !strings.Contains(issue.Error(), want[i]) {
			t.Errorf("warning %d = %q, want %q", i, issue, want[i])
		}
	}
}
