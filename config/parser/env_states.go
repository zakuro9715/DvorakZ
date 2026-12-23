package parser

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/zakuro9715/DvorakZ/config/diag"
)

// envConditionSets lists the AND-ed conditions guarding each conditional key, by file path.
type envConditionSets map[string][][]envCondition

type envKeyScanner struct {
	validator
	sets [][]envCondition
}

func (s *envKeyScanner) scanTable(table map[string]any, prefix string, parent []envCondition) {
	for _, key := range slices.Sorted(maps.Keys(table)) {
		path := joinPath(prefix, key)
		value := table[key]
		_, isTableCond, conds, errMsg := parseEnvKey(key)
		if errMsg != "" {
			s.reportf(path, "%s", errMsg)
			continue
		}
		if _, isTable := value.(map[string]any); isTableCond && !isTable {
			s.reportValuef(path, "env condition %q must be a TOML table", key)
			continue
		}
		set := parent
		if len(conds) > 0 {
			set = slices.Concat(parent, conds)
			s.sets = append(s.sets, set)
		}
		s.scanValue(value, path, set)
	}
}

func (s *envKeyScanner) scanValue(value any, path string, parent []envCondition) {
	switch v := value.(type) {
	case map[string]any:
		s.scanTable(v, path, parent)
	case []any:
		for i, elem := range v {
			s.scanValue(elem, indexPath(path, i), parent)
		}
	}
}

// envState overrides variables of the current environment.
type envState map[string]string

func (s envState) lookup(current func(string) (string, bool)) func(string) (string, bool) {
	return func(name string) (string, bool) {
		if value, ok := s[name]; ok {
			return value, true
		}
		return current(name)
	}
}

// envStates returns the current environment with each variable changed to every
// distinguishable value, plus a state satisfying each condition set.
// It avoids the full product of values, which grows exponentially.
func envStates(files envConditionSets, current func(string) (string, bool)) []envState {
	values := envValues(files, current)
	var states []envState
	for _, name := range slices.Sorted(maps.Keys(values)) {
		for _, value := range values[name][1:] {
			states = append(states, envState{name: value})
		}
	}
	for _, path := range slices.Sorted(maps.Keys(files)) {
		for _, set := range files[path] {
			if state, ok := satisfyingState(set, values); ok {
				states = append(states, state)
			}
		}
	}
	return states
}

// envValues returns one value per distinguishable outcome of each variable, current value first.
func envValues(files envConditionSets, current func(string) (string, bool)) map[string][]string {
	values := make(map[string][]string)
	add := func(name, value string) {
		if !slices.Contains(values[name], value) {
			values[name] = append(values[name], value)
		}
	}
	for _, path := range slices.Sorted(maps.Keys(files)) {
		for _, cond := range slices.Concat(files[path]...) {
			value, _ := current(cond.name)
			add(cond.name, value)
			add(cond.name, "")
			add(cond.name, cond.value)
		}
	}
	for name, known := range values {
		// Longer than every known value, so it matches none of them.
		add(name, strings.Join(known, "")+"_")
	}
	return values
}

func satisfyingState(set []envCondition, values map[string][]string) (envState, bool) {
	state := make(envState)
	for _, cond := range set {
		candidates := values[cond.name]
		index := slices.IndexFunc(candidates, func(value string) bool {
			return !slices.ContainsFunc(set, func(other envCondition) bool {
				return other.name == cond.name && !other.match(value)
			})
		})
		if index < 0 {
			return nil, false
		}
		if index > 0 {
			state[cond.name] = candidates[index]
		}
	}
	return state, true
}

// envProbe pairs a state with the files whose conditions are explored from it.
type envProbe struct {
	state envState
	files envConditionSets
}

// validateEnvStates validates the configuration as it resolves in other environments.
func validateEnvStates(path string, data []byte, files envConditionSets, current func(string) (string, bool)) []error {
	known := maps.Clone(files)
	seen := map[string]bool{fmt.Sprintf("%q", envState{}): true}
	var issues []error
	probes := []envProbe{{files: files}}
	for len(probes) > 0 {
		probe := probes[0]
		probes = probes[1:]
		for _, change := range envStates(probe.files, probe.state.lookup(current)) {
			state := make(envState)
			maps.Copy(state, probe.state)
			maps.Copy(state, change)
			key := fmt.Sprintf("%q", state)
			if seen[key] {
				continue
			}
			seen[key] = true
			found, stateIssues := validateEnvState(path, data, state.lookup(current))
			issues = append(issues, stateIssues...)
			// Files included only in this state have conditions that must be explored from it.
			maps.DeleteFunc(found, func(file string, _ [][]envCondition) bool {
				_, exists := known[file]
				return exists
			})
			if len(found) > 0 {
				maps.Copy(known, found)
				probes = append(probes, envProbe{state: state, files: found})
			}
		}
	}
	return issues
}

func validateEnvState(path string, data []byte, lookup func(string) (string, bool)) (envConditionSets, []error) {
	traversal := includeTraversal{active: make(map[string]bool)}
	doc, err := loadDocument(path, data, &traversal, lookup)
	if err != nil {
		// The file may exist only on machines where the condition matches.
		if traversal.unreadable {
			return nil, nil
		}
		return nil, diag.Issues(err)
	}
	p := validator{positions: doc.positions, rootSource: doc.source, issues: doc.issues, otherEnv: true}
	p.resolve(doc.raw)
	return doc.envConditions, p.issueErrors()
}
