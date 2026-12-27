package keyboard

import (
	"cmp"
	"regexp"
	"slices"
	"strings"

	"github.com/zakuro9715/DvorakZ/config"
)

type windowMatcher struct {
	exe, class, title *regexp.Regexp
}

type compiledApp struct {
	layer string
	not   []windowMatcher
}

// appMatcher is one of the alternative conditions of an entry. Alternatives share app, so
// moving between windows that match different ones stays in the same entry.
type appMatcher struct {
	app        *compiledApp
	conditions config.Conditions
	include    windowMatcher
}

// compileApps sorts the conditions from the most to the least specific and skips invalid entries.
func compileApps(apps []config.App, layers map[string]config.Layer) []appMatcher {
	compiled := make([]appMatcher, 0, len(apps))
	for _, app := range apps {
		if _, ok := layers[app.Layer]; !ok {
			continue
		}
		if matchers, ok := compileApp(app); ok {
			compiled = append(compiled, matchers...)
		}
	}
	slices.SortStableFunc(compiled, func(a, b appMatcher) int { return compareConditions(a.conditions, b.conditions) })
	return compiled
}

func compileApp(app config.App) ([]appMatcher, bool) {
	compiled := &compiledApp{layer: app.Layer}
	for _, conditions := range app.Not {
		not, ok := compileConditions(conditions)
		if !ok {
			return nil, false
		}
		compiled.not = append(compiled.not, not)
	}
	if len(app.Any) == 0 {
		return []appMatcher{{app: compiled}}, len(app.Not) > 0
	}
	matchers := make([]appMatcher, len(app.Any))
	for i, conditions := range app.Any {
		include, ok := compileConditions(conditions)
		if !ok {
			return nil, false
		}
		matchers[i] = appMatcher{app: compiled, conditions: conditions, include: include}
	}
	return matchers, true
}

// compileConditions reports false if there is no condition or a pattern is invalid.
func compileConditions(conditions config.Conditions) (windowMatcher, bool) {
	exe, exeOK := compileCondition(conditions.Exe, exeExpression)
	class, classOK := compileCondition(conditions.Class, func(name string) string { return "^" + regexp.QuoteMeta(name) + "$" })
	title, titleOK := compileCondition(conditions.Title, regexp.QuoteMeta)
	return windowMatcher{exe: exe, class: class, title: title}, exeOK && classOK && titleOK && conditionCount(conditions) > 0
}

// compileCondition converts a condition to a regular expression, using literal unless
// the condition already is one. It returns nil, true for an empty condition.
func compileCondition(condition config.Condition, literal func(string) string) (*regexp.Regexp, bool) {
	if condition.Pattern == "" {
		return nil, true
	}
	expression := condition.Pattern
	if !condition.Regex {
		expression = literal(expression)
	}
	if condition.IgnoreCase {
		expression = "(?i)" + expression
	}
	compiled, err := regexp.Compile(expression)
	return compiled, err == nil
}

func exeExpression(exe string) string {
	exe = normalizeExe(exe)
	if strings.Contains(exe, `\`) {
		return "^" + regexp.QuoteMeta(exe) + "$"
	}
	return `(?:^|\\)` + regexp.QuoteMeta(exe) + "$"
}

func normalizeExe(exe string) string {
	return strings.ReplaceAll(exe, "/", `\`)
}

func compareConditions(a, b config.Conditions) int {
	// More conditions first, then title, exe, and class, each from the most specific form.
	return cmp.Or(
		cmp.Compare(conditionCount(b), conditionCount(a)),
		cmp.Compare(titleRank(a.Title), titleRank(b.Title)),
		cmp.Compare(exeRank(a.Exe), exeRank(b.Exe)),
		cmp.Compare(classRank(a.Class), classRank(b.Class)),
	)
}

func conditionCount(conditions config.Conditions) int {
	count := 0
	for _, condition := range [...]config.Condition{conditions.Exe, conditions.Class, conditions.Title} {
		if condition.Pattern != "" {
			count++
		}
	}
	return count
}

func titleRank(title config.Condition) int {
	if title.Pattern == "" {
		return 1
	}
	return 0
}

func exeRank(exe config.Condition) int {
	switch {
	case exe.Pattern == "":
		return 3
	case exe.Regex:
		return 2
	case !strings.Contains(normalizeExe(exe.Pattern), `\`):
		return 1
	default:
		return 0
	}
}

func classRank(class config.Condition) int {
	switch {
	case class.Pattern == "":
		return 2
	case class.Regex:
		return 1
	default:
		return 0
	}
}

func matchCondition(condition *regexp.Regexp, value string) bool {
	return condition == nil || condition.MatchString(value)
}

func (m windowMatcher) matches(window config.Window) bool {
	if m.exe != nil && window.Exe == "" {
		return false
	}
	return matchCondition(m.exe, window.Exe) && matchCondition(m.class, window.Class) && matchCondition(m.title, window.Title)
}

// mayMatch treats an unknown executable as a match for any exe condition.
func (m windowMatcher) mayMatch(window config.Window) bool {
	if window.Exe == "" {
		m.exe = nil
	}
	return m.matches(window)
}

func (m *appMatcher) matches(window config.Window) bool {
	return m.include.matches(window) &&
		!slices.ContainsFunc(m.app.not, func(m windowMatcher) bool { return m.mayMatch(window) })
}

// matchApp returns the most specific entry that matches window, or nil.
// An empty window means that no window has the focus and matches no entry.
func (c compiledConfig) matchApp(window config.Window) *compiledApp {
	if window.Handle == 0 && window.Exe == "" && window.Class == "" && window.Title == "" {
		return nil
	}
	for i := range c.apps {
		if matcher := &c.apps[i]; matcher.matches(window) {
			return matcher.app
		}
	}
	return nil
}

func (app *compiledApp) layerName() string {
	if app == nil {
		return ""
	}
	return app.layer
}
