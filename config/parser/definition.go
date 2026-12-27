package parser

import (
	"fmt"
	"slices"
	"strings"

	"github.com/mattn/go-runewidth"

	"github.com/zakuro9715/DvorakZ/config/parser/internal/ast"
	"github.com/zakuro9715/DvorakZ/config/parser/internal/toml"
	"github.com/zakuro9715/DvorakZ/keys"
)

func (v *validator) parseChordArg(raw string, sp ast.Span, path, context string, fromTOML, quoted bool) (keys.Chord, bool) {
	tok, ok := v.unescapeToken(raw, sp, path, fromTOML, quoted)
	if !ok {
		return keys.Chord{}, false
	}
	return v.parseChordToken(tok, path, context)
}

func (v *validator) unescapeToken(raw string, sp ast.Span, path string, fromTOML, quoted bool) (ast.DefToken, bool) {
	if !fromTOML && quoted {
		return ast.DefToken{Value: raw, Span: sp}, true
	}
	unescape := ast.UnescapeKeyName
	if fromTOML {
		unescape = ast.UnescapeRemapKey
	}
	name, err := unescape(raw)
	if err != nil {
		v.addError(path, sp, err.Error())
		return ast.DefToken{}, false
	}
	return ast.DefToken{Value: name, Escaped: name != raw, Span: sp}, true
}

func (v *validator) definitionTokens(node *ast.ValueNode, path string) []ast.DefToken {
	switch node.Kind {
	case ast.ValueDefBlock:
		if len(node.Items) == 0 {
			v.addError(path, node.Span, path+" must contain at least one key")
			return nil
		}
		tokens := make([]ast.DefToken, len(node.Items))
		for i, item := range node.Items {
			sp := item.Span
			if item.Quoted {
				sp = item.ContentSpan()
			}
			tokens[i] = ast.DefToken{Value: item.Scalar, Escaped: item.Escaped, Span: sp}
		}
		return tokens
	case ast.ValueArray:
		if len(node.Items) == 0 {
			v.addError(path, node.Span, path+" must contain at least one key")
			return nil
		}
		tokens := make([]ast.DefToken, len(node.Items))
		valid := true
		for i, item := range node.Items {
			itemPath := ast.IndexPath(path, i)
			if item.Kind != ast.ValueScalar {
				v.addError(itemPath, item.Span, itemPath+" must be a string")
				valid = false
				continue
			}
			var ok bool
			tokens[i], ok = v.unescapeToken(item.Scalar, item.Span, itemPath, false, false)
			valid = valid && ok
		}
		if !valid {
			return nil
		}
		return tokens
	case ast.ValueScalar:
		return v.splitTOMLDefinition(node, path)
	case ast.ValueTable, ast.ValueCall, ast.ValueOther:
	}
	v.addError(path, node.Span, path+" must be a "+node.SyntaxTerm("string or string array", "definition block"))
	return nil
}

func (v *validator) splitTOMLDefinition(node *ast.ValueNode, path string) []ast.DefToken {
	tokens, errSpan, errMsg := toml.SplitDefinition(node)
	if errMsg != "" {
		v.addError(path, errSpan, errMsg)
		return nil
	}
	if len(tokens) == 0 {
		v.addError(path, node.Span, path+" must contain at least one key")
		return nil
	}
	node.DefTokens = tokens
	return tokens
}

func (v *validator) checkDefinitionLength(path string, node *ast.ValueNode, tokens []ast.DefToken) bool {
	count := len(node.Items)
	if tokens != nil {
		count = len(tokens)
	}
	aligned := v.source != nil && len(v.source) == count
	if len(v.sourceTokens) == count || v.sourceTokens == nil || v.standalone {
		return aligned
	}

	var targetSpans []ast.Span
	for _, token := range tokens {
		targetSpans = append(targetSpans, token.Span)
	}
	for _, item := range node.Items {
		targetSpans = append(targetSpans, item.Span)
	}
	sourceSpans := make([]ast.Span, 0, len(v.sourceTokens))
	for _, token := range v.sourceTokens {
		sourceSpans = append(sourceSpans, token.Span)
	}
	sourceRows := definitionRows(sourceSpans)
	targetRows := definitionRows(targetSpans)
	if !definitionRowsAligned(sourceRows, targetRows) {
		targetRows = splitDefinitionRows(slices.Concat(targetRows...), sourceRows)
	}

	var message strings.Builder
	fmt.Fprintf(&message, "source and layer definitions have different lengths: %d and %d", len(v.sourceTokens), count)
	for i := range max(len(sourceRows), len(targetRows)) {
		var sourceRow, targetRow []string
		if i < len(sourceRows) {
			sourceRow = sourceRows[i]
		}
		if i < len(targetRows) {
			targetRow = targetRows[i]
		}
		writeDefinitionComparison(&message, sourceRow, targetRow)
	}
	v.addError(path, node.Span, message.String())
	return false
}

// definitionRows groups entries by line. An entry spanning lines keeps the entries after it on its row.
func definitionRows(spans []ast.Span) [][]string {
	var rows [][]string
	escape := strings.NewReplacer("\r", `\r`, "\t", `\t`)
	lastLine := 0
	for _, span := range spans {
		raw := string(span.Source.Data[span.Offset : span.Offset+span.Length])
		line := span.Location().Line
		if line != lastLine {
			rows = append(rows, nil)
		}
		lastLine = line + strings.Count(raw, "\n")
		if first, _, multiline := strings.Cut(raw, "\n"); multiline {
			raw = strings.TrimSpace(first) + " ..."
		}
		rows[len(rows)-1] = append(rows[len(rows)-1], escape.Replace(raw))
	}
	return rows
}

// definitionRowsAligned reports whether comparing row by row marks only as many entries as the
// lengths differ by. Otherwise the line breaks differ and present entries would be marked.
func definitionRowsAligned(source, target [][]string) bool {
	missing, extra := 0, 0
	for i := range max(len(source), len(target)) {
		diff := 0
		if i < len(source) {
			diff += len(source[i])
		}
		if i < len(target) {
			diff -= len(target[i])
		}
		missing += max(0, diff)
		extra += max(0, -diff)
	}
	return missing == 0 || extra == 0
}

// splitDefinitionRows breaks entries at the source row widths, with any extra entries on a final row.
func splitDefinitionRows(entries []string, source [][]string) [][]string {
	rows := make([][]string, 0, len(source)+1)
	for _, row := range source {
		width := min(len(row), len(entries))
		rows = append(rows, entries[:width])
		entries = entries[width:]
	}
	if len(entries) > 0 {
		rows = append(rows, entries)
	}
	return rows
}

func writeDefinitionComparison(message *strings.Builder, source, target []string) {
	var sourceLine, targetLine strings.Builder
	count := max(len(source), len(target))
	for i := range count {
		sourceEntry, targetEntry := "<extra>", "<missing>"
		if i < len(source) {
			sourceEntry = source[i]
		}
		if i < len(target) {
			targetEntry = target[i]
		}
		sourceLine.WriteString(sourceEntry)
		targetLine.WriteString(targetEntry)
		if i+1 < count {
			sourceWidth, targetWidth := runewidth.StringWidth(sourceEntry), runewidth.StringWidth(targetEntry)
			width := max(sourceWidth, targetWidth) + 1
			sourceLine.WriteString(strings.Repeat(" ", width-sourceWidth))
			targetLine.WriteString(strings.Repeat(" ", width-targetWidth))
		}
	}
	fmt.Fprintf(message, "\n  src: %s\n  def: %s", sourceLine.String(), targetLine.String())
}
