package ast

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"

	"github.com/zakuro9715/DvorakZ/config/diag"
)

// Source represents a loaded configuration file or input buffer.
type Source struct {
	Path  string
	Data  []byte
	lines []string
}

// Lines returns the source split into lines without trailing carriage returns.
func (s *Source) Lines() []string {
	if s.lines == nil && s.Data != nil {
		s.lines = splitSourceLines(s.Data)
	}
	return s.lines
}

// Location converts a byte offset and length in s into a diag.Location.
func (s *Source) Location(offset, length int) diag.Location {
	clamped := min(max(0, offset), len(s.Data))
	line := 1 + bytes.Count(s.Data[:clamped], []byte{'\n'})
	col := clamped - bytes.LastIndexByte(s.Data[:clamped], '\n')
	return diag.Location{
		Path:   s.Path,
		Line:   line,
		Column: col,
		Length: max(1, length),
		Text:   lineText(s.Lines(), line),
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

// Span identifies a byte range within a Source.
type Span struct {
	Source *Source
	Offset int
	Length int
}

// Valid reports whether the span refers to a source.
func (s Span) Valid() bool {
	return s.Source != nil
}

// Location returns the diagnostic location corresponding to s.
func (s Span) Location() diag.Location {
	return s.Source.Location(s.Offset, s.Length)
}

// ValueKind identifies the syntactic kind of a ValueNode.
type ValueKind uint8

// Supported ValueNode kinds.
const (
	ValueScalar ValueKind = iota
	ValueArray
	ValueTable
	ValueDefBlock
	ValueCall
	ValueOther
)

// CommandToken represents a token within an unquoted command or sequence key.
type CommandToken struct {
	Value  string
	Quoted bool
	Span   Span
}

// DefToken represents a token within a key definition block or string.
type DefToken struct {
	Value   string
	Escaped bool
	Span    Span
}

// ValueNode represents any parsed configuration value in the format-independent AST.
type ValueNode struct {
	Kind     ValueKind
	Span     Span
	Content  Span
	Quoted   bool
	Escaped  bool
	FromTOML bool
	// Explicit is set for a table written with its own header or braces,
	// rather than implied by a dotted TOML key.
	Explicit bool
	// Unmatched is set for an array element that is empty because none of its conditions match.
	Unmatched bool
	Scalar    string
	// Bool is the value of a TOML boolean, which is a ValueOther node.
	Bool      *bool
	TypeName  string
	CmdTokens []CommandToken
	DefTokens []DefToken
	Items     []*ValueNode
	Entries   map[string]*EntryNode
	// Conditionals lists the entries of a table that have conditions, in source order.
	Conditionals []*EntryNode
}

// ContentSpan returns Content if valid, otherwise Span.
func (n *ValueNode) ContentSpan() Span {
	if n.Content.Valid() {
		return n.Content
	}
	return n.Span
}

// SyntaxTerm returns the term matching the format the node was written in.
func (n *ValueNode) SyntaxTerm(toml, dvk string) string {
	if n != nil && n.FromTOML {
		return toml
	}
	return dvk
}

// DescribeType returns a human-readable name for the node's value type.
func (n *ValueNode) DescribeType() string {
	switch n.Kind {
	case ValueScalar:
		return "string"
	case ValueArray:
		return n.SyntaxTerm("array", "list")
	case ValueTable:
		return n.SyntaxTerm("table", "block")
	case ValueCall:
		return "action"
	case ValueDefBlock, ValueOther:
		if n.TypeName != "" {
			return n.TypeName
		}
	}
	return "unknown"
}

// EntryNode represents a key-value entry in a table or top-level section.
type EntryNode struct {
	Key       string
	KeySpan   Span
	KeyQuoted bool
	KeyTokens []CommandToken
	// Conditions must all match for the entry to apply. An entry with conditions and
	// an empty Key applies the contents of its table to the enclosing table.
	Conditions []EnvCondition
	Value      *ValueNode
}

// Document represents a parsed configuration file before include expansion and validation.
type Document struct {
	Source  *Source
	Include *EntryNode
	// Startup is the "default: name" setting. It is nil if Layers has a "default" layer, which is the startup layer.
	Startup *EntryNode
	Src     *EntryNode
	Global  *EntryNode
	// App lists the application conditions. Only TOML files can define it.
	App    *EntryNode
	Layers map[string]*EntryNode
}

func newDocument(source *Source) Document {
	return Document{
		Source: source,
		Layers: make(map[string]*EntryNode),
	}
}

// documentFromTable reads "include" and "default" as layers if they are tables.
func documentFromTable(source *Source, table *ValueNode) Document {
	doc := newDocument(source)
	for key, entry := range table.Entries {
		isTable := entry.Value.Kind == ValueTable
		switch {
		case key == IncludeSection && !isTable:
			doc.Include = entry
		case key == DefaultName && !isTable:
			doc.Startup = entry
		case key == SrcSection:
			doc.Src = entry
		case key == GlobalSection:
			doc.Global = entry
		case key == AppSection:
			doc.App = entry
		default:
			if name, reserved := strings.CutPrefix(key, reservedLayerPrefix); reserved {
				renamed := *entry
				renamed.Key = name
				key, entry = name, &renamed
			}
			doc.Layers[key] = entry
		}
	}
	return doc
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
