package dvk

import (
	"slices"
	"strings"

	"github.com/zakuro9715/DvorakZ/config/parser/internal/ast"
)

const envKeyword = "env"

// parseEnvBlock parses "env <condition>... { ... }" into table and reports whether there was one.
// Without conditions, "env" is an ordinary name.
func (p *dvkParser) parseEnvBlock(table *ast.ValueNode, parseBody func(openOffset int) (*ast.ValueNode, error)) (bool, error) {
	start := p.pos
	if !p.skipEnvKeyword() {
		p.pos = start
		return false, nil
	}
	var conds []ast.EnvCondition
	end := p.pos
	for !p.eof() && p.src[p.pos] != '{' {
		cond, err := p.readEnvCondition()
		if err != nil {
			return true, err
		}
		conds = append(conds, cond)
		end = p.pos
		if err := p.skipHSpaceAndComments(); err != nil {
			return true, err
		}
	}
	if p.eof() {
		return true, p.syntaxError(p.pos, 1, `expected "{" after env conditions`)
	}
	openOffset := p.pos
	p.pos++
	outer := p.envConds
	p.envConds = slices.Concat(outer, conds)
	body, err := parseBody(openOffset)
	p.envConds = outer
	if err != nil {
		return true, err
	}
	table.Conditionals = append(table.Conditionals, &ast.EntryNode{KeySpan: p.span(start, end-start), Conditions: conds, Value: body})
	return true, nil
}

// skipEnvKeyword moves to the first condition after "env" and reports whether there is one.
func (p *dvkParser) skipEnvKeyword() bool {
	if !strings.HasPrefix(p.src[p.pos:], envKeyword) {
		return false
	}
	p.pos += len(envKeyword)
	keywordEnd := p.pos
	if err := p.skipHSpaceAndComments(); err != nil || p.pos == keywordEnd {
		return false
	}
	return !p.eof() && !p.atLineComment() && strings.IndexByte("{}:,\n", p.src[p.pos]) < 0
}

func (p *dvkParser) readEnvCondition() (ast.EnvCondition, error) {
	start := p.pos
	if p.src[p.pos] == '"' {
		text, sp, _, err := p.readQuotedString()
		if err != nil {
			return ast.EnvCondition{}, err
		}
		if !p.atSeqKeyBoundary() {
			return ast.EnvCondition{}, p.syntaxError(p.pos, 1, "unexpected trailing token after quoted string")
		}
		return p.newEnvCondition(text, sp)
	}
	for !p.atSeqKeyBoundary() {
		p.pos++
	}
	text := p.src[start:p.pos]
	if text == "" {
		return ast.EnvCondition{}, p.syntaxError(p.pos, 1, `expected "{" after env conditions; quote a condition with special characters, e.g. "NAME=a:b"`)
	}
	cond, err := p.newEnvCondition(text, p.span(start, len(text)))
	if err != nil {
		return ast.EnvCondition{}, err
	}
	// "NAME= value" and NAME="a value" would otherwise be read as two conditions.
	if strings.HasSuffix(text, "=") || strings.Contains(text, `"`) {
		return ast.EnvCondition{}, p.syntaxError(start, len(text), `quote the whole condition for an empty value or spaces, e.g. "NAME=" or "NAME=a b"`)
	}
	return cond, nil
}

func (p *dvkParser) newEnvCondition(text string, sp ast.Span) (ast.EnvCondition, error) {
	cond, ok := ast.ParseEnvCondition(text)
	if !ok {
		return ast.EnvCondition{}, p.syntaxErrorf(sp.Offset, sp.Length, "invalid env condition %q; expected NAME, NAME=value, or NAME!=value", text)
	}
	return cond, nil
}
