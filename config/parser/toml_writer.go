package parser

import (
	"fmt"
	"io"

	"github.com/pelletier/go-toml/v2"
)

func (doc document) writeTOML(w io.Writer, defaultLayer string) error {
	raw := doc.tomlTable()
	if defaultLayer != "" {
		raw[metaSection] = map[string]any{"default": defaultLayer}
	}
	if err := toml.NewEncoder(w).Encode(raw); err != nil {
		return fmt.Errorf("write resolved config: %w", err)
	}
	return nil
}

func (doc document) tomlTable() map[string]any {
	table := make(map[string]any, len(doc.layers)+3)
	for name, entry := range doc.layers {
		table[name] = entry.value.tomlValue()
	}
	for name, entry := range map[string]*entryNode{metaSection: doc.meta, srcSection: doc.src, globalSection: doc.global} {
		if entry != nil {
			table[name] = entry.value.tomlValue()
		}
	}
	return table
}

// tomlValue converts a validated TOML node, which contains only strings, arrays, and tables.
func (n *valueNode) tomlValue() any {
	switch n.kind {
	case valueArray:
		items := make([]any, len(n.items))
		for i, item := range n.items {
			items[i] = item.tomlValue()
		}
		return items
	case valueTable:
		table := make(map[string]any, len(n.entries))
		for key, entry := range n.entries {
			table[key] = entry.value.tomlValue()
		}
		return table
	case valueScalar, valueDefBlock, valueCall, valueOther:
	}
	return n.scalar
}
