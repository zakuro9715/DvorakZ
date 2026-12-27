package dsl_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/zakuro9715/DvorakZ/testing/internal/dsl"
)

func TestTokens(t *testing.T) {
	for _, test := range []struct {
		text string
		want []string
	}{
		{"", nil},
		{"# comment only", nil},
		{"a:down\tb # comment\n c#d", []string{"a:down", "b", "c"}},
		{`clip:"a \"b\" # c" d`, []string{`clip:"a \"b\" # c"`, "d"}},
		{`unicode:" b unicode:"# c"`, []string{`unicode:"`, "b", `unicode:"`}},
		{"clip:\"a # b\nc", []string{`clip:"a # b`, "c"}},
	} {
		require.Equal(t, test.want, dsl.Tokens(test.text), test.text)
	}
}

func TestStripComments(t *testing.T) {
	require.Equal(t, "a \n\nclip:\"# b\" c", dsl.StripComments("a # comment\n# comment\nclip:\"# b\" c"))
}
