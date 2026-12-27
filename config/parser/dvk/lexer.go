package dvk

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/zakuro9715/DvorakZ/config/ast"
	"github.com/zakuro9715/DvorakZ/config/diag"
)

const (
	missingSeparator      = `expected ":" or "{"`
	missingChildSeparator = `expected ":" or "{"; use "(step1, step2)" for a multi-action`
	missingTapSeparator   = `expected ":" or "{"; use "to { ... }" for a multi-action`
)

type dvkParser struct {
	source *ast.Source
	src    string
	pos    int
	// envConds lists the conditions of the enclosing env blocks.
	envConds []ast.EnvCondition
	// apps lists all app blocks, or is nil if there are none.
	apps *ast.EntryNode
}

func parseTopLevelTable(source *ast.Source) (*ast.ValueNode, error) {
	p := &dvkParser{
		source: source,
		src:    string(source.Data),
	}
	table := newTable()
	for {
		if err := p.skipTrivia(); err != nil {
			return nil, err
		}
		if p.eof() {
			if p.apps != nil {
				table.Entries[ast.AppSection] = p.apps
			}
			return table, nil
		}
		if err := p.parseTopLevelItem(table); err != nil {
			return nil, err
		}
	}
}

func newTable() *ast.ValueNode {
	return &ast.ValueNode{Kind: ast.ValueTable, Explicit: true, Entries: make(map[string]*ast.EntryNode)}
}

func (p *dvkParser) eof() bool {
	return p.pos >= len(p.src)
}

func (p *dvkParser) span(offset, length int) ast.Span {
	return ast.Span{Source: p.source, Offset: offset, Length: length}
}

func (p *dvkParser) syntaxError(offset, length int, message string) error {
	return diag.NewSyntaxError(p.source.Location(offset, length), nil, message)
}

func (p *dvkParser) syntaxErrorf(offset, length int, format string, args ...any) error {
	return p.syntaxError(offset, length, fmt.Sprintf(format, args...))
}

func (p *dvkParser) atLineComment() bool {
	return strings.HasPrefix(p.src[p.pos:], "//")
}

func (p *dvkParser) atBlockComment() bool {
	return strings.HasPrefix(p.src[p.pos:], "/*")
}

func (p *dvkParser) atComment() bool {
	return p.atLineComment() || p.atBlockComment()
}

func (p *dvkParser) atValueBoundary() bool {
	if p.eof() {
		return true
	}
	ch := p.src[p.pos]
	return ch == '\n' || ch == '}' || ch == ',' || p.atLineComment()
}

func (p *dvkParser) atParenStepBoundary() bool {
	if p.eof() {
		return false
	}
	ch := p.src[p.pos]
	return ch == ',' || ch == ')'
}

func (p *dvkParser) skipLineComment() {
	for !p.eof() && p.src[p.pos] != '\n' {
		p.pos++
	}
}

func (p *dvkParser) skipBlockComment() error {
	start := p.pos
	p.pos += 2
	depth := 1
	for !p.eof() {
		if strings.HasPrefix(p.src[p.pos:], "/*") {
			depth++
			p.pos += 2
			continue
		}
		if strings.HasPrefix(p.src[p.pos:], "*/") {
			depth--
			p.pos += 2
			if depth == 0 {
				return nil
			}
			continue
		}
		p.pos++
	}
	return p.syntaxError(start, 2, "unclosed block comment")
}

func (p *dvkParser) skipHSpaceAndComments() error {
	for !p.eof() {
		switch {
		case p.src[p.pos] == ' ' || p.src[p.pos] == '\t' || p.src[p.pos] == '\r':
			p.pos++
		case p.atBlockComment():
			if err := p.skipBlockComment(); err != nil {
				return err
			}
		default:
			return nil
		}
	}
	return nil
}

func (p *dvkParser) skipTrivia() error {
	for !p.eof() {
		switch {
		case p.src[p.pos] == ' ' || p.src[p.pos] == '\t' || p.src[p.pos] == '\r' || p.src[p.pos] == '\n':
			p.pos++
		case p.atLineComment():
			p.skipLineComment()
		case p.atBlockComment():
			if err := p.skipBlockComment(); err != nil {
				return err
			}
		default:
			return nil
		}
	}
	return nil
}

// parseTopLevelEnvBody parses the top-level items inside an env block. They need no separators.
func (p *dvkParser) parseTopLevelEnvBody(openOffset int) (*ast.ValueNode, error) {
	table := newTable()
	for {
		if err := p.skipTrivia(); err != nil {
			return nil, err
		}
		if p.eof() {
			return nil, p.syntaxError(openOffset, 1, `unclosed "{"`)
		}
		if p.src[p.pos] == '}' {
			p.pos++
			table.Span = p.span(openOffset, p.pos-openOffset)
			return table, nil
		}
		if err := p.parseTopLevelItem(table); err != nil {
			return nil, err
		}
	}
}

func (p *dvkParser) parseTopLevelItem(table *ast.ValueNode) error {
	if matched, err := p.parseEnvBlock(table, p.parseTopLevelEnvBody); matched {
		return err
	}
	name, quoted, nameSpan, isLayer, err := p.readTopLevelHeader()
	if err != nil {
		return err
	}
	if err := p.skipHSpaceAndComments(); err != nil {
		return err
	}
	if p.eof() {
		return p.syntaxError(p.pos, 1, `expected "{"`)
	}
	if name == ast.DefaultName && !quoted && !isLayer && p.src[p.pos] == ':' {
		p.pos++
		return p.parseStartup(table, nameSpan)
	}
	if p.src[p.pos] != '{' {
		return p.syntaxError(p.pos, 1, `expected "{"`)
	}
	openOffset := p.pos
	p.pos++
	return p.parseTopLevelSection(table, name, quoted, nameSpan, isLayer, openOffset)
}

func (p *dvkParser) parseStartup(table *ast.ValueNode, nameSpan ast.Span) error {
	if existing := table.Entries[ast.DefaultName]; existing != nil {
		if existing.Value.Kind == ast.ValueTable {
			return p.startupConflict(nameSpan)
		}
		return p.syntaxErrorf(nameSpan.Offset, nameSpan.Length, "duplicate %q", ast.DefaultName)
	}
	if err := p.skipHSpaceAndComments(); err != nil {
		return err
	}
	value, err := p.parseValue()
	if err != nil {
		return err
	}
	table.Entries[ast.DefaultName] = &ast.EntryNode{Key: ast.DefaultName, KeySpan: nameSpan, Value: value}
	return nil
}

func (p *dvkParser) startupConflict(nameSpan ast.Span) error {
	return p.syntaxError(nameSpan.Offset, nameSpan.Length, `cannot use "default: <layer>" with a layer named "default"`)
}

func (p *dvkParser) parseTopLevelSection(table *ast.ValueNode, name string, quoted bool, nameSpan ast.Span, isLayer bool, openOffset int) error {
	if isLayer {
		return p.addLayerSection(table, name, nameSpan, openOffset)
	}
	if !quoted {
		switch name {
		case ast.SrcSection:
			return p.setUniqueSection(table, ast.SrcSection, nameSpan, func() (*ast.ValueNode, error) {
				return p.parseDefBlock(openOffset, false)
			})
		case ast.GlobalSection:
			return p.setUniqueSection(table, ast.GlobalSection, nameSpan, func() (*ast.ValueNode, error) {
				return p.parseLayerBlock(openOffset)
			})
		case ast.IncludeSection:
			return p.setUniqueSection(table, ast.IncludeSection, nameSpan, func() (*ast.ValueNode, error) {
				return p.parseIncludeBlock(openOffset)
			})
		case ast.AppSection:
			return p.parseAppSection(nameSpan, openOffset)
		}
	}
	return p.addLayerSection(table, name, nameSpan, openOffset)
}

func (p *dvkParser) parseIncludeBlock(openOffset int) (*ast.ValueNode, error) {
	return p.parseBraceList(openOffset, p.parseIncludeItem)
}

func (p *dvkParser) parseIncludeItem() (*ast.ValueNode, error) {
	if p.src[p.pos] == '"' {
		return p.parseQuotedValue()
	}
	return p.parseRawText("expected include path")
}

// parseRawText reads an unquoted value up to a separator, including its spaces.
func (p *dvkParser) parseRawText(missing string) (*ast.ValueNode, error) {
	start := p.pos
	for !p.eof() {
		ch := p.src[p.pos]
		if ch == '\n' || ch == '}' || ch == ',' || p.atComment() {
			break
		}
		p.pos++
	}
	raw := strings.TrimRight(p.src[start:p.pos], " \t\r")
	if raw == "" {
		return nil, p.syntaxError(start, 1, missing)
	}
	sp := p.span(start, len(raw))
	return &ast.ValueNode{Kind: ast.ValueScalar, Span: sp, Content: sp, Scalar: raw}, nil
}

func (p *dvkParser) setUniqueSection(table *ast.ValueNode, name string, nameSpan ast.Span, parse func() (*ast.ValueNode, error)) error {
	if table.Entries[name] != nil {
		return p.syntaxErrorf(nameSpan.Offset, nameSpan.Length, "duplicate %q section", name)
	}
	val, err := parse()
	if err != nil {
		return err
	}
	table.Entries[name] = &ast.EntryNode{Key: name, KeySpan: nameSpan, Value: val}
	return nil
}

func (p *dvkParser) addLayerSection(table *ast.ValueNode, name string, nameSpan ast.Span, openOffset int) error {
	key := ast.LayerKey(name)
	if existing := table.Entries[key]; existing != nil {
		if existing.Value.Kind != ast.ValueTable {
			return p.startupConflict(nameSpan)
		}
		return p.syntaxErrorf(nameSpan.Offset, nameSpan.Length, "duplicate layer %q", name)
	}
	val, err := p.parseLayerBlock(openOffset)
	if err != nil {
		return err
	}
	table.Entries[key] = &ast.EntryNode{Key: key, KeySpan: nameSpan, Value: val}
	return nil
}

func (p *dvkParser) readTopLevelHeader() (name string, quoted bool, sp ast.Span, isLayer bool, err error) {
	name, quoted, sp, err = p.readHeaderToken()
	if err != nil {
		return "", false, ast.Span{}, false, err
	}
	if quoted || name != ast.LayerKeyword {
		return name, quoted, sp, false, nil
	}
	if err := p.skipHSpaceAndComments(); err != nil {
		return "", false, ast.Span{}, false, err
	}
	if !p.eof() && p.src[p.pos] == '{' {
		return ast.LayerKeyword, false, sp, true, nil
	}
	if p.eof() || p.src[p.pos] == '\n' || p.src[p.pos] == '}' || p.src[p.pos] == ':' || p.atComment() {
		return "", false, ast.Span{}, false, p.syntaxError(sp.Offset, sp.Length, `expected layer name or "{"`)
	}
	name, _, sp, err = p.readHeaderToken()
	if err != nil {
		return "", false, ast.Span{}, false, err
	}
	return name, false, sp, true, nil
}

func (p *dvkParser) readHeaderToken() (string, bool, ast.Span, error) {
	if p.src[p.pos] == '"' {
		val, sp, _, err := p.readQuotedString()
		return val, true, sp, err
	}
	start := p.pos
	for !p.eof() {
		ch := p.src[p.pos]
		if ch == ' ' || ch == '\t' || ch == '\r' || ch == '\n' || ch == ':' || ch == '{' || ch == '}' || p.atComment() {
			break
		}
		p.pos++
	}
	if p.pos == start {
		return "", false, ast.Span{}, p.syntaxError(start, 1, "expected identifier")
	}
	return p.src[start:p.pos], false, p.span(start, p.pos-start), nil
}

func (p *dvkParser) parseLayerBlock(openOffset int) (*ast.ValueNode, error) {
	return p.parseTable(openOffset, func(entries map[string]*ast.EntryNode) error {
		key, keySpan, keyQuoted, sep, err := p.readKeyAndSep(missingSeparator)
		if err != nil {
			return err
		}
		if _, exists := entries[key]; exists {
			return p.syntaxErrorf(keySpan.Offset, keySpan.Length, "duplicate key %q", key)
		}
		if strings.HasPrefix(key, "def:") {
			return p.syntaxErrorf(keySpan.Offset, keySpan.Length, `use "def-%s" for a shifting definition`, key[4:])
		}
		val, err := p.parseLayerFieldValue(key, sep)
		if err != nil {
			return err
		}
		entries[key] = &ast.EntryNode{Key: key, KeySpan: keySpan, KeyQuoted: keyQuoted, Value: val}
		return nil
	})
}

func (p *dvkParser) parseLayerFieldValue(key string, sep byte) (*ast.ValueNode, error) {
	if key == ast.DefField || ast.IsShiftingDefinitionField(key) {
		return p.parseLayerDefField(sep)
	}
	if sep == '{' {
		switch key {
		case ast.ActionsField, ast.RemapsField:
			return p.parseBindingBlock(p.pos-1, missingSeparator, p.parseStepBlock)
		case ast.TapsField:
			return p.parseTableEntriesWith(
				p.pos-1,
				missingSeparator,
				true,
				func(string) (*ast.ValueNode, error) { return p.parseValue() },
				p.parseTapOptionsBlock,
			)
		case ast.TapDanceField:
			return p.parseTapDanceBlock(p.pos - 1)
		}
		return p.parseTableEntries(p.pos - 1)
	}
	if err := p.skipToValue(key); err != nil {
		return nil, err
	}
	return p.parseValue()
}

// skipToValue moves to the value after "key:", rejecting a block written as "key: { ... }".
func (p *dvkParser) skipToValue(key string) error {
	if err := p.skipHSpaceAndComments(); err != nil {
		return err
	}
	if !p.eof() && p.src[p.pos] == '{' && p.escapedKeyLen() == 0 {
		return p.syntaxErrorf(p.pos, 1, `unexpected "{" after ":"; write a block without ":", e.g. "%s { ... }"`, key)
	}
	return nil
}

func (p *dvkParser) parseLayerDefField(sep byte) (*ast.ValueNode, error) {
	if sep != '{' {
		return nil, p.syntaxError(p.pos-1, 1, `expected "{" for definition block, e.g. "def { ... }" or "def-ctrl { ... }"`)
	}
	return p.parseDefBlock(p.pos-1, true)
}

func (p *dvkParser) atDefBoundary() bool {
	if p.eof() || p.atComment() {
		return true
	}
	r, _ := utf8.DecodeRuneInString(p.src[p.pos:])
	return unicode.IsSpace(r) || r == '|' || r == '}'
}

func (p *dvkParser) skipDefComment() error {
	if p.atBlockComment() {
		return p.skipBlockComment()
	}
	p.skipLineComment()
	return nil
}

func (p *dvkParser) parseDefBlock(openOffset int, allowParens bool) (*ast.ValueNode, error) {
	var items []*ast.ValueNode
	var tok strings.Builder
	tokStart := 0
	flush := func(end int) {
		if tok.Len() == 0 {
			return
		}
		sp := p.span(tokStart, end-tokStart)
		items = append(items, &ast.ValueNode{Kind: ast.ValueScalar, Span: sp, Content: sp, Scalar: tok.String()})
		tok.Reset()
	}
	for !p.eof() {
		if p.atComment() {
			flush(p.pos)
			if err := p.skipDefComment(); err != nil {
				return nil, err
			}
			continue
		}
		r, size := utf8.DecodeRuneInString(p.src[p.pos:])
		switch {
		case r == '"':
			item, err := p.readDefQuotedNode(tok.Len())
			if err != nil {
				return nil, err
			}
			items = append(items, item)
		case allowParens && r == '(':
			item, err := p.parseDefDelimited(tok.Len(), "( must start an inline action", p.parseParenthesized)
			if err != nil {
				return nil, err
			}
			items = append(items, item)
		case allowParens && r == ')':
			return nil, p.syntaxError(p.pos, 1, `unexpected ")"`)
		case r == '{':
			item, err := p.parseDefDelimited(tok.Len(), "{ must start a key definition", p.readDefEscapedKey)
			if err != nil {
				return nil, err
			}
			items = append(items, item)
		case r == '}':
			flush(p.pos)
			p.pos++
			return &ast.ValueNode{Kind: ast.ValueDefBlock, Span: p.span(openOffset, p.pos-openOffset), Items: items}, nil
		case unicode.IsSpace(r) || r == '|':
			flush(p.pos)
			p.pos += size
		default:
			if tok.Len() == 0 {
				tokStart = p.pos
			}
			tok.WriteRune(r)
			p.pos += size
		}
	}
	return nil, p.syntaxError(openOffset, 1, `unclosed "{"`)
}

// parseParenthesized parses "(step)" or a multi-action "(step1, step2)". Newlines are plain whitespace.
func (p *dvkParser) parseParenthesized(openOffset int) (*ast.ValueNode, error) {
	var items []*ast.ValueNode
	sawComma := false
	for {
		if err := p.skipTrivia(); err != nil {
			return nil, err
		}
		if p.eof() {
			return nil, p.syntaxError(openOffset, 1, `unclosed "("`)
		}
		if p.src[p.pos] == ')' {
			p.pos++
			sp := p.span(openOffset, p.pos-openOffset)
			if len(items) == 0 {
				return &ast.ValueNode{Kind: ast.ValueCall, Span: sp}, nil
			}
			if len(items) == 1 && !sawComma {
				if items[0].Kind == ast.ValueScalar {
					call := *items[0]
					call.Kind = ast.ValueCall
					call.Span = sp
					return &call, nil
				}
				return nil, p.syntaxError(items[0].Span.Offset, items[0].Span.Length, `nested "(" requires "," to form a multi-action`)
			}
			return &ast.ValueNode{Kind: ast.ValueArray, Span: sp, Items: items}, nil
		}
		item, err := p.parseParenStep()
		if err != nil {
			return nil, err
		}
		items = append(items, item)
		hasComma, err := p.consumeParenSeparator()
		if err != nil {
			return nil, err
		}
		sawComma = sawComma || hasComma
	}
}

func (p *dvkParser) parseParenStep() (*ast.ValueNode, error) {
	if p.src[p.pos] == '(' {
		childOffset := p.pos
		p.pos++
		return p.parseParenthesized(childOffset)
	}
	if p.src[p.pos] == '{' && p.escapedKeyLen() == 0 {
		return nil, p.syntaxError(p.pos, 1, `unexpected "{"`)
	}
	tokens, firstContent, err := p.readCommandTokens(p.atParenStepBoundary, true)
	if err != nil {
		return nil, err
	}
	if len(tokens) == 0 {
		return nil, p.syntaxError(p.pos, 1, "expected value")
	}
	first := tokens[0].Span
	last := tokens[len(tokens)-1].Span
	fullSpan := p.span(first.Offset, last.Offset+last.Length-first.Offset)
	node := &ast.ValueNode{
		Kind:      ast.ValueScalar,
		Span:      fullSpan,
		Content:   fullSpan,
		Scalar:    buildUnquotedScalar(tokens),
		CmdTokens: tokens,
	}
	if len(tokens) == 1 && tokens[0].Quoted {
		node.Quoted = true
		node.Content = firstContent
	}
	return node, nil
}

func (p *dvkParser) consumeParenSeparator() (bool, error) {
	if err := p.skipTrivia(); err != nil {
		return false, err
	}
	if p.eof() || p.src[p.pos] == ')' {
		return false, nil
	}
	if p.src[p.pos] == ',' {
		p.pos++
		return true, nil
	}
	return false, p.syntaxError(p.pos, 1, `expected "," or ")"`)
}

func (p *dvkParser) readDefQuotedNode(tokLen int) (*ast.ValueNode, error) {
	if tokLen > 0 {
		return nil, p.syntaxError(p.pos, 1, `" must start a quoted token`)
	}
	val, sp, content, err := p.readQuotedString()
	if err != nil {
		return nil, err
	}
	if !p.atDefBoundary() {
		return nil, p.syntaxError(p.pos, 1, "unexpected token after quoted string")
	}
	return &ast.ValueNode{Kind: ast.ValueScalar, Span: sp, Content: content, Quoted: true, Scalar: val}, nil
}

func (p *dvkParser) parseDefDelimited(tokLen int, msg string, parse func(int) (*ast.ValueNode, error)) (*ast.ValueNode, error) {
	if tokLen > 0 {
		return nil, p.syntaxError(p.pos, 1, msg)
	}
	start := p.pos
	p.pos++
	node, err := parse(start)
	if err != nil {
		return nil, err
	}
	if !p.atDefBoundary() {
		return nil, p.syntaxError(p.pos, 1, "unexpected token after delimiter")
	}
	return node, nil
}

func (p *dvkParser) readDefEscapedKey(openOffset int) (*ast.ValueNode, error) {
	contentStart := p.pos
	for !p.eof() {
		ch := p.src[p.pos]
		switch ch {
		case '{':
			return nil, p.syntaxError(p.pos, 1, "nested { is not allowed")
		case '}':
			val := p.src[contentStart:p.pos]
			if val == "" {
				return nil, p.syntaxError(openOffset, 2, "{} is not allowed")
			}
			p.pos++
			return &ast.ValueNode{
				Kind:    ast.ValueScalar,
				Span:    p.span(openOffset, p.pos-openOffset),
				Content: p.span(contentStart, len(val)),
				Escaped: true,
				Scalar:  val,
			}, nil
		case '\n':
			return nil, p.syntaxError(openOffset, 1, "unclosed {")
		default:
			p.pos++
		}
	}
	return nil, p.syntaxError(openOffset, 1, "unclosed {")
}

// escapedKeyLen returns the length of the "{x}" key literal at p.pos, or 0 if there is none.
func (p *dvkParser) escapedKeyLen() int {
	rest := p.src[p.pos:]
	if !strings.HasPrefix(rest, "{") {
		return 0
	}
	end := strings.IndexAny(rest[1:], "{} \t\r\n") + 1
	if end <= 1 || rest[end] != '}' {
		return 0
	}
	return end + 1
}

// atSequenceBlock reports whether p.pos starts a block after sequence keys. Unlike "{:}",
// a compact block such as "{to:esc}" has text after a colon.
func (p *dvkParser) atSequenceBlock() bool {
	if p.src[p.pos] != '{' {
		return false
	}
	length := p.escapedKeyLen()
	if length == 0 {
		return true
	}
	colon := strings.IndexByte(p.src[p.pos:p.pos+length], ':')
	return colon > 1 && colon < length-2
}

func (p *dvkParser) takeEscapedKey() string {
	start := p.pos
	p.pos += p.escapedKeyLen()
	return p.src[start:p.pos]
}

func (p *dvkParser) parseBindingBlock(openOffset int, missingSep string, parseBlock func(string, int) (*ast.ValueNode, error)) (*ast.ValueNode, error) {
	return p.parseTableEntriesWith(
		openOffset,
		missingSep,
		false,
		func(string) (*ast.ValueNode, error) { return p.parseValue() },
		parseBlock,
	)
}

func (p *dvkParser) parseTapOptionsBlock(_ string, openOffset int) (*ast.ValueNode, error) {
	return p.parseBindingBlock(openOffset, missingTapSeparator, func(field string, childOffset int) (*ast.ValueNode, error) {
		if field == ast.TapOptionTo {
			return p.parseStepBlock(field, childOffset)
		}
		return p.parseChildTable(childOffset)
	})
}

// parseStepBlock parses "name { step ... }", where each step has the same syntax as a value after ":".
func (p *dvkParser) parseStepBlock(name string, openOffset int) (*ast.ValueNode, error) {
	// Reject "a {pause}", which is most likely "a: {pause}" with a missing colon.
	if !p.eof() && strings.IndexByte(" \t\r\n}", p.src[p.pos]) < 0 {
		return nil, p.syntaxErrorf(openOffset, 1, `expected a space or newline after "{"; use "%s: {key}" for an escaped key`, name)
	}
	return p.parseBraceList(openOffset, p.parseValue)
}

func (p *dvkParser) parseBraceBlock(openOffset int, parseItem func() error) (ast.Span, error) {
	for {
		if err := p.skipTrivia(); err != nil {
			return ast.Span{}, err
		}
		if p.eof() {
			return ast.Span{}, p.syntaxError(openOffset, 1, `unclosed "{"`)
		}
		if p.src[p.pos] == '}' {
			p.pos++
			return p.span(openOffset, p.pos-openOffset), nil
		}
		if err := parseItem(); err != nil {
			return ast.Span{}, err
		}
		if err := p.consumeBlockSeparator(); err != nil {
			return ast.Span{}, err
		}
	}
}

// parseTable parses a block of entries, which may be grouped in env blocks.
func (p *dvkParser) parseTable(openOffset int, parseEntry func(map[string]*ast.EntryNode) error) (*ast.ValueNode, error) {
	table := newTable()
	parseEnvBody := func(envOffset int) (*ast.ValueNode, error) { return p.parseTable(envOffset, parseEntry) }
	sp, err := p.parseBraceBlock(openOffset, func() error {
		if matched, err := p.parseEnvBlock(table, parseEnvBody); matched {
			return err
		}
		return parseEntry(table.Entries)
	})
	if err != nil {
		return nil, err
	}
	table.Span = sp
	return table, nil
}

func (p *dvkParser) parseBraceList(openOffset int, parseItem func() (*ast.ValueNode, error)) (*ast.ValueNode, error) {
	var items []*ast.ValueNode
	sp, err := p.parseBraceBlock(openOffset, func() error {
		item, err := parseItem()
		if err != nil {
			return err
		}
		items = append(items, item)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &ast.ValueNode{Kind: ast.ValueArray, Span: sp, Items: items}, nil
}

func (p *dvkParser) parseTapDanceBlock(openOffset int) (*ast.ValueNode, error) {
	return p.parseTableEntriesWith(
		openOffset,
		missingSeparator,
		true,
		func(string) (*ast.ValueNode, error) { return p.parseTargetListValue() },
		func(_ string, childOffset int) (*ast.ValueNode, error) {
			return p.parseTapDanceOptionsBlock(childOffset)
		},
	)
}

func (p *dvkParser) parseTapDanceOptionsBlock(openOffset int) (*ast.ValueNode, error) {
	return p.parseTableEntriesWith(
		openOffset,
		missingChildSeparator,
		false,
		func(field string) (*ast.ValueNode, error) {
			if field == ast.TapOptionTo {
				return p.parseTargetListValue()
			}
			return p.parseValue()
		},
		func(field string, childOffset int) (*ast.ValueNode, error) {
			if field == ast.TapOptionTo {
				return p.parseStepBlock(field, childOffset)
			}
			return p.parseChildTable(childOffset)
		},
	)
}

// parseTargetListValue always returns a list, so a sole "(a, b)" is one multi-action target.
func (p *dvkParser) parseTargetListValue() (*ast.ValueNode, error) {
	var items []*ast.ValueNode
	for {
		if err := p.skipHSpaceAndComments(); err != nil {
			return nil, err
		}
		if p.eof() || p.src[p.pos] == '\n' || p.src[p.pos] == '}' || p.src[p.pos] == ',' || p.atLineComment() {
			break
		}
		if p.src[p.pos] == '|' {
			p.pos++
			continue
		}
		item, err := p.parseTargetListItem()
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	if len(items) == 0 {
		return nil, p.syntaxError(p.pos, 1, "expected value")
	}
	first := items[0].Span
	last := items[len(items)-1].Span
	fullSpan := p.span(first.Offset, last.Offset+last.Length-first.Offset)
	return &ast.ValueNode{Kind: ast.ValueArray, Span: fullSpan, Items: items}, nil
}

func (p *dvkParser) atTargetListBoundary() bool {
	if p.eof() || p.atComment() {
		return true
	}
	return strings.IndexByte(" \t\r\n|,}", p.src[p.pos]) >= 0
}

func (p *dvkParser) parseTargetListItem() (*ast.ValueNode, error) {
	switch p.src[p.pos] {
	case '(':
		openOffset := p.pos
		p.pos++
		node, err := p.parseParenthesized(openOffset)
		if err != nil {
			return nil, err
		}
		if !p.atTargetListBoundary() {
			return nil, p.syntaxError(p.pos, 1, `unexpected token after ")"`)
		}
		return node, nil
	case '"':
		val, sp, content, err := p.readQuotedString()
		if err != nil {
			return nil, err
		}
		if !p.atTargetListBoundary() {
			return nil, p.syntaxError(p.pos, 1, "unexpected token after quoted string")
		}
		return &ast.ValueNode{Kind: ast.ValueScalar, Span: sp, Content: content, Quoted: true, Scalar: val}, nil
	default:
		start := p.pos
		if p.takeEscapedKey() == "" && p.src[p.pos] == '{' {
			return nil, p.syntaxError(p.pos, 1, `unexpected "{"`)
		}
		for !p.eof() {
			ch := p.src[p.pos]
			if ch == '(' {
				return nil, p.syntaxError(p.pos, 1, `unexpected "("`)
			}
			if ch == ' ' || ch == '\t' || ch == '\r' || ch == '\n' || ch == '|' || ch == ',' || ch == '}' || p.atComment() {
				break
			}
			p.pos++
		}
		tok := p.src[start:p.pos]
		sp := p.span(start, len(tok))
		return &ast.ValueNode{Kind: ast.ValueScalar, Span: sp, Content: sp, Scalar: tok}, nil
	}
}

func (p *dvkParser) parseTableEntries(openOffset int) (*ast.ValueNode, error) {
	return p.parseValueTable(openOffset, missingSeparator)
}

func (p *dvkParser) parseChildTable(openOffset int) (*ast.ValueNode, error) {
	return p.parseValueTable(openOffset, missingChildSeparator)
}

func (p *dvkParser) parseValueTable(openOffset int, missingSep string) (*ast.ValueNode, error) {
	return p.parseBindingBlock(openOffset, missingSep, func(_ string, childOffset int) (*ast.ValueNode, error) {
		return p.parseChildTable(childOffset)
	})
}

func (p *dvkParser) parseTableEntriesWith(
	openOffset int,
	missingSep string,
	seqKeys bool,
	parseVal func(string) (*ast.ValueNode, error),
	parseBlock func(string, int) (*ast.ValueNode, error),
) (*ast.ValueNode, error) {
	return p.parseTable(openOffset, func(entries map[string]*ast.EntryNode) error {
		var key string
		var keySpan ast.Span
		var keyQuoted bool
		var keyTokens []ast.CommandToken
		var sep byte
		var err error
		if seqKeys {
			key, keySpan, keyQuoted, keyTokens, sep, err = p.readSequenceKeyAndSep(missingSep)
		} else {
			key, keySpan, keyQuoted, sep, err = p.readKeyAndSep(missingSep)
		}
		if err != nil {
			return err
		}
		if _, exists := entries[key]; exists {
			return p.syntaxErrorf(keySpan.Offset, keySpan.Length, "duplicate key %q", key)
		}
		var val *ast.ValueNode
		if sep == '{' {
			val, err = parseBlock(key, p.pos-1)
		} else {
			if err = p.skipToValue(key); err == nil {
				val, err = parseVal(key)
			}
		}
		if err != nil {
			return err
		}
		entries[key] = &ast.EntryNode{Key: key, KeySpan: keySpan, KeyQuoted: keyQuoted, KeyTokens: keyTokens, Value: val}
		return nil
	})
}

func (p *dvkParser) consumeBlockSeparator() error {
	if err := p.skipHSpaceAndComments(); err != nil {
		return err
	}
	if p.atLineComment() {
		p.skipLineComment()
	}
	if p.eof() || p.src[p.pos] == '}' {
		return nil
	}
	if p.src[p.pos] == '\n' || p.src[p.pos] == ',' {
		p.pos++
		return nil
	}
	return p.syntaxError(p.pos, 1, `expected ",", newline, or "}"`)
}

func (p *dvkParser) readKeyAndSep(missingSep string) (string, ast.Span, bool, byte, error) {
	key, keySpan, keyQuoted, err := p.readKey()
	if err != nil {
		return "", ast.Span{}, false, 0, err
	}
	if err := p.skipHSpaceAndComments(); err != nil {
		return "", ast.Span{}, false, 0, err
	}
	if p.eof() || (p.src[p.pos] != ':' && p.src[p.pos] != '{') {
		return "", ast.Span{}, false, 0, p.syntaxError(keySpan.Offset, keySpan.Length, missingSep)
	}
	sep := p.src[p.pos]
	p.pos++
	return key, keySpan, keyQuoted, sep, nil
}

func (p *dvkParser) readKey() (string, ast.Span, bool, error) {
	if p.src[p.pos] == '"' {
		val, sp, _, err := p.readQuotedString()
		return val, sp, true, err
	}
	start := p.pos
	var buf strings.Builder
	buf.WriteString(p.takeEscapedKey())
	for !p.eof() {
		ch := p.src[p.pos]
		if ch == ':' || ch == '{' || ch == '}' || ch == ',' || ch == '\n' || p.atComment() {
			break
		}
		buf.WriteByte(ch)
		p.pos++
	}
	key := strings.TrimRight(buf.String(), " \t\r")
	if key == "" {
		return "", ast.Span{}, false, p.syntaxError(start, 1, "expected key")
	}
	return key, p.span(start, len(key)), false, nil
}

func (p *dvkParser) readSequenceKeyAndSep(missingSep string) (string, ast.Span, bool, []ast.CommandToken, byte, error) {
	tokens, err := p.readSequenceKeyTokens()
	if err != nil {
		return "", ast.Span{}, false, nil, 0, err
	}
	first := tokens[0].Span
	last := tokens[len(tokens)-1].Span
	keySpan := p.span(first.Offset, last.Offset+last.Length-first.Offset)
	key := buildUnquotedScalar(tokens)
	keyQuoted := len(tokens) == 1 && tokens[0].Quoted
	if err := p.skipHSpaceAndComments(); err != nil {
		return "", ast.Span{}, false, nil, 0, err
	}
	if p.eof() || (p.src[p.pos] != ':' && p.src[p.pos] != '{') {
		return "", ast.Span{}, false, nil, 0, p.syntaxError(keySpan.Offset, keySpan.Length, missingSep)
	}
	sep := p.src[p.pos]
	p.pos++
	return key, keySpan, keyQuoted, tokens, sep, nil
}

func (p *dvkParser) atSeqKeyBoundary() bool {
	if p.eof() || p.atComment() {
		return true
	}
	ch := p.src[p.pos]
	return ch == ' ' || ch == '\t' || ch == '\r' || ch == '\n' || ch == ':' || ch == '{' || ch == '}' || ch == ','
}

func (p *dvkParser) readSequenceKeyTokens() ([]ast.CommandToken, error) {
	start := p.pos
	var tokens []ast.CommandToken
	for !p.eof() {
		if err := p.skipHSpaceAndComments(); err != nil {
			return nil, err
		}
		if p.eof() {
			break
		}
		ch := p.src[p.pos]
		if ch == ':' || ch == '}' || ch == ',' || ch == '\n' || p.atLineComment() {
			break
		}
		if p.atSequenceBlock() {
			break
		}
		if ch == '"' {
			val, sp, _, err := p.readQuotedString()
			if err != nil {
				return nil, err
			}
			if !p.atSeqKeyBoundary() {
				return nil, p.syntaxError(p.pos, 1, "unexpected trailing token after quoted string")
			}
			tokens = append(tokens, ast.CommandToken{Value: val, Quoted: true, Span: sp})
			continue
		}
		tokStart := p.pos
		var buf strings.Builder
		buf.WriteString(p.takeEscapedKey())
		for !p.eof() {
			c := p.src[p.pos]
			if c == ' ' || c == '\t' || c == '\r' || c == '\n' || c == ':' || c == '}' || c == ',' || p.atComment() {
				break
			}
			if p.atSequenceBlock() {
				break
			}
			buf.WriteByte(c)
			p.pos++
		}
		tokens = append(tokens, ast.CommandToken{Value: buf.String(), Span: p.span(tokStart, p.pos-tokStart)})
	}
	if len(tokens) == 0 {
		return nil, p.syntaxError(start, 1, "expected key")
	}
	return tokens, nil
}

func (p *dvkParser) parseValue() (*ast.ValueNode, error) {
	if p.eof() {
		return nil, p.syntaxError(p.pos, 1, "expected value")
	}
	switch p.src[p.pos] {
	case '"':
		return p.parseQuotedValue()
	case '(':
		openOffset := p.pos
		p.pos++
		return p.parseParenthesized(openOffset)
	default:
		if p.src[p.pos] == '{' && p.escapedKeyLen() == 0 {
			return nil, p.syntaxError(p.pos, 1, `unexpected "{"`)
		}
		return p.readUnquotedValue()
	}
}

func (p *dvkParser) parseQuotedValue() (*ast.ValueNode, error) {
	val, sp, content, err := p.readQuotedString()
	if err != nil {
		return nil, err
	}
	if err := p.skipHSpaceAndComments(); err != nil {
		return nil, err
	}
	if !p.atValueBoundary() {
		return nil, p.syntaxError(p.pos, 1, "unexpected trailing token after quoted string")
	}
	return &ast.ValueNode{
		Kind:    ast.ValueScalar,
		Span:    sp,
		Content: content,
		Quoted:  true,
		Scalar:  val,
	}, nil
}

func (p *dvkParser) readUnquotedValue() (*ast.ValueNode, error) {
	tokens, _, err := p.readCommandTokens(p.atValueBoundary, false)
	if err != nil {
		return nil, err
	}
	if len(tokens) == 0 {
		return nil, p.syntaxError(p.pos, 1, "expected value")
	}
	first := tokens[0].Span
	last := tokens[len(tokens)-1].Span
	fullSpan := p.span(first.Offset, last.Offset+last.Length-first.Offset)
	return &ast.ValueNode{
		Kind:      ast.ValueScalar,
		Span:      fullSpan,
		Content:   fullSpan,
		Scalar:    buildUnquotedScalar(tokens),
		CmdTokens: tokens,
	}, nil
}

func (p *dvkParser) readCommandTokens(stop func() bool, inParen bool) ([]ast.CommandToken, ast.Span, error) {
	var tokens []ast.CommandToken
	var tokBuf strings.Builder
	var firstContent ast.Span
	tokStart := -1
	prevSpace := true
	skipBlank := p.skipHSpaceAndComments
	if inParen {
		skipBlank = p.skipTrivia
	}
	flush := func() {
		if tokBuf.Len() > 0 {
			tokens = append(tokens, ast.CommandToken{Value: tokBuf.String(), Span: p.span(tokStart, p.pos-tokStart)})
			tokBuf.Reset()
		}
	}
	for !p.eof() {
		ch := p.src[p.pos]
		if stop() {
			break
		}
		if strings.IndexByte(" \t\r\n", ch) >= 0 || p.atComment() {
			flush()
			if err := skipBlank(); err != nil {
				return nil, ast.Span{}, err
			}
			prevSpace = true
			continue
		}
		if err := p.checkTokenOpen(inParen, tokBuf.Len() == 0); err != nil {
			return nil, ast.Span{}, err
		}
		if prevSpace && ch == '"' {
			tok, content, err := p.readCommandQuotedToken(stop)
			if err != nil {
				return nil, ast.Span{}, err
			}
			if len(tokens) == 0 {
				firstContent = content
			}
			tokens = append(tokens, tok)
			prevSpace = false
			continue
		}
		if tokBuf.Len() == 0 {
			tokStart = p.pos
			if key := p.takeEscapedKey(); key != "" {
				tokBuf.WriteString(key)
				prevSpace = false
				continue
			}
		}
		tokBuf.WriteByte(ch)
		prevSpace = false
		p.pos++
	}
	flush()
	return tokens, firstContent, nil
}

func (p *dvkParser) readCommandQuotedToken(stop func() bool) (ast.CommandToken, ast.Span, error) {
	val, sp, content, err := p.readQuotedString()
	if err != nil {
		return ast.CommandToken{}, ast.Span{}, err
	}
	if !p.eof() && !stop() && !p.atComment() && strings.IndexByte(" \t\r\n", p.src[p.pos]) < 0 {
		return ast.CommandToken{}, ast.Span{}, p.syntaxError(p.pos, 1, "unexpected trailing token after quoted string")
	}
	return ast.CommandToken{Value: val, Quoted: true, Span: sp}, content, nil
}

func (p *dvkParser) checkTokenOpen(inParen, tokenStart bool) error {
	if inParen && p.src[p.pos] == '(' {
		return p.syntaxError(p.pos, 1, `unexpected "("; separate steps with ","`)
	}
	if tokenStart && p.src[p.pos] == '{' && p.escapedKeyLen() == 0 {
		return p.syntaxError(p.pos, 1, `unexpected "{"`)
	}
	return nil
}

func buildUnquotedScalar(tokens []ast.CommandToken) string {
	if len(tokens) == 1 {
		return tokens[0].Value
	}
	parts := make([]string, len(tokens))
	for i, tok := range tokens {
		parts[i] = tok.Value
	}
	return strings.Join(parts, " ")
}

func (p *dvkParser) readQuotedString() (string, ast.Span, ast.Span, error) {
	start := p.pos
	p.pos++
	contentStart := p.pos
	var b strings.Builder
	for !p.eof() {
		ch := p.src[p.pos]
		if ch == '"' {
			contentEnd := p.pos
			p.pos++
			return b.String(), p.span(start, p.pos-start), p.span(contentStart, contentEnd-contentStart), nil
		}
		if ch == '\n' {
			return "", ast.Span{}, ast.Span{}, p.syntaxError(start, 1, "unterminated string")
		}
		if ch == '\\' {
			if err := p.readDoubleQuotedEscape(&b); err != nil {
				return "", ast.Span{}, ast.Span{}, err
			}
			continue
		}
		b.WriteByte(ch)
		p.pos++
	}
	return "", ast.Span{}, ast.Span{}, p.syntaxError(start, 1, "unterminated string")
}

func (p *dvkParser) readDoubleQuotedEscape(b *strings.Builder) error {
	escPos := p.pos
	p.pos++
	if p.eof() || p.src[p.pos] == '\n' {
		return p.syntaxError(escPos, 1, "unterminated escape sequence")
	}
	ch := p.src[p.pos]
	p.pos++
	switch ch {
	case '\\', '"':
		b.WriteByte(ch)
		return nil
	case 'n':
		b.WriteByte('\n')
		return nil
	case 't':
		b.WriteByte('\t')
		return nil
	case 'r':
		b.WriteByte('\r')
		return nil
	case 'x':
		return p.readHexEscape(b, escPos, 2)
	case 'u':
		return p.readHexEscape(b, escPos, 4)
	case 'U':
		return p.readHexEscape(b, escPos, 8)
	default:
		return p.syntaxErrorf(escPos, 2, "invalid escape sequence \"\\%c\"", ch)
	}
}

func (p *dvkParser) readHexEscape(b *strings.Builder, escPos, digits int) error {
	if p.pos+digits > len(p.src) {
		return p.syntaxError(escPos, len(p.src)-escPos, "incomplete unicode escape sequence")
	}
	hexStr := p.src[p.pos : p.pos+digits]
	val, err := strconv.ParseUint(hexStr, 16, 32)
	if err != nil || !utf8.ValidRune(rune(val)) {
		return p.syntaxErrorf(escPos, 2+digits, "invalid escape sequence \"\\%s\"", p.src[escPos+1:p.pos+digits])
	}
	b.WriteRune(rune(val))
	p.pos += digits
	return nil
}
