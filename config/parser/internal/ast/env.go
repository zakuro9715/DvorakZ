package ast

import (
	"iter"
	"maps"
	"slices"
	"strings"
	"unicode"
)

// EnvOp identifies how an EnvCondition compares its variable.
type EnvOp uint8

// Supported EnvCondition operators.
const (
	EnvNonEmpty EnvOp = iota
	EnvEqual
	EnvNotEqual
)

// EnvCondition compares an environment variable. Unset variables are treated as empty.
type EnvCondition struct {
	Name  string
	Op    EnvOp
	Value string
}

// Match reports whether the condition is met when the variable has the given value.
func (c EnvCondition) Match(value string) bool {
	switch c.Op {
	case EnvEqual:
		return value == c.Value
	case EnvNotEqual:
		return value != c.Value
	case EnvNonEmpty:
	}
	return value != ""
}

// String describes the condition for diagnostics.
func (c EnvCondition) String() string {
	switch c.Op {
	case EnvEqual:
		return c.Name + "=" + c.Value
	case EnvNotEqual:
		return c.Name + "!=" + c.Value
	case EnvNonEmpty:
	}
	return c.Name + " is set"
}

func parseEnvCondition(text string) (EnvCondition, bool) {
	name, value, hasValue := strings.Cut(text, "=")
	cond := EnvCondition{}
	if hasValue {
		cond.Op = EnvEqual
		cond.Value = strings.TrimSpace(value)
		if before, negated := strings.CutSuffix(name, "!"); negated {
			cond.Op = EnvNotEqual
			name = before
		}
	}
	cond.Name = strings.TrimSpace(name)
	return cond, cond.Name != "" && !strings.Contains(cond.Name, "!") && strings.IndexFunc(cond.Name, unicode.IsSpace) < 0
}

// IsEnvBlock reports whether the entry only groups settings under conditions, without a key of its own.
func (e *EntryNode) IsEnvBlock() bool {
	return e.Key == "" && len(e.Conditions) > 0
}

// AllEntries iterates over the entries in key order, followed by the conditional ones.
func (n *ValueNode) AllEntries() iter.Seq[*EntryNode] {
	return func(yield func(*EntryNode) bool) {
		for _, key := range slices.Sorted(maps.Keys(n.Entries)) {
			if !yield(n.Entries[key]) {
				return
			}
		}
		for _, entry := range n.Conditionals {
			if !yield(entry) {
				return
			}
		}
	}
}

// IsEmptyTable reports whether nothing is written in the table, not even conditional settings.
func (n *ValueNode) IsEmptyTable() bool {
	return n.Kind == ValueTable && len(n.Entries) == 0 && len(n.Conditionals) == 0
}

// reservedLayerPrefix marks a layer whose name would otherwise be read as a section.
const reservedLayerPrefix = "\x00"

func layerKey(name string) string {
	if name == SrcSection || name == GlobalSection || name == IncludeSection || name == AppSection || strings.HasPrefix(name, reservedLayerPrefix) {
		return reservedLayerPrefix + name
	}
	return name
}
