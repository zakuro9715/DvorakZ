package parser

import (
	"fmt"
	"maps"
	"runtime"
	"slices"
	"strings"

	"github.com/zakuro9715/DvorakZ/config/ast"
	"github.com/zakuro9715/DvorakZ/config/diag"
)

// envConditionSets lists the AND-ed conditions guarding each conditional key, by file path.
type envConditionSets map[string][][]envCondition

func conditionSets(files map[string]envFile) envConditionSets {
	sets := make(envConditionSets, len(files))
	for path, file := range files {
		for _, def := range file.definitions {
			sets[path] = append(sets[path], def.conds)
		}
	}
	return sets
}

type envKeyScanner struct {
	validator
	definitions []envDefinition
	// includeLayer and includeSetting are the last top-level include entries.
	includeLayer   *ast.EntryNode
	includeSetting *ast.EntryNode
}

// envScope describes the keys enclosing a value.
type envScope struct {
	conds []envCondition
	keys  []*ast.EntryNode
	path  envPath
	// inEntry is set inside an entry, which is replaced as a whole when overridden.
	inEntry bool
}

// scanTable reports malformed conditions. The prefix is the path of table as written.
func (s *envKeyScanner) scanTable(table *ast.ValueNode, prefix string, scope envScope) {
	for _, key := range slices.Sorted(maps.Keys(table.Entries)) {
		entry := table.Entries[key]
		path := ast.JoinPath(prefix, key)
		baseKey, isTableCond, conds, errMsg := parseEnvKey(key)
		if errMsg != "" {
			s.addError(path, entry.KeySpan, errMsg)
			continue
		}
		isTable := entry.Value.Kind == ast.ValueTable
		if isTableCond && !isTable {
			s.addError(path, entry.Value.Span, fmt.Sprintf("env condition %q must be a table", key))
			continue
		}
		inner := scope
		if !inner.inEntry && !isTableCond {
			inner.path = scope.path.with(entry, baseKey)
			s.recordInclude(inner.path, isTable)
			inner.inEntry = !isTable || len(inner.path) > 2
		}
		if len(conds) > 0 {
			inner.conds = slices.Concat(scope.conds, conds)
			inner.keys = append(slices.Clip(scope.keys), entry)
			def := envDefinition{conds: inner.conds, keys: inner.keys, path: inner.path}
			if !inner.inEntry && isTableCond {
				def.contents = entry.Value
			}
			s.definitions = append(s.definitions, def)
		}
		s.scanValue(entry.Value, path, inner)
	}
}

func (s *envKeyScanner) recordInclude(path envPath, isTable bool) {
	if len(path) != 1 || path[0].Key != ast.IncludeSection {
		return
	}
	if isTable {
		s.includeLayer = path[0]
	} else {
		s.includeSetting = path[0]
	}
}

func (s *envKeyScanner) scanValue(value *ast.ValueNode, path string, scope envScope) {
	if value.Kind == ast.ValueTable {
		s.scanTable(value, path, scope)
	}
	for i, item := range value.Items {
		s.scanValue(item, ast.IndexPath(path, i), scope)
	}
}

// unlistedValue stands for any value the configuration does not mention.
// Environment variables cannot contain NUL, so it never equals a real value.
const unlistedValue = "\x00"

// envNameKey identifies a variable. Windows ignores the case of variable names.
func envNameKey(goos, name string) string {
	if goos == "windows" {
		return strings.ToUpper(name)
	}
	return name
}

func (c envCondition) nameKey() string {
	return envNameKey(runtime.GOOS, c.name)
}

// envState overrides variables of the current environment, by envNameKey.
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
		if value, ok := s[envNameKey(runtime.GOOS, name)]; ok {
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
			if key := cond.nameKey(); !slices.Contains(conds[key], cond) {
				conds[key] = append(conds[key], cond)
			}
		}
	}
	values := make(map[string][]string, len(conds))
	for name, conds := range conds {
		value, _ := current(conds[0].name)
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
		candidates := values[cond.nameKey()]
		index := slices.IndexFunc(candidates, func(value string) bool {
			return !slices.ContainsFunc(set, func(other envCondition) bool {
				return other.nameKey() == cond.nameKey() && !other.match(value)
			})
		})
		if index < 0 {
			return nil, false
		}
		if index > 0 {
			state[cond.nameKey()] = candidates[index]
		}
	}
	return state, true
}

// envProbe pairs a state with the files whose conditions are explored from it.
type envProbe struct {
	state envState
	files map[string]envFile
}

type issueKey struct {
	at      diag.Location
	message string
}

type envIssues struct {
	reported map[issueKey]bool
	issues   []*diag.FieldError
}

// add reports each issue once, naming the first condition that causes it.
func (e *envIssues) add(err error, when string) {
	for _, issue := range diag.Issues(err) {
		key := issueKey{message: issue.Error()}
		if located, ok := issue.(interface{ Location() diag.Location }); ok {
			key.at = located.Location()
		}
		if !e.reported[key] {
			e.reported[key] = true
			e.issues = append(e.issues, diag.NewFieldError(key.at, "", fmt.Sprintf("%s (when %s)", key.message, when)))
		}
	}
}

// validateEnvStates validates the configuration as it resolves in other environments,
// then each definition on its own to find mistakes hidden by overrides in all of them.
func validateEnvStates(path string, data []byte, format Format, initial *includeTraversal) error {
	current := initial.lookup
	files := initial.envFiles
	known := maps.Clone(files)
	seen := map[string]bool{envState{}.key(): true}
	issues := envIssues{reported: make(map[issueKey]bool)}
	// loadedIn lists the states that load each file. The empty state is the current environment.
	loadedIn := make(map[string][]envState)
	for file := range files {
		loadedIn[file] = []envState{{}}
	}
	probes := []envProbe{{files: files}}
	for len(probes) > 0 {
		probe := probes[0]
		probes = probes[1:]
		for _, change := range envStates(conditionSets(probe.files), probe.state.lookup(current)) {
			state := make(envState)
			maps.Copy(state, probe.state)
			maps.Copy(state, change)
			key := state.key()
			if seen[key] {
				continue
			}
			seen[key] = true
			found, err := validateEnvState(path, data, format, state.lookup(current), initial)
			issues.add(err, state.String())
			for file := range found {
				loadedIn[file] = append(loadedIn[file], state)
			}
			// Files included only in this state have conditions that must be explored from it.
			maps.DeleteFunc(found, func(file string, _ envFile) bool {
				_, exists := known[file]
				return exists
			})
			if len(found) > 0 {
				maps.Copy(known, found)
				probes = append(probes, envProbe{state: state, files: found})
			}
		}
	}
	for _, file := range slices.Sorted(maps.Keys(known)) {
		known[file].validateDefinitions(&issues, loadedIn[file], current, func(state envState) bool {
			key := state.key()
			if !seen[key] {
				seen[key] = true
				found, _ := validateEnvState(path, data, format, state.lookup(current), initial)
				for loaded := range found {
					loadedIn[loaded] = append(loadedIn[loaded], state)
				}
			}
			return slices.ContainsFunc(loadedIn[file], func(loaded envState) bool {
				return maps.Equal(loaded, state)
			})
		})
	}
	if len(issues.issues) == 0 {
		return nil
	}
	return ast.NewValidationError(issues.issues)
}

func validateEnvState(path string, data []byte, format Format, lookup func(string) (string, bool), initial *includeTraversal) (map[string]envFile, error) {
	traversal := newIncludeTraversal(lookup, initial.decoded)
	traversal.canonicalRoot = initial.canonicalRoot
	traversal.includes = initial.includes
	// The file may exist only on machines where the condition matches.
	traversal.skipUnreadable = true
	doc, err := loadDocument(path, data, format, traversal)
	if err != nil {
		return traversal.envFiles, err
	}
	if traversal.unreadable {
		// The missing file could define or override anything.
		return traversal.envFiles, nil
	}
	v := validator{rootSource: doc.Source, issues: traversal.issues, otherEnv: true}
	return traversal.envFiles, v.check(doc)
}
