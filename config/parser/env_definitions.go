package parser

import (
	"slices"
	"strings"
)

// envFile is a configuration file before its conditions are resolved.
type envFile struct {
	document
	explicitTables map[string]bool
	definitions    []envDefinition
}

// envDefinition is a conditional setting, together with the entry that contains it.
type envDefinition struct {
	conds []envCondition
	// keys lists the raw paths of the conditional keys that must match.
	keys    []string
	value   any
	rawPath string
	relPath []string
	// contents is set for an env table, whose contents belong to relPath itself.
	contents bool
}

// validateDefinitions reports malformed conditions, then validates the unconditional settings
// and each conditional definition without the other definitions that could override them.
// Definitions that match in none of the states that load the file are ignored.
func (f envFile) validateDefinitions(issues *envIssues, loadedIn []envState, current func(string) (string, bool)) {
	when := loadedIn[0].String()
	active := when == ""
	if active && len(f.definitions) == 0 {
		return
	}
	syntax := validator{issues: f.issues}
	issues.add(syntax.issueErrors(), when)
	// Mistakes in settings that take effect were usually reported by the states already.
	unconditional := "not overridden"
	if !active {
		unconditional = when + " and not overridden"
	}
	issues.add(f.validateDefinition(envDefinition{value: f.raw, contents: true}), unconditional)
	for _, def := range f.definitions {
		index := slices.IndexFunc(loadedIn, func(state envState) bool {
			return matchAllEnv(def.conds, state.lookup(current))
		})
		if index < 0 {
			continue
		}
		when := describeConditions(def.conds)
		if !active {
			// The conditions of the include must match too.
			when = loadedIn[index].String()
		}
		issues.add(f.validateDefinition(def), when)
	}
}

func (f envFile) validateDefinition(def envDefinition) []error {
	r := newEnvResolver(f.positions, f.explicitTables, func(rawPath string, conds []envCondition) bool {
		return len(conds) == 0 || slices.Contains(def.keys, rawPath)
	})
	if table, ok := def.value.(map[string]any); ok && def.contents {
		r.resolveMap(table, def.rawPath, def.relPath, 0)
	} else {
		r.applyEntry(def.value, def.rawPath, def.relPath, 0)
	}
	r.applySectionValues()
	p := validator{positions: r.outPos, rootSource: f.source, otherEnv: true, standalone: true}
	// Validate include values without loading files. A table named include is a layer.
	if value, exists := r.outRaw["include"]; exists {
		if _, layer := value.(map[string]any); !layer {
			entries, array := p.includeEntries(value)
			for index, entry := range entries {
				p.includeName(includeEntryPath(index, array), entry)
			}
			delete(r.outRaw, "include")
		}
	}
	p.resolve(r.outRaw)
	return p.issueErrors()
}

func describeConditions(conds []envCondition) string {
	var parts []string
	for _, cond := range conds {
		if text := cond.String(); !slices.Contains(parts, text) {
			parts = append(parts, text)
		}
	}
	return strings.Join(parts, " and ")
}
