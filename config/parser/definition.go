package parser

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

type byteSpan struct {
	start int
	end   int
}

type splitDefError struct {
	message    string
	start, end int
}

func unescapeKeyName(name string) (string, error) {
	if !strings.ContainsAny(name, "{}") {
		return name, nil
	}
	if len(name) < 3 || name[0] != '{' || name[len(name)-1] != '}' {
		return "", fmt.Errorf("%q must be enclosed by one pair of braces", name)
	}
	inner := name[1 : len(name)-1]
	if inner == "" || strings.ContainsAny(inner, "{}") {
		return "", fmt.Errorf("%q contains invalid braces", name)
	}
	return inner, nil
}

func unescapeRemapKey(name string) (string, error) {
	if name != "" && strings.IndexAny(name, "{}") == len(name)-1 &&
		(len(name) == 1 || strings.ContainsRune("-+", rune(name[len(name)-2]))) {
		return name, nil
	}
	return unescapeKeyName(name)
}

func (v *validator) literalToken(raw string, sp span, path string) (defToken, bool) {
	name, err := unescapeKeyName(raw)
	if err != nil {
		v.addError(path, sp, err.Error())
		return defToken{}, false
	}
	return defToken{value: name, escaped: name != raw, span: sp}, true
}

func (v *validator) definitionTokens(node *valueNode, path string) []defToken {
	switch node.kind {
	case valueDefBlock:
		if len(node.items) == 0 {
			v.addError(path, node.span, path+" must contain at least one key")
			return nil
		}
		tokens := make([]defToken, len(node.items))
		for i, item := range node.items {
			sp := item.span
			if item.quoted {
				sp = item.contentSpan()
			}
			tokens[i] = defToken{value: item.scalar, escaped: item.escaped, span: sp}
		}
		return tokens
	case valueArray:
		if len(node.items) == 0 {
			v.addError(path, node.span, path+" must contain at least one key")
			return nil
		}
		tokens := make([]defToken, len(node.items))
		valid := true
		for i, item := range node.items {
			itemPath := indexPath(path, i)
			if item.kind != valueScalar {
				v.addError(itemPath, item.span, itemPath+" must be a string")
				valid = false
				continue
			}
			var ok bool
			tokens[i], ok = v.literalToken(item.scalar, item.span, itemPath)
			valid = valid && ok
		}
		if !valid {
			return nil
		}
		return tokens
	case valueScalar:
		return v.splitTOMLDefinition(node, path)
	case valueTable, valueCall, valueOther:
	}
	v.addError(path, node.span, path+" must be a "+node.syntaxTerm("string or string array", "definition block"))
	return nil
}

func (v *validator) splitTOMLDefinition(node *valueNode, path string) []defToken {
	tokens, problem := splitTOMLDefString(node.scalar)
	if problem != nil {
		if tokSpan, ok := sliceTOMLDefSpan(node.span, node.scalar, problem.start, problem.end); ok {
			v.addError(path, tokSpan, problem.message)
			return nil
		}
		v.addError(path, node.span, problem.message)
		return nil
	}
	if len(tokens) == 0 {
		v.addError(path, node.span, path+" must contain at least one key")
		return nil
	}
	for i := range tokens {
		if tokSpan, ok := sliceTOMLDefSpan(node.span, node.scalar, tokens[i].span.offset, tokens[i].span.length); ok {
			tokens[i].span = tokSpan
		} else {
			tokens[i].span = node.span
		}
	}
	return tokens
}

func sliceTOMLDefSpan(valSpan span, decoded string, start, end int) (span, bool) {
	raw := valSpan.source.data[valSpan.offset : valSpan.offset+valSpan.length]
	spans := tomlStringByteSpans(raw)
	if len(spans) != len(decoded) {
		return span{}, false
	}
	first := spans[start].start
	last := spans[end-1].end
	return span{source: valSpan.source, offset: valSpan.offset + first, length: last - first}, true
}

func splitTOMLDefString(definition string) ([]defToken, *splitDefError) {
	text, offsets := tomlDefinitionText(definition)
	var tokens []defToken
	var tok strings.Builder
	escaped := false
	start := 0
	emit := func(end int) {
		tokens = append(tokens, defToken{
			value:   tok.String(),
			escaped: escaped,
			span:    span{offset: offsets[start], length: offsets[end-1] + 1},
		})
		tok.Reset()
	}
	fail := func(msg string, first, last int) ([]defToken, *splitDefError) {
		return nil, &splitDefError{message: msg, start: offsets[first], end: offsets[last-1] + 1}
	}
	for i, r := range text {
		switch {
		case escaped:
			switch r {
			case '{':
				return fail("nested { is not allowed", i, i+1)
			case '}':
				if tok.Len() == 0 {
					return fail("{} is not allowed", start, i+1)
				}
				emit(i + utf8.RuneLen(r))
				escaped = false
			default:
				tok.WriteRune(r)
			}
		case r == '{':
			if tok.Len() != 0 {
				return fail("{ must start a key definition", i, i+1)
			}
			start = i
			escaped = true
		case r == '}':
			return fail("unexpected }", i, i+1)
		case unicode.IsSpace(r) || r == ',' || r == '|':
			if tok.Len() != 0 {
				emit(i)
			}
		default:
			if tok.Len() == 0 {
				start = i
			}
			tok.WriteRune(r)
		}
	}
	if escaped {
		return fail("unclosed {", start, len(text))
	}
	if tok.Len() != 0 {
		emit(len(text))
	}
	return tokens, nil
}

func tomlDefinitionText(definition string) (string, []int) {
	var text strings.Builder
	var offsets []int
	offset := 0
	for line := range strings.SplitSeq(definition, "\n") {
		trimmedLeft := strings.TrimLeftFunc(line, unicode.IsSpace)
		trimmed := strings.TrimRightFunc(trimmedLeft, unicode.IsSpace)
		if trimmed != "" && !strings.HasPrefix(trimmed, "#") {
			if text.Len() > 0 {
				text.WriteByte(' ')
				offsets = append(offsets, offset-1)
			}
			start := offset + len(line) - len(trimmedLeft)
			text.WriteString(trimmed)
			for i := range len(trimmed) {
				offsets = append(offsets, start+i)
			}
		}
		offset += len(line) + 1
	}
	return text.String(), offsets
}

func tomlStringByteSpans(raw []byte) []byteSpan {
	quotes := tomlQuoteWidth(raw)
	end := len(raw) - quotes
	i := quotes
	if quotes == 3 && i < end {
		if raw[i] == '\r' {
			i++
		}
		if i < end && raw[i] == '\n' {
			i++
		}
	}
	spans := make([]byteSpan, 0, max(0, end-i))
	for i < end {
		start := i
		size := 1
		if raw[0] == '"' && raw[i] == '\\' {
			i, size = tomlEscapeSpan(raw, i+1, end)
			if size == 0 {
				continue
			}
		} else {
			i++
		}
		for range size {
			spans = append(spans, byteSpan{start: start, end: i})
		}
	}
	return spans
}

func tomlEscapeSpan(raw []byte, i, end int) (next, size int) {
	if raw[i] == ' ' || raw[i] == '\t' || raw[i] == '\r' || raw[i] == '\n' {
		for i < end && (raw[i] == ' ' || raw[i] == '\t' || raw[i] == '\r' || raw[i] == '\n') {
			i++
		}
		return i, 0
	}
	var digits int
	switch raw[i] {
	case 'x':
		digits = 2
	case 'u':
		digits = 4
	case 'U':
		digits = 8
	}
	i++
	if digits == 0 {
		return i, 1
	}
	number, _ := strconv.ParseUint(string(raw[i:i+digits]), 16, 32)
	return i + digits, utf8.RuneLen(rune(number))
}
