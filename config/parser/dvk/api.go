// Package dvk parses and writes DvorakZ configuration files in .dvk format.
package dvk

import (
	"io"

	"github.com/zakuro9715/DvorakZ/config/ast"
)

// Parse parses a .dvk configuration source into a format-independent AST document.
func Parse(source *ast.Source) (ast.Document, error) {
	return parseDocument(source)
}

// Write formats and writes a validated AST document as .dvk syntax to w.
func Write(w io.Writer, doc ast.Document, defaultLayer string) error {
	return writeDocument(w, doc, defaultLayer)
}
