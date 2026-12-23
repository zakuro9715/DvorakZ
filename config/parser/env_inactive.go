package parser

import (
	"maps"
	"slices"

	"github.com/zakuro9715/DvorakZ/config"
)

type symbolCollector struct {
	layers            map[string]bool
	actions           map[string]map[string]int
	hasSkippedInclude bool
}

func collectKnownSymbols(raw map[string]any, inactive []inactiveBranch) (map[string]bool, map[string]map[string]int, bool) {
	c := symbolCollector{
		layers:  make(map[string]bool),
		actions: make(map[string]map[string]int),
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
		c.actions[section] = make(map[string]int)
	}
	c.actions[section][name]++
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

func (p *validator) validateInactiveArrayAction(branch inactiveBranch) {
	if len(branch.logicalPath) < 2 {
		return
	}
	section, field := branch.logicalPath[0], branch.logicalPath[1]
	if section == metaSection || section == srcSection || section == includeField {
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
