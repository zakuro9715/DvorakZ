package parser

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode"

	"github.com/zakuro9715/DvorakZ/config/diag"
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

type inactiveBranch struct {
	logicalPath       []string
	value             any
	positions         sourcePositions
	source            *configSource
	actionPath        string
	actionName        string
	partialTapOptions bool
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
	baseLogical    []string
	actionPath     string
	actionName     string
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
	resolver.resolveMap(doc.raw, "", nil, 0)
	return document{
		raw:       resolver.outRaw,
		positions: resolver.outPos,
		source:    doc.source,
		inactive:  resolver.inactive,
		issues:    resolver.issues,
	}
}

func (r *envResolver) fullLogical(relPath []string) []string {
	if len(r.baseLogical) == 0 {
		return relPath
	}
	return append(slices.Clone(r.baseLogical), relPath...)
}

func (r *envResolver) resolveMap(table map[string]any, rawPrefix string, relPath []string, condCount int) {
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
			r.handleTableCondition(subTable, rawPath, relPath, condCount, conds)
			continue
		}
		nextRel := appendPath(relPath, baseKey)
		if len(conds) > 0 && !matchAllEnv(conds, r.lookup) {
			r.collectInactiveEntry(value, rawPath, nextRel)
			continue
		}
		r.applyEntry(value, rawPath, nextRel, condCount+len(conds))
	}
}

func (r *envResolver) handleTableCondition(subTable map[string]any, rawPath string, relPath []string, condCount int, conds []envCondition) {
	if !matchAllEnv(conds, r.lookup) {
		r.collectInactiveSubTable(subTable, rawPath, relPath)
		return
	}
	if len(r.baseLogical) == 0 && r.explicitTables[rawPath] && len(relPath) > 0 && len(relPath) <= 2 {
		r.ensureActiveTable(relPath, rawPath)
	}
	r.resolveMap(subTable, rawPath, relPath, condCount+len(conds))
}

func (r *envResolver) applyEntry(value any, rawPath string, relPath []string, condCount int) {
	if subTable, isMap := value.(map[string]any); isMap && r.applyMapEntry(subTable, rawPath, relPath, condCount) {
		return
	}
	resolvedVal, valPos := r.resolveValue(value, rawPath, relPath, condCount)
	r.assignLeaf(relPath, rawPath, resolvedVal, valPos, envPriority{
		condCount: condCount,
		offset:    positionOffset(r.positions, rawPath),
	})
}

func (r *envResolver) applyMapEntry(subTable map[string]any, rawPath string, relPath []string, condCount int) bool {
	if len(r.baseLogical) > 0 || len(relPath) > 2 {
		return false
	}
	if !r.canMergeTableAt(relPath, condCount, rawPath) {
		r.collectInactiveSubTable(subTable, rawPath, relPath)
		return true
	}
	if r.explicitTables[rawPath] {
		r.ensureActiveTable(relPath, rawPath)
	}
	r.resolveMap(subTable, rawPath, relPath, condCount)
	return true
}

func (r *envResolver) resolveValue(value any, rawPath string, relPath []string, condCount int) (any, sourcePositions) {
	if subTable, ok := value.(map[string]any); ok {
		full := r.fullLogical(relPath)
		subActionPath := ""
		if r.actionPath != "" {
			subActionPath = joinRelActionPath(r.actionPath, relPath)
		}
		return r.resolveSubTable(subTable, rawPath, full, subActionPath, condCount)
	}
	if items, ok := value.([]any); ok {
		full := r.fullLogical(relPath)
		return r.resolveArray(items, rawPath, full, joinPathSlice(full), condCount)
	}
	return value, extractPositions(r.positions, rawPath, "")
}

func (r *envResolver) resolveArray(items []any, rawPrefix string, targetPath []string, baseActionPath string, condCount int) ([]any, sourcePositions) {
	out := make([]any, len(items))
	outPos := make(sourcePositions)
	if pos, ok := r.positions[rawPrefix]; ok {
		outPos[""] = pos
	}
	for i, elem := range items {
		elemRaw := indexPath(rawPrefix, i)
		elemRel := indexPath("", i)
		elemActionPath := indexPath(baseActionPath, i)
		switch v := elem.(type) {
		case map[string]any:
			resolvedMap, elemPos := r.resolveSubTable(v, elemRaw, targetPath, elemActionPath, condCount)
			out[i] = resolvedMap
			copyRemappedPositions(outPos, elemPos, "", elemRel)
		case []any:
			resolvedArr, subPos := r.resolveArray(v, elemRaw, targetPath, elemActionPath, condCount)
			out[i] = resolvedArr
			copyRemappedPositions(outPos, subPos, "", elemRel)
		default:
			out[i] = elem
			copyRemappedPositions(outPos, r.positions, elemRaw, elemRel)
		}
	}
	return out, outPos
}

func arrayActionName(targetPath []string, elemActionPath string) string {
	if len(targetPath) >= 3 {
		return targetPath[2]
	}
	return elemActionPath
}

func (r *envResolver) resolveSubTable(table map[string]any, rawPrefix string, baseLogical []string, actionPath string, condCount int) (map[string]any, sourcePositions) {
	sub := envResolver{
		lookup:         r.lookup,
		positions:      r.positions,
		explicitTables: r.explicitTables,
		source:         r.source,
		outRaw:         make(map[string]any),
		outPos:         make(sourcePositions),
		priorities:     make(map[string]envPriority),
		baseLogical:    baseLogical,
		actionPath:     actionPath,
	}
	if actionPath != "" {
		sub.actionName = arrayActionName(baseLogical, actionPath)
	}
	if pos, ok := r.positions[rawPrefix]; ok {
		sub.outPos[""] = pos
	}
	sub.resolveMap(table, rawPrefix, nil, condCount)
	r.issues = append(r.issues, sub.issues...)
	r.inactive = append(r.inactive, sub.inactive...)
	return sub.outRaw, sub.outPos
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

func joinRelActionPath(base string, rel []string) string {
	path := base
	for _, seg := range rel {
		path = joinPath(path, seg)
	}
	return path
}

type inactiveActionCtx struct {
	logicalPath []string
	actionPath  string
	actionName  string
	relPath     []string
	positions   sourcePositions
}

func (c inactiveActionCtx) posPrefix(logicalPath []string) string {
	if c.actionPath != "" {
		return joinRelActionPath(c.actionPath, c.relPath)
	}
	return joinPathSlice(logicalPath)
}

func (c inactiveActionCtx) descend(seg, posPath string, pos sourcePosition) inactiveActionCtx {
	if c.actionPath == "" {
		return c
	}
	nextPos := make(sourcePositions, len(c.positions)+1)
	maps.Copy(nextPos, c.positions)
	nextPos[posPath] = pos
	c.relPath = appendPath(c.relPath, seg)
	c.positions = nextPos
	return c
}

func (r *envResolver) emitInactiveAction(ctx inactiveActionCtx, rel []string, value any, valPos sourcePositions) {
	pos := make(sourcePositions, len(ctx.positions)+len(valPos))
	maps.Copy(pos, valPos)
	maps.Copy(pos, ctx.positions)
	r.inactive = append(r.inactive, inactiveBranch{
		logicalPath: slices.Clone(ctx.logicalPath),
		value:       wrapPathMap(rel, value),
		positions:   pos,
		source:      r.source,
		actionPath:  ctx.actionPath,
		actionName:  ctx.actionName,
	})
}

func (r *envResolver) collectInactiveSubTable(subTable map[string]any, rawPath string, relPath []string) {
	full := r.fullLogical(relPath)
	if r.actionPath == "" {
		r.collectInactiveTable(subTable, rawPath, full, isTapEntryPath(full))
		return
	}
	ctx := inactiveActionCtx{
		logicalPath: r.baseLogical,
		actionPath:  r.actionPath,
		actionName:  r.actionName,
		relPath:     relPath,
	}
	if branch, ok := r.unwrapInactiveTableAt(subTable, rawPath, full, ctx, false); ok {
		r.emitInactiveAction(ctx, ctx.relPath, branch.value, branch.positions)
	}
}

func (r *envResolver) collectInactiveEntry(value any, rawPath string, relPath []string) {
	full := r.fullLogical(relPath)
	if r.actionPath == "" {
		r.collectInactiveValue(value, rawPath, full)
		return
	}
	if subTable, ok := value.(map[string]any); ok {
		prefix := joinRelActionPath(r.actionPath, relPath)
		ctx := inactiveActionCtx{
			logicalPath: r.baseLogical,
			actionPath:  r.actionPath,
			actionName:  r.actionName,
			relPath:     relPath,
			positions:   sourcePositions{prefix: r.positions[rawPath]},
		}
		if branch, ok := r.unwrapInactiveTableAt(subTable, rawPath, full, ctx, r.explicitTables[rawPath]); ok {
			r.emitInactiveAction(ctx, ctx.relPath, branch.value, branch.positions)
		}
		return
	}
	r.emitInactive(relPath, value, extractPositions(r.positions, rawPath, ""))
}

func (r *envResolver) assignLeaf(relPath []string, rawPath string, value any, valPos sourcePositions, incoming envPriority) {
	relKey := joinPathSlice(relPath)
	if existing, exists := lookupRawPath(r.outRaw, relPath); exists {
		if !incoming.beats(r.priorities[relKey]) {
			r.emitInactive(relPath, value, valPos)
			return
		}
		r.demoteExisting(relPath, relKey, existing)
	}
	parent := ensureParentMap(r.outRaw, relPath[:len(relPath)-1])
	parent[relPath[len(relPath)-1]] = value
	copyRemappedPositions(r.outPos, valPos, "", relKey)
	if len(r.baseLogical) == 0 {
		r.fillAncestorPositions(relPath, rawPath)
	}
	r.priorities[relKey] = incoming
}

func (r *envResolver) demoteExisting(relPath []string, relKey string, existing any) {
	r.emitInactive(relPath, existing, extractPositions(r.outPos, relKey, ""))
	removePositions(r.outPos, relKey)
	deleteRawPath(r.outRaw, relPath)
}

func (r *envResolver) emitInactive(relPath []string, value any, valPos sourcePositions) {
	if r.actionPath != "" {
		prefix := joinRelActionPath(r.actionPath, relPath)
		r.inactive = append(r.inactive, inactiveBranch{
			logicalPath: slices.Clone(r.baseLogical),
			value:       wrapPathMap(relPath, value),
			positions:   extractPositions(valPos, "", prefix),
			source:      r.source,
			actionPath:  r.actionPath,
			actionName:  r.actionName,
		})
		return
	}
	logicalPath := r.fullLogical(relPath)
	r.inactive = append(r.inactive, inactiveBranch{
		logicalPath: slices.Clone(logicalPath),
		value:       value,
		positions:   extractPositions(valPos, "", joinPathSlice(logicalPath)),
		source:      r.source,
	})
}

func isTapEntryPath(logicalPath []string) bool {
	return len(logicalPath) == 3 &&
		logicalPath[0] != metaSection && logicalPath[0] != srcSection &&
		(logicalPath[1] == tapsField || logicalPath[1] == tapDanceLabel)
}

func (r *envResolver) collectInactiveTable(table map[string]any, rawPrefix string, logicalPath []string, partialTap bool) {
	preserveEmpty := len(logicalPath) > 0 && r.explicitTables[rawPrefix]
	if branch, ok := r.unwrapInactiveTableAt(table, rawPrefix, logicalPath, inactiveActionCtx{}, preserveEmpty); ok {
		branch.partialTapOptions = branch.partialTapOptions || partialTap
		r.inactive = append(r.inactive, branch)
	}
}

func tableDefinesKey(table map[string]any, target string) bool {
	for key, value := range table {
		baseKey, isTableCond, _, _ := parseEnvKey(key)
		if isTableCond {
			if sub, ok := value.(map[string]any); ok && tableDefinesKey(sub, target) {
				return true
			}
			continue
		}
		if baseKey == target {
			return true
		}
	}
	return false
}

func (r *envResolver) unwrapInactiveTableCond(key string, value any, rawPath string, logicalPath []string, ctx inactiveActionCtx) bool {
	subTable, ok := value.(map[string]any)
	if !ok {
		r.reportValueError(rawPath, fmt.Sprintf("env condition %q must be a TOML table", key))
		return false
	}
	if ctx.actionPath != "" {
		if sub, ok := r.unwrapInactiveTableAt(subTable, rawPath, logicalPath, ctx, false); ok {
			r.emitInactiveAction(ctx, ctx.relPath, sub.value, sub.positions)
		}
		return false
	}
	r.collectInactiveTable(subTable, rawPath, logicalPath, isTapEntryPath(logicalPath))
	return isTapEntryPath(logicalPath) && tableDefinesKey(subTable, tapOptionTo)
}

func (r *envResolver) unwrapInactiveTableAt(table map[string]any, rawPrefix string, logicalPath []string, ctx inactiveActionCtx, preserveEmpty bool) (inactiveBranch, bool) {
	posPrefix := ctx.posPrefix(logicalPath)
	clean := make(map[string]any)
	cleanPos := make(sourcePositions)
	if pos, ok := r.positions[rawPrefix]; ok && posPrefix != "" {
		cleanPos[posPrefix] = pos
	}
	hasCondTo := false
	for _, key := range slices.Sorted(maps.Keys(table)) {
		rawPath := joinPath(rawPrefix, key)
		value := table[key]
		baseKey, isTableCond, conds, errMsg := parseEnvKey(key)
		if errMsg != "" {
			r.reportKeyError(rawPath, errMsg)
			continue
		}
		if isTableCond {
			if r.unwrapInactiveTableCond(key, value, rawPath, logicalPath, ctx) {
				hasCondTo = true
			}
			continue
		}
		childPath := appendPath(logicalPath, baseKey)
		childPosPrefix := joinPath(posPrefix, baseKey)
		if _, exists := clean[baseKey]; exists || len(conds) > 0 {
			if len(conds) > 0 && baseKey == tapOptionTo {
				hasCondTo = true
			}
			r.collectDuplicateInactiveValue(value, rawPath, childPath, ctx, childPosPrefix, baseKey)
			continue
		}
		r.unwrapInactiveChild(clean, cleanPos, value, rawPath, childPath, ctx, childPosPrefix, baseKey)
	}
	if len(clean) == 0 && (!preserveEmpty || len(table) > 0) {
		return inactiveBranch{}, false
	}
	return inactiveBranch{
		logicalPath:       slices.Clone(logicalPath),
		value:             clean,
		positions:         cleanPos,
		source:            r.source,
		partialTapOptions: isTapEntryPath(logicalPath) && hasCondTo,
	}, true
}

func (r *envResolver) unwrapInactiveChild(
	clean map[string]any,
	cleanPos sourcePositions,
	value any,
	rawPath string,
	childPath []string,
	ctx inactiveActionCtx,
	childPosPrefix, baseKey string,
) {
	switch v := value.(type) {
	case map[string]any:
		childCtx := ctx.descend(baseKey, childPosPrefix, r.positions[rawPath])
		subClean, ok := r.unwrapInactiveTableAt(v, rawPath, childPath, childCtx, r.explicitTables[rawPath])
		if !ok {
			return
		}
		if subClean.partialTapOptions {
			r.inactive = append(r.inactive, subClean)
			return
		}
		clean[baseKey] = subClean.value
		maps.Copy(cleanPos, subClean.positions)
	case []any:
		cleanArr, arrPos := r.unwrapInactiveArray(v, rawPath, childPath, childPosPrefix)
		clean[baseKey] = cleanArr
		maps.Copy(cleanPos, arrPos)
	default:
		clean[baseKey] = value
		copyRemappedPositions(cleanPos, r.positions, rawPath, childPosPrefix)
	}
}

func (r *envResolver) collectDuplicateInactiveValue(value any, rawPath string, childPath []string, ctx inactiveActionCtx, childPosPrefix, baseKey string) {
	if ctx.actionPath != "" {
		childCtx := ctx.descend(baseKey, childPosPrefix, r.positions[rawPath])
		cleanVal := value
		valPos := extractPositions(r.positions, rawPath, childPosPrefix)
		if subTable, ok := value.(map[string]any); ok {
			sub, ok := r.unwrapInactiveTableAt(subTable, rawPath, childPath, childCtx, len(subTable) == 0)
			if !ok {
				return
			}
			cleanVal = sub.value
			valPos = sub.positions
		}
		r.emitInactiveAction(ctx, childCtx.relPath, cleanVal, valPos)
		return
	}
	r.collectInactiveValue(value, rawPath, childPath)
}

func (r *envResolver) unwrapInactiveArray(items []any, rawPrefix string, logicalPath []string, posPrefix string) ([]any, sourcePositions) {
	clean := make([]any, len(items))
	cleanPos := make(sourcePositions)
	if pos, ok := r.positions[rawPrefix]; ok {
		cleanPos[posPrefix] = pos
	}
	for i, elem := range items {
		elemRaw := indexPath(rawPrefix, i)
		elemPosPrefix := indexPath(posPrefix, i)
		if pos, ok := r.positions[elemRaw]; ok {
			cleanPos[elemPosPrefix] = pos
		}
		switch v := elem.(type) {
		case map[string]any:
			ctx := inactiveActionCtx{
				logicalPath: logicalPath,
				actionPath:  elemPosPrefix,
				actionName:  arrayActionName(logicalPath, elemPosPrefix),
			}
			subClean, ok := r.unwrapInactiveTableAt(v, elemRaw, logicalPath, ctx, len(v) == 0)
			if ok {
				clean[i] = subClean.value
				maps.Copy(cleanPos, subClean.positions)
			} else {
				clean[i] = "noop"
			}
		case []any:
			subArr, subPos := r.unwrapInactiveArray(v, elemRaw, logicalPath, elemPosPrefix)
			clean[i] = subArr
			maps.Copy(cleanPos, subPos)
		default:
			clean[i] = elem
			copyRemappedPositions(cleanPos, r.positions, elemRaw, elemPosPrefix)
		}
	}
	return clean, cleanPos
}

func (r *envResolver) collectInactiveValue(value any, rawPath string, logicalPath []string) {
	targetKey := joinPathSlice(logicalPath)
	switch v := value.(type) {
	case map[string]any:
		r.collectInactiveTable(v, rawPath, logicalPath, false)
	case []any:
		cleanArr, arrPos := r.unwrapInactiveArray(v, rawPath, logicalPath, targetKey)
		r.inactive = append(r.inactive, inactiveBranch{
			logicalPath: slices.Clone(logicalPath),
			value:       cleanArr,
			positions:   arrPos,
			source:      r.source,
		})
	default:
		r.inactive = append(r.inactive, inactiveBranch{
			logicalPath: slices.Clone(logicalPath),
			value:       value,
			positions:   extractPositions(r.positions, rawPath, targetKey),
			source:      r.source,
		})
	}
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
