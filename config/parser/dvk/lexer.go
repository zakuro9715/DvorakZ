package dvk

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/zakuro9715/DvorakZ/config/diag"
)

const (
	missingSeparator      = `expected ":" or "{"`
	missingChildSeparator = `expected ":" or "{"; use "(step1, step2)" for a multi-action`
	missingTapSeparator   = `expected ":" or "{"; use "to { ... }" for a multi-action`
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
	if p.src[p.pos] != '{' {
		return p.syntaxError(p.pos, 1, `expected "{"`)
	}
	openOffset := p.pos
	p.pos++
	return p.parseTopLevelSection(doc, name, quoted, nameSpan, isLayer, openOffset)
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
			return p.setUniqueIncludeSection(&doc.include, nameSpan, openOffset)
		}
	}
	return p.addLayerSection(doc, name, nameSpan, openOffset)
}

func (p *dvkParser) setUniqueIncludeSection(target **entryNode, nameSpan span, openOffset int) error {
	if *target != nil {
		return p.syntaxError(nameSpan.offset, nameSpan.length, `duplicate "include" section`)
	}
	val, err := p.parseIncludeBlock(openOffset)
	if err != nil {
		return err
	}
	*target = &entryNode{key: includeSection, keySpan: nameSpan, value: val}
	return nil
}

func (p *dvkParser) parseIncludeBlock(openOffset int) (*valueNode, error) {
	var items []*valueNode
	for {
		if err := p.skipTrivia(); err != nil {
			return nil, err
		}
		if p.eof() {
			return nil, p.syntaxError(openOffset, 1, `unclosed "{"`)
		}
		if p.src[p.pos] == '}' {
			p.pos++
			return &valueNode{kind: valueArray, span: p.span(openOffset, p.pos-openOffset), items: items}, nil
		}
		item, err := p.parseIncludeItem()
		if err != nil {
			return nil, err
		}
		items = append(items, item)
		if err := p.consumeBlockSeparator(); err != nil {
			return nil, err
		}
	}
}

func (p *dvkParser) parseIncludeItem() (*valueNode, error) {
	if p.src[p.pos] == '"' {
		return p.parseQuotedValue()
	}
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
		return nil, p.syntaxError(start, 1, "expected include path")
	}
	sp := p.span(start, len(raw))
	return &valueNode{kind: valueScalar, span: sp, content: sp, scalar: raw}, nil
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
	if p.eof() || p.src[p.pos] == '\n' || p.src[p.pos] == '}' || p.src[p.pos] == ':' || p.atComment() {
		return "", false, span{}, false, p.syntaxError(sp.offset, sp.length, `expected layer name or "{"`)
	}
	name, _, sp, err = p.readHeaderToken()
	if err != nil {
		return "", false, span{}, false, err
	}
	return name, false, sp, true, nil
}

func (p *dvkParser) readHeaderToken() (string, bool, span, error) {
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
		key, keySpan, keyQuoted, sep, err := p.readKeyAndSep(missingSeparator, false)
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
		entries[key] = &entryNode{key: key, keySpan: keySpan, keyQuoted: keyQuoted, value: val}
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
		switch key {
		case "actions", "remaps":
			return p.parseBindingBlock(p.pos-1, missingSeparator, p.parseStepBlock)
		case "taps":
			return p.parseTableEntriesWith(
				p.pos-1,
				missingSeparator,
				true,
				func(string) (*valueNode, error) { return p.parseValue() },
				p.parseTapOptionsBlock,
			)
		case tapDanceLabel:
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

func (p *dvkParser) parseLayerDefField(sep byte) (*valueNode, error) {
	if sep != '{' {
		return nil, p.syntaxError(p.pos-1, 1, `expected "{" for definition block, e.g. "def { ... }" or "def-ctrl { ... }"`)
	}
	return p.parseLayerDefBlock(p.pos - 1)
}

func (p *dvkParser) atDefBoundary() bool {
	if p.eof() || p.atComment() {
		return true
	}
	r, _ := utf8.DecodeRuneInString(p.src[p.pos:])
	return unicode.IsSpace(r) || r == '|' || r == '}'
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
		if p.atBlockComment() {
			flush(p.pos)
			if err := p.skipBlockComment(); err != nil {
				return nil, err
			}
			continue
		}
		if p.atLineComment() {
			flush(p.pos)
			p.skipLineComment()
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

// parseParenthesized parses "(step)" or a multi-action "(step1, step2)". Newlines are plain whitespace.
func (p *dvkParser) parseParenthesized(openOffset int) (*valueNode, error) {
	var items []*valueNode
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
				return &valueNode{kind: valueCall, span: sp}, nil
			}
			if len(items) == 1 && !sawComma {
				if items[0].kind == valueScalar {
					call := *items[0]
					call.kind = valueCall
					call.span = sp
					return &call, nil
				}
				return nil, p.syntaxError(items[0].span.offset, items[0].span.length, `nested "(" requires "," to form a multi-action`)
			}
			return &valueNode{kind: valueArray, span: sp, items: items}, nil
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

func (p *dvkParser) parseParenStep() (*valueNode, error) {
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
	first := tokens[0].span
	last := tokens[len(tokens)-1].span
	fullSpan := p.span(first.offset, last.offset+last.length-first.offset)
	node := &valueNode{
		kind:      valueScalar,
		span:      fullSpan,
		content:   fullSpan,
		scalar:    buildUnquotedScalar(tokens),
		cmdTokens: tokens,
	}
	if len(tokens) == 1 && tokens[0].quoted {
		node.quoted = true
		node.content = firstContent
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

func (p *dvkParser) readDefQuotedNode(tokLen int) (*valueNode, error) {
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
	return &valueNode{kind: valueScalar, span: sp, content: content, quoted: true, scalar: val}, nil
}

func (p *dvkParser) parseLayerDefDelimited(tokLen int, msg string, parse func(int) (*valueNode, error)) (*valueNode, error) {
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
	if !strings.HasPrefix(rest, "{") {
		return 0
	}
	end := strings.IndexAny(rest[1:], "{} \t\r\n") + 1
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

func (p *dvkParser) readSrcQuotedToken(tokLen int) (defToken, error) {
	if tokLen > 0 {
		return defToken{}, p.syntaxError(p.pos, 1, `" must start a quoted token`)
	}
	val, _, content, err := p.readQuotedString()
	if err != nil {
		return defToken{}, err
	}
	if !p.atDefBoundary() {
		return defToken{}, p.syntaxError(p.pos, 1, "unexpected token after quoted string")
	}
	return defToken{value: val, span: content}, nil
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
		if p.atBlockComment() {
			flush(p.pos)
			if err := p.skipBlockComment(); err != nil {
				return nil, err
			}
			continue
		}
		if p.atLineComment() {
			flush(p.pos)
			p.skipLineComment()
			continue
		}
		r, size := utf8.DecodeRuneInString(p.src[p.pos:])
		switch {
		case r == '"':
			defTok, err := p.readSrcQuotedToken(tok.Len())
			if err != nil {
				return nil, err
			}
			tokens = append(tokens, defTok)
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
		if !p.atDefBoundary() {
			return 0, false, p.syntaxError(p.pos, 1, `unexpected token after "}"`)
		}
		return 0, false, nil
	case '\n':
		return 0, false, p.syntaxError(tokStart, 1, "unclosed {")
	default:
		tok.WriteByte(ch)
		p.pos++
		return tokStart, true, nil
	}
}

func (p *dvkParser) parseBindingBlock(openOffset int, missingSep string, parseBlock func(string, int) (*valueNode, error)) (*valueNode, error) {
	return p.parseTableEntriesWith(
		openOffset,
		missingSep,
		false,
		func(string) (*valueNode, error) { return p.parseValue() },
		parseBlock,
	)
}

func (p *dvkParser) parseTapOptionsBlock(_ string, openOffset int) (*valueNode, error) {
	return p.parseBindingBlock(openOffset, missingTapSeparator, func(field string, childOffset int) (*valueNode, error) {
		if field == tapOptionTo {
			return p.parseStepBlock(field, childOffset)
		}
		return p.parseChildTable(childOffset)
	})
}

// parseStepBlock parses "name { step ... }", where each step has the same syntax as a value after ":".
func (p *dvkParser) parseStepBlock(name string, openOffset int) (*valueNode, error) {
	// Reject "a {pause}", which is most likely "a: {pause}" with a missing colon.
	if !p.eof() && strings.IndexByte(" \t\r\n}", p.src[p.pos]) < 0 {
		return nil, p.syntaxErrorf(openOffset, 1, `expected a space or newline after "{"; use "%s: {key}" for an escaped key`, name)
	}
	var items []*valueNode
	for {
		if err := p.skipTrivia(); err != nil {
			return nil, err
		}
		if p.eof() {
			return nil, p.syntaxError(openOffset, 1, `unclosed "{"`)
		}
		if p.src[p.pos] == '}' {
			p.pos++
			return &valueNode{kind: valueArray, span: p.span(openOffset, p.pos-openOffset), items: items}, nil
		}
		item, err := p.parseValue()
		if err != nil {
			return nil, err
		}
		items = append(items, item)
		if err := p.consumeBlockSeparator(); err != nil {
			return nil, err
		}
	}
}

func (p *dvkParser) parseTapDanceBlock(openOffset int) (*valueNode, error) {
	return p.parseTableEntriesWith(
		openOffset,
		missingSeparator,
		true,
		func(string) (*valueNode, error) { return p.parseTargetListValue() },
		func(_ string, childOffset int) (*valueNode, error) { return p.parseTapDanceOptionsBlock(childOffset) },
	)
}

func (p *dvkParser) parseTapDanceOptionsBlock(openOffset int) (*valueNode, error) {
	return p.parseTableEntriesWith(
		openOffset,
		missingChildSeparator,
		false,
		func(field string) (*valueNode, error) {
			if field == tapOptionTo {
				return p.parseTargetListValue()
			}
			return p.parseValue()
		},
		func(field string, childOffset int) (*valueNode, error) {
			if field == tapOptionTo {
				return p.parseStepBlock(field, childOffset)
			}
			return p.parseChildTable(childOffset)
		},
	)
}

// parseTargetListValue always returns a list, so a sole "(a, b)" is one multi-action target.
func (p *dvkParser) parseTargetListValue() (*valueNode, error) {
	var items []*valueNode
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
	first := items[0].span
	last := items[len(items)-1].span
	fullSpan := p.span(first.offset, last.offset+last.length-first.offset)
	return &valueNode{kind: valueArray, span: fullSpan, items: items}, nil
}

func (p *dvkParser) atTargetListBoundary() bool {
	if p.eof() || p.atComment() {
		return true
	}
	return strings.IndexByte(" \t\r\n|,}", p.src[p.pos]) >= 0
}

func (p *dvkParser) parseTargetListItem() (*valueNode, error) {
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
		return &valueNode{kind: valueScalar, span: sp, content: content, quoted: true, scalar: val}, nil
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
	return p.parseBindingBlock(openOffset, missingSep, func(_ string, childOffset int) (*valueNode, error) {
		return p.parseChildTable(childOffset)
	})
}

func (p *dvkParser) parseTableEntriesWith(
	openOffset int,
	missingSep string,
	seqKeys bool,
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
		var key string
		var keySpan span
		var keyQuoted bool
		var keyTokens []commandToken
		var sep byte
		var err error
		if seqKeys {
			key, keySpan, keyQuoted, keyTokens, sep, err = p.readSequenceKeyAndSep(missingSep)
		} else {
			key, keySpan, keyQuoted, sep, err = p.readKeyAndSep(missingSep, false)
		}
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
			if err = p.skipToValue(key); err == nil {
				val, err = parseVal(key)
			}
		}
		if err != nil {
			return nil, err
		}
		entries[key] = &entryNode{key: key, keySpan: keySpan, keyQuoted: keyQuoted, keyTokens: keyTokens, value: val}
		if err := p.consumeBlockSeparator(); err != nil {
			return nil, err
		}
	}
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

func (p *dvkParser) readKeyAndSep(missingSep string, _ bool) (string, span, bool, byte, error) {
	key, keySpan, keyQuoted, err := p.readKey()
	if err != nil {
		return "", span{}, false, 0, err
	}
	if err := p.skipHSpaceAndComments(); err != nil {
		return "", span{}, false, 0, err
	}
	if p.eof() || (p.src[p.pos] != ':' && p.src[p.pos] != '{') {
		return "", span{}, false, 0, p.syntaxError(keySpan.offset, keySpan.length, missingSep)
	}
	sep := p.src[p.pos]
	p.pos++
	return key, keySpan, keyQuoted, sep, nil
}

func (p *dvkParser) readKey() (string, span, bool, error) {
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
		return "", span{}, false, p.syntaxError(start, 1, "expected key")
	}
	return key, p.span(start, len(key)), false, nil
}

func (p *dvkParser) readSequenceKeyAndSep(missingSep string) (string, span, bool, []commandToken, byte, error) {
	tokens, err := p.readSequenceKeyTokens()
	if err != nil {
		return "", span{}, false, nil, 0, err
	}
	first := tokens[0].span
	last := tokens[len(tokens)-1].span
	keySpan := p.span(first.offset, last.offset+last.length-first.offset)
	key := buildUnquotedScalar(tokens)
	keyQuoted := len(tokens) == 1 && tokens[0].quoted
	if err := p.skipHSpaceAndComments(); err != nil {
		return "", span{}, false, nil, 0, err
	}
	if p.eof() || (p.src[p.pos] != ':' && p.src[p.pos] != '{') {
		return "", span{}, false, nil, 0, p.syntaxError(keySpan.offset, keySpan.length, missingSep)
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

func (p *dvkParser) readSequenceKeyTokens() ([]commandToken, error) {
	start := p.pos
	var tokens []commandToken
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
		if ch == '{' && p.escapedKeyLen() == 0 {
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
			tokens = append(tokens, commandToken{value: val, quoted: true, span: sp})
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
			if c == '{' && p.escapedKeyLen() == 0 {
				break
			}
			buf.WriteByte(c)
			p.pos++
		}
		tokens = append(tokens, commandToken{value: buf.String(), span: p.span(tokStart, p.pos-tokStart)})
	}
	if len(tokens) == 0 {
		return nil, p.syntaxError(start, 1, "expected key")
	}
	return tokens, nil
}

func (p *dvkParser) parseValue() (*valueNode, error) {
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

func (p *dvkParser) parseQuotedValue() (*valueNode, error) {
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
	return &valueNode{
		kind:    valueScalar,
		span:    sp,
		content: content,
		quoted:  true,
		scalar:  val,
	}, nil
}

func (p *dvkParser) readUnquotedValue() (*valueNode, error) {
	tokens, _, err := p.readCommandTokens(p.atValueBoundary, false)
	if err != nil {
		return nil, err
	}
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

func (p *dvkParser) readCommandTokens(stop func() bool, inParen bool) ([]commandToken, span, error) {
	var tokens []commandToken
	var tokBuf strings.Builder
	var firstContent span
	tokStart := -1
	prevSpace := true
	skipBlank := p.skipHSpaceAndComments
	if inParen {
		skipBlank = p.skipTrivia
	}
	flush := func() {
		if tokBuf.Len() > 0 {
			tokens = append(tokens, commandToken{value: tokBuf.String(), span: p.span(tokStart, p.pos-tokStart)})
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
				return nil, span{}, err
			}
			prevSpace = true
			continue
		}
		if err := p.checkTokenOpen(inParen, tokBuf.Len() == 0); err != nil {
			return nil, span{}, err
		}
		if prevSpace && ch == '"' {
			tok, content, err := p.readCommandQuotedToken(stop)
			if err != nil {
				return nil, span{}, err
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

func (p *dvkParser) readCommandQuotedToken(stop func() bool) (commandToken, span, error) {
	val, sp, content, err := p.readQuotedString()
	if err != nil {
		return commandToken{}, span{}, err
	}
	if !stop() && !p.atComment() && strings.IndexByte(" \t\r\n", p.src[p.pos]) < 0 {
		return commandToken{}, span{}, p.syntaxError(p.pos, 1, "unexpected trailing token after quoted string")
	}
	return commandToken{value: val, quoted: true, span: sp}, content, nil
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
