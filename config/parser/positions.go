package parser

import (
	"bytes"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/pelletier/go-toml/v2"
	"github.com/pelletier/go-toml/v2/unstable"
	"github.com/zakuro9715/DvorakZ/config/diag"
)

type span struct {
	source *configSource
	offset int
	length int
}

type sourcePosition struct {
	key     span
	value   span
	content span
}

type sourcePositions map[string]sourcePosition

type positionIndexer struct {
	parser         unstable.Parser
	source         *configSource
	positions      sourcePositions
	explicitTables map[string]bool
}

func collectSourcePositions(data []byte, source *configSource) (sourcePositions, map[string]bool, error) {
	ix := positionIndexer{
		source:         source,
		positions:      make(sourcePositions),
		explicitTables: make(map[string]bool),
	}
	ix.parser.Reset(data)
	tablePath := ""
	arrayCounts := make(map[string]int)
	for ix.parser.NextExpression() {
		expression := ix.parser.Expression()
		if expression.Kind == unstable.Table || expression.Kind == unstable.ArrayTable {
			tablePath = ix.recordTablePositions(expression, arrayCounts)
			continue
		}
		if expression.Kind == unstable.KeyValue {
			if key := expression.Key(); key.Next() {
				ix.recordKeyValuePositions(expression, tablePath, key)
			}
		}
	}
	if err := ix.parser.Error(); err != nil {
		return nil, nil, err
	}
	return ix.positions, ix.explicitTables, nil
}

func (ix *positionIndexer) recordTablePositions(expression *unstable.Node, arrayCounts map[string]int) string {
	tablePath := ""
	key := expression.Key()
	for key.Next() {
		node := key.Node()
		tablePath = joinPath(tablePath, string(node.Data))
		pos := sourcePosition{key: ix.nodeSpan(node)}
		if _, exists := ix.positions[tablePath]; !exists {
			ix.positions[tablePath] = pos
		}
		if key.IsLast() && expression.Kind == unstable.ArrayTable {
			index := arrayCounts[tablePath]
			arrayCounts[tablePath]++
			tablePath = indexPath(tablePath, index)
			ix.positions[tablePath] = pos
		} else if count := arrayCounts[tablePath]; count > 0 {
			tablePath = indexPath(tablePath, count-1)
		}
	}
	if tablePath != "" {
		ix.explicitTables[tablePath] = true
	}
	return tablePath
}

func (ix *positionIndexer) recordKeyValuePositions(expression *unstable.Node, parent string, key unstable.Iterator) int {
	path := parent
	keySpan := ix.nodeSpan(key.Node())
	for !key.IsLast() {
		node := key.Node()
		path = joinPath(path, string(node.Data))
		if _, exists := ix.positions[path]; !exists {
			ix.positions[path] = sourcePosition{key: ix.nodeSpan(node)}
		}
		key.Next()
	}
	path = joinPath(path, string(key.Node().Data))
	raw := key.Node().Raw
	data := ix.parser.Data()
	start := len(data) - len(bytes.TrimLeft(data[raw.Offset+raw.Length:], " =\t"))
	value := expression.Value()
	end := ix.recordValuePositions(value, path, start)
	pos := sourcePosition{key: keySpan, value: ix.span(start, end-start)}
	if value.Kind == unstable.String {
		quote := stringDelimiterWidth(data[start:end])
		if end-start > 2*quote {
			pos.content = ix.span(start+quote, end-start-2*quote)
		}
	}
	ix.positions[path] = pos
	return end
}

// Container nodes expose only their opening delimiter or no raw range at all.
func (ix *positionIndexer) recordValuePositions(node *unstable.Node, path string, start int) int {
	data := ix.parser.Data()
	if node.Kind == unstable.Array {
		end := start + 1
		index := 0
		for child := node.Child(); child != nil; child = child.Next() {
			childPath := indexPath(path, index)
			first := skipContainerTrivia(data, end)
			end = ix.recordValuePositions(child, childPath, first)
			ix.positions[childPath] = sourcePosition{key: ix.span(first, end-first)}
			index++
		}
		return skipContainerTrivia(data, end) + 1
	}
	if node.Kind == unstable.InlineTable {
		ix.explicitTables[path] = true
		end := start + 1
		for child := node.Child(); child != nil; child = child.Next() {
			if key := child.Key(); key.Next() {
				end = ix.recordKeyValuePositions(child, path, key)
			}
		}
		return skipContainerTrivia(data, end) + 1
	}
	return int(node.Raw.Offset + node.Raw.Length)
}

func stringDelimiterWidth(raw []byte) int {
	if len(raw) >= 6 && raw[1] == raw[0] && raw[2] == raw[0] {
		return 3
	}
	return 1
}

func skipContainerTrivia(data []byte, offset int) int {
	for offset < len(data) {
		switch data[offset] {
		case ' ', '\t', '\r', '\n', ',':
			offset++
		case '#':
			newline := bytes.IndexByte(data[offset:], '\n')
			if newline < 0 {
				return len(data)
			}
			offset += newline + 1
		default:
			return offset
		}
	}
	return offset
}

func (ix *positionIndexer) nodeSpan(node *unstable.Node) span {
	return ix.span(int(node.Raw.Offset), int(node.Raw.Length))
}

func (ix *positionIndexer) span(offset, length int) span {
	return span{source: ix.source, offset: offset, length: length}
}

func (s *configSource) sourceLines() []string {
	if s.lines == nil && s.data != nil {
		s.lines = splitSourceLines(s.data)
	}
	return s.lines
}

func (s *configSource) location(offset, length int) diag.Location {
	line := 1 + bytes.Count(s.data[:offset], []byte{'\n'})
	col := offset - bytes.LastIndexByte(s.data[:offset], '\n')
	return diag.Location{Path: s.path, Line: line, Column: col, Length: length, Text: lineText(s.sourceLines(), line)}
}

func syntaxError(data []byte, path string, err error) *diag.SyntaxError {
	at := diag.Location{Path: path, Line: 1, Column: 1, Length: 1}
	if decodeError, ok := errors.AsType[*toml.DecodeError](err); ok {
		at.Line, at.Column = decodeError.Position()
	}
	at.Text = lineText(splitSourceLines(data), at.Line)
	return diag.NewSyntaxError(at, err, strings.TrimPrefix(err.Error(), "toml: "))
}

func lineText(lines []string, line int) string {
	if line < 1 || line > len(lines) {
		return ""
	}
	return lines[line-1]
}

func splitSourceLines(data []byte) []string {
	lines := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	for i := range lines {
		lines[i] = strings.TrimSuffix(lines[i], "\r")
	}
	return lines
}

func joinPath(parent, key string) string {
	segment := pathSegment(key)
	if parent == "" {
		return segment
	}
	return parent + "." + segment
}

func pathSegment(key string) string {
	if key == "" || strings.ContainsAny(key, ".[]\"") {
		return strconv.Quote(key)
	}
	return key
}

func (p *validator) reportf(path, format string, args ...any) {
	sp := p.positions[path].key
	for i := len(path) - 1; sp.source == nil && i >= 0; i-- {
		if path[i] == '.' || path[i] == '[' {
			sp = p.positions[path[:i]].key
		}
	}
	p.addFieldError(path, sp, fmt.Sprintf(format, args...))
}

func (p *validator) reportValuef(path, format string, args ...any) {
	if sp := p.positions[path].value; sp.source != nil {
		p.addFieldError(path, sp, fmt.Sprintf(format, args...))
		return
	}
	p.reportf(path, format, args...)
}

func (p *validator) reportContentf(path, format string, args ...any) {
	if sp := p.positions[path].content; sp.source != nil {
		p.addFieldError(path, sp, fmt.Sprintf(format, args...))
		return
	}
	p.reportValuef(path, format, args...)
}

func joinPathSlice(parts []string) string {
	path := ""
	for _, part := range parts {
		path = joinPath(path, part)
	}
	return path
}

func positionOffset(positions sourcePositions, path string) int {
	if pos := positions[path]; pos.key.source != nil {
		return pos.key.offset
	}
	return 0
}

func remapPositionPath(key, oldPrefix, newPrefix string) (string, bool) {
	if oldPrefix == "" {
		if key == "" {
			return newPrefix, true
		}
		if newPrefix == "" {
			return key, true
		}
		if strings.HasPrefix(key, "[") {
			return newPrefix + key, true
		}
		return newPrefix + "." + key, true
	}
	if key == oldPrefix {
		return newPrefix, true
	}
	if rest, ok := strings.CutPrefix(key, oldPrefix+"."); ok {
		if newPrefix == "" {
			return rest, true
		}
		return newPrefix + "." + rest, true
	}
	if rest, ok := strings.CutPrefix(key, oldPrefix+"["); ok {
		return newPrefix + "[" + rest, true
	}
	return "", false
}

func extractPositions(positions sourcePositions, oldPrefix, newPrefix string) sourcePositions {
	out := make(sourcePositions)
	for key, pos := range positions {
		if mapped, ok := remapPositionPath(key, oldPrefix, newPrefix); ok && (mapped != "" || key == oldPrefix) {
			out[mapped] = pos
		}
	}
	return out
}

func copyRemappedPositions(dst, src sourcePositions, oldPrefix, newPrefix string) {
	removePositions(dst, newPrefix)
	for key, pos := range src {
		if mapped, ok := remapPositionPath(key, oldPrefix, newPrefix); ok && mapped != "" {
			dst[mapped] = pos
		}
	}
}

func (p *validator) addFieldError(path string, sp span, message string) {
	at := diag.Location{Path: p.rootSource.path, Line: 1, Column: 1, Text: lineText(p.rootSource.sourceLines(), 1)}
	if sp.source != nil {
		at = sp.source.location(sp.offset, sp.length)
	}
	p.issues = append(p.issues, diag.NewFieldError(at, path, message))
}
