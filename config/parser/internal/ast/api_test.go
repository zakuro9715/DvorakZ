package ast_test

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/zakuro9715/DvorakZ/config/diag"
	"github.com/zakuro9715/DvorakZ/config/parser/internal/ast"
)

func TestSourceAndSpan(t *testing.T) {
	t.Parallel()

	src := &ast.Source{Path: "cfg.dvk", Data: []byte("ab\r\ncd\n")}
	assert.Equal(t, []string{"ab", "cd"}, src.Lines())
	assert.Equal(t, "ab", ast.LineText(src.Lines(), 1))
	assert.Empty(t, ast.LineText(src.Lines(), 0))
	assert.Empty(t, ast.LineText(src.Lines(), 3))

	loc := src.Location(4, 2)
	assert.Equal(t, diag.Location{Path: "cfg.dvk", Line: 2, Column: 1, Length: 2, Text: "cd"}, loc)

	var invalid ast.Span
	assert.False(t, invalid.Valid())

	sp := ast.Span{Source: src, Offset: 4, Length: 2}
	assert.True(t, sp.Valid())
	assert.Equal(t, loc, sp.Location())
}

func TestDocumentAndNodes(t *testing.T) {
	t.Parallel()

	src := &ast.Source{Path: "cfg.dvk", Data: []byte("a")}
	doc := ast.NewDocument(src)
	assert.Equal(t, src, doc.Source)
	assert.Empty(t, doc.Layers)

	sp := ast.Span{Source: src, Offset: 0, Length: 1}
	content := ast.Span{Source: src, Offset: 0, Length: 1}
	node := &ast.ValueNode{Kind: ast.ValueScalar, Span: sp}
	assert.Equal(t, sp, node.ContentSpan())
	node.Content = content
	assert.Equal(t, content, node.ContentSpan())

	assert.Equal(t, "block", node.SyntaxTerm("table", "block"))
	node.FromTOML = true
	assert.Equal(t, "table", node.SyntaxTerm("table", "block"))

	assert.Equal(t, "string", (&ast.ValueNode{Kind: ast.ValueScalar}).DescribeType())
	assert.Equal(t, "list", (&ast.ValueNode{Kind: ast.ValueArray}).DescribeType())
	assert.Equal(t, "array", (&ast.ValueNode{Kind: ast.ValueArray, FromTOML: true}).DescribeType())
	assert.Equal(t, "block", (&ast.ValueNode{Kind: ast.ValueTable}).DescribeType())
	assert.Equal(t, "table", (&ast.ValueNode{Kind: ast.ValueTable, FromTOML: true}).DescribeType())
	assert.Equal(t, "action", (&ast.ValueNode{Kind: ast.ValueCall}).DescribeType())
	assert.Equal(t, "number", (&ast.ValueNode{Kind: ast.ValueOther, TypeName: "number"}).DescribeType())
	assert.Equal(t, "unknown", (&ast.ValueNode{Kind: ast.ValueOther}).DescribeType())
}

func TestDocumentFromTable(t *testing.T) {
	t.Parallel()

	entries := func(kind ast.ValueKind) *ast.ValueNode {
		table := &ast.ValueNode{Kind: ast.ValueTable, Entries: make(map[string]*ast.EntryNode)}
		for _, key := range []string{"include", "default", "src", "global", "base"} {
			table.Entries[key] = &ast.EntryNode{Key: key, Value: &ast.ValueNode{Kind: kind}}
		}
		return table
	}
	src := &ast.Source{Path: "cfg.toml"}

	doc := ast.DocumentFromTable(src, entries(ast.ValueScalar))
	assert.Equal(t, src, doc.Source)
	assert.NotNil(t, doc.Include)
	assert.NotNil(t, doc.Startup)
	assert.NotNil(t, doc.Src)
	assert.NotNil(t, doc.Global)
	assert.Len(t, doc.Layers, 1)

	doc = ast.DocumentFromTable(src, entries(ast.ValueTable))
	assert.Nil(t, doc.Include)
	assert.Nil(t, doc.Startup)
	assert.Contains(t, doc.Layers, "include")
	assert.Contains(t, doc.Layers, "default")
}

func TestPathAndFieldHelpers(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "global", ast.JoinPath("", "global"))
	assert.Equal(t, `global."a.b"`, ast.JoinPath("global", "a.b"))
	assert.Equal(t, `""`, ast.JoinPath("", ""))
	assert.Equal(t, "items[2]", ast.IndexPath("items", 2))

	assert.True(t, ast.IsShiftingDefinitionField("def-ctrl"))
	assert.True(t, ast.IsShiftingDefinitionField("def:shift"))
	assert.False(t, ast.IsShiftingDefinitionField("def"))

	assert.True(t, ast.IsTapOptionsTable(map[string]*ast.EntryNode{"to": {}}))
	assert.True(t, ast.IsTapOptionsTable(map[string]*ast.EntryNode{"timeout": {}}))
	assert.False(t, ast.IsTapOptionsTable(map[string]*ast.EntryNode{"other": {}}))
}

func TestActionAndUnescapeHelpers(t *testing.T) {
	t.Parallel()

	assert.True(t, ast.IsNoArgAction("noop"))
	assert.True(t, ast.IsNoArgAction("_"))
	assert.False(t, ast.IsNoArgAction("keys"))

	assert.True(t, ast.IsDelayShorthand("10ms"))
	assert.True(t, ast.IsDelayShorthand(".5s"))
	assert.False(t, ast.IsDelayShorthand("x"))
	assert.False(t, ast.IsDelayShorthand("10"))
	assert.False(t, ast.IsDelayShorthand("+s"))
	assert.False(t, ast.IsDelayShorthand("1 0s"))

	assert.True(t, ast.IsActionWord("pause"))
	assert.True(t, ast.IsActionWord("100ms"))
	assert.True(t, ast.IsActionWord("@act"))
	assert.False(t, ast.IsActionWord("@"))
	assert.False(t, ast.IsActionWord("a"))

	got, err := ast.UnescapeKeyName("a")
	require.NoError(t, err)
	assert.Equal(t, "a", got)

	got, err = ast.UnescapeKeyName("{,}")
	require.NoError(t, err)
	assert.Equal(t, ",", got)

	_, err = ast.UnescapeKeyName("a{b}")
	require.Error(t, err)
	_, err = ast.UnescapeKeyName("{}")
	require.Error(t, err)
	_, err = ast.UnescapeKeyName("{a{b}}")
	require.Error(t, err)

	got, err = ast.UnescapeRemapKey("C-{")
	require.NoError(t, err)
	assert.Equal(t, "C-{", got)

	got, err = ast.UnescapeRemapKey("{,}")
	require.NoError(t, err)
	assert.Equal(t, ",", got)
}

func TestNewValidationErrorSortsFields(t *testing.T) {
	t.Parallel()

	err := ast.NewValidationError([]*diag.FieldError{
		diag.NewFieldError(diag.Location{Path: "b.dvk", Line: 2, Column: 1}, "x", "second"),
		diag.NewFieldError(diag.Location{Path: "a.dvk", Line: 5, Column: 3}, "y", "first"),
	})
	verr, ok := errors.AsType[*diag.ValidationError](err)
	require.True(t, ok)
	issues := verr.Unwrap()
	require.Len(t, issues, 2)
	assert.Contains(t, issues[0].Error(), "first")
	assert.Contains(t, issues[1].Error(), "second")
}
