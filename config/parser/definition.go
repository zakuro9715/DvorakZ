package parser

import (
	"cmp"
	"fmt"
	"maps"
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

	var target []definitionEntry
	for _, token := range tokens {
		target = append(target, definitionEntry{token.Span, spanText(token.Span)})
	}
	for _, item := range node.Items {
		target = append(target, definitionEntry{item.Span, definitionText(item)})
	}
	source := make([]definitionEntry, 0, len(v.sourceTokens))
	for _, token := range v.sourceTokens {
		source = append(source, definitionEntry{token.Span, spanText(token.Span)})
	}
	sourceRows := definitionRows(source)
	targetRows := definitionRows(target)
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

type definitionEntry struct {
	span ast.Span
	text string
}

func spanText(span ast.Span) string {
	return string(span.Source.Data[span.Offset : span.Offset+span.Length])
}

// definitionText returns the source of an entry. The span of a table written with a TOML header
// or dotted keys covers only its key, so the table is written inline instead.
func definitionText(node *ast.ValueNode) string {
	text := spanText(node.Span)
	if node.Kind != ast.ValueTable || strings.HasPrefix(text, "{") {
		return text
	}
	entries := slices.SortedFunc(maps.Values(node.Entries), func(a, b *ast.EntryNode) int {
		return cmp.Compare(a.KeySpan.Offset, b.KeySpan.Offset)
	})
	fields := make([]string, len(entries))
	for i, entry := range entries {
		fields[i] = entry.Key + " = " + definitionText(entry.Value)
	}
	return "{ " + strings.Join(fields, ", ") + " }"
}

// definitionRows groups entries by line. An entry spanning lines keeps the entries after it on its row.
func definitionRows(entries []definitionEntry) [][]string {
	var rows [][]string
	escape := strings.NewReplacer("\r", `\r`, "\t", `\t`)
	lastLine := 0
	for _, entry := range entries {
		line := entry.span.Location().Line
		if line != lastLine {
			rows = append(rows, nil)
		}
		lastLine = line + strings.Count(spanText(entry.span), "\n")
		text := entry.text
		if first, _, multiline := strings.Cut(text, "\n"); multiline {
			text = strings.TrimSpace(first) + " ..."
		}
		rows[len(rows)-1] = append(rows[len(rows)-1], escape.Replace(text))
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
