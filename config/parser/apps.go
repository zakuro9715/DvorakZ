package parser

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/config/ast"
)

var absoluteExePattern = regexp.MustCompile(`^(?:[A-Za-z]:\\|\\\\).*[^\\]$`)

func (v *validator) apps(entry *ast.EntryNode, layers map[string]config.Layer) []config.App {
	if entry == nil {
		return nil
	}
	if entry.Value.Kind != ast.ValueArray {
		v.addError(ast.AppSection, entry.Value.Span, "app must be an array of tables")
		return nil
	}
	var apps []config.App
	seen := make(map[config.Conditions]bool)
	for i, item := range entry.Value.Items {
		path := ast.IndexPath(ast.AppSection, i)
		if item.Unmatched {
			continue
		}
		table := v.layerTable(item, path, false, "exe", "bin", "class", "title", "layer", "regex", "ignore-case", "not")
		if table == nil {
			continue
		}
		conditions, ok := v.appConditions(table, path)
		not, notOK := v.appNot(table["not"], path+".not")
		layer, layerOK := v.appLayer(table["layer"], item.Span, path+".layer", layers)
		if !hasCondition(table) && notOK && len(not) == 0 {
			v.addRequiredError(path, item.Span, path+" requires exe, class, title, or not")
			continue
		}
		if !ok {
			continue
		}
		if !v.standalone && v.duplicateApp(conditions, item.Span, path, seen) {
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

func (v *validator) duplicateApp(conditions []config.Conditions, sp ast.Span, path string, seen map[config.Conditions]bool) bool {
	duplicate := false
	for _, alternative := range conditions {
		if !seen[conditionsKey(alternative)] {
			continue
		}
		duplicate = true
		if len(conditions) == 1 {
			v.addError(path, sp, "duplicate application condition")
		} else {
			v.addError(path, sp, fmt.Sprintf("duplicate application condition for exe %q", alternative.Exe.Pattern))
		}
	}
	return duplicate
}

func (v *validator) appNot(entry *ast.EntryNode, path string) ([]config.Conditions, bool) {
	if entry == nil {
		return nil, true
	}
	if entry.Value.Kind == ast.ValueTable {
		return v.appNotEntry(entry.Value, entry.KeySpan, path)
	}
	if entry.Value.Kind != ast.ValueArray {
		v.addError(path, entry.Value.Span, path+" must be a table or an array of tables")
		return nil, false
	}
	not := make([]config.Conditions, 0, len(entry.Value.Items))
	valid := true
	for i, item := range entry.Value.Items {
		if item.Unmatched {
			continue
		}
		conditions, ok := v.appNotEntry(item, item.Span, ast.IndexPath(path, i))
		valid = valid && ok
		not = append(not, conditions...)
	}
	return not, valid
}

// appNotEntry reports a table without conditions at sp.
func (v *validator) appNotEntry(node *ast.ValueNode, sp ast.Span, path string) ([]config.Conditions, bool) {
	table := v.layerTable(node, path, false, "exe", "bin", "class", "title", "regex", "ignore-case")
	if table == nil {
		return nil, false
	}
	if len(table) == 0 || !v.otherEnv && !hasCondition(table) {
		v.addError(path, sp, path+" requires exe, class, or title")
	}
	return v.appConditions(table, path)
}

func hasCondition(table map[string]*ast.EntryNode) bool {
	return table["exe"] != nil || table["bin"] != nil || table["class"] != nil || table["title"] != nil
}

// appFlags holds the flags of an entry. They are nil if the entry does not set them.
type appFlags struct {
	regex      *bool
	ignoreCase *bool
}

// appConditions returns one alternative for each executable, or a single one without exe.
func (v *validator) appConditions(table map[string]*ast.EntryNode, path string) ([]config.Conditions, bool) {
	regex, regexOK := v.appFlag(table["regex"], path+".regex")
	ignoreCase, ignoreCaseOK := v.appFlag(table["ignore-case"], path+".ignore-case")
	flags := appFlags{regex: regex, ignoreCase: ignoreCase}
	exes, exeOK := v.appExes(table, flags, path)
	class, classOK := v.appField(table["class"], flags, path+".class", config.Condition{IgnoreCase: true})
	title, titleOK := v.appField(table["title"], flags, path+".title", config.Condition{Regex: true})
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
func (v *validator) appExes(table map[string]*ast.EntryNode, flags appFlags, path string) ([]config.Condition, bool) {
	var exes []config.Condition
	seen := make(map[config.Condition]bool)
	valid := true
	add := func(node *ast.ValueNode, path string) {
		exe, ok := v.appExe(node, flags, path)
		valid = valid && ok
		if key := exeKey(exe); ok && !seen[key] {
			seen[key] = true
			exes = append(exes, exe)
		}
	}
	for _, field := range [...]string{"exe", "bin"} {
		entry := table[field]
		if entry == nil {
			continue
		}
		path := path + "." + field
		switch node := entry.Value; node.Kind {
		case ast.ValueScalar:
			add(node, path)
		case ast.ValueArray:
			if len(node.Items) == 0 {
				v.addError(path, node.Span, path+" must not be empty")
				valid = false
			}
			for i, item := range node.Items {
				add(item, ast.IndexPath(path, i))
			}
		case ast.ValueTable, ast.ValueDefBlock, ast.ValueCall, ast.ValueOther:
			v.addError(path, node.Span, path+" must be a string or an array of strings")
			valid = false
		}
	}
	return exes, valid
}

func (v *validator) appExe(node *ast.ValueNode, flags appFlags, path string) (config.Condition, bool) {
	exe, ok := v.appCondition(node, flags, path, config.Condition{IgnoreCase: true})
	if ok && !exe.Regex && !isExeNameOrPath(exe.Pattern) {
		v.addError(path, node.ContentSpan(), fmt.Sprintf("%s must be a file name or an absolute path, got %q", path, exe.Pattern))
		return config.Condition{}, false
	}
	return exe, ok
}

func (v *validator) appField(entry *ast.EntryNode, flags appFlags, path string, defaults config.Condition) (config.Condition, bool) {
	if entry == nil {
		return config.Condition{}, true
	}
	return v.appCondition(entry.Value, flags, path, defaults)
}

// appCondition reads one condition. The flags override those of defaults.
func (v *validator) appCondition(node *ast.ValueNode, flags appFlags, path string, defaults config.Condition) (config.Condition, bool) {
	if node.Kind != ast.ValueScalar || node.Scalar == "" {
		v.addError(path, node.ContentSpan(), path+" must be a non-empty string")
		return config.Condition{}, false
	}
	condition := defaults
	condition.Pattern = node.Scalar
	if flags.regex != nil {
		condition.Regex = *flags.regex
	}
	if flags.ignoreCase != nil {
		condition.IgnoreCase = *flags.ignoreCase
	}
	if condition.Regex {
		if _, err := regexp.Compile(condition.Pattern); err != nil {
			v.addError(path, node.ContentSpan(), fmt.Sprintf("%s is not a valid regular expression: %v", path, err))
			return config.Condition{}, false
		}
	}
	return condition, true
}

func (v *validator) appFlag(entry *ast.EntryNode, path string) (*bool, bool) {
	if entry == nil {
		return nil, true
	}
	if entry.Value.Bool == nil {
		v.addError(path, entry.Value.Span, path+" must be a boolean")
		return nil, false
	}
	return entry.Value.Bool, true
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

// appLayer reports a missing layer at sp.
func (v *validator) appLayer(entry *ast.EntryNode, sp ast.Span, path string, layers map[string]config.Layer) (string, bool) {
	message := path + " must be a non-empty string layer name"
	if entry == nil {
		v.addRequiredError(path, sp, message)
		return "", false
	}
	name := entry.Value.Scalar
	if entry.Value.Kind != ast.ValueScalar || name == "" {
		v.addError(path, entry.Value.ContentSpan(), message)
		return "", false
	}
	if _, exists := layers[name]; !exists && !v.standalone {
		v.addError(path, entry.Value.ContentSpan(), fmt.Sprintf("%s references undefined layer %q", path, name))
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
