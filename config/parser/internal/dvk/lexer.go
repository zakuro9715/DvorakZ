package dvk

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/zakuro9715/DvorakZ/config/diag"
	"github.com/zakuro9715/DvorakZ/config/parser/internal/ast"
)

const unexpectedTrailingQuote = "unexpected trailing token after quoted string"

type dvkParser struct {
	source *ast.Source
	src    string
	pos    int
	// envConds lists the conditions of the enclosing env blocks.
	envConds []ast.EnvCondition
	// apps lists all app blocks, or is nil if there are none.
	apps *ast.EntryNode
}

func (p *dvkParser) checkUTF8() error {
	for offset, char := range p.src {
		// A valid U+FFFD is also decoded as RuneError, but is 3 bytes long.
		if char == utf8.RuneError && !strings.HasPrefix(p.src[offset:], string(utf8.RuneError)) {
			return p.syntaxError(offset, 1, "invalid UTF-8 character; save the file as UTF-8")
		}
	}
	return nil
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
	ch := p.src[p.pos]
	return ch == ',' || ch == ')'
}

func (p *dvkParser) atDefBoundary() bool {
	if p.eof() || p.atComment() {
		return true
	}
	r, _ := utf8.DecodeRuneInString(p.src[p.pos:])
	return unicode.IsSpace(r) || r == '|' || r == '}'
}

func (p *dvkParser) atTargetListBoundary() bool {
	if p.eof() || p.atComment() {
		return true
	}
	return strings.IndexByte(" \t\r\n|,}", p.src[p.pos]) >= 0
}

func (p *dvkParser) atSeqKeyBoundary() bool {
	if p.eof() || p.atComment() {
		return true
	}
	ch := p.src[p.pos]
	return ch == ' ' || ch == '\t' || ch == '\r' || ch == '\n' || ch == ':' || ch == '{' || ch == '}' || ch == ','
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

func (p *dvkParser) skipDefComment() error {
	if p.atBlockComment() {
		return p.skipBlockComment()
	}
	p.skipLineComment()
	return nil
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

func (p *dvkParser) readHeaderToken() (string, bool, ast.Span, error) {
	if p.src[p.pos] == '"' {
		val, sp, _, err := p.readQuotedString()
		return val, true, sp, err
	}
	start := p.pos
	for !p.eof() {
		ch := p.src[p.pos]
		if ch == ' ' || ch == '\t' || ch == '\r' || ch == '\n' || ch == ':' || ch == '{' || ch == '}' || ch == ',' || p.atComment() {
			break
		}
		p.pos++
	}
	if p.pos == start {
		return "", false, ast.Span{}, p.syntaxError(start, 1, "expected identifier")
	}
	return p.src[start:p.pos], false, p.span(start, p.pos-start), nil
}

func (p *dvkParser) readKeyAndSep(missingSep string) (string, ast.Span, bool, byte, error) {
	key, keySpan, keyQuoted, err := p.readKey()
	if err != nil {
		return "", ast.Span{}, false, 0, err
	}
	sep, err := p.consumeKeySep(keySpan, missingSep)
	if err != nil {
		return "", ast.Span{}, false, 0, err
	}
	return key, keySpan, keyQuoted, sep, nil
}

func (p *dvkParser) consumeKeySep(keySpan ast.Span, missingSep string) (byte, error) {
	if err := p.skipHSpaceAndComments(); err != nil {
		return 0, err
	}
	if p.eof() || (p.src[p.pos] != ':' && p.src[p.pos] != '{') {
		return 0, p.syntaxError(keySpan.Offset, keySpan.Length, missingSep)
	}
	sep := p.src[p.pos]
	p.pos++
	return sep, nil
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
	sep, err := p.consumeKeySep(keySpan, missingSep)
	if err != nil {
		return "", ast.Span{}, false, nil, 0, err
	}
	return key, keySpan, keyQuoted, tokens, sep, nil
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
			val, sp, _, err := p.readQuotedStringBounded(p.atSeqKeyBoundary, unexpectedTrailingQuote)
			if err != nil {
				return nil, err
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

func (p *dvkParser) readCommandScalar(stop func() bool, inParen bool) (*ast.ValueNode, error) {
	tokens, firstContent, err := p.readCommandTokens(stop, inParen)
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
	if inParen && len(tokens) == 1 && tokens[0].Quoted {
		node.Quoted = true
		node.Content = firstContent
	}
	return node, nil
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
	val, sp, content, err := p.readQuotedStringBounded(func() bool {
		return p.eof() || stop() || p.atComment() || strings.IndexByte(" \t\r\n", p.src[p.pos]) >= 0
	}, unexpectedTrailingQuote)
	if err != nil {
		return ast.CommandToken{}, ast.Span{}, err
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

func (p *dvkParser) readQuotedStringBounded(atBoundary func() bool, errMsg string) (string, ast.Span, ast.Span, error) {
	val, sp, content, err := p.readQuotedString()
	if err != nil {
		return "", ast.Span{}, ast.Span{}, err
	}
	if !atBoundary() {
		return "", ast.Span{}, ast.Span{}, p.syntaxError(p.pos, 1, errMsg)
	}
	return val, sp, content, nil
}

func (p *dvkParser) readQuotedNode(atBoundary func() bool, errMsg string) (*ast.ValueNode, error) {
	val, sp, content, err := p.readQuotedStringBounded(atBoundary, errMsg)
	if err != nil {
		return nil, err
	}
	return &ast.ValueNode{Kind: ast.ValueScalar, Span: sp, Content: content, Quoted: true, Scalar: val}, nil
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
