package dvk

import (
	"strings"

	"github.com/zakuro9715/DvorakZ/config/parser/internal/ast"
)

const (
	appExeField        = "exe"
	appBinField        = "bin"
	appRegexField      = "regex"
	appIgnoreCaseField = "ignore-case"
	appNotField        = "not"
)

// parseAppSection parses "app { ... }" and adds it to the list of all app blocks in the file.
func (p *dvkParser) parseAppSection(nameSpan ast.Span, openOffset int) error {
	var nots *ast.EntryNode
	return p.addAppBlock(&p.apps, ast.AppSection, nameSpan, func() (*ast.ValueNode, error) {
		body, err := p.parseTable(openOffset, func(entries map[string]*ast.EntryNode) error {
			return p.parseAppField(entries, &nots)
		})
		if err == nil && nots != nil {
			body.Entries[appNotField] = nots
		}
		return body, err
	})
}

// addAppBlock appends a block that may be repeated to the array in list. Blocks inside env blocks
// add to the others instead of replacing them, so the conditions move into the array element.
func (p *dvkParser) addAppBlock(list **ast.EntryNode, name string, nameSpan ast.Span, parse func() (*ast.ValueNode, error)) error {
	conds := p.envConds
	p.envConds = nil
	item, err := parse()
	p.envConds = conds
	if err != nil {
		return err
	}
	item.Span = nameSpan
	if len(conds) > 0 {
		body := item
		item = newTable()
		item.Span = nameSpan
		item.Conditionals = []*ast.EntryNode{{KeySpan: nameSpan, Conditions: conds, Value: body}}
	}
	if *list == nil {
		*list = &ast.EntryNode{Key: name, KeySpan: nameSpan, Value: &ast.ValueNode{Kind: ast.ValueArray, Span: nameSpan}}
	}
	(*list).Value.Items = append((*list).Value.Items, item)
	return nil
}

// parseAppField parses one field of an app block, or of its not block if nots is nil.
func (p *dvkParser) parseAppField(entries map[string]*ast.EntryNode, nots **ast.EntryNode) error {
	key, keySpan, keyQuoted, sep, err := p.readKeyAndSep(missingSeparator)
	if err != nil {
		return err
	}
	if key == appNotField && nots != nil {
		if sep != '{' {
			return p.syntaxError(p.pos-1, 1, `expected "{" after "not"`)
		}
		openOffset := p.pos - 1
		return p.addAppBlock(nots, key, keySpan, func() (*ast.ValueNode, error) {
			return p.parseTable(openOffset, func(entries map[string]*ast.EntryNode) error {
				return p.parseAppField(entries, nil)
			})
		})
	}
	if _, exists := entries[key]; exists {
		return p.syntaxErrorf(keySpan.Offset, keySpan.Length, "duplicate key %q", key)
	}
	value, err := p.parseAppFieldValue(key, sep)
	if err != nil {
		return err
	}
	entries[key] = &ast.EntryNode{Key: key, KeySpan: keySpan, KeyQuoted: keyQuoted, Value: value}
	return nil
}

func (p *dvkParser) parseAppFieldValue(key string, sep byte) (*ast.ValueNode, error) {
	if sep == '{' {
		if key != appExeField && key != appBinField {
			return nil, p.syntaxErrorf(p.pos-1, 1, `expected ":" after %q`, key)
		}
		return p.parseBraceList(p.pos-1, p.parseAppText)
	}
	if err := p.skipToValue(key); err != nil {
		return nil, err
	}
	if p.atValueBoundary() {
		return nil, p.syntaxError(p.pos, 1, "expected value")
	}
	value, err := p.parseAppText()
	if err != nil {
		return nil, err
	}
	isFlag := key == appRegexField || key == appIgnoreCaseField
	if isFlag && !value.Quoted && (value.Scalar == "true" || value.Scalar == "false") {
		enabled := value.Scalar == "true"
		return &ast.ValueNode{Kind: ast.ValueOther, Span: value.Span, TypeName: "boolean", Bool: &enabled}, nil
	}
	return value, nil
}

// parseAppText reads unquoted text as written, because spaces and parentheses are common
// in paths, titles, and regular expressions.
func (p *dvkParser) parseAppText() (*ast.ValueNode, error) {
	if p.src[p.pos] == '"' {
		return p.parseQuotedValue()
	}
	value, err := p.parseRawText("expected value")
	if err != nil {
		return nil, err
	}
	if i := strings.IndexByte(value.Scalar, '{'); i >= 0 {
		return nil, p.syntaxError(value.Span.Offset+i, 1, `unexpected "{"; quote a value that contains braces`)
	}
	return value, nil
}
