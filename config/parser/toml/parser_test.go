package toml

import (
	"errors"
	"strings"
	"testing"

	"github.com/zakuro9715/DvorakZ/config/diag"
)

func hasErrorMessage(err error, want string) bool {
	issues, ok := validationIssues(err)
	if !ok {
		return false
	}
	for _, diagnostic := range issues {
		if strings.Contains(diagnostic.Error(), want) {
			return true
		}
	}
	return false
}

func TestValidationErrorUnwrapReturnsIndependentCopy(t *testing.T) {
	_, err := Parse([]byte("[global]\nunknown = true\n"))
	validation, ok := errors.AsType[*diag.ValidationError](err)
	if !ok {
		t.Fatalf("Parse() = %v, want validation error", err)
	}
	children := validation.Unwrap()
	children[0] = nil
	child, ok := errors.AsType[*diag.FieldError](err)
	if !ok || child.Field() != "global.unknown" || child.Location().Text != "unknown = true" {
		t.Fatalf("field error = %#v, want global.unknown and its source line", child)
	}
}

func validationIssues(err error) ([]*diag.FieldError, bool) {
	validation, ok := errors.AsType[*diag.ValidationError](err)
	if !ok {
		return nil, false
	}
	issues := make([]*diag.FieldError, 0)
	for _, child := range validation.Unwrap() {
		field, ok := errors.AsType[*diag.FieldError](child)
		if !ok {
			return nil, false
		}
		issues = append(issues, field)
	}
	return issues, true
}

func TestValidationErrorWithoutIssuesHasDefaultSummary(t *testing.T) {
	if got := (&diag.ValidationError{}).Error(); got != "invalid configuration" {
		t.Errorf("Error() = %q, want default summary", got)
	}
}

func TestParseMultiActionAtAndAboveReferenceStepLimit(t *testing.T) {
	data := `
[meta]
default = "base"

[global.actions]
leaf = { send-keys = "a" }
full = [
` + strings.Repeat(`"@leaf",`, maxReferencedActionSteps) + `
]

[global.remaps]
x = "@full"

[base]
`
	loaded, err := Parse([]byte(data))
	if err != nil {
		t.Fatalf("Parse() at the reference limit: %v", err)
	}
	if got := len(loaded.Global.Actions["full"].Actions); got != maxReferencedActionSteps {
		t.Errorf("expanded steps = %d, want %d", got, maxReferencedActionSteps)
	}

	_, err = Parse([]byte(data + `
[base.actions]
overflow = ["@full", "@leaf"]
`))
	issues, ok := validationIssues(err)
	if !ok || len(issues) != 1 {
		t.Fatalf("Parse() error = %v, want one reference limit error", err)
	}
	if got := issues[0]; got.Field() != "base.actions.overflow[1]" || !strings.Contains(got.Error(), "referenced steps") {
		t.Errorf("validation error = %q at %q, want reference limit error at the second reference", got.Error(), got.Field())
	}
}

func TestParseConfigExpansionLimitCountsKeysAcrossScopes(t *testing.T) {
	data := `
[meta]
default = "base"

[global.actions]
long = { send-keys = "` + strings.Repeat("a ", 4095) + `" }
unused = [` + strings.Repeat(`"@long",`, 8) + `]

[global.remaps]
x = "@long"

[base.actions]
unused = [` + strings.Repeat(`"@long",`, 9) + `]
`
	_, err := Parse([]byte(data))
	issues, ok := validationIssues(err)
	if !ok || len(issues) != 1 {
		t.Fatalf("Parse() error = %v, want one configuration expansion error", err)
	}
	if got := issues[0]; got.Field() != "base.actions.unused[8]" || !strings.Contains(got.Error(), "configuration limit") {
		t.Errorf("validation error = %q at %q, want configuration limit error at the ninth local reference", got.Error(), got.Field())
	}
}

func TestParseInlineRemapEnforcesExpansionLimits(t *testing.T) {
	repeatedSteps := strings.Repeat(`"@s", `, 2050)
	overCostBody := "[global.actions]\ns = { keys = \"" + strings.Repeat("a ", 64) + "\" }\n[global.remaps]\na = [" + repeatedSteps[:len(repeatedSteps)-2] + "]\n"

	tests := []struct {
		name string
		data string
		want string
	}{
		{
			name: "inline multi exceeds reference step limit",
			data: "[global.actions]\ns = [{ send-keys = \"a\" }, { send-keys = \"b\" }]\n[global.remaps]\na = [" + repeatedSteps[:len(repeatedSteps)-2] + "]\n",
			want: `action "a" exceeds the limit of 4096 referenced steps`,
		},
		{
			name: "inline multi exceeds config reference cost",
			data: overCostBody,
			want: "action references exceed the configuration limit of 65536 expanded steps and keys",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := Parse([]byte(test.data))
			if err == nil || !hasErrorMessage(err, test.want) {
				t.Fatalf("Parse() error = %v, want %q", err, test.want)
			}
		})
	}
}

func TestParseInlineDefinitionRejectsExcessReferencedSteps(t *testing.T) {
	steps := strings.Repeat(`"@s", `, 2049) + `"@s"`
	data := "[src]\ndef = '1'\n[global.actions]\ns = [{ send-keys = 'a' }, { send-keys = 'b' }]\n[base]\ndef = [[" + steps + "]]\n"
	_, err := Parse([]byte(data))
	const want = "exceeds the limit of 4096 referenced steps"
	if !hasErrorMessage(err, want) {
		t.Fatalf("Parse() error = %v, want %q", err, want)
	}
}

func TestStringDefinitionTokensReportsUnclosedBraceWithoutPosition(t *testing.T) {
	p := validator{rootSource: &configSource{path: "config.toml", lines: []string{`def = "{unclosed"`}}}
	if tokens := p.stringDefinitionTokens("{unclosed", "base.def"); tokens != nil {
		t.Fatalf("stringDefinitionTokens() = %#v, want nil", tokens)
	}
	if len(p.issues) != 1 || !strings.Contains(p.issues[0].Error(), "unclosed {") {
		t.Fatalf("issues = %#v, want single unclosed { error", p.issues)
	}
}

func TestValidationErrorSummaryIncludesIssueCountAndFirstMessage(t *testing.T) {
	_, err := Parse([]byte("[global]\nhotkeys = []\nremaps = { unknown = 'ctrl' }\n"))
	validation, ok := errors.AsType[*diag.ValidationError](err)
	if !ok || len(validation.Unwrap()) != 2 {
		t.Fatalf("Parse() = %v, want two validation errors", err)
	}
	want := `invalid configuration (2 issues): unsupported [global] field "hotkeys"`
	if got := validation.Error(); got != want {
		t.Errorf("Error() = %q, want %q", got, want)
	}
}
