package parser

import (
	"slices"

	"github.com/zakuro9715/DvorakZ/config/ast"
	"github.com/zakuro9715/DvorakZ/keys"
)

// dropOverriddenAliases lets a conditional entry override one that spells the same key
// differently, such as "escape" and "esc". Entries in the same table with the same conditions
// are kept, so the validator reports them as duplicates, as TOML does for equal spellings.
func (r *envResolver) dropOverriddenAliases() {
	for name, section := range r.out.Entries {
		if section.Value.Kind != ast.ValueTable || name == ast.SrcSection {
			continue
		}
		path := envPath{section}
		r.dropOverridden(path, func(entry *ast.EntryNode) (any, bool) {
			return shiftCondition(entry.Key)
		})
		for _, field := range []string{ast.RemapsField, ast.TapsField, ast.TapDanceField} {
			if entries := section.Value.Entries[field]; entries != nil && entries.Value.Kind == ast.ValueTable {
				r.dropOverridden(path.append(entries), func(entry *ast.EntryNode) (any, bool) {
					if field == ast.TapDanceField {
						return tapDanceIdentity(entry)
					}
					return keyIdentity(field, entry)
				})
			}
		}
	}
}

// dropOverridden groups the entries in the table at path by identity, which must be comparable.
func (r *envResolver) dropOverridden(path envPath, identify func(*ast.EntryNode) (any, bool)) {
	table := path.last().Value.Entries
	spellings := make(map[any][]*ast.EntryNode, len(table))
	for _, entry := range table {
		// Invalid keys are reported later by the main validator.
		if identity, ok := identify(entry); ok {
			spellings[identity] = append(spellings[identity], entry)
		}
	}
	for _, entries := range spellings {
		best := path.append(entries[0]).String()
		for _, entry := range entries[1:] {
			if key := path.append(entry).String(); r.priorities[key].beats(r.priorities[best]) {
				best = key
			}
		}
		for _, entry := range entries {
			if r.origins[path.append(entry).String()] != r.origins[best] {
				delete(table, entry.Key)
			}
		}
	}
}

// tapDanceIdentity ignores how often a single key is repeated: "a", "a a", and "a a a" all
// start a tap-dance on the same key, so only one of them can be used.
func tapDanceIdentity(entry *ast.EntryNode) (string, bool) {
	v := validator{rootSource: entry.KeySpan.Source}
	seq, ok := v.parseChordSequence(entry, "", "", 1)
	if ok && !slices.ContainsFunc(seq, func(chord keys.Chord) bool { return chord != seq[0] }) {
		seq = seq[:1]
	}
	return tapSequenceKey(seq), ok
}
