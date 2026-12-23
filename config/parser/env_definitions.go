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
// and each conditional definition
// without the other definitions that could override them.
func (f envFile) validateDefinitions(issues *envIssues, includedWhen envState) {
	when := includedWhen.String()
	if when == "" {
		if len(f.definitions) == 0 {
			return
		}
		when = "no env condition matches"
	}
	syntax := validator{issues: f.issues}
	issues.add(syntax.issueErrors(), when)
	issues.add(f.validateDefinition(envDefinition{value: f.raw, contents: true}), when)
	for _, def := range f.definitions {
		if satisfiable(def.conds) {
			issues.add(f.validateDefinition(def), describeConditions(def.conds))
		}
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
	// Includes are checked while loading. A table named include is a layer.
	if _, layer := r.outRaw["include"].(map[string]any); !layer {
		delete(r.outRaw, "include")
	}
	p := validator{positions: r.outPos, rootSource: f.source, otherEnv: true, standalone: true}
	p.resolve(r.outRaw)
	return p.issueErrors()
}

func satisfiable(conds []envCondition) bool {
	unset := func(string) (string, bool) { return "", false }
	_, ok := satisfyingState(conds, envValues(envConditionSets{"": {conds}}, unset))
	return ok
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
