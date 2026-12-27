package toml

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	gotoml "github.com/pelletier/go-toml/v2"
	"github.com/pelletier/go-toml/v2/unstable"

	"github.com/zakuro9715/DvorakZ/config/diag"
	"github.com/zakuro9715/DvorakZ/config/parser/internal/ast"
)

type spanPair struct {
	key     ast.Span
	value   ast.Span
	content ast.Span
	// explicit marks a table written with its own header or braces.
	explicit bool
}

type positionCollector struct {
	parser unstable.Parser
	source *ast.Source
	spans  map[string]spanPair
}

func parseTable(source *ast.Source) (*ast.ValueNode, []*diag.FieldError, error) {
	var raw map[string]any
	if err := gotoml.Unmarshal(source.Data, &raw); err != nil {
		return nil, nil, syntaxError(source, err)
	}
	b := nodeBuilder{spans: collectSpans(source)}
	table := b.valueToNode(raw, "")
	return table, b.issues, nil
}

func syntaxError(source *ast.Source, err error) error {
	at := diag.Location{Path: source.Path, Line: 1, Column: 1, Length: 1}
	if decodeErr, ok := errors.AsType[*gotoml.DecodeError](err); ok {
		at.Line, at.Column = decodeErr.Position()
	}
	at.Text = ast.LineText(source.Lines(), at.Line)
	return diag.NewSyntaxError(at, err, strings.TrimPrefix(err.Error(), "toml: "))
}

func collectSpans(source *ast.Source) map[string]spanPair {
	c := positionCollector{
		source: source,
		spans:  make(map[string]spanPair),
	}
	c.parser.Reset(source.Data)
	tablePath := ""
	arrayCounts := make(map[string]int)
	for c.parser.NextExpression() {
		expr := c.parser.Expression()
		if expr.Kind == unstable.Table || expr.Kind == unstable.ArrayTable {
			tablePath = c.recordHeader(expr, arrayCounts)
			continue
		}
		if expr.Kind == unstable.KeyValue {
			if key := expr.Key(); key.Next() {
				c.recordKeyValue(expr, tablePath, key)
			}
		}
	}
	return c.spans
}

func (c *positionCollector) recordHeader(expr *unstable.Node, arrayCounts map[string]int) string {
	path := ""
	key := expr.Key()
	for key.Next() {
		node := key.Node()
		path = ast.JoinPath(path, string(node.Data))
		sp := c.makeSpan(int(node.Raw.Offset), int(node.Raw.Length))
		if _, exists := c.spans[path]; !exists {
			c.spans[path] = spanPair{key: sp}
		}
		if key.IsLast() && expr.Kind == unstable.ArrayTable {
			idx := arrayCounts[path]
			arrayCounts[path] = idx + 1
			path = ast.IndexPath(path, idx)
			c.spans[path] = spanPair{key: sp}
		} else if count := arrayCounts[path]; count > 0 {
			path = ast.IndexPath(path, count-1)
		}
	}
	pair := c.spans[path]
	pair.explicit = true
	c.spans[path] = pair
	return path
}

func (c *positionCollector) recordKeyValue(expr *unstable.Node, parent string, key unstable.Iterator) int {
	path := parent
	firstSpan := c.nodeSpan(key.Node())
	for !key.IsLast() {
		node := key.Node()
		path = ast.JoinPath(path, string(node.Data))
		if _, exists := c.spans[path]; !exists {
			c.spans[path] = spanPair{key: c.nodeSpan(node)}
		}
		key.Next()
	}
	path = ast.JoinPath(path, string(key.Node().Data))
	raw := key.Node().Raw
	data := c.parser.Data()
	start := len(data) - len(bytes.TrimLeft(data[raw.Offset+raw.Length:], " =\t"))
	valNode := expr.Value()
	end := c.recordValue(valNode, path, start)
	pair := spanPair{
		key:   firstSpan,
		value: c.makeSpan(start, end-start),
		// Only read for tables.
		explicit: true,
	}
	if valNode.Kind == unstable.String {
		q := quoteWidth(data[start:end])
		if end-start > 2*q {
			pair.content = c.makeSpan(start+q, end-start-2*q)
		}
	}
	c.spans[path] = pair
	return end
}

func (c *positionCollector) recordValue(node *unstable.Node, path string, start int) int {
	data := c.parser.Data()
	if node.Kind == unstable.Array {
		end := start + 1
		idx := 0
		for child := node.Child(); child != nil; child = child.Next() {
			childPath := ast.IndexPath(path, idx)
			first := skipContainerTrivia(data, end)
			end = c.recordValue(child, childPath, first)
			c.spans[childPath] = spanPair{key: c.makeSpan(first, end-first), value: c.makeSpan(first, end-first), explicit: true}
			idx++
		}
		return skipContainerTrivia(data, end) + 1
	}
	if node.Kind == unstable.InlineTable {
		end := start + 1
		for child := node.Child(); child != nil; child = child.Next() {
			if key := child.Key(); key.Next() {
				end = c.recordKeyValue(child, path, key)
			}
		}
		return skipContainerTrivia(data, end) + 1
	}
	return int(node.Raw.Offset + node.Raw.Length)
}

func (c *positionCollector) nodeSpan(node *unstable.Node) ast.Span {
	return c.makeSpan(int(node.Raw.Offset), int(node.Raw.Length))
}

func (c *positionCollector) makeSpan(offset, length int) ast.Span {
	return ast.Span{Source: c.source, Offset: offset, Length: length}
}

func quoteWidth(raw []byte) int {
	if len(raw) >= 6 && raw[1] == raw[0] && raw[2] == raw[0] {
		return 3
	}
	return 1
}

func skipContainerTrivia(data []byte, offset int) int {
	for {
		switch data[offset] {
		case ' ', '\t', '\r', '\n', ',':
			offset++
		case '#':
			offset += bytes.IndexByte(data[offset:], '\n') + 1
		default:
			return offset
		}
	}
}

// span returns the span of the value, or of the key for tables declared with headers.
func (p spanPair) span() ast.Span {
	if p.value.Valid() {
		return p.value
	}
	return p.key
}

type nodeBuilder struct {
	spans  map[string]spanPair
	issues []*diag.FieldError
}

func (b *nodeBuilder) addError(path string, sp ast.Span, message string) {
	b.issues = append(b.issues, diag.NewFieldError(sp.Location(), path, message))
}

func (b *nodeBuilder) valueToNode(raw any, path string) *ast.ValueNode {
	pair := b.spans[path]
	sp := pair.span()
	switch v := raw.(type) {
	case string:
		return &ast.ValueNode{
			Kind:     ast.ValueScalar,
			Span:     sp,
			Content:  pair.content,
			Quoted:   true,
			FromTOML: true,
			Scalar:   v,
		}
	case []any:
		items := make([]*ast.ValueNode, len(v))
		for i, elem := range v {
			items[i] = b.valueToNode(elem, ast.IndexPath(path, i))
		}
		return &ast.ValueNode{Kind: ast.ValueArray, Span: sp, FromTOML: true, Items: items}
	case map[string]any:
		table := &ast.ValueNode{Kind: ast.ValueTable, Span: sp, FromTOML: true, Explicit: pair.explicit, Entries: make(map[string]*ast.EntryNode, len(v))}
		for k, elem := range v {
			b.addEntry(table, k, elem, ast.JoinPath(path, k))
		}
		slices.SortFunc(table.Conditionals, func(x, y *ast.EntryNode) int {
			return cmp.Compare(x.KeySpan.Offset, y.KeySpan.Offset)
		})
		return table
	case bool:
		return &ast.ValueNode{Kind: ast.ValueOther, Span: sp, FromTOML: true, TypeName: typeName(v), Bool: &v}
	default:
		return &ast.ValueNode{Kind: ast.ValueOther, Span: sp, FromTOML: true, TypeName: typeName(v)}
	}
}

func (b *nodeBuilder) addEntry(table *ast.ValueNode, key string, raw any, path string) {
	baseKey, conds, errMsg := parseEnvKey(key)
	pair := b.spans[path]
	if errMsg != "" {
		b.addError(path, pair.key, errMsg)
		return
	}
	entry := &ast.EntryNode{Key: baseKey, KeySpan: pair.key, Conditions: conds}
	if _, isTable := raw.(map[string]any); entry.IsEnvBlock() && !isTable {
		b.addError(path, pair.span(), fmt.Sprintf("env condition %q must be a table", key))
		return
	}
	entry.Value = b.valueToNode(raw, path)
	if len(conds) > 0 {
		table.Conditionals = append(table.Conditionals, entry)
	} else {
		table.Entries[key] = entry
	}
}

func typeName(value any) string {
	switch value.(type) {
	case int64, float64:
		return "number"
	case bool:
		return "boolean"
	case time.Time, gotoml.LocalDateTime:
		return "date-time"
	case gotoml.LocalDate:
		return "date"
	case gotoml.LocalTime:
		return "time"
	default:
		return strconv.Quote(fmt.Sprintf("%T", value))
	}
}
