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

// unlistedValue stands for any value the configuration does not mention.
// Environment variables cannot contain NUL, so it never equals a real value.
const unlistedValue = "\x00"

// envState overrides variables of the current environment.
type envState map[string]string

func (s envState) String() string {
	parts := make([]string, 0, len(s))
	for _, name := range slices.Sorted(maps.Keys(s)) {
		switch value := s[name]; value {
		case "":
			parts = append(parts, name+" is empty")
		case unlistedValue:
			parts = append(parts, name+" has another value")
		default:
			parts = append(parts, name+"="+value)
		}
	}
	return strings.Join(parts, " and ")
}

// key identifies the state. Unlike String, it keeps names and values apart.
func (s envState) key() string {
	return fmt.Sprintf("%q", map[string]string(s))
}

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
	conds := make(map[string][]envCondition)
	for _, path := range slices.Sorted(maps.Keys(files)) {
		for _, cond := range slices.Concat(files[path]...) {
			if !slices.Contains(conds[cond.name], cond) {
				conds[cond.name] = append(conds[cond.name], cond)
			}
		}
	}
	values := make(map[string][]string, len(conds))
	for name, conds := range conds {
		value, _ := current(name)
		candidates := []string{value, ""}
		for _, cond := range conds {
			candidates = append(candidates, cond.value)
		}
		seen := make(map[string]bool)
		for _, candidate := range append(candidates, unlistedValue) {
			outcome := matchOutcome(conds, candidate)
			if !seen[outcome] {
				seen[outcome] = true
				values[name] = append(values[name], candidate)
			}
		}
	}
	return values
}

func matchOutcome(conds []envCondition, value string) string {
	outcome := make([]byte, len(conds))
	for i, cond := range conds {
		if cond.match(value) {
			outcome[i] = 1
		}
	}
	return string(outcome)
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

type issueKey struct {
	at      diag.Location
	message string
}

// validateEnvStates validates the configuration as it resolves in other environments.
// Each issue is reported once, naming the first state that causes it.
// Included files are recorded in seenIncludes.
func validateEnvStates(path string, data []byte, files envConditionSets, current func(string) (string, bool), seenIncludes includeSnapshot) []error {
	known := maps.Clone(files)
	seen := map[string]bool{envState{}.key(): true}
	reported := make(map[issueKey]bool)
	var issues []error
	probes := []envProbe{{files: files}}
	for len(probes) > 0 {
		probe := probes[0]
		probes = probes[1:]
		for _, change := range envStates(probe.files, probe.state.lookup(current)) {
			state := make(envState)
			maps.Copy(state, probe.state)
			maps.Copy(state, change)
			key := state.key()
			if seen[key] {
				continue
			}
			seen[key] = true
			found, stateIssues := validateEnvState(path, data, state.lookup(current), seenIncludes)
			for _, issue := range stateIssues {
				key := issueKey{at: issueLocation(issue), message: issue.Error()}
				if !reported[key] {
					reported[key] = true
					issues = append(issues, diag.NewFieldError(key.at, "", fmt.Sprintf("%s (when %s)", key.message, state)))
				}
			}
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

func validateEnvState(path string, data []byte, lookup func(string) (string, bool), seenIncludes includeSnapshot) (envConditionSets, []error) {
	traversal := newIncludeTraversal(seenIncludes)
	doc, err := loadDocument(path, data, traversal, lookup)
	if err != nil {
		// The file may exist only on machines where the condition matches.
		if traversal.unreadable {
			return traversal.envConditions, nil
		}
		return traversal.envConditions, diag.Issues(err)
	}
	p := validator{positions: doc.positions, rootSource: doc.source, issues: doc.issues, otherEnv: true}
	p.resolve(doc.raw)
	return traversal.envConditions, p.issueErrors()
}
