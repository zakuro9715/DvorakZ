package diff_test

import (
	"reflect"
	"strings"
	"testing"

	fatihcolor "github.com/fatih/color"

	"github.com/zakuro9715/DvorakZ/testing/diff"
)

func TestTokensAlignsAndMarksDifferences(t *testing.T) {
	got := diff.Tokens("a x c", "a longer c")
	want := []diff.Column{
		{Want: "a", Got: "a"},
		{Want: "x", Got: "longer", Different: true},
		{Want: "c", Got: "c"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("columns = %#v, want %#v", got, want)
	}
}

func TestTokensAlignsInsertions(t *testing.T) {
	got := diff.Tokens("a", "a b")
	want := []diff.Column{
		{Want: "a", Got: "a"},
		{Got: "b", Different: true},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("columns = %#v, want %#v", got, want)
	}
}

func TestTokensPairsReplacementRuns(t *testing.T) {
	got := diff.Tokens("0x41 0x41 0x43", "0x42 0x42 0x43")
	want := []diff.Column{
		{Want: "0x41", Got: "0x42", Different: true},
		{Want: "0x41", Got: "0x42", Different: true},
		{Want: "0x43", Got: "0x43"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("columns = %#v, want %#v", got, want)
	}
}

func TestTokensPrefersReplacementOverSharedTokenAlignment(t *testing.T) {
	got := diff.Tokens("0x41 0x42 0x43", "0x42 0x42 0x43")
	want := []diff.Column{
		{Want: "0x41", Got: "0x42", Different: true},
		{Want: "0x42", Got: "0x42"},
		{Want: "0x43", Got: "0x43"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("columns = %#v, want %#v", got, want)
	}
}

func TestFormatColorsAndAlignsTokens(t *testing.T) {
	previousColor := fatihcolor.NoColor
	fatihcolor.NoColor = true
	t.Cleanup(func() {
		fatihcolor.NoColor = previousColor
	})

	want, got := diff.Format("a x c", "a longer c")
	if want != "\x1b[38;2;255;95;135ma \x1b[7mx\x1b[27m"+strings.Repeat(" ", 6)+"c\x1b[0;22;0;0;0m" {
		t.Errorf("want = %q", want)
	}

	if got != "\x1b[38;2;95;215;135ma \x1b[7mlonger\x1b[27m c\x1b[0;22;0;0;0m" {
		t.Errorf("got = %q", got)
	}
}

func TestFormatterDisableColor(t *testing.T) {
	formatter := diff.NewFormatter().DisableColor()
	want, got := formatter.Format("a x c", "a longer c")
	if want != "a x      c" {
		t.Errorf("want = %q", want)
	}
	if got != "a longer c" {
		t.Errorf("got = %q", got)
	}
}

func TestFormatterPreservesExpectedLineBreaks(t *testing.T) {
	formatter := diff.NewFormatter().DisableColor()
	for _, test := range []struct {
		name, expected, actual, want, got string
	}{
		{
			name: "blank lines and insertion",
			expected: `
a

b
`,
			actual: "a x b",
			want: `
a

b
`,
			got: `
a x

b
`,
		},
		{
			name: "deleted line",
			expected: `a
x
b`,
			actual: "a b",
			want: `a
x
b`,
			got: `a

b`,
		},
		{
			name: "no expected tokens",
			expected: " " + `

`,
			actual: "a b",
			want: `

`,
			got: "a b",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			want, got := formatter.Format(test.expected, test.actual)
			if want != test.want || got != test.got {
				t.Errorf("Format() = (%q, %q), want (%q, %q)", want, got, test.want, test.got)
			}
		})
	}
}

func TestFormatUnifiedPreservesBlankLines(t *testing.T) {
	formatter := diff.NewFormatter().DisableColor()
	got := formatter.FormatUnified(`a

x
b`, `a
b`)
	want := `  a

- x
+` + " " + `
  b`
	if got != want {
		t.Errorf("FormatUnified() = %q, want %q", got, want)
	}

	got = formatter.FormatUnified(`

`, "a")
	if got != "- \n+ a\n\n" {
		t.Errorf("FormatUnified() = %q, want an added token followed by blank lines", got)
	}
}
