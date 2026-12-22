package dvk

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/zakuro9715/DvorakZ/config/diag"
	"github.com/zakuro9715/DvorakZ/keys"
)

const (
	missingSeparator      = `expected ":" or "{"`
	missingChildSeparator = `expected ":" or "{"; use "[step1, step2]" for a multi-action`
)

type dvkParser struct {
	source *configSource
	src    string
	pos    int
}

func parseDVKDocument(source *configSource) (document, error) {
	p := &dvkParser{
		source: source,
		src:    string(source.data),
	}
	doc := newDocument(source)
	if err := p.parseTopLevel(&doc); err != nil {
		return document{}, err
	}
	return doc, nil
}

func (p *dvkParser) eof() bool {
	return p.pos >= len(p.src)
}

func (p *dvkParser) span(offset, length int) span {
	return span{source: p.source, offset: offset, length: length}
}

func (p *dvkParser) syntaxError(offset, length int, message string) error {
	return diag.NewSyntaxError(p.source.location(offset, length), nil, message)
}

func (p *dvkParser) syntaxErrorf(offset, length int, format string, args ...any) error {
	return p.syntaxError(offset, length, fmt.Sprintf(format, args...))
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
		if strings.HasPrefix(p.src[p.pos:], "{#") {
			depth++
			p.pos += 2
			continue
		}
		if strings.HasPrefix(p.src[p.pos:], "#}") {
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
		switch p.src[p.pos] {
		case ' ', '\t', '\r':
			p.pos++
		case '{':
			if !strings.HasPrefix(p.src[p.pos:], "{#") {
				return nil
			}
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
		switch p.src[p.pos] {
		case ' ', '\t', '\r', '\n':
			p.pos++
		case '#':
			p.skipLineComment()
		case '{':
			if !strings.HasPrefix(p.src[p.pos:], "{#") {
				return nil
			}
			if err := p.skipBlockComment(); err != nil {
				return err
			}
		default:
			return nil
		}
	}
	return nil
}

func (p *dvkParser) parseTopLevel(doc *document) error {
	for {
		if err := p.skipTrivia(); err != nil {
			return err
		}
		if p.eof() {
			return nil
		}
		if err := p.parseTopLevelItem(doc); err != nil {
			return err
		}
	}
}

func (p *dvkParser) parseTopLevelItem(doc *document) error {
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
	if p.src[p.pos] == ':' && !isLayer && !quoted && name == includeSection {
		return p.parseTopLevelInclude(doc, nameSpan)
	}
	if p.src[p.pos] != '{' {
		return p.syntaxError(p.pos, 1, `expected "{"`)
	}
	openOffset := p.pos
	p.pos++
	return p.parseTopLevelSection(doc, name, quoted, nameSpan, isLayer, openOffset)
}

func (p *dvkParser) parseTopLevelInclude(doc *document, nameSpan span) error {
	if doc.include != nil {
		return p.syntaxError(nameSpan.offset, nameSpan.length, `duplicate "include" declaration`)
	}
	p.pos++ // skip ':'
	if err := p.skipHSpaceAndComments(); err != nil {
		return err
	}
	val, err := p.parseValue(false)
	if err != nil {
		return err
	}
	if err := p.expectTopLevelLineEnd(); err != nil {
		return err
	}
	doc.include = &entryNode{key: includeSection, keySpan: nameSpan, value: val}
	return nil
}

func (p *dvkParser) expectTopLevelLineEnd() error {
	if err := p.skipHSpaceAndComments(); err != nil {
		return err
	}
	if !p.eof() && p.src[p.pos] == '#' {
		p.skipLineComment()
	}
	if p.eof() {
		return nil
	}
	if p.src[p.pos] == '\n' {
		p.pos++
		return nil
	}
	return p.syntaxError(p.pos, 1, "expected newline after include")
}

func (p *dvkParser) parseTopLevelSection(doc *document, name string, quoted bool, nameSpan span, isLayer bool, openOffset int) error {
	if isLayer {
		return p.addLayerSection(doc, name, nameSpan, openOffset)
	}
	if !quoted {
		switch name {
		case metaSection:
			return p.setUniqueSection(&doc.meta, metaSection, nameSpan, openOffset, false)
		case srcSection:
			return p.setUniqueDefSection(&doc.src, nameSpan, openOffset)
		case globalSection:
			return p.setUniqueSection(&doc.global, globalSection, nameSpan, openOffset, true)
		case includeSection:
			return p.setUniqueSection(&doc.include, includeSection, nameSpan, openOffset, false)
		}
	}
	return p.addLayerSection(doc, name, nameSpan, openOffset)
}

func (p *dvkParser) setUniqueSection(target **entryNode, name string, nameSpan span, openOffset int, layer bool) error {
	if *target != nil {
		return p.syntaxErrorf(nameSpan.offset, nameSpan.length, "duplicate %q section", name)
	}
	var val *valueNode
	var err error
	if layer {
		val, err = p.parseLayerBlock(openOffset)
	} else {
		val, err = p.parseTableEntries(openOffset)
	}
	if err != nil {
		return err
	}
	*target = &entryNode{key: name, keySpan: nameSpan, value: val}
	return nil
}

func (p *dvkParser) setUniqueDefSection(target **entryNode, nameSpan span, openOffset int) error {
	if *target != nil {
		return p.syntaxError(nameSpan.offset, nameSpan.length, `duplicate "src" section`)
	}
	val, err := p.parseDefBlock(openOffset)
	if err != nil {
		return err
	}
	*target = &entryNode{key: "src", keySpan: nameSpan, value: val}
	return nil
}

func (p *dvkParser) addLayerSection(doc *document, name string, nameSpan span, openOffset int) error {
	if _, exists := doc.layers[name]; exists {
		return p.syntaxErrorf(nameSpan.offset, nameSpan.length, "duplicate layer %q", name)
	}
	val, err := p.parseLayerBlock(openOffset)
	if err != nil {
		return err
	}
	doc.layers[name] = &entryNode{key: name, keySpan: nameSpan, value: val}
	return nil
}

func (p *dvkParser) readTopLevelHeader() (name string, quoted bool, sp span, isLayer bool, err error) {
	name, quoted, sp, err = p.readHeaderToken()
	if err != nil {
		return "", false, span{}, false, err
	}
	if quoted || name != "layer" {
		return name, quoted, sp, false, nil
	}
	if err := p.skipHSpaceAndComments(); err != nil {
		return "", false, span{}, false, err
	}
	if !p.eof() && p.src[p.pos] == '{' {
		return "layer", false, sp, true, nil
	}
	if p.eof() || p.src[p.pos] == '\n' || p.src[p.pos] == '#' || p.src[p.pos] == '}' || p.src[p.pos] == ':' {
		return "", false, span{}, false, p.syntaxError(sp.offset, sp.length, `expected layer name or "{"`)
	}
	name, _, sp, err = p.readHeaderToken()
	if err != nil {
		return "", false, span{}, false, err
	}
	return name, false, sp, true, nil
}

func (p *dvkParser) readHeaderToken() (string, bool, span, error) {
	if p.src[p.pos] == '\'' || p.src[p.pos] == '"' {
		val, sp, _, err := p.readQuotedString()
		return val, true, sp, err
	}
	start := p.pos
	for !p.eof() {
		ch := p.src[p.pos]
		if ch == ' ' || ch == '\t' || ch == '\r' || ch == '\n' || ch == ':' || ch == '{' || ch == '}' || ch == '#' {
			break
		}
		p.pos++
	}
	if p.pos == start {
		return "", false, span{}, p.syntaxError(start, 1, "expected identifier")
	}
	return p.src[start:p.pos], false, p.span(start, p.pos-start), nil
}

func (p *dvkParser) parseLayerBlock(openOffset int) (*valueNode, error) {
	entries := make(map[string]*entryNode)
	for {
		if err := p.skipTrivia(); err != nil {
			return nil, err
		}
		if p.eof() {
			return nil, p.syntaxError(openOffset, 1, `unclosed "{"`)
		}
		if p.src[p.pos] == '}' {
			p.pos++
			return &valueNode{kind: valueTable, span: p.span(openOffset, p.pos-openOffset), entries: entries}, nil
		}
		key, keySpan, sep, err := p.readKeyAndSep(missingSeparator)
		if err != nil {
			return nil, err
		}
		if _, exists := entries[key]; exists {
			return nil, p.syntaxErrorf(keySpan.offset, keySpan.length, "duplicate key %q", key)
		}
		if strings.HasPrefix(key, "def:") {
			return nil, p.syntaxErrorf(keySpan.offset, keySpan.length, `use "def-%s" for a shifting definition`, key[4:])
		}
		val, err := p.parseLayerFieldValue(key, sep)
		if err != nil {
			return nil, err
		}
		entries[key] = &entryNode{key: key, keySpan: keySpan, value: val}
		if err := p.consumeBlockSeparator(); err != nil {
			return nil, err
		}
	}
}

func (p *dvkParser) parseLayerFieldValue(key string, sep byte) (*valueNode, error) {
	if key == defField || isShiftingDefinitionField(key) {
		return p.parseLayerDefField(sep)
	}
	if sep == '{' {
		if key == tapDanceLabel {
			return p.parseTapDanceBlock(p.pos - 1)
		}
		return p.parseTableEntries(p.pos - 1)
	}
	if err := p.skipHSpaceAndComments(); err != nil {
		return nil, err
	}
	return p.parseValue(false)
}

func (p *dvkParser) parseLayerDefField(sep byte) (*valueNode, error) {
	if sep != '{' {
		return nil, p.syntaxError(p.pos-1, 1, `expected "{" for definition block, e.g. "def { ... }" or "def-ctrl { ... }"`)
	}
	return p.parseLayerDefBlock(p.pos - 1)
}

func (p *dvkParser) parseLayerDefBlock(openOffset int) (*valueNode, error) {
	var items []*valueNode
	var tok strings.Builder
	tokStart := 0
	flush := func(end int) {
		if tok.Len() == 0 {
			return
		}
		sp := p.span(tokStart, end-tokStart)
		items = append(items, &valueNode{kind: valueScalar, span: sp, content: sp, scalar: tok.String()})
		tok.Reset()
	}
	for !p.eof() {
		if strings.HasPrefix(p.src[p.pos:], "{#") {
			flush(p.pos)
			if err := p.skipBlockComment(); err != nil {
				return nil, err
			}
			continue
		}
		r, size := utf8.DecodeRuneInString(p.src[p.pos:])
		switch {
		case r == '#':
			flush(p.pos)
			p.skipLineComment()
		case r == '(':
			item, err := p.parseLayerDefDelimited(tok.Len(), "( must start an inline action", p.parseParenthesized)
			if err != nil {
				return nil, err
			}
			items = append(items, item)
		case r == ')':
			return nil, p.syntaxError(p.pos, 1, `unexpected ")"`)
		case r == '{':
			item, err := p.parseLayerDefDelimited(tok.Len(), "{ must start a key definition", p.readDefEscapedKey)
			if err != nil {
				return nil, err
			}
			items = append(items, item)
		case r == '}':
			flush(p.pos)
			p.pos++
			return &valueNode{kind: valueDefBlock, span: p.span(openOffset, p.pos-openOffset), items: items}, nil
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

// parseParenthesized parses "(action args)", "(k1 k2)", or a multi-action "([step1, step2])".
func (p *dvkParser) parseParenthesized(openOffset int) (*valueNode, error) {
	if err := p.skipTrivia(); err != nil {
		return nil, err
	}
	if p.eof() || p.src[p.pos] != '[' {
		return p.parseActionCall(openOffset)
	}
	arrayOffset := p.pos
	p.pos++
	action, err := p.parseArray(arrayOffset)
	if err != nil {
		return nil, err
	}
	if err := p.skipTrivia(); err != nil {
		return nil, err
	}
	if p.eof() || p.src[p.pos] != ')' {
		return nil, p.syntaxError(p.pos, 1, `expected ")" after inline multi-action`)
	}
	p.pos++
	action.span = p.span(openOffset, p.pos-openOffset)
	return action, nil
}

func (p *dvkParser) parseLayerDefDelimited(tokLen int, msg string, parse func(int) (*valueNode, error)) (*valueNode, error) {
	if tokLen > 0 {
		return nil, p.syntaxError(p.pos, 1, msg)
	}
	start := p.pos
	p.pos++
	return parse(start)
}

func (p *dvkParser) readDefEscapedKey(openOffset int) (*valueNode, error) {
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
			return &valueNode{
				kind:    valueScalar,
				span:    p.span(openOffset, p.pos-openOffset),
				content: p.span(contentStart, len(val)),
				escaped: true,
				scalar:  val,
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
	if !strings.HasPrefix(rest, "{") || strings.HasPrefix(rest, "{#") {
		return 0
	}
	end := strings.IndexAny(rest[1:], "{}: \t\r\n") + 1
	if end <= 1 || rest[end] != '}' {
		return 0
	}
	return end + 1
}

func (p *dvkParser) takeEscapedKey() string {
	start := p.pos
	p.pos += p.escapedKeyLen()
	return p.src[start:p.pos]
}

func (p *dvkParser) parseDefBlock(openOffset int) (*valueNode, error) {
	var tokens []defToken
	var tok strings.Builder
	escaped := false
	tokStart := 0
	flush := func(end int) {
		if tok.Len() > 0 {
			tokens = append(tokens, defToken{value: tok.String(), escaped: escaped, span: p.span(tokStart, end-tokStart)})
			tok.Reset()
		}
	}
	for !p.eof() {
		if escaped {
			nextTokStart, stillEscaped, err := p.stepDefEscaped(&tok, &tokens, tokStart)
			if err != nil {
				return nil, err
			}
			escaped = stillEscaped
			tokStart = nextTokStart
			continue
		}
		if strings.HasPrefix(p.src[p.pos:], "{#") {
			flush(p.pos)
			if err := p.skipBlockComment(); err != nil {
				return nil, err
			}
			continue
		}
		r, size := utf8.DecodeRuneInString(p.src[p.pos:])
		switch {
		case r == '#':
			flush(p.pos)
			p.skipLineComment()
		case r == '{':
			if tok.Len() > 0 {
				return nil, p.syntaxError(p.pos, 1, "{ must start a key definition")
			}
			tokStart = p.pos
			escaped = true
			p.pos++
		case r == '}':
			flush(p.pos)
			p.pos++
			return &valueNode{kind: valueDefBlock, span: p.span(openOffset, p.pos-openOffset), defTokens: tokens}, nil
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
	if escaped {
		return nil, p.syntaxError(tokStart, 1, "unclosed {")
	}
	return nil, p.syntaxError(openOffset, 1, `unclosed "{"`)
}

func (p *dvkParser) stepDefEscaped(tok *strings.Builder, tokens *[]defToken, tokStart int) (int, bool, error) {
	ch := p.src[p.pos]
	switch ch {
	case '{':
		return 0, false, p.syntaxError(p.pos, 1, "nested { is not allowed")
	case '}':
		if tok.Len() == 0 {
			return 0, false, p.syntaxError(tokStart, 2, "{} is not allowed")
		}
		*tokens = append(*tokens, defToken{value: tok.String(), escaped: true, span: p.span(tokStart, p.pos+1-tokStart)})
		tok.Reset()
		p.pos++
		return 0, false, nil
	case '\n':
		return 0, false, p.syntaxError(tokStart, 1, "unclosed {")
	default:
		tok.WriteByte(ch)
		p.pos++
		return tokStart, true, nil
	}
}

func (p *dvkParser) parseTapDanceBlock(openOffset int) (*valueNode, error) {
	return p.parseTableEntriesWith(
		openOffset,
		missingSeparator,
		func(string) (*valueNode, error) { return p.parseTargetListValue() },
		func(_ string, childOffset int) (*valueNode, error) { return p.parseTapDanceOptionsBlock(childOffset) },
	)
}

func (p *dvkParser) parseTapDanceOptionsBlock(openOffset int) (*valueNode, error) {
	return p.parseTableEntriesWith(
		openOffset,
		missingChildSeparator,
		func(field string) (*valueNode, error) {
			if field == tapOptionTo {
				return p.parseTargetListValue()
			}
			return p.parseValue(false)
		},
		func(_ string, childOffset int) (*valueNode, error) { return p.parseChildTable(childOffset) },
	)
}

// parseTargetListValue always returns a list, so a sole "[a, b]" is one multi-action target.
func (p *dvkParser) parseTargetListValue() (*valueNode, error) {
	var items []*valueNode
	for {
		if err := p.skipHSpaceAndComments(); err != nil {
			return nil, err
		}
		if p.eof() || p.src[p.pos] == '\n' || p.src[p.pos] == '#' || p.src[p.pos] == '}' || (p.src[p.pos] == ',' && len(items) > 0) {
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
	first := items[0].span
	last := items[len(items)-1].span
	fullSpan := p.span(first.offset, last.offset+last.length-first.offset)
	return &valueNode{kind: valueArray, span: fullSpan, items: items}, nil
}

func (p *dvkParser) parseTargetListItem() (*valueNode, error) {
	switch p.src[p.pos] {
	case '(':
		openOffset := p.pos
		p.pos++
		return p.parseParenthesized(openOffset)
	case '[':
		openOffset := p.pos
		p.pos++
		return p.parseArray(openOffset)
	case '\'', '"':
		val, sp, content, err := p.readQuotedString()
		if err != nil {
			return nil, err
		}
		return &valueNode{kind: valueScalar, span: sp, content: content, quoted: true, scalar: val}, nil
	default:
		start := p.pos
		if p.takeEscapedKey() == "" && p.src[p.pos] == '{' {
			return nil, p.syntaxError(p.pos, 1, `unexpected "{"`)
		}
		for !p.eof() {
			ch := p.src[p.pos]
			commaKey := ch == ',' && acceptsCommaKey(p.src[start:p.pos])
			if ch == ' ' || ch == '\t' || ch == '\r' || ch == '\n' || ch == '|' || (ch == ',' && !commaKey) || ch == '#' || ch == '}' || ch == '(' || ch == '[' {
				break
			}
			if strings.HasPrefix(p.src[p.pos:], "{#") {
				break
			}
			p.pos++
		}
		tok := p.src[start:p.pos]
		sp := p.span(start, len(tok))
		return &valueNode{kind: valueScalar, span: sp, content: sp, scalar: tok}, nil
	}
}

func (p *dvkParser) parseTableEntries(openOffset int) (*valueNode, error) {
	return p.parseValueTable(openOffset, missingSeparator)
}

func (p *dvkParser) parseChildTable(openOffset int) (*valueNode, error) {
	return p.parseValueTable(openOffset, missingChildSeparator)
}

func (p *dvkParser) parseValueTable(openOffset int, missingSep string) (*valueNode, error) {
	return p.parseTableEntriesWith(
		openOffset,
		missingSep,
		func(string) (*valueNode, error) { return p.parseValue(false) },
		func(_ string, childOffset int) (*valueNode, error) { return p.parseChildTable(childOffset) },
	)
}

func (p *dvkParser) parseTableEntriesWith(
	openOffset int,
	missingSep string,
	parseVal func(string) (*valueNode, error),
	parseBlock func(string, int) (*valueNode, error),
) (*valueNode, error) {
	entries := make(map[string]*entryNode)
	for {
		if err := p.skipTrivia(); err != nil {
			return nil, err
		}
		if p.eof() {
			return nil, p.syntaxError(openOffset, 1, `unclosed "{"`)
		}
		if p.src[p.pos] == '}' {
			p.pos++
			return &valueNode{kind: valueTable, span: p.span(openOffset, p.pos-openOffset), entries: entries}, nil
		}
		key, keySpan, sep, err := p.readKeyAndSep(missingSep)
		if err != nil {
			return nil, err
		}
		if _, exists := entries[key]; exists {
			return nil, p.syntaxErrorf(keySpan.offset, keySpan.length, "duplicate key %q", key)
		}
		var val *valueNode
		if sep == '{' {
			val, err = parseBlock(key, p.pos-1)
		} else {
			if err = p.skipHSpaceAndComments(); err == nil {
				val, err = parseVal(key)
			}
		}
		if err != nil {
			return nil, err
		}
		entries[key] = &entryNode{key: key, keySpan: keySpan, value: val}
		if err := p.consumeBlockSeparator(); err != nil {
			return nil, err
		}
	}
}

func (p *dvkParser) consumeBlockSeparator() error {
	if err := p.skipHSpaceAndComments(); err != nil {
		return err
	}
	if !p.eof() && p.src[p.pos] == '#' {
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

func (p *dvkParser) readKeyAndSep(missingSep string) (string, span, byte, error) {
	key, keySpan, err := p.readKey()
	if err != nil {
		return "", span{}, 0, err
	}
	if err := p.skipHSpaceAndComments(); err != nil {
		return "", span{}, 0, err
	}
	if p.eof() || (p.src[p.pos] != ':' && p.src[p.pos] != '{') {
		return "", span{}, 0, p.syntaxError(keySpan.offset, keySpan.length, missingSep)
	}
	sep := p.src[p.pos]
	p.pos++
	return key, keySpan, sep, nil
}

func (p *dvkParser) readKey() (string, span, error) {
	if p.src[p.pos] == '\'' || p.src[p.pos] == '"' {
		val, sp, _, err := p.readQuotedString()
		return val, sp, err
	}
	start := p.pos
	var buf strings.Builder
	buf.WriteString(p.takeEscapedKey())
	for !p.eof() {
		ch := p.src[p.pos]
		if ch == ':' || ch == '{' || ch == '}' || ch == '\n' || ch == '#' {
			break
		}
		buf.WriteByte(ch)
		p.pos++
	}
	key := strings.TrimRight(buf.String(), " \t\r")
	if key == "" {
		return "", span{}, p.syntaxError(start, 1, "expected key")
	}
	return key, p.span(start, len(key)), nil
}

func (p *dvkParser) parseValue(inArray bool) (*valueNode, error) {
	if p.eof() {
		return nil, p.syntaxError(p.pos, 1, "expected value")
	}
	switch p.src[p.pos] {
	case '\'', '"':
		return p.parseQuotedValue(inArray)
	case '[':
		openOffset := p.pos
		p.pos++
		return p.parseArray(openOffset)
	case '(':
		openOffset := p.pos
		p.pos++
		return p.parseParenthesized(openOffset)
	default:
		if p.src[p.pos] == '{' && p.escapedKeyLen() == 0 {
			return nil, p.syntaxError(p.pos, 1, `unexpected "{"`)
		}
		return p.readUnquotedValue(inArray)
	}
}

func (p *dvkParser) parseActionCall(openOffset int) (*valueNode, error) {
	var tokens []commandToken
	for {
		if err := p.skipTrivia(); err != nil {
			return nil, err
		}
		if p.eof() {
			return nil, p.syntaxError(openOffset, 1, `unclosed "("`)
		}
		ch := p.src[p.pos]
		if ch == ')' {
			p.pos++
			return &valueNode{kind: valueCall, span: p.span(openOffset, p.pos-openOffset), cmdTokens: tokens}, nil
		}
		if ch == '(' {
			return nil, p.syntaxError(p.pos, 1, `unexpected "("`)
		}
		tok, err := p.readActionCallToken()
		if err != nil {
			return nil, err
		}
		tokens = append(tokens, tok)
	}
}

func (p *dvkParser) readActionCallToken() (commandToken, error) {
	if p.src[p.pos] == '\'' || p.src[p.pos] == '"' {
		val, sp, _, err := p.readQuotedString()
		if err != nil {
			return commandToken{}, err
		}
		return commandToken{value: val, quoted: true, span: sp}, nil
	}
	start := p.pos
	for !p.eof() {
		ch := p.src[p.pos]
		if ch == ' ' || ch == '\t' || ch == '\r' || ch == '\n' || ch == ')' || ch == '(' || ch == '#' {
			break
		}
		if strings.HasPrefix(p.src[p.pos:], "{#") {
			break
		}
		p.pos++
	}
	tok := p.src[start:p.pos]
	return commandToken{value: tok, span: p.span(start, len(tok))}, nil
}

func (p *dvkParser) parseQuotedValue(inArray bool) (*valueNode, error) {
	val, sp, content, err := p.readQuotedString()
	if err != nil {
		return nil, err
	}
	if err := p.skipHSpaceAndComments(); err != nil {
		return nil, err
	}
	if !p.eof() && !isValueBoundary(p.src[p.pos], inArray) {
		return nil, p.syntaxError(p.pos, 1, "unexpected trailing token after quoted string")
	}
	return &valueNode{
		kind:    valueScalar,
		span:    sp,
		content: content,
		quoted:  true,
		scalar:  val,
	}, nil
}

// acceptsCommaKey reports whether a "," after prefix is a key rather than a separator.
// Neither an empty value nor a chord without a key, such as "C-", is valid by itself.
func acceptsCommaKey(prefix string) bool {
	if prefix == "" {
		return true
	}
	_, err := keys.ParseChord(prefix + ",")
	return err == nil
}

func isValueBoundary(ch byte, inArray bool) bool {
	return ch == '\n' || ch == '#' || ch == '}' || ch == ',' || (inArray && ch == ']')
}

func (p *dvkParser) parseArray(openOffset int) (*valueNode, error) {
	var items []*valueNode
	for {
		if err := p.skipTrivia(); err != nil {
			return nil, err
		}
		if p.eof() {
			return nil, p.syntaxError(openOffset, 1, `unclosed "["`)
		}
		if p.src[p.pos] == ']' {
			p.pos++
			return &valueNode{kind: valueArray, span: p.span(openOffset, p.pos-openOffset), items: items}, nil
		}
		item, err := p.parseValue(true)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
		if err := p.consumeArraySeparator(); err != nil {
			return nil, err
		}
	}
}

func (p *dvkParser) consumeArraySeparator() error {
	if err := p.skipHSpaceAndComments(); err != nil {
		return err
	}
	if !p.eof() && p.src[p.pos] == '#' {
		p.skipLineComment()
	}
	if p.eof() || p.src[p.pos] == ']' {
		return nil
	}
	if p.src[p.pos] == ',' || p.src[p.pos] == '\n' {
		p.pos++
		return nil
	}
	return p.syntaxError(p.pos, 1, `expected ",", newline, or "]"`)
}

func (p *dvkParser) readUnquotedValue(inArray bool) (*valueNode, error) {
	var tokens []commandToken
	var tokBuf strings.Builder
	tokStart := -1
	prevSpace := true
	flush := func() {
		if tokBuf.Len() > 0 {
			tokens = append(tokens, commandToken{value: tokBuf.String(), span: p.span(tokStart, p.pos-tokStart)})
			tokBuf.Reset()
		}
	}
	for !p.eof() {
		ch := p.src[p.pos]
		commaKey := ch == ',' && !inArray && len(tokens) == 0 && acceptsCommaKey(tokBuf.String())
		if isValueBoundary(ch, inArray) && !commaKey {
			break
		}
		if strings.HasPrefix(p.src[p.pos:], "{#") {
			flush()
			if err := p.skipBlockComment(); err != nil {
				return nil, err
			}
			prevSpace = true
			continue
		}
		if ch == ' ' || ch == '\t' || ch == '\r' {
			flush()
			prevSpace = true
			p.pos++
			continue
		}
		if prevSpace && (ch == '\'' || ch == '"') {
			val, sp, _, err := p.readQuotedString()
			if err != nil {
				return nil, err
			}
			tokens = append(tokens, commandToken{value: val, quoted: true, span: sp})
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
	if len(tokens) == 0 {
		return nil, p.syntaxError(p.pos, 1, "expected value")
	}
	first := tokens[0].span
	last := tokens[len(tokens)-1].span
	fullSpan := p.span(first.offset, last.offset+last.length-first.offset)
	return &valueNode{
		kind:      valueScalar,
		span:      fullSpan,
		content:   fullSpan,
		scalar:    buildUnquotedScalar(tokens),
		cmdTokens: tokens,
	}, nil
}

func buildUnquotedScalar(tokens []commandToken) string {
	if len(tokens) == 1 {
		return tokens[0].value
	}
	parts := make([]string, len(tokens))
	for i, tok := range tokens {
		parts[i] = tok.value
	}
	return strings.Join(parts, " ")
}

func (p *dvkParser) readQuotedString() (string, span, span, error) {
	quote := p.src[p.pos]
	start := p.pos
	p.pos++
	if quote == '\'' {
		return p.readSingleQuotedString(start)
	}
	return p.readDoubleQuotedString(start)
}

func (p *dvkParser) readSingleQuotedString(start int) (string, span, span, error) {
	contentStart := p.pos
	for !p.eof() {
		ch := p.src[p.pos]
		if ch == '\'' {
			val := p.src[contentStart:p.pos]
			p.pos++
			return val, p.span(start, p.pos-start), p.span(contentStart, len(val)), nil
		}
		if ch == '\n' {
			return "", span{}, span{}, p.syntaxError(start, 1, "unterminated string literal")
		}
		p.pos++
	}
	return "", span{}, span{}, p.syntaxError(start, 1, "unterminated string literal")
}

func (p *dvkParser) readDoubleQuotedString(start int) (string, span, span, error) {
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
			return "", span{}, span{}, p.syntaxError(start, 1, "unterminated string")
		}
		if ch == '\\' {
			if err := p.readDoubleQuotedEscape(&b); err != nil {
				return "", span{}, span{}, err
			}
			continue
		}
		b.WriteByte(ch)
		p.pos++
	}
	return "", span{}, span{}, p.syntaxError(start, 1, "unterminated string")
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
