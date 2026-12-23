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
	seen := make(map[string]bool)
	for i, entry := range entries {
		path := indexPath(appSection, i)
		table := p.table(entry, path, false, "exe", "layer")
		if table == nil {
			continue
		}
		exe, exeOK := p.appExe(table["exe"], path+".exe", seen)
		layer, layerOK := p.appLayer(table["layer"], path+".layer", layers)
		if exeOK && layerOK {
			apps = append(apps, config.App{Exe: exe, Layer: layer})
		}
	}
	return apps
}

func (p *validator) appExe(value any, path string, seen map[string]bool) (string, bool) {
	exe, _ := value.(string)
	if exe == "" {
		p.reportContentf(path, "%s must be a non-empty string", path)
		return "", false
	}
	normalized := config.NormalizeExe(exe)
	if !isExeNameOrPath(normalized) {
		p.reportContentf(path, "%s must be a file name or an absolute path, got %q", path, exe)
		return "", false
	}
	if seen[normalized] {
		p.reportContentf(path, "duplicate application %q", exe)
		return "", false
	}
	seen[normalized] = true
	return exe, true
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
