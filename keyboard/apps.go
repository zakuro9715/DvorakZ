package keyboard

import (
	"cmp"
	"regexp"
	"slices"
	"strings"

	"github.com/zakuro9715/DvorakZ/config"
)

type compiledApp struct {
	window config.Window
	title  *regexp.Regexp
	layer  string
}

// compileApps sorts entries from the most to the least specific and skips invalid ones.
func compileApps(apps []config.App, layers map[string]config.Layer) []compiledApp {
	compiled := make([]compiledApp, 0, len(apps))
	for _, app := range apps {
		window := app.Window()
		title, err := regexp.Compile(window.Title)
		if _, ok := layers[app.Layer]; !ok || err != nil || window == (config.Window{}) {
			continue
		}
		compiled = append(compiled, compiledApp{window: window, title: title, layer: app.Layer})
	}
	slices.SortStableFunc(compiled, compareApps)
	return compiled
}

func compareApps(a, b compiledApp) int {
	// More conditions first, then title, exe, and class. A full path precedes a file name.
	return cmp.Or(
		cmp.Compare(conditionCount(b.window), conditionCount(a.window)),
		compareSet(a.window.Title, b.window.Title),
		compareSet(a.window.Exe, b.window.Exe),
		cmp.Compare(strings.Count(b.window.Exe, `\`), strings.Count(a.window.Exe, `\`)),
	)
}

func conditionCount(window config.Window) int {
	count := 0
	for _, condition := range [...]string{window.Exe, window.Class, window.Title} {
		if condition != "" {
			count++
		}
	}
	return count
}

func compareSet(a, b string) int {
	switch {
	case (a == "") == (b == ""):
		return 0
	case a != "":
		return -1
	default:
		return 1
	}
}

func (app compiledApp) matches(window config.Window) bool {
	exe := window.Exe
	if !strings.Contains(app.window.Exe, `\`) {
		exe = exe[strings.LastIndexByte(exe, '\\')+1:]
	}
	return (app.window.Exe == "" || app.window.Exe == exe) &&
		(app.window.Class == "" || app.window.Class == window.Class) &&
		app.title.MatchString(window.Title)
}

// matchApp returns the conditions and layer of the most specific entry that matches window.
func (c compiledConfig) matchApp(window config.Window) (config.Window, string) {
	for _, app := range c.apps {
		if app.matches(window) {
			return app.window, app.layer
		}
	}
	return config.Window{}, ""
}
