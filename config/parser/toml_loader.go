package parser

import (
	"bytes"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/pelletier/go-toml/v2"
	"github.com/pelletier/go-toml/v2/unstable"

	"github.com/zakuro9715/DvorakZ/config/diag"
)

type tomlSpanPair struct {
	key     span
	value   span
	content span
}

type tomlPositionCollector struct {
	parser unstable.Parser
	source *configSource
	spans  map[string]tomlSpanPair
}

func parseTOMLDocument(source *configSource) (document, error) {
	var raw map[string]any
	if err := toml.Unmarshal(source.data, &raw); err != nil {
		return document{}, tomlSyntaxError(source, err)
	}
	spans := collectTOMLSpans(source)
	doc := newDocument(source)
	for key, val := range raw {
		entryPath := joinPath("", key)
		entry := &entryNode{
			key:     key,
			keySpan: spans[entryPath].key,
			value:   tomlValueToNode(val, entryPath, spans),
		}
		switch key {
		case includeSection:
			if entry.value.kind == valueTable {
				doc.layers[key] = entry
			} else {
				doc.include = entry
			}
		case defaultName:
			if entry.value.kind == valueTable {
				doc.layers[key] = entry
			} else {
				doc.startup = entry
			}
		case srcSection:
			doc.src = entry
		case globalSection:
			doc.global = entry
		default:
			doc.layers[key] = entry
		}
	}
	return doc, nil
}

func tomlSyntaxError(source *configSource, err error) error {
	at := diag.Location{Path: source.path, Line: 1, Column: 1, Length: 1}
	if decodeErr, ok := errors.AsType[*toml.DecodeError](err); ok {
		at.Line, at.Column = decodeErr.Position()
	}
	at.Text = lineText(source.sourceLines(), at.Line)
	return diag.NewSyntaxError(at, err, strings.TrimPrefix(err.Error(), "toml: "))
}

func collectTOMLSpans(source *configSource) map[string]tomlSpanPair {
	c := tomlPositionCollector{
		source: source,
		spans:  make(map[string]tomlSpanPair),
	}
	c.parser.Reset(source.data)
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

func (c *tomlPositionCollector) recordHeader(expr *unstable.Node, arrayCounts map[string]int) string {
	path := ""
	key := expr.Key()
	for key.Next() {
		node := key.Node()
		path = joinPath(path, string(node.Data))
		sp := c.makeSpan(int(node.Raw.Offset), int(node.Raw.Length))
		if _, exists := c.spans[path]; !exists {
			c.spans[path] = tomlSpanPair{key: sp}
		}
		if key.IsLast() && expr.Kind == unstable.ArrayTable {
			idx := arrayCounts[path]
			arrayCounts[path] = idx + 1
			path = indexPath(path, idx)
			c.spans[path] = tomlSpanPair{key: sp}
		} else if count := arrayCounts[path]; count > 0 {
			path = indexPath(path, count-1)
		}
	}
	return path
}

func (c *tomlPositionCollector) recordKeyValue(expr *unstable.Node, parent string, key unstable.Iterator) int {
	path := parent
	firstSpan := c.nodeSpan(key.Node())
	for !key.IsLast() {
		node := key.Node()
		path = joinPath(path, string(node.Data))
		if _, exists := c.spans[path]; !exists {
			c.spans[path] = tomlSpanPair{key: c.nodeSpan(node)}
		}
		key.Next()
	}
	path = joinPath(path, string(key.Node().Data))
	raw := key.Node().Raw
	data := c.parser.Data()
	start := len(data) - len(bytes.TrimLeft(data[raw.Offset+raw.Length:], " =\t"))
	valNode := expr.Value()
	end := c.recordValue(valNode, path, start)
	pair := tomlSpanPair{
		key:   firstSpan,
		value: c.makeSpan(start, end-start),
	}
	if valNode.Kind == unstable.String {
		q := tomlQuoteWidth(data[start:end])
		if end-start > 2*q {
			pair.content = c.makeSpan(start+q, end-start-2*q)
		}
	}
	c.spans[path] = pair
	return end
}

func (c *tomlPositionCollector) recordValue(node *unstable.Node, path string, start int) int {
	data := c.parser.Data()
	if node.Kind == unstable.Array {
		end := start + 1
		idx := 0
		for child := node.Child(); child != nil; child = child.Next() {
			childPath := indexPath(path, idx)
			first := skipTOMLContainerTrivia(data, end)
			end = c.recordValue(child, childPath, first)
			c.spans[childPath] = tomlSpanPair{key: c.makeSpan(first, end-first), value: c.makeSpan(first, end-first)}
			idx++
		}
		return skipTOMLContainerTrivia(data, end) + 1
	}
	if node.Kind == unstable.InlineTable {
		end := start + 1
		for child := node.Child(); child != nil; child = child.Next() {
			if key := child.Key(); key.Next() {
				end = c.recordKeyValue(child, path, key)
			}
		}
		return skipTOMLContainerTrivia(data, end) + 1
	}
	return int(node.Raw.Offset + node.Raw.Length)
}

func (c *tomlPositionCollector) nodeSpan(node *unstable.Node) span {
	return c.makeSpan(int(node.Raw.Offset), int(node.Raw.Length))
}

func (c *tomlPositionCollector) makeSpan(offset, length int) span {
	return span{source: c.source, offset: offset, length: length}
}

func tomlQuoteWidth(raw []byte) int {
	if len(raw) >= 6 && raw[1] == raw[0] && raw[2] == raw[0] {
		return 3
	}
	return 1
}

func skipTOMLContainerTrivia(data []byte, offset int) int {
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

func tomlValueToNode(raw any, path string, spans map[string]tomlSpanPair) *valueNode {
	pair := spans[path]
	sp := pair.value
	if !sp.valid() {
		sp = pair.key
	}
	switch v := raw.(type) {
	case string:
		return &valueNode{
			kind:     valueScalar,
			span:     sp,
			content:  pair.content,
			quoted:   true,
			fromTOML: true,
			scalar:   v,
		}
	case []any:
		items := make([]*valueNode, len(v))
		for i, elem := range v {
			items[i] = tomlValueToNode(elem, indexPath(path, i), spans)
		}
		return &valueNode{kind: valueArray, span: sp, fromTOML: true, items: items}
	case map[string]any:
		entries := make(map[string]*entryNode, len(v))
		for k, elem := range v {
			childPath := joinPath(path, k)
			entries[k] = &entryNode{
				key:     k,
				keySpan: spans[childPath].key,
				value:   tomlValueToNode(elem, childPath, spans),
			}
		}
		return &valueNode{kind: valueTable, span: sp, fromTOML: true, entries: entries}
	default:
		return &valueNode{kind: valueOther, span: sp, fromTOML: true, typeName: tomlTypeName(v)}
	}
}

func tomlTypeName(value any) string {
	switch value.(type) {
	case int64, float64:
		return "number"
	case bool:
		return "boolean"
	case time.Time, toml.LocalDateTime:
		return "date-time"
	case toml.LocalDate:
		return "date"
	case toml.LocalTime:
		return "time"
	default:
		return strconv.Quote(fmt.Sprintf("%T", value))
	}
}
