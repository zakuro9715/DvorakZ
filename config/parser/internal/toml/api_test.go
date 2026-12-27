package toml_test

import (
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/zakuro9715/DvorakZ/config/diag"
	"github.com/zakuro9715/DvorakZ/config/parser/internal/ast"
	"github.com/zakuro9715/DvorakZ/config/parser/internal/toml"
)

type closedWriter struct{}

func (closedWriter) Write([]byte) (int, error) {
	return 0, io.ErrClosedPipe
}

func TestParseAndWrite(t *testing.T) {
	t.Parallel()

	src := &ast.Source{
		Path: "config.toml",
		Data: []byte("default = 'base'\n[base.remaps]\na = 'b'\n"),
	}
	table, _, err := toml.Parse(src)
	require.NoError(t, err)
	doc := ast.DocumentFromTable(src, table)
	require.NotNil(t, doc.Layers["base"])

	var out strings.Builder
	require.NoError(t, toml.Write(&out, doc, "base"))
	assert.Equal(t, "default = 'base'\n\n[base]\n[base.remaps]\na = 'b'\n", out.String())

	require.ErrorIs(t, toml.Write(closedWriter{}, doc, "base"), io.ErrClosedPipe)
}

func TestParseMarksExplicitTables(t *testing.T) {
	t.Parallel()

	src := &ast.Source{Data: []byte("[a.b]\nc.d = 1\ne = {}\nf = [{}]\n[[g]]\n")}
	table, _, err := toml.Parse(src)
	require.NoError(t, err)
	a := table.Entries["a"].Value
	b := a.Entries["b"].Value
	assert.False(t, a.Explicit)
	assert.True(t, b.Explicit)
	assert.False(t, b.Entries["c"].Value.Explicit)
	assert.True(t, b.Entries["e"].Value.Explicit)
	assert.True(t, b.Entries["f"].Value.Items[0].Explicit)
	assert.True(t, table.Entries["g"].Value.Items[0].Explicit)
}

func TestParseSyntaxError(t *testing.T) {
	t.Parallel()

	_, _, err := toml.Parse(&ast.Source{Path: "bad.toml", Data: []byte("[global\n")})
	_, ok := errors.AsType[*diag.SyntaxError](err)
	require.True(t, ok)
}

func TestSplitDefinition(t *testing.T) {
	t.Parallel()

	src := &ast.Source{Path: "m.toml", Data: []byte(`"abc"`)}
	sp := ast.Span{Source: src, Offset: 0, Length: 5}

	tokens, errSpan, errMsg := toml.SplitDefinition(&ast.ValueNode{Kind: ast.ValueScalar, Span: sp, FromTOML: true, Scalar: "xy"})
	assert.Empty(t, errMsg)
	assert.False(t, errSpan.Valid())
	require.Len(t, tokens, 1)
	assert.Equal(t, sp, tokens[0].Span)

	tokens, errSpan, errMsg = toml.SplitDefinition(&ast.ValueNode{Kind: ast.ValueScalar, Span: sp, FromTOML: true, Scalar: "{bad"})
	assert.Nil(t, tokens)
	assert.Equal(t, sp, errSpan)
	assert.Contains(t, errMsg, "unclosed {")

	tokens, errSpan, errMsg = toml.SplitDefinition(&ast.ValueNode{Kind: ast.ValueScalar, Span: sp, FromTOML: true, Scalar: "  "})
	assert.Empty(t, tokens)
	assert.False(t, errSpan.Valid())
	assert.Empty(t, errMsg)
}
