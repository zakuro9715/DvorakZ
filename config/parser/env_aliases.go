package parser

import (
	"slices"
	"strings"

	"github.com/zakuro9715/DvorakZ/keys"
)

// dropOverriddenAliases lets a conditional entry override one that spells the same key
// differently, such as "escape" and "esc". Entries in the same table with the same conditions
// are kept, so the validator reports them as duplicates, as TOML does for equal spellings.
func (r *envResolver) dropOverriddenAliases(source *configSource) {
	// Invalid keys are reported later by the main validator.
	scratch := validator{rootSource: source}
	for section, value := range r.outRaw {
		table, ok := value.(map[string]any)
		if !ok || section == metaSection || section == srcSection {
			continue
		}
		r.dropOverridden(table, []string{section}, shiftIdentity)
		for field, identify := range map[string]func(string) (any, bool){
			"remaps":      scratch.remapIdentity,
			"taps":        scratch.sequenceIdentity,
			tapDanceLabel: scratch.tapDanceIdentity,
		} {
			if entries, ok := table[field].(map[string]any); ok {
				r.dropOverridden(entries, []string{section, field}, identify)
			}
		}
	}
}

// dropOverridden groups the names in table by identity, which must be comparable.
func (r *envResolver) dropOverridden(table map[string]any, path []string, identify func(string) (any, bool)) {
	spellings := make(map[any][]string, len(table))
	for name := range table {
		if identity, ok := identify(name); ok {
			spellings[identity] = append(spellings[identity], name)
		}
	}
	for _, names := range spellings {
		best := joinPathSlice(appendPath(path, names[0]))
		for _, name := range names[1:] {
			if key := joinPathSlice(appendPath(path, name)); r.priorities[key].beats(r.priorities[best]) {
				best = key
			}
		}
		for _, name := range names {
			entry := appendPath(path, name)
			if key := joinPathSlice(entry); entryScope(r.rawPaths[key]) != entryScope(r.rawPaths[best]) {
				r.removeExisting(entry, key)
			}
		}
	}
}

// entryScope returns the raw path without the entry's own name, leaving its table and conditions.
func entryScope(rawPath string) string {
	table, entry := "", rawPath
	if dot := lastUnquotedDot(rawPath); dot >= 0 {
		table, entry = rawPath[:dot], rawPath[dot+1:]
	}
	_, conds, _ := strings.Cut(entry, envSuffixMarker)
	// Only some names need quotes in a path.
	return table + envSuffixMarker + strings.TrimSuffix(conds, `"`)
}

func shiftIdentity(field string) (any, bool) {
	if !isShiftingDefinitionField(field) {
		return nil, false
	}
	cond, err := keys.ParseShift(field[4:])
	return cond, err == nil
}

func (p *validator) remapIdentity(name string) (any, bool) {
	return p.remapSource(name, "")
}

func (p *validator) sequenceIdentity(name string) (any, bool) {
	seq, ok := p.parseChordSequence(name, "", "", 1)
	return tapSequenceKey(seq), ok
}

// tapDanceIdentity ignores how often a single key is repeated: "a", "a a", and "a a a" all
// start a tap-dance on the same key, so only one of them can be used.
func (p *validator) tapDanceIdentity(name string) (any, bool) {
	seq, ok := p.parseChordSequence(name, "", "", 1)
	if ok && !slices.ContainsFunc(seq, func(chord keys.Chord) bool { return chord != seq[0] }) {
		seq = seq[:1]
	}
	return tapSequenceKey(seq), ok
}
