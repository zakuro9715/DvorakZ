package keyboard

import (
	"cmp"
	"regexp"
	"slices"
	"strings"

	"github.com/zakuro9715/DvorakZ/config"
)

type compiledApp struct {
	config.App

	exe, class, title *regexp.Regexp
}

// compileApps sorts entries from the most to the least specific and skips invalid ones.
func compileApps(apps []config.App, layers map[string]config.Layer) []compiledApp {
	compiled := make([]compiledApp, 0, len(apps))
	for _, app := range apps {
		exe, exeErr := compileCondition(app.Exe, exeExpression)
		class, classErr := compileCondition(app.Class, func(name string) string { return "^" + regexp.QuoteMeta(name) + "$" })
		title, titleErr := compileCondition(app.Title, regexp.QuoteMeta)
		_, ok := layers[app.Layer]
		if !ok || exeErr != nil || classErr != nil || titleErr != nil || conditionCount(app) == 0 {
			continue
		}
		compiled = append(compiled, compiledApp{App: app, exe: exe, class: class, title: title})
	}
	slices.SortStableFunc(compiled, func(a, b compiledApp) int { return compareApps(a.App, b.App) })
	return compiled
}

// compileCondition converts a condition to a regular expression, using literal unless
// the condition already is one. It returns nil for an empty condition.
func compileCondition(condition config.Condition, literal func(string) string) (*regexp.Regexp, error) {
	if condition.Pattern == "" {
		return nil, nil //nolint:nilnil
	}
	expression := condition.Pattern
	if !condition.Regex {
		expression = literal(expression)
	}
	if condition.IgnoreCase {
		expression = "(?i)" + expression
	}
	return regexp.Compile(expression)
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

func compareApps(a, b config.App) int {
	// More conditions first, then title, exe, and class, each from the most specific form.
	return cmp.Or(
		cmp.Compare(conditionCount(b), conditionCount(a)),
		cmp.Compare(titleRank(a.Title), titleRank(b.Title)),
		cmp.Compare(exeRank(a.Exe), exeRank(b.Exe)),
		cmp.Compare(classRank(a.Class), classRank(b.Class)),
	)
}

func conditionCount(app config.App) int {
	count := 0
	for _, condition := range [...]config.Condition{app.Exe, app.Class, app.Title} {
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

// matchApp returns the most specific entry that matches window, or nil.
func (c compiledConfig) matchApp(window config.Window) *compiledApp {
	for i := range c.apps {
		app := &c.apps[i]
		if matchCondition(app.exe, window.Exe) && matchCondition(app.class, window.Class) && matchCondition(app.title, window.Title) {
			return app
		}
	}
	return nil
}

func (app *compiledApp) layerName() string {
	if app == nil {
		return ""
	}
	return app.Layer
}
