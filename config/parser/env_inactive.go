package parser

import (
	"maps"
	"slices"
	"strings"

	"github.com/zakuro9715/DvorakZ/config"
)

type inactiveActionDef struct {
	value     any
	positions sourcePositions
	source    *configSource
}

type symbolCollector struct {
	layers            map[string]bool
	actions           map[string]map[string]int
	inactiveActions   map[string]map[string]inactiveActionDef
	hasSkippedInclude bool
}

func collectKnownSymbols(raw map[string]any, inactive []inactiveBranch) (map[string]bool, map[string]map[string]int, map[string]map[string]inactiveActionDef, bool) {
	c := symbolCollector{
		layers:          make(map[string]bool),
		actions:         make(map[string]map[string]int),
		inactiveActions: make(map[string]map[string]inactiveActionDef),
	}
	c.inspectRoot(raw, false, nil)
	for i := range inactive {
		c.inspectBranch(&inactive[i])
	}
	return c.layers, c.actions, c.inactiveActions, c.hasSkippedInclude
}

func (c *symbolCollector) addActionTable(section string, table map[string]any, branch *inactiveBranch) {
	for name, val := range table {
		c.addActionName(section, name, val, branch)
	}
}

func (c *symbolCollector) addActionName(section, name string, val any, branch *inactiveBranch) {
	if c.actions[section] == nil {
		c.actions[section] = make(map[string]int)
	}
	c.actions[section][name]++
	if branch != nil {
		if c.inactiveActions[section] == nil {
			c.inactiveActions[section] = make(map[string]inactiveActionDef)
		}
		c.inactiveActions[section][name] = inactiveActionDef{
			value:     val,
			positions: branch.positions,
			source:    branch.source,
		}
	}
}

func (c *symbolCollector) inspectRoot(root map[string]any, checkInclude bool, branch *inactiveBranch) {
	for name, val := range root {
		if checkInclude && name == includeField && isIncludeValue(val) {
			c.hasSkippedInclude = true
			continue
		}
		c.inspectSection(name, val, branch)
	}
}

func (c *symbolCollector) inspectSection(name string, val any, branch *inactiveBranch) {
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
		c.addActionTable(name, actions, branch)
	}
}

func (c *symbolCollector) inspectBranch(branch *inactiveBranch) {
	if branch.actionPath != "" {
		return
	}
	switch len(branch.logicalPath) {
	case 0:
		if root, ok := branch.value.(map[string]any); ok {
			c.inspectRoot(root, true, branch)
		}
	case 1:
		name := branch.logicalPath[0]
		if name == includeField && isIncludeValue(branch.value) {
			c.hasSkippedInclude = true
			return
		}
		c.inspectSection(name, branch.value, branch)
	case 2:
		sec, field := branch.logicalPath[0], branch.logicalPath[1]
		if !isReservedSection(sec) {
			c.layers[sec] = true
		}
		if field == actionsField && sec != metaSection && sec != srcSection {
			if actions, ok := branch.value.(map[string]any); ok {
				c.addActionTable(sec, actions, branch)
			}
		}
	default:
		sec, field, actionName := branch.logicalPath[0], branch.logicalPath[1], branch.logicalPath[2]
		if !isReservedSection(sec) {
			c.layers[sec] = true
		}
		if field == actionsField && sec != metaSection && sec != srcSection {
			if len(branch.logicalPath) == 3 {
				c.addActionName(sec, actionName, branch.value, branch)
			} else {
				c.addActionName(sec, actionName, nil, nil)
			}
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

func (p *validator) isUniqueAction(section, name string) bool {
	if section == globalSection {
		return p.allActions[globalSection][name] == 1
	}
	return p.allActions[section][name] == 1 && p.allActions[globalSection][name] == 0
}

func rawActionTable(raw map[string]any, section string) map[string]any {
	table, ok := raw[section].(map[string]any)
	if !ok {
		return nil
	}
	actions, _ := table[actionsField].(map[string]any)
	return actions
}

func actionRefs(entry any) []string {
	switch v := entry.(type) {
	case string:
		if ref, ok := strings.CutPrefix(v, "@"); ok {
			return []string{ref}
		}
	case []any:
		var refs []string
		for _, elem := range v {
			if s, ok := elem.(string); ok {
				if ref, ok := strings.CutPrefix(s, "@"); ok {
					refs = append(refs, ref)
				}
			}
		}
		return refs
	}
	return nil
}

func (p *validator) stableActiveActions(
	section string,
	rawActions map[string]any,
	activeActions, globalUnique config.Actions,
) config.Actions {
	memo := make(map[string]bool, len(activeActions))
	var isStable func(string) bool
	isStable = func(name string) bool {
		if stable, seen := memo[name]; seen {
			return stable
		}
		if !p.isUniqueAction(section, name) {
			memo[name] = false
			return false
		}
		for _, ref := range actionRefs(rawActions[name]) {
			if _, inLocal := activeActions[ref]; inLocal {
				if !isStable(ref) {
					memo[name] = false
					return false
				}
				continue
			}
			if _, inGlobal := globalUnique[ref]; !inGlobal || p.allActions[section][ref] != 0 {
				memo[name] = false
				return false
			}
		}
		memo[name] = true
		return true
	}
	resolved := make(config.Actions, len(activeActions))
	for _, name := range slices.Sorted(maps.Keys(activeActions)) {
		if isStable(name) {
			resolved[name] = activeActions[name]
		}
	}
	return resolved
}

func (p *validator) resolveUniqueInactiveActions(raw map[string]any, loaded config.Config) {
	p.uniqueActions = make(map[string]config.Actions)
	p.validatedUniqueInactive = make(map[string]map[string]bool)
	if p.hasSkippedInclude {
		return
	}
	p.resolveSectionUniqueActions(globalSection, rawActionTable(raw, globalSection), loaded.Global.Actions, nil)
	for _, sec := range slices.Sorted(maps.Keys(p.allActions)) {
		if sec == globalSection {
			continue
		}
		p.resolveSectionUniqueActions(sec, rawActionTable(raw, sec), loaded.Layers[sec].Actions, p.uniqueActions[globalSection])
	}
}

func (p *validator) resolveSectionUniqueActions(section string, rawActions map[string]any, activeActions, globalUnique config.Actions) {
	resolved := p.stableActiveActions(section, rawActions, activeActions, globalUnique)
	if defs := p.inactiveActions[section]; len(defs) > 0 {
		p.resolveInactiveSectionUniqueActions(section, defs, resolved, globalUnique)
	}
	if len(resolved) > 0 {
		p.uniqueActions[section] = resolved
	}
}

func (p *validator) resolveInactiveSectionUniqueActions(
	section string,
	defs map[string]inactiveActionDef,
	resolved, globalUnique config.Actions,
) {
	savedPos := p.positions
	savedSource := p.rootSource
	savedScope := p.scope
	savedLayers := p.layers
	savedInactive := p.inactive
	savedSection := p.currentSection
	savedCost := p.referenceCost

	p.scope = config.ActionScope{}
	p.layers = p.allLayers
	p.inactive = true
	p.currentSection = section
	p.referenceCost = 0
	defer func() {
		p.positions = savedPos
		p.rootSource = savedSource
		p.scope = savedScope
		p.layers = savedLayers
		p.inactive = savedInactive
		p.currentSection = savedSection
		p.referenceCost = savedCost
	}()

	actionsPath := joinPathSlice([]string{section, actionsField})
	rawActions := make(map[string]rawAction, len(defs))
	mergedPos := make(sourcePositions)
	validated := make(map[string]bool, len(defs))
	for _, name := range slices.Sorted(maps.Keys(defs)) {
		if !p.isUniqueAction(section, name) {
			continue
		}
		def := defs[name]
		actionPath := joinPath(actionsPath, name)
		p.positions = def.positions
		p.rootSource = def.source
		rawActions[name] = p.parseRawAction(def.value, actionPath, name)
		copyRemappedPositions(mergedPos, def.positions, actionPath, actionPath)
		validated[name] = true
	}
	if len(rawActions) == 0 {
		return
	}
	fallback := make(config.Actions, len(resolved)+len(globalUnique))
	for name, act := range globalUnique {
		if p.allActions[section][name] == 0 {
			fallback[name] = act
		}
	}
	maps.Copy(fallback, resolved)
	p.positions = mergedPos
	p.validatedUniqueInactive[section] = validated
	maps.Copy(resolved, p.resolveRawActions(rawActions, fallback, actionsPath))
}

func (p *validator) inactiveFallbackActions(section string) config.Actions {
	fallback := make(config.Actions)
	if section != globalSection {
		for name, act := range p.uniqueActions[globalSection] {
			if p.allActions[section][name] == 0 {
				fallback[name] = act
			}
		}
	}
	maps.Copy(fallback, p.uniqueActions[section])
	return fallback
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
	savedSkipUnique := p.skipUniqueActions

	p.positions = branch.positions
	p.rootSource = branch.source
	p.scope = config.ActionScope{}
	p.inactive = true
	p.partialTapOptions = branch.partialTapOptions || isPartialTapOptionPath(branch.logicalPath)
	p.layers = p.allLayers
	p.referenceCost = 0
	p.skipUniqueActions = len(branch.logicalPath) <= 3
	defer func() {
		p.positions = savedPos
		p.rootSource = savedSource
		p.scope = savedScope
		p.layers = savedLayers
		p.inactive = savedInactive
		p.partialTapOptions = savedPartialTap
		p.currentSection = savedSection
		p.referenceCost = savedCost
		p.skipUniqueActions = savedSkipUnique
	}()

	if branch.actionPath != "" {
		p.validateInactiveArrayAction(branch)
		return
	}
	p.validateInactiveRoot(wrapPathMap(branch.logicalPath, branch.value))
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
		p.parseActionTable(table, branch.actionPath, branch.actionName)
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
		p.parseLayer(table, path, p.inactiveFallbackActions(name))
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
