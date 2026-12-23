package parser

import (
	"regexp"
	"strings"

	"github.com/zakuro9715/DvorakZ/config"
)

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
	seen := make(map[config.Window]bool)
	for i, entry := range entries {
		path := indexPath(appSection, i)
		table := p.table(entry, path, false, "exe", "class", "title", "layer")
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

func (p *validator) appConditions(table map[string]any, path string, seen map[config.Window]bool) (config.App, bool) {
	if table["exe"] == nil && table["class"] == nil && table["title"] == nil {
		p.reportf(path, "%s requires exe, class, or title", path)
		return config.App{}, false
	}
	exe, exeOK := p.appCondition(table["exe"], path+".exe")
	class, classOK := p.appCondition(table["class"], path+".class")
	title, titleOK := p.appCondition(table["title"], path+".title")
	app := config.App{Exe: exe, Class: class, Title: title}
	window := app.Window()
	if exe != "" && !isExeNameOrPath(window.Exe) {
		p.reportContentf(path+".exe", "%s.exe must be a file name or an absolute path, got %q", path, exe)
		exeOK = false
	}
	if _, err := regexp.Compile(title); err != nil {
		p.reportContentf(path+".title", "%s.title is not a valid regular expression: %v", path, err)
		titleOK = false
	}
	if !exeOK || !classOK || !titleOK {
		return config.App{}, false
	}
	if seen[window] {
		p.reportf(path, "duplicate application condition")
		return config.App{}, false
	}
	seen[window] = true
	return app, true
}

func (p *validator) appCondition(value any, path string) (string, bool) {
	if value == nil {
		return "", true
	}
	text, _ := value.(string)
	if text == "" {
		p.reportContentf(path, "%s must be a non-empty string", path)
		return "", false
	}
	return text, true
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
func isExeNameOrPath(normalized string) bool {
	if !strings.ContainsAny(normalized, `\:`) {
		return true
	}
	if strings.HasSuffix(normalized, `\`) {
		return false
	}
	if strings.HasPrefix(normalized, `\\`) {
		return true
	}
	return len(normalized) > 3 && normalized[0] >= 'a' && normalized[0] <= 'z' && normalized[1:3] == `:\`
}
