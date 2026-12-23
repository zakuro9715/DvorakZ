package parser

import (
	"fmt"
	"maps"
	"slices"

	"github.com/zakuro9715/DvorakZ/config"
)

type inactiveBranch struct {
	logicalPath       []string
	value             any
	positions         sourcePositions
	source            *configSource
	actionPath        string
	partialTapOptions bool
}

type inactiveActionCtx struct {
	logicalPath []string
	actionPath  string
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

func (r *envResolver) arrayActionCtx(relPath []string) inactiveActionCtx {
	return inactiveActionCtx{logicalPath: r.baseLogical, actionPath: r.actionPath, relPath: relPath}
}

func (r *envResolver) emitInactiveAction(ctx inactiveActionCtx, value any, valPos sourcePositions) {
	pos := make(sourcePositions, len(ctx.positions)+len(valPos))
	maps.Copy(pos, valPos)
	maps.Copy(pos, ctx.positions)
	r.inactive = append(r.inactive, inactiveBranch{
		logicalPath: slices.Clone(ctx.logicalPath),
		value:       wrapPathMap(ctx.relPath, value),
		positions:   pos,
		source:      r.source,
		actionPath:  ctx.actionPath,
	})
}

func (r *envResolver) emitInactive(relPath []string, value any, valPos sourcePositions) {
	logicalPath := r.fullLogical(relPath)
	if r.actionPath != "" {
		ctx := r.arrayActionCtx(relPath)
		r.emitInactiveAction(ctx, value, extractPositions(valPos, "", ctx.posPrefix(logicalPath)))
		return
	}
	r.inactive = append(r.inactive, inactiveBranch{
		logicalPath: slices.Clone(logicalPath),
		value:       value,
		positions:   extractPositions(valPos, "", joinPathSlice(logicalPath)),
		source:      r.source,
	})
}

func (r *envResolver) collectInactiveSubTable(subTable map[string]any, rawPath string, relPath []string) {
	full := r.fullLogical(relPath)
	if r.actionPath == "" {
		r.collectInactiveTable(subTable, rawPath, full, isTapEntryPath(full))
		return
	}
	r.collectInactiveActionTable(subTable, rawPath, full, r.arrayActionCtx(relPath), false)
}

func (r *envResolver) collectInactiveActionTable(table map[string]any, rawPath string, logicalPath []string, ctx inactiveActionCtx, preserveEmpty bool) {
	if branch, ok := r.unwrapInactiveTableAt(table, rawPath, logicalPath, ctx, preserveEmpty); ok {
		r.emitInactiveAction(ctx, branch.value, branch.positions)
	}
}

func (r *envResolver) collectInactiveEntry(value any, rawPath string, relPath []string) {
	full := r.fullLogical(relPath)
	if r.actionPath == "" {
		r.collectInactiveValue(value, rawPath, full)
		return
	}
	if subTable, ok := value.(map[string]any); ok {
		ctx := r.arrayActionCtx(relPath)
		ctx.positions = sourcePositions{ctx.posPrefix(full): r.positions[rawPath]}
		r.collectInactiveActionTable(subTable, rawPath, full, ctx, r.explicitTables[rawPath])
		return
	}
	r.emitInactive(relPath, value, extractPositions(r.positions, rawPath, ""))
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
		r.collectInactiveActionTable(subTable, rawPath, logicalPath, ctx, false)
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
		if subTable, ok := value.(map[string]any); ok {
			r.collectInactiveActionTable(subTable, rawPath, childPath, childCtx, len(subTable) == 0)
			return
		}
		r.emitInactiveAction(childCtx, value, extractPositions(r.positions, rawPath, childPosPrefix))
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
			ctx := inactiveActionCtx{logicalPath: logicalPath, actionPath: elemPosPrefix}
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
	for name := range table {
		c.addActionName(section, name)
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
	if branch.actionPath != "" {
		return
	}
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
	default:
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

func isPartialTapOptionPath(logicalPath []string) bool {
	return len(logicalPath) == 4 &&
		logicalPath[0] != metaSection && logicalPath[0] != srcSection &&
		(logicalPath[1] == tapsField || logicalPath[1] == tapDanceLabel) &&
		(logicalPath[3] == tapOptionTo || logicalPath[3] == tapOptionTimeout)
}

func wrapPathMap(rest []string, value any) any {
	current := value
	for _, seg := range slices.Backward(rest) {
		current = map[string]any{seg: current}
	}
	return current
}

func (p *validator) validateInactive(branch inactiveBranch) {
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
	p.scope = config.ActionScope{}
	p.inactive = true
	p.partialTapOptions = branch.partialTapOptions || isPartialTapOptionPath(branch.logicalPath)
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

	if branch.actionPath != "" {
		p.validateInactiveArrayAction(branch)
		return
	}
	p.validateInactiveRoot(wrapPathMap(branch.logicalPath, branch.value))
}

func arrayActionName(targetPath []string, elemActionPath string) string {
	if len(targetPath) >= 3 {
		return targetPath[2]
	}
	return elemActionPath
}

func (p *validator) validateInactiveArrayAction(branch inactiveBranch) {
	if len(branch.logicalPath) < 2 {
		return
	}
	section, field := branch.logicalPath[0], branch.logicalPath[1]
	if section == metaSection || section == srcSection {
		return
	}
	if !slices.Contains(layerFields, field) && !isShiftingDefinitionField(field) {
		return
	}
	p.currentSection = section
	p.scope = config.ActionScope{}
	if table, ok := branch.value.(map[string]any); ok {
		p.parseActionTable(table, branch.actionPath, arrayActionName(branch.logicalPath, branch.actionPath))
	}
}

func (p *validator) validateInactiveRoot(value any) {
	root, ok := value.(map[string]any)
	if !ok {
		return
	}
	for _, name := range slices.Sorted(maps.Keys(root)) {
		p.validateInactiveSection(name, root[name])
	}
}

func (p *validator) validateInactiveSection(name string, value any) {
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
	p.scope = config.ActionScope{}
	if table := p.table(value, path, true, layerFields...); table != nil {
		p.parseLayer(table, path, nil)
	}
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
