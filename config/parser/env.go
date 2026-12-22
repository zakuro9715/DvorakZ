package parser

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/config/diag"
	"github.com/zakuro9715/DvorakZ/keys"
)

const (
	envPrefix       = "env:"
	envSuffixMarker = ":env:"
	includeField    = "include"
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

func (c envCondition) match(lookup func(string) (string, bool)) bool {
	val, _ := lookup(c.name)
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
		if !cond.match(lookup) {
			return false
		}
	}
	return true
}

func parseEnvKey(key string) (baseKey string, isTableCond bool, conds []envCondition, errMsg string) {
	if rest, ok := strings.CutPrefix(key, envPrefix); ok {
		conds, errMsg = parseEnvConditions(key, rest)
		return "", true, conds, errMsg
	}
	if idx := strings.Index(key, envSuffixMarker); idx >= 0 {
		if idx == 0 {
			return "", false, nil, fmt.Sprintf("invalid env condition key %q: missing key before %q", key, envSuffixMarker)
		}
		conds, errMsg = parseEnvConditions(key, key[idx+len(envSuffixMarker):])
		return key[:idx], false, conds, errMsg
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
	if strings.ContainsAny(name, " \t\r\n=!") {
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

type inactiveBranch struct {
	logicalPath []string
	value       any
	positions   sourcePositions
	source      *configSource
}

type envResolver struct {
	lookup         func(string) (string, bool)
	positions      sourcePositions
	explicitTables map[string]bool
	source         *configSource
	outRaw         map[string]any
	outPos         sourcePositions
	priorities     map[string]envPriority
	inactive       []inactiveBranch
	issues         []*diag.FieldError
}

func resolveEnvDocument(doc document, explicitTables map[string]bool, lookup func(string) (string, bool)) document {
	resolver := envResolver{
		lookup:         lookup,
		positions:      doc.positions,
		explicitTables: explicitTables,
		source:         doc.source,
		outRaw:         make(map[string]any),
		outPos:         make(sourcePositions),
		priorities:     make(map[string]envPriority),
	}
	resolver.resolveTable(doc.raw, "", nil, 0)
	return document{
		raw:       resolver.outRaw,
		positions: resolver.outPos,
		source:    doc.source,
		inactive:  resolver.inactive,
		issues:    resolver.issues,
	}
}

func (r *envResolver) resolveTable(table map[string]any, rawPrefix string, logicalPath []string, condCount int) {
	for _, key := range slices.Sorted(maps.Keys(table)) {
		rawPath := joinPath(rawPrefix, key)
		value := table[key]
		baseKey, isTableCond, conds, errMsg := parseEnvKey(key)
		if errMsg != "" {
			r.reportKeyError(rawPath, errMsg)
			continue
		}
		if isTableCond {
			subTable, ok := value.(map[string]any)
			if !ok {
				r.reportValueError(rawPath, fmt.Sprintf("env condition %q must be a TOML table", key))
				continue
			}
			r.handleTableCondition(subTable, rawPath, logicalPath, condCount, conds)
			continue
		}
		targetPath := appendPath(logicalPath, baseKey)
		if len(conds) > 0 && !matchAllEnv(conds, r.lookup) {
			r.collectInactiveValue(value, rawPath, targetPath)
			continue
		}
		r.applyActiveEntry(value, rawPath, targetPath, condCount+len(conds))
	}
}

func (r *envResolver) handleTableCondition(subTable map[string]any, rawPath string, logicalPath []string, condCount int, conds []envCondition) {
	if !matchAllEnv(conds, r.lookup) {
		r.collectInactiveTable(subTable, rawPath, logicalPath)
		return
	}
	if r.explicitTables[rawPath] && len(logicalPath) > 0 && len(logicalPath) <= 2 {
		r.ensureActiveTable(logicalPath, rawPath)
	}
	r.resolveTable(subTable, rawPath, logicalPath, condCount+len(conds))
}

func (r *envResolver) applyActiveEntry(value any, rawPath string, targetPath []string, condCount int) {
	subTable, isMap := value.(map[string]any)
	if isMap && len(targetPath) <= 2 {
		if !r.canMergeTableAt(targetPath, condCount, rawPath) {
			r.collectInactiveTable(subTable, rawPath, targetPath)
			return
		}
		if r.explicitTables[rawPath] {
			r.ensureActiveTable(targetPath, rawPath)
		}
		r.resolveTable(subTable, rawPath, targetPath, condCount)
		return
	}
	resolvedVal := value
	resolvedPos := extractPositions(r.positions, rawPath, "")
	if isMap {
		resolvedVal, resolvedPos = r.resolveNestedValueTable(subTable, rawPath, targetPath, condCount)
	}
	r.assignLeaf(targetPath, rawPath, resolvedVal, resolvedPos, envPriority{
		condCount: condCount,
		offset:    positionOffset(r.positions, rawPath),
	})
}

func (r *envResolver) canMergeTableAt(targetPath []string, condCount int, rawPath string) bool {
	targetKey := joinPathSlice(targetPath)
	existing, exists := lookupRawPath(r.outRaw, targetPath)
	if !exists {
		return true
	}
	if _, isMap := existing.(map[string]any); isMap {
		return true
	}
	incoming := envPriority{condCount: condCount, offset: positionOffset(r.positions, rawPath)}
	current := r.priorities[targetKey]
	if !incoming.beats(current) {
		return false
	}
	r.demoteExisting(targetPath, targetKey, existing)
	delete(r.priorities, targetKey)
	return true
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
			i++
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

func (r *envResolver) resolveNestedValueTable(table map[string]any, rawPrefix string, targetPath []string, baseCond int) (map[string]any, sourcePositions) {
	sub := envResolver{
		lookup:         r.lookup,
		positions:      r.positions,
		explicitTables: r.explicitTables,
		source:         r.source,
		outRaw:         make(map[string]any),
		outPos:         make(sourcePositions),
		priorities:     make(map[string]envPriority),
	}
	if pos, ok := r.positions[rawPrefix]; ok {
		sub.outPos[""] = pos
	}
	sub.resolveNestedMap(table, rawPrefix, nil, targetPath, baseCond)
	r.issues = append(r.issues, sub.issues...)
	r.inactive = append(r.inactive, sub.inactive...)
	return sub.outRaw, sub.outPos
}

func (r *envResolver) resolveNestedMap(table map[string]any, rawPrefix string, relPath, baseLogicalPath []string, condCount int) {
	for _, key := range slices.Sorted(maps.Keys(table)) {
		rawPath := joinPath(rawPrefix, key)
		value := table[key]
		baseKey, isTableCond, conds, errMsg := parseEnvKey(key)
		if errMsg != "" {
			r.reportKeyError(rawPath, errMsg)
			continue
		}
		if isTableCond {
			subTable, ok := value.(map[string]any)
			if !ok {
				r.reportValueError(rawPath, fmt.Sprintf("env condition %q must be a TOML table", key))
				continue
			}
			fullLogical := append(slices.Clone(baseLogicalPath), relPath...)
			if !matchAllEnv(conds, r.lookup) {
				r.collectInactiveTable(subTable, rawPath, fullLogical)
				continue
			}
			r.resolveNestedMap(subTable, rawPath, relPath, baseLogicalPath, condCount+len(conds))
			continue
		}
		nextRel := appendPath(relPath, baseKey)
		fullLogical := append(slices.Clone(baseLogicalPath), nextRel...)
		if len(conds) > 0 && !matchAllEnv(conds, r.lookup) {
			r.collectInactiveValue(value, rawPath, fullLogical)
			continue
		}
		r.applyNestedEntry(value, rawPath, nextRel, baseLogicalPath, condCount+len(conds))
	}
}

func (r *envResolver) applyNestedEntry(value any, rawPath string, relPath, baseLogicalPath []string, condCount int) {
	relKey := joinPathSlice(relPath)
	if subTable, ok := value.(map[string]any); ok {
		if r.explicitTables[rawPath] {
			ensureParentMap(r.outRaw, relPath)
		}
		if pos, ok := r.positions[rawPath]; ok {
			r.outPos[relKey] = pos
		}
		r.resolveNestedMap(subTable, rawPath, relPath, baseLogicalPath, condCount)
		return
	}
	incoming := envPriority{condCount: condCount, offset: positionOffset(r.positions, rawPath)}
	valPos := extractPositions(r.positions, rawPath, "")
	fullLogical := append(slices.Clone(baseLogicalPath), relPath...)
	if existing, exists := lookupRawPath(r.outRaw, relPath); exists {
		current := r.priorities[relKey]
		if !incoming.beats(current) {
			r.pushInactive(fullLogical, value, valPos)
			return
		}
		oldPos := extractPositions(r.outPos, relKey, joinPathSlice(fullLogical))
		r.inactive = append(r.inactive, inactiveBranch{
			logicalPath: fullLogical,
			value:       existing,
			positions:   oldPos,
			source:      r.source,
		})
	}
	parent := ensureParentMap(r.outRaw, relPath[:len(relPath)-1])
	parent[relPath[len(relPath)-1]] = value
	copyRemappedPositions(r.outPos, valPos, "", relKey)
	r.priorities[relKey] = incoming
}

func (r *envResolver) assignLeaf(targetPath []string, rawPath string, value any, valPos sourcePositions, incoming envPriority) {
	targetKey := joinPathSlice(targetPath)
	if existing, exists := lookupRawPath(r.outRaw, targetPath); exists {
		current := r.priorities[targetKey]
		if !incoming.beats(current) {
			r.pushInactive(targetPath, value, valPos)
			return
		}
		r.demoteExisting(targetPath, targetKey, existing)
	}
	parent := ensureParentMap(r.outRaw, targetPath[:len(targetPath)-1])
	parent[targetPath[len(targetPath)-1]] = value
	copyRemappedPositions(r.outPos, valPos, "", targetKey)
	if basePos, ok := valPos[""]; ok {
		r.outPos[targetKey] = basePos
	}
	r.fillAncestorPositions(targetPath, rawPath)
	r.priorities[targetKey] = incoming
}

func (r *envResolver) demoteExisting(targetPath []string, targetKey string, existing any) {
	oldPos := extractPositions(r.outPos, targetKey, targetKey)
	r.inactive = append(r.inactive, inactiveBranch{
		logicalPath: slices.Clone(targetPath),
		value:       existing,
		positions:   oldPos,
		source:      r.source,
	})
	removePositions(r.outPos, targetKey)
	deleteRawPath(r.outRaw, targetPath)
}

func (r *envResolver) pushInactive(logicalPath []string, value any, valPos sourcePositions) {
	targetKey := joinPathSlice(logicalPath)
	pos := extractPositions(valPos, "", targetKey)
	if basePos, ok := valPos[""]; ok && targetKey != "" {
		pos[targetKey] = basePos
	}
	r.inactive = append(r.inactive, inactiveBranch{
		logicalPath: slices.Clone(logicalPath),
		value:       value,
		positions:   pos,
		source:      r.source,
	})
}

func (r *envResolver) collectInactiveTable(table map[string]any, rawPrefix string, logicalPath []string) {
	preserveEmpty := len(logicalPath) > 0 && r.explicitTables[rawPrefix]
	if branch, ok := r.unwrapInactiveTable(table, rawPrefix, logicalPath, preserveEmpty); ok {
		r.inactive = append(r.inactive, branch)
	}
}

func (r *envResolver) unwrapInactiveTable(table map[string]any, rawPrefix string, logicalPath []string, preserveEmpty bool) (inactiveBranch, bool) {
	clean := make(map[string]any)
	cleanPos := make(sourcePositions)
	targetKey := joinPathSlice(logicalPath)
	if pos, ok := r.positions[rawPrefix]; ok && targetKey != "" {
		cleanPos[targetKey] = pos
	}
	for _, key := range slices.Sorted(maps.Keys(table)) {
		rawPath := joinPath(rawPrefix, key)
		value := table[key]
		baseKey, isTableCond, _, errMsg := parseEnvKey(key)
		if errMsg != "" {
			r.reportKeyError(rawPath, errMsg)
			continue
		}
		if isTableCond {
			subTable, ok := value.(map[string]any)
			if !ok {
				r.reportValueError(rawPath, fmt.Sprintf("env condition %q must be a TOML table", key))
				continue
			}
			r.collectInactiveTable(subTable, rawPath, logicalPath)
			continue
		}
		childPath := appendPath(logicalPath, baseKey)
		if _, exists := clean[baseKey]; exists {
			r.collectInactiveValue(value, rawPath, childPath)
			continue
		}
		if subTable, ok := value.(map[string]any); ok {
			if subClean, ok := r.unwrapInactiveTable(subTable, rawPath, childPath, r.explicitTables[rawPath]); ok {
				clean[baseKey] = subClean.value
				maps.Copy(cleanPos, subClean.positions)
			}
			continue
		}
		clean[baseKey] = value
		copyRemappedPositions(cleanPos, r.positions, rawPath, joinPathSlice(childPath))
	}
	if len(clean) == 0 && !preserveEmpty {
		return inactiveBranch{}, false
	}
	return inactiveBranch{
		logicalPath: slices.Clone(logicalPath),
		value:       clean,
		positions:   cleanPos,
		source:      r.source,
	}, true
}

func (r *envResolver) collectInactiveValue(value any, rawPath string, logicalPath []string) {
	if subTable, ok := value.(map[string]any); ok {
		r.collectInactiveTable(subTable, rawPath, logicalPath)
		return
	}
	targetKey := joinPathSlice(logicalPath)
	r.inactive = append(r.inactive, inactiveBranch{
		logicalPath: slices.Clone(logicalPath),
		value:       value,
		positions:   extractPositions(r.positions, rawPath, targetKey),
		source:      r.source,
	})
}

func (r *envResolver) reportKeyError(path, message string) {
	r.addError(path, r.positions[path].key, message)
}

func (r *envResolver) reportValueError(path, message string) {
	sp := r.positions[path].value
	if sp.source == nil {
		sp = r.positions[path].key
	}
	r.addError(path, sp, message)
}

func (r *envResolver) addError(path string, sp span, message string) {
	at := diag.Location{Path: r.source.path, Line: 1, Column: 1, Text: lineText(r.source.sourceLines(), 1)}
	if sp.source != nil {
		at = sp.source.location(sp.offset, sp.length)
	}
	r.issues = append(r.issues, diag.NewFieldError(at, path, message))
}

func appendPath(base []string, elem string) []string {
	next := make([]string, len(base)+1)
	copy(next, base)
	next[len(base)] = elem
	return next
}

func lookupRawPath(root map[string]any, path []string) (any, bool) {
	var current any = root
	for _, seg := range path {
		m, ok := current.(map[string]any)
		if !ok {
			return nil, false
		}
		val, exists := m[seg]
		if !exists {
			return nil, false
		}
		current = val
	}
	return current, true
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

type symbolCollector struct {
	layers            map[string]bool
	actions           map[string]map[string]bool
	hasSkippedInclude bool
}

func collectKnownSymbols(raw map[string]any, inactive []inactiveBranch) (map[string]bool, map[string]map[string]bool, bool) {
	c := symbolCollector{
		layers:  make(map[string]bool),
		actions: make(map[string]map[string]bool),
	}
	c.inspectRoot(raw, false)
	for _, branch := range inactive {
		c.inspectBranch(branch)
	}
	return c.layers, c.actions, c.hasSkippedInclude
}

func (c *symbolCollector) addActionTable(section string, table map[string]any) {
	if c.actions[section] == nil {
		c.actions[section] = make(map[string]bool, len(table))
	}
	for name := range table {
		c.actions[section][name] = true
	}
}

func (c *symbolCollector) addActionName(section, name string) {
	if c.actions[section] == nil {
		c.actions[section] = make(map[string]bool)
	}
	c.actions[section][name] = true
}

func (c *symbolCollector) inspectRoot(root map[string]any, checkInclude bool) {
	for name, val := range root {
		if checkInclude && name == includeField && isIncludeValue(val) {
			c.hasSkippedInclude = true
			continue
		}
		c.inspectSection(name, val)
	}
}

func (c *symbolCollector) inspectSection(name string, val any) {
	table, ok := val.(map[string]any)
	if !ok {
		return
	}
	if !isReservedSection(name) {
		c.layers[name] = true
	}
	if name == metaSection || name == srcSection {
		return
	}
	if actions, ok := table[actionsField].(map[string]any); ok {
		c.addActionTable(name, actions)
	}
}

func (c *symbolCollector) inspectBranch(branch inactiveBranch) {
	switch len(branch.logicalPath) {
	case 0:
		if root, ok := branch.value.(map[string]any); ok {
			c.inspectRoot(root, true)
		}
	case 1:
		name := branch.logicalPath[0]
		if name == includeField && isIncludeValue(branch.value) {
			c.hasSkippedInclude = true
			return
		}
		c.inspectSection(name, branch.value)
	case 2:
		sec, field := branch.logicalPath[0], branch.logicalPath[1]
		if !isReservedSection(sec) {
			c.layers[sec] = true
		}
		if field == actionsField && sec != metaSection && sec != srcSection {
			if actions, ok := branch.value.(map[string]any); ok {
				c.addActionTable(sec, actions)
			}
		}
	case 3:
		sec, field, actionName := branch.logicalPath[0], branch.logicalPath[1], branch.logicalPath[2]
		if !isReservedSection(sec) {
			c.layers[sec] = true
		}
		if field == actionsField && sec != metaSection && sec != srcSection {
			c.addActionName(sec, actionName)
		}
	}
}

func isIncludeValue(val any) bool {
	switch val.(type) {
	case string, []any:
		return true
	default:
		return false
	}
}

func (p *validator) validateInactive(branch inactiveBranch, activeGlobal config.Actions) {
	savedPos := p.positions
	savedSource := p.rootSource
	savedScope := p.scope
	savedLayers := p.layers
	savedInactive := p.inactive
	savedPartialTap := p.partialTapOptions
	savedSection := p.currentSection
	savedCost := p.referenceCost

	p.positions = branch.positions
	p.rootSource = branch.source
	p.inactive = true
	p.layers = p.allLayers
	p.referenceCost = 0
	defer func() {
		p.positions = savedPos
		p.rootSource = savedSource
		p.scope = savedScope
		p.layers = savedLayers
		p.inactive = savedInactive
		p.partialTapOptions = savedPartialTap
		p.currentSection = savedSection
		p.referenceCost = savedCost
	}()

	switch len(branch.logicalPath) {
	case 0:
		p.validateInactiveRoot(branch.value, activeGlobal)
	case 1:
		p.validateInactiveSection(branch.logicalPath[0], branch.value, activeGlobal)
	case 2:
		p.validateInactiveSectionField(branch.logicalPath[0], branch.logicalPath[1], branch.value, activeGlobal)
	case 3:
		p.validateInactiveSubEntry(branch.logicalPath[0], branch.logicalPath[1], branch.logicalPath[2], branch.value, activeGlobal)
	default:
		p.validateInactiveDeep(branch.logicalPath, branch.value, activeGlobal)
	}
}

func (p *validator) validateInactiveRoot(value any, activeGlobal config.Actions) {
	root, ok := value.(map[string]any)
	if !ok {
		return
	}
	for _, name := range slices.Sorted(maps.Keys(root)) {
		p.validateInactiveSection(name, root[name], activeGlobal)
	}
}

func (p *validator) validateInactiveSection(name string, value any, activeGlobal config.Actions) {
	path := joinPath("", name)
	switch name {
	case includeField:
		if _, isLayer := value.(map[string]any); !isLayer {
			p.validateInactiveInclude(value, path)
			return
		}
	case metaSection:
		if table := p.table(value, path, false, defaultField); table != nil {
			if rawName, exists := table[defaultField]; exists {
				p.validateDefaultLayerValue(rawName)
			}
		}
		return
	case srcSection:
		if table := p.table(value, path, false, defField); table != nil {
			if defVal, exists := table[defField]; exists {
				p.parseSourceDef(defVal)
			}
		}
		return
	}
	p.currentSection = name
	var globalForLayer config.Actions
	if name != globalSection {
		globalForLayer = activeGlobal
	}
	if table := p.table(value, path, true, layerFields...); table != nil {
		p.parseLayer(table, path, globalForLayer)
	}
}

func (p *validator) validateInactiveSectionField(section, field string, value any, activeGlobal config.Actions) {
	secPath := joinPath("", section)
	fieldPath := joinPath(secPath, field)
	switch section {
	case metaSection:
		if field != defaultField {
			p.reportf(fieldPath, "unsupported [%s] field %q", secPath, field)
			return
		}
		p.validateDefaultLayerValue(value)
	case srcSection:
		if field != defField {
			p.reportf(fieldPath, "unsupported [%s] field %q", secPath, field)
			return
		}
		p.parseSourceDef(value)
	default:
		if !slices.Contains(layerFields, field) && !isShiftingDefinitionField(field) {
			p.reportf(fieldPath, "unsupported [%s] field %q", secPath, field)
			return
		}
		p.currentSection = section
		var globalForLayer config.Actions
		if section != globalSection {
			globalForLayer = activeGlobal
		}
		p.scope = config.NewActionScope(nil, globalForLayer)
		p.validateLayerField(field, fieldPath, value, globalForLayer)
	}
}

func (p *validator) validateLayerField(field, fieldPath string, value any, globalForLayer config.Actions) {
	switch field {
	case actionsField:
		p.parseActions(value, fieldPath, globalForLayer)
	case defField:
		if value != nil {
			p.layerDefinition(value, fieldPath)
		}
	case remapsField:
		p.remaps(value, fieldPath)
	case tapsField:
		p.taps(value, fieldPath)
	case tapDanceLabel:
		p.tapDances(value, fieldPath, nil)
	default:
		p.validateSingleShiftedDef(field, fieldPath, value)
	}
}

func (p *validator) validateSingleShiftedDef(field, entry string, value any) {
	if _, err := keys.ParseShift(field[4:]); err != nil {
		if errors.Is(err, keys.ErrDuplicateModifier) {
			p.reportf(entry, "duplicate modifier in shifting definition key %q", field)
		} else {
			p.reportf(entry, "unsupported shifting definition key %q", field)
		}
		return
	}
	p.layerDefinition(value, entry)
}

func (p *validator) validateInactiveSubEntry(section, field, entryKey string, value any, activeGlobal config.Actions) {
	secPath := joinPath("", section)
	fieldPath := joinPath(secPath, field)
	entryPath := joinPath(fieldPath, entryKey)
	if section == metaSection || section == srcSection {
		p.reportf(fieldPath, "unsupported [%s] field %q", secPath, field)
		return
	}
	p.currentSection = section
	var globalForLayer config.Actions
	if section != globalSection {
		globalForLayer = activeGlobal
	}
	p.scope = config.NewActionScope(nil, globalForLayer)
	switch field {
	case actionsField:
		raw := p.parseRawAction(value, entryPath, entryKey)
		if !raw.invalid {
			p.resolveRawActions(map[string]rawAction{entryKey: raw}, globalForLayer, fieldPath)
		}
	case remapsField:
		p.remaps(map[string]any{entryKey: value}, fieldPath)
	case tapsField:
		p.taps(map[string]any{entryKey: value}, fieldPath)
	case tapDanceLabel:
		p.tapDances(map[string]any{entryKey: value}, fieldPath, nil)
	default:
		p.reportf(fieldPath, "unsupported [%s] field %q", secPath, field)
	}
}

func (p *validator) validateInactiveDeep(logicalPath []string, value any, activeGlobal config.Actions) {
	section, field, entryKey := logicalPath[0], logicalPath[1], logicalPath[2]
	secPath := joinPath("", section)
	fieldPath := joinPath(secPath, field)
	if section == metaSection || section == srcSection {
		p.reportf(fieldPath, "unsupported [%s] field %q", secPath, field)
		return
	}
	p.currentSection = section
	var globalForLayer config.Actions
	if section != globalSection {
		globalForLayer = activeGlobal
	}
	p.scope = config.NewActionScope(nil, globalForLayer)
	if len(logicalPath) == 4 && (field == tapsField || field == tapDanceLabel) {
		optKey := logicalPath[3]
		if optKey == tapOptionTo || optKey == tapOptionTimeout {
			p.partialTapOptions = true
			nested := map[string]any{entryKey: map[string]any{optKey: value}}
			if field == tapsField {
				p.taps(nested, fieldPath)
			} else {
				p.tapDances(nested, fieldPath, nil)
			}
			return
		}
	}
	wrapped := wrapPathMap(logicalPath[3:], value)
	switch field {
	case actionsField, remapsField, tapsField, tapDanceLabel:
		p.validateInactiveSubEntry(section, field, entryKey, wrapped, activeGlobal)
	default:
		p.reportf(fieldPath, "unsupported [%s] field %q", secPath, field)
	}
}

func wrapPathMap(rest []string, value any) any {
	current := value
	for _, seg := range slices.Backward(rest) {
		current = map[string]any{seg: current}
	}
	return current
}

func (p *validator) validateInactiveInclude(value any, path string) {
	switch v := value.(type) {
	case string:
		if v == "" {
			p.reportValuef(path, "include path must be a non-empty string")
		}
	case []any:
		for index, entry := range v {
			name, valid := entry.(string)
			if !valid || name == "" {
				p.reportValuef(indexPath(path, index), "include path must be a non-empty string")
			}
		}
	default:
		p.reportValuef(path, "include must be a string or an array of strings")
	}
}
