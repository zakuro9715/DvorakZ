package parser

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode"

	"github.com/zakuro9715/DvorakZ/config/ast"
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

// envPath lists the entries enclosing a setting and the setting itself, without the
// conditions in their keys. Env tables are left out.
type envPath []*ast.EntryNode

func (p envPath) with(entry *ast.EntryNode, key string) envPath {
	renamed := *entry
	renamed.Key = key
	return p.append(&renamed)
}

func (p envPath) String() string {
	path := ""
	for _, entry := range p {
		path = ast.JoinPath(path, entry.Key)
	}
	return path
}

func (p envPath) last() *ast.EntryNode {
	return p[len(p)-1]
}

// append never shares the backing array, because sibling settings extend the same path.
func (p envPath) append(entry *ast.EntryNode) envPath {
	return append(slices.Clip(p), entry)
}

// envOrigin identifies the table and conditions a definition was written with.
type envOrigin struct {
	table *ast.ValueNode
	conds string
}

type envValue struct {
	path     envPath
	priority envPriority
	origin   envOrigin
}

// envResolver resolves one table. Tables nested below the depth-2 sections use their own
// resolver because their values replace each other as a whole.
type envResolver struct {
	// matches reports whether the conditions of the entry are met.
	matches       func(entry *ast.EntryNode, conds []envCondition) bool
	out           *ast.ValueNode
	priorities    map[string]envPriority
	origins       map[string]envOrigin
	nested        bool
	sectionValues [2][]envValue
}

// resolve returns the document with only the settings whose conditions match.
func (f envFile) resolve(lookup func(string) (string, bool)) ast.Document {
	if f.table == nil {
		return f.doc
	}
	resolver := newEnvResolver(f.table, func(_ *ast.EntryNode, conds []envCondition) bool {
		return matchAllEnv(conds, lookup)
	})
	resolver.resolveTable(f.table, nil, 0)
	resolver.applySectionValues()
	if len(f.definitions) > 0 {
		resolver.dropOverriddenAliases()
	}
	return ast.DocumentFromTable(f.source, resolver.out)
}

func newEnvResolver(table *ast.ValueNode, matches func(*ast.EntryNode, []envCondition) bool) envResolver {
	return envResolver{
		matches:    matches,
		out:        emptyTable(table),
		priorities: make(map[string]envPriority),
		origins:    make(map[string]envOrigin),
	}
}

func emptyTable(table *ast.ValueNode) *ast.ValueNode {
	empty := *table
	empty.Entries = make(map[string]*ast.EntryNode)
	return &empty
}

func (r *envResolver) resolveTable(table *ast.ValueNode, path envPath, condCount int) {
	for _, key := range slices.Sorted(maps.Keys(table.Entries)) {
		entry := table.Entries[key]
		baseKey, isTableCond, conds, errMsg := parseEnvKey(key)
		if errMsg != "" || !r.matches(entry, conds) {
			continue
		}
		if !isTableCond {
			_, suffix, _ := strings.Cut(key, envSuffixMarker)
			r.applyEntry(path.with(entry, baseKey), condCount+len(conds), envOrigin{table: table, conds: suffix})
			continue
		}
		if entry.Value.Kind == ast.ValueTable {
			if !r.nested && len(path) > 0 && definesTable(path, entry.Value) {
				r.ensureTable(path)
			}
			r.resolveTable(entry.Value, path, condCount+len(conds))
		}
	}
}

func (r *envResolver) applyEntry(path envPath, condCount int, origin envOrigin) {
	entry := path.last()
	priority := envPriority{condCount: condCount, offset: entry.KeySpan.Offset}
	if entry.Value.Kind == ast.ValueTable && !r.nested && len(path) <= len(r.sectionValues) {
		// A table competes with other values by its strongest definition.
		if strongest := r.strongestDefinition(entry, len(path), condCount); strongest.beats(priority) {
			priority = strongest
		}
		if key := path.String(); priority.beats(r.priorities[key]) {
			r.priorities[key] = priority
		}
		// A layer exists once its own conditions match, even if everything in it is inactive.
		isLayer := len(path) == 1 && entry.Key != ast.SrcSection && entry.Key != ast.GlobalSection
		if isLayer || definesTable(path, entry.Value) {
			r.ensureTable(path)
		}
		r.resolveTable(entry.Value, path, condCount)
		return
	}
	value := envValue{path: path, priority: priority, origin: origin}
	if !r.nested && len(path) <= len(r.sectionValues) {
		depth := len(path) - 1
		r.sectionValues[depth] = append(r.sectionValues[depth], value)
		return
	}
	r.assignValue(value)
}

// applySectionValues compares values after every competing table has been merged.
// Apply deeper values first so a winning parent value replaces its entire table.
func (r *envResolver) applySectionValues() {
	for _, values := range slices.Backward(r.sectionValues[:]) {
		for _, value := range values {
			r.assignValue(value)
		}
	}
}

func (r *envResolver) assignValue(value envValue) {
	entry := *value.path.last()
	resolved := r.resolveValue(entry.Value, value.priority.condCount)
	if onlyUnmatched(entry.Value, resolved) {
		return
	}
	entry.Value = resolved
	key := value.path.String()
	parent := r.ensureTable(value.path[:len(value.path)-1])
	if _, exists := parent.Entries[entry.Key]; exists && !value.priority.beats(r.priorities[key]) {
		return
	}
	parent.Entries[entry.Key] = &entry
	r.priorities[key] = value.priority
	r.origins[key] = value.origin
}

// ensureTable returns the resolved table at path, creating it if it does not exist yet.
func (r *envResolver) ensureTable(path envPath) *ast.ValueNode {
	table := r.out
	for _, entry := range path {
		next, exists := table.Entries[entry.Key]
		if !exists {
			created := *entry
			created.Value = emptyTable(entry.Value)
			next = &created
			table.Entries[entry.Key] = next
		}
		table = next.Value
	}
	return table
}

// definesTable reports whether a table exists even if everything in it is inactive.
// [src] does not, because it is optional but must not be empty.
func definesTable(path envPath, table *ast.ValueNode) bool {
	return table.Explicit && (path[0].Key != ast.SrcSection || len(table.Entries) == 0)
}

// strongestDefinition returns the highest priority among the matching definitions in a table
// that is merged at the given depth.
func (r *envResolver) strongestDefinition(table *ast.EntryNode, depth, condCount int) envPriority {
	var strongest envPriority
	if table.Value.Explicit {
		strongest = envPriority{condCount: condCount, offset: table.KeySpan.Offset}
	}
	for key, entry := range table.Value.Entries {
		_, isTableCond, conds, errMsg := parseEnvKey(key)
		entryDepth, entryConds := depth, condCount+len(conds)
		if errMsg != "" || !r.matches(entry, conds) {
			continue
		}
		if !isTableCond {
			entryDepth++
		}
		var priority envPriority
		if entry.Value.Kind == ast.ValueTable && entryDepth <= len(r.sectionValues) {
			priority = r.strongestDefinition(entry, entryDepth, entryConds)
		} else if !onlyUnmatched(entry.Value, r.resolveValue(entry.Value, entryConds)) {
			priority = envPriority{condCount: entryConds, offset: entry.KeySpan.Offset}
		}
		if priority.beats(strongest) {
			strongest = priority
		}
	}
	return strongest
}

// onlyUnmatched reports whether every setting in a table was dropped by its conditions,
// in which case the table is treated as if it were not written.
func onlyUnmatched(value, resolved *ast.ValueNode) bool {
	return len(value.Entries) > 0 && len(resolved.Entries) == 0
}

// resolveValue returns a copy, so that validating it does not change the decoded file.
func (r *envResolver) resolveValue(value *ast.ValueNode, condCount int) *ast.ValueNode {
	if value.Kind == ast.ValueTable {
		sub := newEnvResolver(value, r.matches)
		sub.nested = true
		sub.resolveTable(value, nil, condCount)
		return sub.out
	}
	resolved := *value
	if value.Kind == ast.ValueArray {
		resolved.Items = make([]*ast.ValueNode, len(value.Items))
		for i, item := range value.Items {
			resolved.Items[i] = r.resolveValue(item, condCount)
		}
	}
	return &resolved
}
