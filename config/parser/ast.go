package parser

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"

	"github.com/zakuro9715/DvorakZ/config/diag"
)

type configSource struct {
	path  string
	data  []byte
	lines []string
}

func (s *configSource) sourceLines() []string {
	if s.lines == nil && s.data != nil {
		s.lines = splitSourceLines(s.data)
	}
	return s.lines
}

func (s *configSource) location(offset, length int) diag.Location {
	clamped := min(max(0, offset), len(s.data))
	line := 1 + bytes.Count(s.data[:clamped], []byte{'\n'})
	col := clamped - bytes.LastIndexByte(s.data[:clamped], '\n')
	return diag.Location{
		Path:   s.path,
		Line:   line,
		Column: col,
		Length: max(1, length),
		Text:   lineText(s.sourceLines(), line),
	}
}

func splitSourceLines(data []byte) []string {
	lines := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	for i := range lines {
		lines[i] = strings.TrimSuffix(lines[i], "\r")
	}
	return lines
}

func lineText(lines []string, line int) string {
	if line < 1 || line > len(lines) {
		return ""
	}
	return lines[line-1]
}

type span struct {
	source *configSource
	offset int
	length int
}

func (s span) valid() bool {
	return s.source != nil
}

func (s span) location() diag.Location {
	return s.source.location(s.offset, s.length)
}

type valueKind uint8

const (
	valueScalar valueKind = iota
	valueArray
	valueTable
	valueDefBlock
	valueCall
	valueOther
)

type commandToken struct {
	value  string
	quoted bool
	span   span
}

type defToken struct {
	value   string
	escaped bool
	span    span
}

type valueNode struct {
	kind      valueKind
	span      span
	content   span
	quoted    bool
	escaped   bool
	fromTOML  bool
	scalar    string
	typeName  string
	cmdTokens []commandToken
	items     []*valueNode
	entries   map[string]*entryNode
}

func (n *valueNode) contentSpan() span {
	if n.content.valid() {
		return n.content
	}
	return n.span
}

// syntaxTerm returns the term matching the format the node was written in.
func (n *valueNode) syntaxTerm(toml, dvk string) string {
	if n != nil && n.fromTOML {
		return toml
	}
	return dvk
}

func (n *valueNode) describeType() string {
	switch n.kind {
	case valueScalar:
		return "string"
	case valueArray:
		return n.syntaxTerm("array", "list")
	case valueTable:
		return n.syntaxTerm("table", "block")
	case valueCall:
		return "action"
	case valueDefBlock, valueOther:
		if n.typeName != "" {
			return n.typeName
		}
	}
	return "unknown"
}

type entryNode struct {
	key       string
	keySpan   span
	keyQuoted bool
	keyTokens []commandToken
	value     *valueNode
}

type document struct {
	source  *configSource
	include *entryNode
	// startup is the "default: name" setting. It is nil if layers has a "default" layer, which is the startup layer.
	startup *entryNode
	src     *entryNode
	global  *entryNode
	layers  map[string]*entryNode
}

func newDocument(source *configSource) document {
	return document{
		source: source,
		layers: make(map[string]*entryNode),
	}
}

func joinPath(parent, key string) string {
	segment := key
	if key == "" || strings.ContainsAny(key, ".[]\"") {
		segment = strconv.Quote(key)
	}
	if parent == "" {
		return segment
	}
	return parent + "." + segment
}

func indexPath(path string, index int) string {
	return fmt.Sprintf("%s[%d]", path, index)
}
