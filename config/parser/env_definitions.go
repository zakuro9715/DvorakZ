package parser

import (
	"maps"
	"slices"
	"strings"

	"github.com/zakuro9715/DvorakZ/config/ast"
	"github.com/zakuro9715/DvorakZ/config/diag"
)

// envFile is a configuration file before its conditions are resolved.
type envFile struct {
	source *ast.Source
	// table is nil for formats without conditions, which set doc instead.
	table       *ast.ValueNode
	doc         ast.Document
	issues      []*diag.FieldError
	definitions []envDefinition
}

// envDefinition is a conditional setting, together with the entry that contains it.
type envDefinition struct {
	conds []envCondition
	// keys lists the conditional entries that must match.
	keys []*ast.EntryNode
	path envPath
	// contents is set for an env table, whose contents belong to path itself.
	contents *ast.ValueNode
}

// validateDefinitions reports malformed conditions, then validates the unconditional settings
// and each conditional definition without the other definitions that could override them.
func (f envFile) validateDefinitions(issues *envIssues, loadedIn []envState, current func(string) (string, bool), loadsFile func(envState) bool) {
	when := loadedIn[0].String()
	active := when == ""
	if active && len(f.definitions) == 0 {
		return
	}
	issues.add(ast.NewValidationError(f.issues), when)
	// Mistakes in settings that take effect were usually reported by the states already.
	unconditional := "not overridden"
	if !active {
		unconditional = when + " and not overridden"
	}
	issues.add(f.validateDefinition(envDefinition{contents: f.table}), unconditional)
	for _, def := range f.definitions {
		found := f.validateDefinition(def)
		if found == nil {
			continue
		}
		state, ok := definitionState(def.conds, loadedIn, current, loadsFile)
		if !ok {
			continue
		}
		when := describeConditions(def.conds)
		if !active {
			// The conditions of the include must match too.
			when = state.String()
		}
		issues.add(found, when)
	}
}

func definitionState(conds []envCondition, loadedIn []envState, current func(string) (string, bool), loadsFile func(envState) bool) (envState, bool) {
	for _, state := range loadedIn {
		if matchAllEnv(conds, state.lookup(current)) {
			return state, true
		}
	}
	// A sampled include route can also load with different values for variables
	// used by the definition. Confirm that the combined state still loads the file.
	sets := envConditionSets{"": {conds}}
	for _, state := range loadedIn {
		change, ok := satisfyingState(conds, envValues(sets, state.lookup(current)))
		if !ok {
			continue
		}
		candidate := make(envState, len(state)+len(change))
		maps.Copy(candidate, state)
		maps.Copy(candidate, change)
		if loadsFile(candidate) {
			return candidate, true
		}
	}
	return nil, false
}

func (f envFile) validateDefinition(def envDefinition) error {
	doc := f.doc
	if f.table != nil {
		r := newEnvResolver(f.table, func(entry *ast.EntryNode, conds []envCondition) bool {
			return len(conds) == 0 || slices.Contains(def.keys, entry)
		})
		if def.contents != nil {
			r.resolveTable(def.contents, def.path, 0)
		} else {
			r.applyEntry(def.path, 0, envOrigin{})
		}
		r.applySectionValues()
		doc = ast.DocumentFromTable(f.source, r.out)
	}
	v := validator{rootSource: f.source, otherEnv: true, standalone: true}
	// Validate include values without loading files.
	if doc.Include != nil {
		v.includePaths(doc.Include.Value)
	}
	return v.check(doc)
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
