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
		for field, identify := range map[string]func(string, any) (any, bool){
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
func (r *envResolver) dropOverridden(table map[string]any, path []string, identify func(string, any) (any, bool)) {
	spellings := make(map[any][]string, len(table))
	for name, value := range table {
		if identity, ok := identify(name, value); ok {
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

func shiftIdentity(field string, _ any) (any, bool) {
	if !isShiftingDefinitionField(field) {
		return nil, false
	}
	cond, err := keys.ParseShift(field[4:])
	return cond, err == nil
}

func (p *validator) remapIdentity(name string, _ any) (any, bool) {
	return p.remapSource(name, "")
}

func (p *validator) sequenceIdentity(name string, _ any) (any, bool) {
	seq, ok := p.parseChordSequence(name, "", "", 1)
	return tapSequenceKey(seq), ok
}

// tapDanceIdentity treats a single key as repeated once per target, like the validator.
func (p *validator) tapDanceIdentity(name string, value any) (any, bool) {
	seq, ok := p.parseChordSequence(name, "", "", 1)
	if options, isTable := value.(map[string]any); isTable {
		value = options[tapOptionTo]
	}
	if targets, isArray := value.([]any); isArray && len(seq) == 1 {
		seq = slices.Repeat(seq, len(targets))
	}
	return tapSequenceKey(seq), ok
}
