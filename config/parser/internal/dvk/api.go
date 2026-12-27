// Package dvk parses and writes DvorakZ configuration files in .dvk format.
package dvk

import (
	"io"

	"github.com/zakuro9715/DvorakZ/config/parser/internal/ast"
)

// Parse parses a .dvk configuration source into its top-level table.
func Parse(source *ast.Source) (*ast.ValueNode, error) {
	return parseTopLevelTable(source)
}

// Write formats and writes a validated AST document as .dvk syntax to w.
func Write(w io.Writer, doc ast.Document, defaultLayer string) error {
	return writeDocument(w, doc, defaultLayer)
}
