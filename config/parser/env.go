package parser

import (
	"slices"

	"github.com/zakuro9715/DvorakZ/config/parser/internal/ast"
)

func matchAllEnv(conds []ast.EnvCondition, lookup func(string) (string, bool)) bool {
	for _, cond := range conds {
		if val, _ := lookup(cond.Name); !cond.Match(val) {
			return false
		}
	}
	return true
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

// envPath lists the entries enclosing a setting and the setting itself. Env blocks are left out.
type envPath []*ast.EntryNode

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
	matches       func(entry *ast.EntryNode) bool
	out           *ast.ValueNode
	priorities    map[string]envPriority
	origins       map[string]envOrigin
	nested        bool
	sectionValues [2][]envValue
}

// resolve returns the document with only the settings whose conditions match.
func (f envFile) resolve(lookup func(string) (string, bool)) ast.Document {
	resolver := newEnvResolver(f.table, func(entry *ast.EntryNode) bool {
		return matchAllEnv(entry.Conditions, lookup)
	})
	resolver.resolveTable(f.table, nil, 0)
	resolver.applySectionValues()
	if len(f.definitions) > 0 {
		resolver.dropOverriddenAliases()
	}
	return ast.DocumentFromTable(f.source, resolver.out)
}

func newEnvResolver(table *ast.ValueNode, matches func(*ast.EntryNode) bool) envResolver {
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
	empty.Conditionals = nil
	return &empty
}

func (r *envResolver) resolveTable(table *ast.ValueNode, path envPath, condCount int) {
	for entry := range table.AllEntries() {
		if !r.matches(entry) {
			continue
		}
		entryConds := condCount + len(entry.Conditions)
		if !entry.IsEnvBlock() {
			r.applyEntry(path.append(entry), entryConds, envOrigin{table: table, conds: describeConditions(entry.Conditions)})
			continue
		}
		if !r.nested && len(path) > 0 && definesTable(path, entry.Value) {
			r.ensureTable(path)
		}
		r.resolveTable(entry.Value, path, entryConds)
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
		isLayer := len(path) == 1 && entry.Key != ast.SrcSection && entry.Key != ast.GlobalSection && entry.Key != ast.AppSection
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
	isApps := !r.nested && len(value.path) == 1 && entry.Key == ast.AppSection
	isAppNot := r.nested && len(value.path) == 1 && entry.Key == ast.AppNotField
	if (isApps || isAppNot) && allItemsUnmatched(resolved) {
		return
	}
	entry.Value = resolved
	entry.Conditions = nil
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
			created.Conditions = nil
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
	return table.Explicit && (path[0].Key != ast.SrcSection || table.IsEmptyTable())
}

// strongestDefinition returns the highest priority among the matching definitions in a table
// that is merged at the given depth.
func (r *envResolver) strongestDefinition(table *ast.EntryNode, depth, condCount int) envPriority {
	var strongest envPriority
	if table.Value.Explicit {
		strongest = envPriority{condCount: condCount, offset: table.KeySpan.Offset}
	}
	for entry := range table.Value.AllEntries() {
		entryDepth, entryConds := depth, condCount+len(entry.Conditions)
		if !r.matches(entry) {
			continue
		}
		if !entry.IsEnvBlock() {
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
	return value.Kind == ast.ValueTable && !value.IsEmptyTable() && resolved.IsEmptyTable()
}

func allItemsUnmatched(array *ast.ValueNode) bool {
	return len(array.Items) > 0 && !slices.ContainsFunc(array.Items, func(item *ast.ValueNode) bool { return !item.Unmatched })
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
			resolved.Items[i].Unmatched = onlyUnmatched(item, resolved.Items[i])
		}
	}
	return &resolved
}
