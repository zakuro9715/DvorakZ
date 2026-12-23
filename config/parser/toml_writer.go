package parser

import (
	"fmt"
	"io"
	"maps"
	"slices"

	"github.com/pelletier/go-toml/v2"
)

func (doc document) writeTOML(w io.Writer, defaultLayer string) error {
	raw, err := doc.tomlTable()
	if err != nil {
		return fmt.Errorf("write resolved config: %w", err)
	}
	if defaultLayer != "" {
		raw[metaSection] = map[string]any{"default": defaultLayer}
	}
	if err := toml.NewEncoder(w).Encode(raw); err != nil {
		return fmt.Errorf("write resolved config: %w", err)
	}
	return nil
}

func (doc document) tomlTable() (map[string]any, error) {
	table, err := tomlEntries(doc.layers)
	if err != nil {
		return nil, err
	}
	sections := make(map[string]*entryNode)
	for name, entry := range map[string]*entryNode{metaSection: doc.meta, srcSection: doc.src, globalSection: doc.global} {
		if entry != nil {
			sections[name] = entry
		}
	}
	converted, err := tomlEntries(sections)
	if err != nil {
		return nil, err
	}
	maps.Copy(table, converted)
	return table, nil
}

func tomlEntries(entries map[string]*entryNode) (map[string]any, error) {
	table := make(map[string]any, len(entries))
	for _, key := range slices.Sorted(maps.Keys(entries)) {
		value, err := entries[key].value.tomlValue()
		if err != nil {
			return nil, err
		}
		table[key] = value
	}
	return table, nil
}

// tomlValue converts a validated TOML node, which contains only strings, arrays, and tables.
// It rejects DVK nodes because some DVK syntax, such as "send-keys C-a", has no TOML equivalent.
func (n *valueNode) tomlValue() (any, error) {
	if !n.fromTOML {
		return nil, fmt.Errorf("settings from DVK file %q cannot be written as TOML", n.span.source.path)
	}
	switch n.kind {
	case valueArray:
		items := make([]any, len(n.items))
		for i, item := range n.items {
			// Arrays are never merged, so every item is also a TOML node.
			items[i], _ = item.tomlValue()
		}
		return items, nil
	case valueTable:
		return tomlEntries(n.entries)
	case valueScalar, valueDefBlock, valueCall, valueOther:
	}
	return n.scalar, nil
}
