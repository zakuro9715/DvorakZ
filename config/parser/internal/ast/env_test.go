package ast_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/zakuro9715/DvorakZ/config/parser/internal/ast"
)

func TestParseEnvCondition(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		text, description, match, mismatch string
	}{
		{"A", "A is set", "x", ""},
		{" A = b c ", "A=b c", "b c", "b"},
		{"A!=1", "A!=1", "", "1"},
		{"A=x=y", "A=x=y", "x=y", "x"},
	} {
		cond, ok := ast.ParseEnvCondition(tt.text)
		require.True(t, ok, tt.text)
		assert.Equal(t, tt.description, cond.String())
		assert.True(t, cond.Match(tt.match), tt.text)
		assert.False(t, cond.Match(tt.mismatch), tt.text)
	}
	for _, text := range []string{"", "=1", "!=1", "A B=1", "A!B"} {
		_, ok := ast.ParseEnvCondition(text)
		assert.False(t, ok, text)
	}
}

func TestLayerKey(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "base", ast.LayerKey("base"))
	table := &ast.ValueNode{Kind: ast.ValueTable, Entries: make(map[string]*ast.EntryNode)}
	for _, name := range []string{"src", "global", "include", "app", "default", ast.LayerKey("src")} {
		key := ast.LayerKey(name)
		table.Entries[key] = &ast.EntryNode{Key: key, Value: &ast.ValueNode{Kind: ast.ValueTable}}
	}
	doc := ast.DocumentFromTable(&ast.Source{}, table)
	assert.Nil(t, doc.Src)
	assert.Nil(t, doc.App)
	assert.Len(t, doc.Layers, 6)
	for name, layer := range doc.Layers {
		assert.Equal(t, name, layer.Key)
	}
}

func TestAllEntries(t *testing.T) {
	t.Parallel()

	block := &ast.EntryNode{Conditions: []ast.EnvCondition{{Name: "A"}}}
	entry := &ast.EntryNode{Key: "c", Conditions: block.Conditions}
	table := &ast.ValueNode{
		Kind:         ast.ValueTable,
		Entries:      map[string]*ast.EntryNode{"b": {Key: "b"}, "a": {Key: "a"}},
		Conditionals: []*ast.EntryNode{block, entry},
	}
	assert.True(t, block.IsEnvBlock())
	assert.False(t, entry.IsEnvBlock())
	assert.False(t, table.IsEmptyTable())
	assert.True(t, (&ast.ValueNode{Kind: ast.ValueTable}).IsEmptyTable())

	for limit := 1; limit <= 4; limit++ {
		var got []string
		for item := range table.AllEntries() {
			got = append(got, item.Key)
			if len(got) == limit {
				break
			}
		}
		assert.Equal(t, []string{"a", "b", "", "c"}[:limit], got)
	}
}
