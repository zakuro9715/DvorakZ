package parser

import (
	"regexp"
	"strings"

	"github.com/zakuro9715/DvorakZ/config"
)

var absoluteExePattern = regexp.MustCompile(`^(?:[A-Za-z]:\\|\\\\).*[^\\]$`)

func (p *validator) apps(value any, layers map[string]config.Layer) []config.App {
	if value == nil {
		return nil
	}
	entries, ok := value.([]any)
	if !ok {
		p.reportValuef(appSection, "app must be an array of tables")
		return nil
	}
	var apps []config.App
	seen := make(map[config.App]bool)
	for i, entry := range entries {
		path := indexPath(appSection, i)
		table := p.table(entry, path, false, "exe", "class", "title", "layer", "regex", "ignore-case")
		if table == nil {
			continue
		}
		app, ok := p.appConditions(table, path, seen)
		layer, layerOK := p.appLayer(table["layer"], path+".layer", layers)
		if ok && layerOK {
			app.Layer = layer
			apps = append(apps, app)
		}
	}
	return apps
}

func (p *validator) appConditions(table map[string]any, path string, seen map[config.App]bool) (config.App, bool) {
	if table["exe"] == nil && table["class"] == nil && table["title"] == nil {
		p.reportf(path, "%s requires exe, class, or title", path)
		return config.App{}, false
	}
	exe, exeOK := p.appCondition(table, path, "exe", config.Condition{IgnoreCase: true})
	class, classOK := p.appCondition(table, path, "class", config.Condition{IgnoreCase: true})
	title, titleOK := p.appCondition(table, path, "title", config.Condition{Regex: true})
	if exeOK && exe.Pattern != "" && !exe.Regex && !isExeNameOrPath(exe.Pattern) {
		p.reportContentf(path+".exe", "%s.exe must be a file name or an absolute path, got %q", path, exe.Pattern)
		exeOK = false
	}
	regexOK := p.appFlag(table["regex"], path+".regex")
	ignoreCaseOK := p.appFlag(table["ignore-case"], path+".ignore-case")
	if !exeOK || !classOK || !titleOK || !regexOK || !ignoreCaseOK {
		return config.App{}, false
	}
	app := config.App{Exe: exe, Class: class, Title: title}
	key := config.App{Exe: conditionKey(exe), Class: conditionKey(class), Title: conditionKey(title)}
	if !exe.Regex {
		key.Exe.Pattern = strings.ReplaceAll(key.Exe.Pattern, "/", `\`)
	}
	if seen[key] {
		p.reportf(path, "duplicate application condition")
		return config.App{}, false
	}
	seen[key] = true
	return app, true
}

// appCondition reads one condition. The flags of the entry override those of defaults.
func (p *validator) appCondition(table map[string]any, path, field string, defaults config.Condition) (config.Condition, bool) {
	value := table[field]
	if value == nil {
		return config.Condition{}, true
	}
	path = joinPath(path, field)
	condition := defaults
	condition.Pattern, _ = value.(string)
	if condition.Pattern == "" {
		p.reportContentf(path, "%s must be a non-empty string", path)
		return config.Condition{}, false
	}
	if regex, ok := table["regex"].(bool); ok {
		condition.Regex = regex
	}
	if ignoreCase, ok := table["ignore-case"].(bool); ok {
		condition.IgnoreCase = ignoreCase
	}
	if condition.Regex {
		if _, err := regexp.Compile(condition.Pattern); err != nil {
			p.reportContentf(path, "%s is not a valid regular expression: %v", path, err)
			return config.Condition{}, false
		}
	}
	return condition, true
}

func (p *validator) appFlag(value any, path string) bool {
	if _, ok := value.(bool); !ok && value != nil {
		p.reportValuef(path, "%s must be a boolean", path)
		return false
	}
	return true
}

// conditionKey returns the form used to find duplicates. Lowercasing a regular
// expression could change its meaning, so those are compared as written.
func conditionKey(condition config.Condition) config.Condition {
	if condition.IgnoreCase && !condition.Regex {
		condition.Pattern = strings.ToLower(condition.Pattern)
	}
	return condition
}

func (p *validator) appLayer(value any, path string, layers map[string]config.Layer) (string, bool) {
	name, _ := value.(string)
	if name == "" {
		p.reportContentf(path, "%s must be a non-empty string layer name", path)
		return "", false
	}
	if _, exists := layers[name]; !exists {
		p.reportContentf(path, "%s references undefined layer %q", path, name)
		return "", false
	}
	return name, true
}

// isExeNameOrPath follows Windows path rules on every platform, unlike filepath.IsAbs.
func isExeNameOrPath(exe string) bool {
	exe = strings.ReplaceAll(exe, "/", `\`)
	if !strings.ContainsAny(exe, `\:`) {
		return true
	}
	return absoluteExePattern.MatchString(exe)
}
