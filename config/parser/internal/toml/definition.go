package toml

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/zakuro9715/DvorakZ/config/parser/internal/ast"
)

type byteSpan struct {
	start int
	end   int
}

type splitDefError struct {
	message    string
	start, end int
}

func splitDefinition(node *ast.ValueNode) ([]ast.DefToken, ast.Span, string) {
	tokens, problem := splitDefString(node.Scalar)
	if problem != nil {
		if tokSpan, ok := sliceDefSpan(node.Span, node.Scalar, problem.start, problem.end); ok {
			return nil, tokSpan, problem.message
		}
		return nil, node.Span, problem.message
	}
	if len(tokens) == 0 {
		return nil, ast.Span{}, ""
	}
	for i := range tokens {
		if tokSpan, ok := sliceDefSpan(node.Span, node.Scalar, tokens[i].Span.Offset, tokens[i].Span.Length); ok {
			tokens[i].Span = tokSpan
		} else {
			tokens[i].Span = node.Span
		}
	}
	return tokens, ast.Span{}, ""
}

func sliceDefSpan(valSpan ast.Span, decoded string, start, end int) (ast.Span, bool) {
	raw := valSpan.Source.Data[valSpan.Offset : valSpan.Offset+valSpan.Length]
	spans := stringByteSpans(raw)
	if len(spans) != len(decoded) {
		return ast.Span{}, false
	}
	first := spans[start].start
	last := spans[end-1].end
	return ast.Span{Source: valSpan.Source, Offset: valSpan.Offset + first, Length: last - first}, true
}

func splitDefString(definition string) ([]ast.DefToken, *splitDefError) {
	text, offsets := definitionText(definition)
	var tokens []ast.DefToken
	var tok strings.Builder
	escaped := false
	start := 0
	emit := func(end int) {
		tokens = append(tokens, ast.DefToken{
			Value:   tok.String(),
			Escaped: escaped,
			Span:    ast.Span{Offset: offsets[start], Length: offsets[end-1] + 1},
		})
		tok.Reset()
	}
	fail := func(msg string, first, last int) ([]ast.DefToken, *splitDefError) {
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
		case unicode.IsSpace(r) || r == '|':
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

func definitionText(definition string) (string, []int) {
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

func stringByteSpans(raw []byte) []byteSpan {
	quotes := quoteWidth(raw)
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
			i, size = escapeSpan(raw, i+1, end)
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

func escapeSpan(raw []byte, i, end int) (next, size int) {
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
