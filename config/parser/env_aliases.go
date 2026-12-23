package parser

import (
	"slices"

	"github.com/zakuro9715/DvorakZ/keys"
)

// dropOverriddenAliases lets a conditional entry override one that spells the same key
// differently, such as "escape" and "esc". Entries with equally many conditions are kept,
// so the validator still reports them as duplicates.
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
		if len(names) == 1 {
			continue
		}
		most := 0
		for _, name := range names {
			most = max(most, r.condCount(path, name))
		}
		for _, name := range names {
			if r.condCount(path, name) < most {
				entry := appendPath(path, name)
				r.removeExisting(entry, joinPathSlice(entry))
			}
		}
	}
}

func (r *envResolver) condCount(path []string, name string) int {
	return r.priorities[joinPathSlice(appendPath(path, name))].condCount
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
