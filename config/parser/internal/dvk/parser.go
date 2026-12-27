package dvk

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/zakuro9715/DvorakZ/config/parser/internal/ast"
)

const (
	missingSeparator      = `expected ":" or "{"`
	missingChildSeparator = `expected ":" or "{"; use "(step1, step2)" for a multi-action`
	missingTapSeparator   = `expected ":" or "{"; use "to { ... }" for a multi-action`
)

func parseTopLevelTable(source *ast.Source) (*ast.ValueNode, error) {
	p := &dvkParser{
		source: source,
		src:    string(source.Data),
	}
	if err := p.checkUTF8(); err != nil {
		return nil, err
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
			return p.parseTableEntries(p.pos-1, tableSpec{
				missingSep: missingSeparator,
				parseBlock: p.parseStepBlock,
			})
		case ast.TapsField:
			return p.parseTableEntries(p.pos-1, tableSpec{
				missingSep: missingSeparator,
				seqKeys:    true,
				parseBlock: p.parseTapOptionsBlock,
			})
		case ast.TapDanceField:
			return p.parseTapDanceBlock(p.pos - 1)
		}
		return p.parseTableEntries(p.pos-1, tableSpec{missingSep: missingSeparator})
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
		case r == '"' && tok.Len() == 0:
			item, err := p.readQuotedNode(p.atDefBoundary, "unexpected token after quoted string")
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
	return p.readCommandScalar(p.atParenStepBoundary, true)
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

func (p *dvkParser) parseTapOptionsBlock(_ string, openOffset int) (*ast.ValueNode, error) {
	return p.parseTableEntries(openOffset, tableSpec{
		missingSep: missingTapSeparator,
		parseBlock: p.parseTapOptionBlock,
	})
}

func (p *dvkParser) parseTapOptionBlock(field string, childOffset int) (*ast.ValueNode, error) {
	if field == ast.TapOptionTo {
		return p.parseStepBlock(field, childOffset)
	}
	return p.parseTableEntries(childOffset, tableSpec{missingSep: missingChildSeparator})
}

// parseStepBlock parses "name { step ... }", where each step has the same syntax as a value after ":".
func (p *dvkParser) parseStepBlock(name string, openOffset int) (*ast.ValueNode, error) {
	// Reject "a {pause}", which is most likely "a: {pause}" with a missing colon.
	if !p.eof() && !p.atComment() && strings.IndexByte(" \t\r\n}", p.src[p.pos]) < 0 {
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
	return p.parseTableEntries(openOffset, tableSpec{
		missingSep: missingSeparator,
		seqKeys:    true,
		parseVal:   func(string) (*ast.ValueNode, error) { return p.parseTargetListValue() },
		parseBlock: func(_ string, childOffset int) (*ast.ValueNode, error) {
			return p.parseTapDanceOptionsBlock(childOffset)
		},
	})
}

func (p *dvkParser) parseTapDanceOptionsBlock(openOffset int) (*ast.ValueNode, error) {
	return p.parseTableEntries(openOffset, tableSpec{
		missingSep: missingChildSeparator,
		parseVal: func(field string) (*ast.ValueNode, error) {
			if field == ast.TapOptionTo {
				return p.parseTargetListValue()
			}
			return p.parseValue()
		},
		parseBlock: p.parseTapOptionBlock,
	})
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
		return p.readQuotedNode(p.atTargetListBoundary, "unexpected token after quoted string")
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

type tableSpec struct {
	missingSep string
	seqKeys    bool
	parseVal   func(string) (*ast.ValueNode, error)
	parseBlock func(string, int) (*ast.ValueNode, error)
}

func (p *dvkParser) parseTableEntries(openOffset int, spec tableSpec) (*ast.ValueNode, error) {
	if spec.parseBlock == nil {
		spec.parseBlock = func(_ string, childOffset int) (*ast.ValueNode, error) {
			return p.parseTableEntries(childOffset, tableSpec{missingSep: missingChildSeparator})
		}
	}
	if spec.parseVal == nil {
		spec.parseVal = func(string) (*ast.ValueNode, error) { return p.parseValue() }
	}
	return p.parseTable(openOffset, func(entries map[string]*ast.EntryNode) error {
		var key string
		var keySpan ast.Span
		var keyQuoted bool
		var keyTokens []ast.CommandToken
		var sep byte
		var err error
		if spec.seqKeys {
			key, keySpan, keyQuoted, keyTokens, sep, err = p.readSequenceKeyAndSep(spec.missingSep)
		} else {
			key, keySpan, keyQuoted, sep, err = p.readKeyAndSep(spec.missingSep)
		}
		if err != nil {
			return err
		}
		if _, exists := entries[key]; exists {
			return p.syntaxErrorf(keySpan.Offset, keySpan.Length, "duplicate key %q", key)
		}
		var val *ast.ValueNode
		if sep == '{' {
			val, err = spec.parseBlock(key, p.pos-1)
		} else if err = p.skipToValue(key); err == nil {
			val, err = spec.parseVal(key)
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
		return p.readCommandScalar(p.atValueBoundary, false)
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
		return nil, p.syntaxError(p.pos, 1, unexpectedTrailingQuote)
	}
	return &ast.ValueNode{
		Kind:    ast.ValueScalar,
		Span:    sp,
		Content: content,
		Quoted:  true,
		Scalar:  val,
	}, nil
}
