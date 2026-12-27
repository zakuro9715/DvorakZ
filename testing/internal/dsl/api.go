// Package dsl splits the event DSL into tokens.
package dsl

// Tokens returns the space-separated tokens of text without comments. The quoted text
// of a clipboard token can contain spaces and `#`.
func Tokens(text string) []string {
	return tokens(text)
}

// StripComments removes comments from text and keeps its lines.
func StripComments(text string) string {
	return stripComments(text)
}
