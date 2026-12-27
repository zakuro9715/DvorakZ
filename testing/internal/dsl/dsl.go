package dsl

import (
	"regexp"
	"strings"
)

// tokenPattern matches a comment or a token. Only clipboard text is quoted, and an unterminated
// quote ends with its line.
var tokenPattern = regexp.MustCompile(`#.*|clip:"(?:\\.|[^"\\\n])*"?[^\s#]*|[^\s#]+`)

func tokens(text string) []string {
	return tokenPattern.FindAllString(stripComments(text), -1)
}

func stripComments(text string) string {
	return tokenPattern.ReplaceAllStringFunc(text, func(match string) string {
		if strings.HasPrefix(match, "#") {
			return ""
		}
		return match
	})
}
