package parser

import (
	"github.com/zakuro9715/DvorakZ/config/parser/internal/ast"
	"github.com/zakuro9715/DvorakZ/config/parser/internal/toml"
	"github.com/zakuro9715/DvorakZ/keys"
)

func (v *validator) parseChordArg(raw string, sp ast.Span, path, context string, fromTOML, quoted bool) (keys.Chord, bool) {
	tok, ok := v.unescapeToken(raw, sp, path, fromTOML, quoted)
	if !ok {
		return keys.Chord{}, false
	}
	return v.parseChordToken(tok, path, context)
}

func (v *validator) unescapeToken(raw string, sp ast.Span, path string, fromTOML, quoted bool) (ast.DefToken, bool) {
	if !fromTOML && quoted {
		return ast.DefToken{Value: raw, Span: sp}, true
	}
	unescape := ast.UnescapeKeyName
	if fromTOML {
		unescape = ast.UnescapeRemapKey
	}
	name, err := unescape(raw)
	if err != nil {
		v.addError(path, sp, err.Error())
		return ast.DefToken{}, false
	}
	return ast.DefToken{Value: name, Escaped: name != raw, Span: sp}, true
}

func (v *validator) definitionTokens(node *ast.ValueNode, path string) []ast.DefToken {
	switch node.Kind {
	case ast.ValueDefBlock:
		if len(node.Items) == 0 {
			v.addError(path, node.Span, path+" must contain at least one key")
			return nil
		}
		tokens := make([]ast.DefToken, len(node.Items))
		for i, item := range node.Items {
			sp := item.Span
			if item.Quoted {
				sp = item.ContentSpan()
			}
			tokens[i] = ast.DefToken{Value: item.Scalar, Escaped: item.Escaped, Span: sp}
		}
		return tokens
	case ast.ValueArray:
		if len(node.Items) == 0 {
			v.addError(path, node.Span, path+" must contain at least one key")
			return nil
		}
		tokens := make([]ast.DefToken, len(node.Items))
		valid := true
		for i, item := range node.Items {
			itemPath := ast.IndexPath(path, i)
			if item.Kind != ast.ValueScalar {
				v.addError(itemPath, item.Span, itemPath+" must be a string")
				valid = false
				continue
			}
			var ok bool
			tokens[i], ok = v.unescapeToken(item.Scalar, item.Span, itemPath, false, false)
			valid = valid && ok
		}
		if !valid {
			return nil
		}
		return tokens
	case ast.ValueScalar:
		return v.splitTOMLDefinition(node, path)
	case ast.ValueTable, ast.ValueCall, ast.ValueOther:
	}
	v.addError(path, node.Span, path+" must be a "+node.SyntaxTerm("string or string array", "definition block"))
	return nil
}

func (v *validator) splitTOMLDefinition(node *ast.ValueNode, path string) []ast.DefToken {
	tokens, errSpan, errMsg := toml.SplitDefinition(node)
	if errMsg != "" {
		v.addError(path, errSpan, errMsg)
		return nil
	}
	if len(tokens) == 0 {
		v.addError(path, node.Span, path+" must contain at least one key")
		return nil
	}
	node.DefTokens = tokens
	return tokens
}
