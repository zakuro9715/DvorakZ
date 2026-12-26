// Package ast defines the format-independent AST, source spans, and shared helpers for DvorakZ configuration parsers.
package ast

import "github.com/zakuro9715/DvorakZ/config/diag"

// NewDocument creates an empty Document for source.
func NewDocument(source *Source) Document {
	return newDocument(source)
}

// ParseEnvCondition parses "NAME", "NAME=value", or "NAME!=value".
// It reports false if the variable name is missing or invalid.
func ParseEnvCondition(text string) (EnvCondition, bool) {
	return parseEnvCondition(text)
}

// LayerKey returns the key for a layer in a top-level table. It differs from name if name is
// reserved for a section, and DocumentFromTable restores it.
func LayerKey(name string) string {
	return layerKey(name)
}

// DocumentFromTable creates a Document from the top-level table of source.
// The conditions in table must be resolved.
func DocumentFromTable(source *Source, table *ValueNode) Document {
	return documentFromTable(source, table)
}

// LineText returns the 1-indexed line from lines, or an empty string if out of range.
func LineText(lines []string, line int) string {
	return lineText(lines, line)
}

// JoinPath appends key as a path segment onto parent.
func JoinPath(parent, key string) string {
	return joinPath(parent, key)
}

// IndexPath appends an array index onto path.
func IndexPath(path string, index int) string {
	return indexPath(path, index)
}

// IsShiftingDefinitionField reports whether name is a shifting definition field (def-* or def:*).
func IsShiftingDefinitionField(name string) bool {
	return isShiftingDefinitionField(name)
}

// IsTapOptionsTable reports whether entries represents a tap or tap-dance option table.
func IsTapOptionsTable(entries map[string]*EntryNode) bool {
	return isTapOptionsTable(entries)
}

// IsNoArgAction reports whether name is a built-in action that takes no arguments.
func IsNoArgAction(name string) bool {
	return isNoArgAction(name)
}

// IsDelayShorthand reports whether s looks like a duration shorthand such as "10ms".
func IsDelayShorthand(s string) bool {
	return isDelayShorthand(s)
}

// IsActionWord reports whether word is recognized as a standalone action without arguments.
func IsActionWord(word string) bool {
	return isActionWord(word)
}

// UnescapeKeyName removes enclosing "{...}" braces from an escaped key name.
func UnescapeKeyName(name string) (string, error) {
	return unescapeKeyName(name)
}

// UnescapeRemapKey unescapes a remap key name while keeping trailing "{" keys such as "C-{" literal.
func UnescapeRemapKey(name string) (string, error) {
	return unescapeRemapKey(name)
}

// NewValidationError sorts field errors by source location and wraps them in a *diag.ValidationError.
func NewValidationError(fields []*diag.FieldError) error {
	return newValidationError(fields)
}
