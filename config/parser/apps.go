package parser

import (
	"regexp"
	"strings"
	"unicode"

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
	seen := make(map[config.Conditions]bool)
	for i, entry := range entries {
		path := indexPath(appSection, i)
		if p.positions[path].unmatched {
			continue
		}
		table := p.table(entry, path, false, "exe", "bin", "class", "title", "layer", "regex", "ignore-case", "not")
		if table == nil {
			continue
		}
		conditions, ok := p.appConditions(table, path)
		not, notOK := p.appNot(table["not"], path+".not")
		layer, layerOK := p.appLayer(table["layer"], path+".layer", layers)
		if !hasCondition(table) && notOK && len(not) == 0 {
			p.reportRequiredf(path, "%s requires exe, class, title, or not", path)
			continue
		}
		if !ok {
			continue
		}
		if !p.standalone && p.duplicateApp(conditions, path, seen) {
			continue
		}
		// A later entry with the same conditions can still match windows rejected by this one.
		if notOK && len(not) == 0 {
			for _, alternative := range conditions {
				seen[conditionsKey(alternative)] = true
			}
		}
		if !hasCondition(table) {
			conditions = nil
		}
		if notOK && layerOK {
			apps = append(apps, config.App{Any: conditions, Not: not, Layer: layer})
		}
	}
	return apps
}

func (p *validator) duplicateApp(conditions []config.Conditions, path string, seen map[config.Conditions]bool) bool {
	duplicate := false
	for _, alternative := range conditions {
		if !seen[conditionsKey(alternative)] {
			continue
		}
		duplicate = true
		if len(conditions) == 1 {
			p.reportf(path, "duplicate application condition")
		} else {
			p.reportf(path, "duplicate application condition for exe %q", alternative.Exe.Pattern)
		}
	}
	return duplicate
}

func (p *validator) appNot(value any, path string) ([]config.Conditions, bool) {
	switch value := value.(type) {
	case nil:
		return nil, true
	case map[string]any:
		return p.appNotEntry(value, path)
	case []any:
		return p.appNotEntries(value, path)
	default:
		p.reportValuef(path, "%s must be a table or an array of tables", path)
		return nil, false
	}
}

func (p *validator) appNotEntries(entries []any, path string) ([]config.Conditions, bool) {
	not := make([]config.Conditions, 0, len(entries))
	valid := true
	for i, entry := range entries {
		path := indexPath(path, i)
		if p.positions[path].unmatched {
			continue
		}
		conditions, ok := p.appNotEntry(entry, path)
		valid = valid && ok
		not = append(not, conditions...)
	}
	return not, valid
}

func (p *validator) appNotEntry(value any, path string) ([]config.Conditions, bool) {
	table := p.table(value, path, false, "exe", "bin", "class", "title", "regex", "ignore-case")
	if table == nil {
		return nil, false
	}
	if len(table) == 0 || !p.otherEnv && !hasCondition(table) {
		p.reportf(path, "%s requires exe, class, or title", path)
	}
	return p.appConditions(table, path)
}

func hasCondition(table map[string]any) bool {
	return table["exe"] != nil || table["bin"] != nil || table["class"] != nil || table["title"] != nil
}

// appConditions returns one alternative for each executable, or a single one without exe.
func (p *validator) appConditions(table map[string]any, path string) ([]config.Conditions, bool) {
	exes, exeOK := p.appExes(table, path)
	class, classOK := p.appCondition(table, table["class"], path+".class", config.Condition{IgnoreCase: true})
	title, titleOK := p.appCondition(table, table["title"], path+".title", config.Condition{Regex: true})
	regexOK := p.appFlag(table["regex"], path+".regex")
	ignoreCaseOK := p.appFlag(table["ignore-case"], path+".ignore-case")
	if !exeOK || !classOK || !titleOK || !regexOK || !ignoreCaseOK {
		return nil, false
	}
	if len(exes) == 0 {
		return []config.Conditions{{Class: class, Title: title}}, true
	}
	conditions := make([]config.Conditions, len(exes))
	for i, exe := range exes {
		conditions[i] = config.Conditions{Exe: exe, Class: class, Title: title}
	}
	return conditions, true
}

// appExes merges the executables in exe and its alias bin and drops repeated ones.
func (p *validator) appExes(table map[string]any, path string) ([]config.Condition, bool) {
	var exes []config.Condition
	seen := make(map[config.Condition]bool)
	valid := true
	add := func(value any, path string) {
		exe, ok := p.appExe(table, value, path)
		valid = valid && ok
		if key := exeKey(exe); ok && !seen[key] {
			seen[key] = true
			exes = append(exes, exe)
		}
	}
	for _, field := range [...]string{"exe", "bin"} {
		path := path + "." + field
		switch value := table[field].(type) {
		case nil:
		case string:
			add(value, path)
		case []any:
			if len(value) == 0 {
				p.reportValuef(path, "%s must not be empty", path)
				valid = false
			}
			for i, item := range value {
				add(item, indexPath(path, i))
			}
		default:
			p.reportValuef(path, "%s must be a string or an array of strings", path)
			valid = false
		}
	}
	return exes, valid
}

func (p *validator) appExe(table map[string]any, value any, path string) (config.Condition, bool) {
	exe, ok := p.appCondition(table, value, path, config.Condition{IgnoreCase: true})
	if ok && !exe.Regex && !isExeNameOrPath(exe.Pattern) {
		p.reportContentf(path, "%s must be a file name or an absolute path, got %q", path, exe.Pattern)
		return config.Condition{}, false
	}
	return exe, ok
}

// appCondition reads one condition. The flags in table override those of defaults.
func (p *validator) appCondition(table map[string]any, value any, path string, defaults config.Condition) (config.Condition, bool) {
	if value == nil {
		return config.Condition{}, true
	}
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

// conditionsKey returns the form used to find duplicates.
func conditionsKey(conditions config.Conditions) config.Conditions {
	return config.Conditions{
		Exe:   exeKey(conditions.Exe),
		Class: conditionKey(conditions.Class),
		Title: conditionKey(conditions.Title),
	}
}

func exeKey(exe config.Condition) config.Condition {
	if !exe.Regex {
		exe.Pattern = strings.ReplaceAll(exe.Pattern, "/", `\`)
	}
	return conditionKey(exe)
}

// conditionKey normalizes the letter case of a condition that ignores it. Lowercasing a regular
// expression could change its meaning, so those are compared as written.
func conditionKey(condition config.Condition) config.Condition {
	if condition.IgnoreCase && !condition.Regex {
		condition.Pattern = strings.Map(foldRune, condition.Pattern)
	}
	return condition
}

// foldRune returns the smallest rune that a case-insensitive regular expression treats as r.
func foldRune(r rune) rune {
	for next := unicode.SimpleFold(r); next > r; next = unicode.SimpleFold(r) {
		r = next
	}
	return unicode.SimpleFold(r)
}

func (p *validator) appLayer(value any, path string, layers map[string]config.Layer) (string, bool) {
	if value == nil {
		p.reportRequiredf(path, "%s must be a non-empty string layer name", path)
		return "", false
	}
	name, _ := value.(string)
	if name == "" {
		p.reportContentf(path, "%s must be a non-empty string layer name", path)
		return "", false
	}
	if _, exists := layers[name]; !exists && !p.standalone {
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
