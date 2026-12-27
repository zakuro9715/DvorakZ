package dvk_test

import (
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/zakuro9715/DvorakZ/config/diag"
	"github.com/zakuro9715/DvorakZ/config/parser/internal/ast"
	"github.com/zakuro9715/DvorakZ/config/parser/internal/dvk"
)

type closedWriter struct{}

func (closedWriter) Write([]byte) (int, error) {
	return 0, io.ErrClosedPipe
}

func TestParseAndWrite(t *testing.T) {
	t.Parallel()

	src := &ast.Source{
		Path: "config.dvk",
		Data: []byte("default: base\nsrc { a b }\nbase {\n  def { c d }\n  remaps { a: b }\n}\n"),
	}
	table, err := dvk.Parse(src)
	require.NoError(t, err)
	doc := ast.DocumentFromTable(src, table)
	require.NotNil(t, doc.Src)
	require.NotNil(t, doc.Layers["base"])

	var out strings.Builder
	require.NoError(t, dvk.Write(&out, doc, "base"))
	assert.Equal(t, "default: base\n\nsrc {\n  a b\n}\n\nbase {\n  def {\n    c d\n  }\n  remaps {\n    a: b\n  }\n}\n", out.String())
}

func TestParseSyntaxError(t *testing.T) {
	t.Parallel()

	_, err := dvk.Parse(&ast.Source{Path: "bad.dvk", Data: []byte("global { remaps { a: \n")})
	_, ok := errors.AsType[*diag.SyntaxError](err)
	require.True(t, ok)
}

func TestParseInvalidUTF8(t *testing.T) {
	t.Parallel()

	// "日" in Shift-JIS.
	_, err := dvk.Parse(&ast.Source{Path: "sjis.dvk", Data: []byte("// \uFFFD 日\napp { exe: \x93\xFA.exe, layer: a }\n")})
	syntaxErr, ok := errors.AsType[*diag.SyntaxError](err)
	require.True(t, ok)
	assert.Contains(t, err.Error(), "invalid UTF-8 character")
	assert.Equal(t, 2, syntaxErr.Location().Line)
	assert.Equal(t, 12, syntaxErr.Location().Column)
}

func TestWriteScalarDefTokensAndError(t *testing.T) {
	t.Parallel()

	src := &ast.Source{Path: "config.toml", Data: []byte("a\nb")}
	doc := ast.NewDocument(src)
	doc.Src = &ast.EntryNode{
		Key: ast.SrcSection,
		Value: &ast.ValueNode{
			Kind:     ast.ValueScalar,
			FromTOML: true,
			DefTokens: []ast.DefToken{
				{Value: "a", Span: ast.Span{Source: src, Offset: 0, Length: 1}},
				{Value: ",", Escaped: true, Span: ast.Span{Source: src, Offset: 2, Length: 1}},
			},
		},
	}

	var out strings.Builder
	require.NoError(t, dvk.Write(&out, doc, ""))
	assert.Equal(t, "src {\n  a\n  {,}\n}\n", out.String())

	require.ErrorIs(t, dvk.Write(closedWriter{}, doc, ""), io.ErrClosedPipe)
}
