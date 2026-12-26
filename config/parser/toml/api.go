// Package toml parses and writes DvorakZ configuration files in .toml format.
package toml

import (
	"io"

	"github.com/zakuro9715/DvorakZ/config/ast"
)

// Parse parses a .toml configuration source into its top-level table.
// Keys with "env:" conditions are kept as written.
func Parse(source *ast.Source) (*ast.ValueNode, error) {
	return parseTable(source)
}

// Write formats and writes a validated AST document as .toml syntax to w.
func Write(w io.Writer, doc ast.Document, defaultLayer string) error {
	return writeDocument(w, doc, defaultLayer)
}

// SplitDefinition splits a TOML string definition node into key definition tokens.
// If splitting fails, it returns the offending source span and error message.
func SplitDefinition(node *ast.ValueNode) ([]ast.DefToken, ast.Span, string) {
	return splitDefinition(node)
}
