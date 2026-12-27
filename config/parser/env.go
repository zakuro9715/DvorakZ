package parser

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode"
)

const (
	envPrefix       = "env:"
	envSuffixMarker = ":env:"
)

type envOp uint8

const (
	envOpNonEmpty envOp = iota
	envOpEqual
	envOpNotEqual
)

type envCondition struct {
	name  string
	op    envOp
	value string
}

func (c envCondition) match(val string) bool {
	if c.op == envOpEqual {
		return val == c.value
	}
	if c.op == envOpNotEqual {
		return val != c.value
	}
	return val != ""
}

func matchAllEnv(conds []envCondition, lookup func(string) (string, bool)) bool {
	for _, cond := range conds {
		if val, _ := lookup(cond.name); !cond.match(val) {
			return false
		}
	}
	return true
}

func (c envCondition) String() string {
	if c.op == envOpEqual {
		return c.name + "=" + c.value
	}
	if c.op == envOpNotEqual {
		return c.name + "!=" + c.value
	}
	return c.name + " is set"
}

func parseEnvKey(key string) (baseKey string, isTableCond bool, conds []envCondition, errMsg string) {
	if rest, ok := strings.CutPrefix(key, envPrefix); ok {
		conds, errMsg = parseEnvConditions(key, rest)
		return "", true, conds, errMsg
	}
	if base, suffix, ok := strings.Cut(key, envSuffixMarker); ok {
		baseKey = strings.TrimSpace(base)
		if baseKey == "" {
			return "", false, nil, fmt.Sprintf("invalid env condition key %q: missing key before %q", key, envSuffixMarker)
		}
		conds, errMsg = parseEnvConditions(key, suffix)
		return baseKey, false, conds, errMsg
	}
	return key, false, nil, ""
}

func parseEnvConditions(fullKey, rest string) ([]envCondition, string) {
	parts := strings.Split(rest, envSuffixMarker)
	conds := make([]envCondition, 0, len(parts))
	for _, part := range parts {
		cond, errMsg := parseSingleEnvCondition(fullKey, part)
		if errMsg != "" {
			return nil, errMsg
		}
		conds = append(conds, cond)
	}
	return conds, ""
}

func parseSingleEnvCondition(fullKey, part string) (envCondition, string) {
	eqIdx := strings.IndexByte(part, '=')
	if eqIdx < 0 {
		name := strings.TrimSpace(part)
		if errMsg := validateEnvVarName(fullKey, name); errMsg != "" {
			return envCondition{}, errMsg
		}
		return envCondition{name: name, op: envOpNonEmpty}, ""
	}
	op := envOpEqual
	namePart := part[:eqIdx]
	if eqIdx > 0 && part[eqIdx-1] == '!' {
		op = envOpNotEqual
		namePart = part[:eqIdx-1]
	}
	name := strings.TrimSpace(namePart)
	if errMsg := validateEnvVarName(fullKey, name); errMsg != "" {
		return envCondition{}, errMsg
	}
	value := strings.TrimSpace(part[eqIdx+1:])
	return envCondition{name: name, op: op, value: value}, ""
}

func validateEnvVarName(fullKey, name string) string {
	if name == "" {
		return fmt.Sprintf("invalid env condition in key %q: missing variable name", fullKey)
	}
	if strings.IndexFunc(name, unicode.IsSpace) >= 0 || strings.ContainsAny(name, "=!") {
		return fmt.Sprintf("invalid env condition variable name %q in key %q", name, fullKey)
	}
	return ""
}

type envPriority struct {
	condCount int
	offset    int
}

func (p envPriority) beats(other envPriority) bool {
	if p.condCount != other.condCount {
		return p.condCount > other.condCount
	}
	return p.offset > other.offset
}

type envValue struct {
	value    any
	rawPath  string
	relPath  []string
	priority envPriority
}

// envResolver resolves one table. Tables nested below the depth-2 sections use their own
// resolver because their values replace each other as a whole.
type envResolver struct {
	// matches reports whether the conditions of the key at rawPath are met.
	matches        func(rawPath string, conds []envCondition) bool
	positions      sourcePositions
	explicitTables map[string]bool
	outRaw         map[string]any
	outPos         sourcePositions
	priorities     map[string]envPriority
	rawPaths       map[string]string
	nested         bool
	sectionValues  [2][]envValue
}

// resolve returns the document with only the settings whose conditions match.
func (f envFile) resolve(lookup func(string) (string, bool)) document {
	resolver := newEnvResolver(f.positions, f.explicitTables, func(_ string, conds []envCondition) bool {
		return matchAllEnv(conds, lookup)
	})
	resolver.resolveMap(f.raw, "", nil, 0)
	resolver.applySectionValues()
	if len(f.definitions) > 0 {
		resolver.dropOverriddenAliases(f.source)
	}
	return document{raw: resolver.outRaw, positions: resolver.outPos, source: f.source, issues: slices.Clip(f.issues)}
}

func newEnvResolver(positions sourcePositions, explicitTables map[string]bool, matches func(string, []envCondition) bool) envResolver {
	return envResolver{
		matches:        matches,
		positions:      positions,
		explicitTables: explicitTables,
		outRaw:         make(map[string]any),
		outPos:         make(sourcePositions),
		priorities:     make(map[string]envPriority),
		rawPaths:       make(map[string]string),
	}
}

func (r *envResolver) resolveMap(table map[string]any, rawPrefix string, relPath []string, condCount int) {
	for _, key := range slices.Sorted(maps.Keys(table)) {
		baseKey, isTableCond, conds, errMsg := parseEnvKey(key)
		rawPath := joinPath(rawPrefix, key)
		if errMsg != "" || !r.matches(rawPath, conds) {
			continue
		}
		if !isTableCond {
			r.applyEntry(table[key], rawPath, appendPath(relPath, baseKey), condCount+len(conds))
			continue
		}
		if subTable, ok := table[key].(map[string]any); ok {
			if !r.nested && len(relPath) > 0 && len(relPath) <= 2 && r.definesTable(relPath, rawPath, subTable) {
				r.ensureActiveTable(relPath, rawPath)
			}
			r.resolveMap(subTable, rawPath, relPath, condCount+len(conds))
		}
	}
}

func (r *envResolver) applyEntry(value any, rawPath string, relPath []string, condCount int) {
	priority := envPriority{condCount: condCount, offset: positionOffset(r.positions, rawPath)}
	if subTable, ok := value.(map[string]any); ok && !r.nested && len(relPath) <= 2 {
		// A table competes with other values by its strongest definition.
		if strongest := r.strongestDefinition(subTable, rawPath, len(relPath), condCount); strongest.beats(priority) {
			priority = strongest
		}
		if key := joinPathSlice(relPath); priority.beats(r.priorities[key]) {
			r.priorities[key] = priority
		}
		// A layer exists once its own conditions match, even if everything in it is inactive.
		isLayer := len(relPath) == 1 && !isReservedSection(relPath[0])
		if isLayer || r.definesTable(relPath, rawPath, subTable) {
			r.ensureActiveTable(relPath, rawPath)
		}
		r.resolveMap(subTable, rawPath, relPath, condCount)
		return
	}
	entry := envValue{value: value, rawPath: rawPath, relPath: relPath, priority: priority}
	if !r.nested && len(relPath) <= len(r.sectionValues) {
		depth := len(relPath) - 1
		r.sectionValues[depth] = append(r.sectionValues[depth], entry)
		return
	}
	r.assignValue(entry)
}

// applySectionValues compares values after every competing table has been merged.
// Apply deeper values first so a winning parent value replaces its entire table.
func (r *envResolver) applySectionValues() {
	for _, entries := range slices.Backward(r.sectionValues[:]) {
		for _, entry := range entries {
			r.assignValue(entry)
		}
	}
}

func (r *envResolver) assignValue(entry envValue) {
	resolvedVal, valPos := r.resolveValue(entry.value, entry.rawPath, entry.priority.condCount)
	if onlyUnmatched(entry.value, resolvedVal) {
		return
	}
	if !r.nested && len(entry.relPath) == 1 && entry.relPath[0] == appSection && onlyUnmatchedElements(entry.value, resolvedVal) {
		return
	}
	r.assignLeaf(entry.relPath, entry.rawPath, resolvedVal, valPos, entry.priority)
}

// definesTable reports whether a table exists even if everything in it is inactive.
// [src] does not, because it is optional but must not be empty.
func (r *envResolver) definesTable(relPath []string, rawPath string, table map[string]any) bool {
	return r.explicitTables[rawPath] && (relPath[0] != srcSection || len(table) == 0)
}

// strongestDefinition returns the highest priority among the matching definitions in a table
// that is merged at the given depth.
func (r *envResolver) strongestDefinition(table map[string]any, rawPath string, depth, condCount int) envPriority {
	var strongest envPriority
	if r.explicitTables[rawPath] {
		strongest = envPriority{condCount: condCount, offset: positionOffset(r.positions, rawPath)}
	}
	for key, value := range table {
		_, isTableCond, conds, errMsg := parseEnvKey(key)
		entryPath, entryDepth, entryConds := joinPath(rawPath, key), depth, condCount+len(conds)
		if errMsg != "" || !r.matches(entryPath, conds) {
			continue
		}
		if !isTableCond {
			entryDepth++
		}
		var priority envPriority
		if subTable, ok := value.(map[string]any); ok && entryDepth <= 2 {
			priority = r.strongestDefinition(subTable, entryPath, entryDepth, entryConds)
		} else if resolved, _ := r.resolveValue(value, entryPath, entryConds); !onlyUnmatched(value, resolved) {
			priority = envPriority{condCount: entryConds, offset: positionOffset(r.positions, entryPath)}
		}
		if priority.beats(strongest) {
			strongest = priority
		}
	}
	return strongest
}

// onlyUnmatched reports whether every setting in a table was dropped by its conditions,
// in which case the table is treated as if it were not written.
func onlyUnmatched(value, resolved any) bool {
	table, _ := value.(map[string]any)
	kept, _ := resolved.(map[string]any)
	return len(table) > 0 && len(kept) == 0
}

// onlyUnmatchedElements reports whether onlyUnmatched applies to every element of an array.
func onlyUnmatchedElements(value, resolved any) bool {
	items, _ := value.([]any)
	kept, _ := resolved.([]any)
	for i, item := range items {
		if !onlyUnmatched(item, kept[i]) {
			return false
		}
	}
	return len(items) > 0
}

func (r *envResolver) resolveValue(value any, rawPath string, condCount int) (any, sourcePositions) {
	switch v := value.(type) {
	case map[string]any:
		return r.resolveSubTable(v, rawPath, condCount)
	case []any:
		return r.resolveArray(v, rawPath, condCount)
	default:
		return value, sourcePositions{"": r.positions[rawPath]}
	}
}

func (r *envResolver) resolveArray(items []any, rawPrefix string, condCount int) ([]any, sourcePositions) {
	out := make([]any, len(items))
	outPos := make(sourcePositions)
	if pos, ok := r.positions[rawPrefix]; ok {
		outPos[""] = pos
	}
	for i, elem := range items {
		resolved, elemPos := r.resolveValue(elem, indexPath(rawPrefix, i), condCount)
		if onlyUnmatched(elem, resolved) {
			pos := elemPos[""]
			pos.unmatched = true
			elemPos[""] = pos
		}
		out[i] = resolved
		addPositions(outPos, elemPos, indexPath("", i))
	}
	return out, outPos
}

func (r *envResolver) resolveSubTable(table map[string]any, rawPrefix string, condCount int) (map[string]any, sourcePositions) {
	sub := newEnvResolver(r.positions, r.explicitTables, r.matches)
	sub.nested = true
	if pos, ok := r.positions[rawPrefix]; ok {
		sub.outPos[""] = pos
	}
	sub.resolveMap(table, rawPrefix, nil, condCount)
	return sub.outRaw, sub.outPos
}

func (r *envResolver) ensureActiveTable(targetPath []string, rawPath string) {
	targetKey := joinPathSlice(targetPath)
	parent := ensureParentMap(r.outRaw, targetPath[:len(targetPath)-1])
	last := targetPath[len(targetPath)-1]
	if _, exists := parent[last]; !exists {
		parent[last] = make(map[string]any)
	}
	if _, exists := r.outPos[targetKey]; !exists {
		if pos, ok := r.positions[rawPath]; ok {
			r.outPos[targetKey] = pos
		}
	}
	r.fillAncestorPositions(targetPath, rawPath)
}

func (r *envResolver) fillAncestorPositions(targetPath []string, rawPath string) {
	for i := 1; i < len(targetPath); i++ {
		prefixKey := joinPathSlice(targetPath[:i])
		if _, exists := r.outPos[prefixKey]; !exists {
			if pos, ok := r.findAncestorPos(rawPath, len(targetPath)-i); ok {
				r.outPos[prefixKey] = pos
			}
		}
	}
}

func (r *envResolver) findAncestorPos(rawPath string, levelsUp int) (sourcePosition, bool) {
	current := rawPath
	for range levelsUp {
		idx := lastUnquotedDot(current)
		if idx < 0 {
			return sourcePosition{}, false
		}
		current = current[:idx]
	}
	pos, ok := r.positions[current]
	return pos, ok
}

func lastUnquotedDot(path string) int {
	inQuotes := false
	last := -1
	for i := 0; i < len(path); i++ {
		switch path[i] {
		case '\\':
			// Unquoted segments are not escaped.
			if inQuotes {
				i++
			}
		case '"':
			inQuotes = !inQuotes
		case '.':
			if !inQuotes {
				last = i
			}
		}
	}
	return last
}

func (r *envResolver) assignLeaf(relPath []string, rawPath string, value any, valPos sourcePositions, incoming envPriority) {
	relKey := joinPathSlice(relPath)
	if hasRawPath(r.outRaw, relPath) {
		if !incoming.beats(r.priorities[relKey]) {
			return
		}
		r.removeExisting(relPath, relKey)
	}
	parent := ensureParentMap(r.outRaw, relPath[:len(relPath)-1])
	parent[relPath[len(relPath)-1]] = value
	addPositions(r.outPos, valPos, relKey)
	if !r.nested {
		r.fillAncestorPositions(relPath, rawPath)
	}
	r.priorities[relKey] = incoming
	r.rawPaths[relKey] = rawPath
}

func (r *envResolver) removeExisting(relPath []string, relKey string) {
	removePositions(r.outPos, relKey)
	deleteRawPath(r.outRaw, relPath)
}

func appendPath(base []string, elem string) []string {
	next := make([]string, len(base)+1)
	copy(next, base)
	next[len(base)] = elem
	return next
}

func hasRawPath(root map[string]any, path []string) bool {
	var current any = root
	for _, seg := range path {
		m, ok := current.(map[string]any)
		if !ok {
			return false
		}
		val, exists := m[seg]
		if !exists {
			return false
		}
		current = val
	}
	return true
}

func ensureParentMap(root map[string]any, path []string) map[string]any {
	current := root
	for _, seg := range path {
		next, ok := current[seg].(map[string]any)
		if !ok {
			next = make(map[string]any)
			current[seg] = next
		}
		current = next
	}
	return current
}

func deleteRawPath(root map[string]any, path []string) {
	if len(path) == 0 {
		return
	}
	current := root
	for _, seg := range path[:len(path)-1] {
		next, ok := current[seg].(map[string]any)
		if !ok {
			return
		}
		current = next
	}
	delete(current, path[len(path)-1])
}
