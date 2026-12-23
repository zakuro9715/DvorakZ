package parser

import (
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
		table := p.table(entry, path, false, "exe", "class", "layer")
		if table == nil {
			continue
		}
		window, windowOK := p.appWindow(table, path, seen)
		layer, layerOK := p.appLayer(table["layer"], path+".layer", layers)
		if windowOK && layerOK {
			apps = append(apps, config.App{Exe: window.Exe, Class: window.Class, Layer: layer})
		}
	}
	return apps
}

// appWindow returns the window condition of an entry as written in the configuration.
func (p *validator) appWindow(table map[string]any, path string, seen map[config.Window]bool) (config.Window, bool) {
	if table["exe"] == nil && table["class"] == nil {
		p.reportf(path, "%s requires exe or class", path)
		return config.Window{}, false
	}
	exe, exeOK := p.appCondition(table["exe"], path+".exe")
	class, classOK := p.appCondition(table["class"], path+".class")
	normalized := config.NewWindow(exe, class)
	if exe != "" && !isExeNameOrPath(normalized.Exe) {
		p.reportContentf(path+".exe", "%s.exe must be a file name or an absolute path, got %q", path, exe)
		return config.Window{}, false
	}
	if !exeOK || !classOK {
		return config.Window{}, false
	}
	if seen[normalized] {
		p.reportf(path, "duplicate application condition")
		return config.Window{}, false
	}
	seen[normalized] = true
	return config.Window{Exe: exe, Class: class}, true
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
