package parser

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

type definitionToken struct {
	value   string
	escaped bool
	start   int
	end     int
}

type byteSpan struct {
	start int
	end   int
}

func unescapeKeyName(name string) (string, error) {
	if !strings.ContainsAny(name, "{}") {
		return name, nil
	}
	if len(name) < 3 || name[0] != '{' || name[len(name)-1] != '}' {
		return "", fmt.Errorf("%q must be enclosed by one pair of braces", name)
	}
	unescaped := name[1 : len(name)-1]
	if unescaped == "" || strings.ContainsAny(unescaped, "{}") {
		return "", fmt.Errorf("%q contains invalid braces", name)
	}
	return unescaped, nil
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

type definitionError struct {
	message    string
	start, end int
}

func (e *definitionError) Error() string { return e.message }

func splitDefinition(definition string) ([]definitionToken, error) {
	text, offsets := definitionText(definition)
	var tokens []definitionToken
	var token strings.Builder
	escaped := false
	start := 0
	emit := func(end int) {
		tokens = append(tokens, definitionToken{value: token.String(), escaped: escaped, start: offsets[start], end: offsets[end-1] + 1})
		token.Reset()
	}
	fail := func(message string, first, last int) ([]definitionToken, error) {
		return nil, &definitionError{message: message, start: offsets[first], end: offsets[last-1] + 1}
	}
	for i, character := range text {
		switch {
		case escaped:
			switch character {
			case '{':
				return fail("nested { is not allowed", i, i+1)
			case '}':
				if token.Len() == 0 {
					return fail("{} is not allowed", start, i+1)
				}
				emit(i + utf8.RuneLen(character))
				escaped = false
			default:
				token.WriteRune(character)
			}
		case character == '{':
			if token.Len() != 0 {
				return fail("{ must start a key definition", i, i+1)
			}
			start = i
			escaped = true
		case character == '}':
			return fail("unexpected }", i, i+1)
		case unicode.IsSpace(character) || character == ',' || character == '|':
			if token.Len() != 0 {
				emit(i)
			}
		default:
			if token.Len() == 0 {
				start = i
			}
			token.WriteRune(character)
		}
	}
	if escaped {
		return fail("unclosed {", start, len(text))
	}
	if token.Len() != 0 {
		emit(len(text))
	}
	return tokens, nil
}

// definitionSourceSpans maps each decoded byte to the original TOML spelling.
func definitionSourceSpans(raw []byte) []byteSpan {
	quotes := stringDelimiterWidth(raw)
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
	spans := make([]byteSpan, 0, end-i)
	for i < end {
		start := i
		size := 1
		if raw[0] == '"' && raw[i] == '\\' {
			i, size = definitionEscapeSpan(raw, i+1, end)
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

// The TOML decoder has already validated the escape sequence.
func definitionEscapeSpan(raw []byte, i, end int) (next, size int) {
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

func (p *validator) definitionSpans(value, path string) (span, []byteSpan, bool) {
	val := p.positions[path].value
	if val.source == nil || val.source.data == nil {
		return span{}, nil, false
	}
	spans := definitionSourceSpans(val.source.data[val.offset : val.offset+val.length])
	if len(spans) != len(value) {
		return span{}, nil, false
	}
	return val, spans, true
}

func (p *validator) literal(value, path string) (definitionToken, bool) {
	name, err := unescapeKeyName(value)
	if err != nil {
		p.reportf(path, "%v", err)
		return definitionToken{}, false
	}
	return definitionToken{value: name, escaped: name != value}, true
}

func (p *validator) stringDefinitionTokens(value, path string) []definitionToken {
	tokens, err := splitDefinition(value)
	if err != nil {
		if problem, ok := errors.AsType[*definitionError](err); ok {
			if val, spans, ok := p.definitionSpans(value, path); ok {
				s := span{source: val.source, offset: val.offset + spans[problem.start].start, length: spans[problem.end-1].end - spans[problem.start].start}
				p.addFieldError(path, s, err.Error())
				return nil
			}
		}
		p.reportValuef(path, "%v", err)
		return nil
	}
	if len(tokens) == 0 {
		p.reportValuef(path, "%s must contain at least one key", path)
		return nil
	}
	if val, spans, ok := p.definitionSpans(value, path); ok {
		for i, token := range tokens {
			s := span{source: val.source, offset: val.offset + spans[token.start].start, length: spans[token.end-1].end - spans[token.start].start}
			p.positions[indexPath(path, i)] = sourcePosition{key: s}
		}
	}
	return tokens
}

func (p *validator) tokens(value any, path string) []definitionToken {
	switch value := value.(type) {
	case string:
		return p.stringDefinitionTokens(value, path)
	case []any:
		if len(value) == 0 {
			p.reportValuef(path, "%s must contain at least one key", path)
			return nil
		}
		tokens := make([]definitionToken, len(value))
		valid := true
		for i, entry := range value {
			item := indexPath(path, i)
			name, ok := entry.(string)
			if !ok {
				p.reportf(item, "%s must be a string", item)
				valid = false
				continue
			}
			tokens[i], ok = p.literal(name, item)
			valid = valid && ok
		}
		if !valid {
			return nil
		}
		return tokens
	case nil:
		p.reportf(path, "[%s].def is required", strings.TrimSuffix(path, ".def"))
		return nil
	default:
		p.reportValuef(path, "%s must be a string or string array", path)
		return nil
	}
}
