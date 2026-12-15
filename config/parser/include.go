package parser

import (
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

const maxIncludeReads = 256

type includeTraversal struct {
	active map[string]bool
	reads  int
}

type configSource struct {
	path  string
	lines []string
}

type document struct {
	raw       map[string]any
	positions sourcePositions
	source    *configSource
}

func loadDocument(path string, data []byte, traversal *includeTraversal) (document, error) {
	var raw map[string]any
	if err := toml.Unmarshal(data, &raw); err != nil {
		return document{}, syntaxError(data, path, err)
	}
	positions, err := collectSourcePositions(data)
	if err != nil {
		return document{}, fmt.Errorf("index config %q: %w", path, err)
	}
	source := &configSource{path: path, lines: splitSourceLines(data)}
	for key, position := range positions {
		position.source = source
		for _, span := range []*sourcePosition{position.value, position.content, position.brace} {
			if span != nil {
				span.source = source
			}
		}
		positions[key] = position
	}
	local := document{raw: raw, positions: positions, source: source}
	value, exists := raw["include"]
	if _, layer := value.(map[string]any); !exists || layer {
		return local, nil
	}

	entries, ok := value.([]any)
	if _, single := value.(string); single {
		entries = []any{value}
	} else if !ok {
		return document{}, local.includeError("include", "include must be a string or an array of strings")
	}
	if len(entries) > 0 && path == "" {
		return document{}, local.includeError("include", "include requires a configuration file path")
	}
	// ParseFile can receive bytes for a root path that does not exist on disk.
	if len(traversal.active) == 0 && len(entries) > 0 {
		if canonical, err := canonicalPath(path); err == nil {
			traversal.active[canonical] = true
			defer delete(traversal.active, canonical)
		}
	}

	merged := document{raw: make(map[string]any), positions: make(sourcePositions), source: source}
	for index, entry := range entries {
		field := "include"
		if ok {
			field = indexPath(field, index)
		}
		name, valid := entry.(string)
		if !valid || name == "" {
			return document{}, local.includeError(field, "include path must be a non-empty string")
		}
		child, err := local.loadInclude(field, name, traversal)
		if err != nil {
			return document{}, err
		}
		merged.merge(child)
	}
	delete(local.raw, "include")
	removePositions(local.positions, "include")
	merged.merge(local)
	return merged, nil
}

func canonicalPath(path string) (string, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(absolute)
}

func (doc document) loadInclude(field, path string, traversal *includeTraversal) (document, error) {
	if traversal.reads >= maxIncludeReads {
		return document{}, doc.includeError(field, "configuration exceeds the limit of %d includes", maxIncludeReads)
	}
	traversal.reads++
	if runtime.GOOS == "windows" && isWindowsNamespacePath(path) {
		return document{}, doc.includeError(field, "include %q must use a local path without a Windows namespace prefix", path)
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(filepath.Dir(doc.source.path), path)
	}
	if runtime.GOOS == "windows" && isWindowsNamespacePath(path) {
		return document{}, doc.includeError(field, "include %q must use a local path without a Windows namespace prefix", path)
	}
	canonical, err := canonicalPath(path)
	if err != nil {
		return document{}, doc.includeError(field, "resolve include %q: %v", path, err)
	}
	if traversal.active[canonical] {
		return document{}, doc.includeError(field, "include cycle through %q", path)
	}
	info, err := os.Stat(canonical)
	if err != nil {
		return document{}, doc.includeError(field, "stat include %q: %v", path, err)
	}
	if !info.Mode().IsRegular() {
		return document{}, doc.includeError(field, "include %q must be a regular file", path)
	}
	data, err := doc.readInclude(field, path, canonical)
	if err != nil {
		return document{}, err
	}
	traversal.active[canonical] = true
	defer delete(traversal.active, canonical)
	return loadDocument(path, data, traversal)
}

func (doc document) readInclude(field, path, canonical string) ([]byte, error) {
	file, err := os.Open(canonical)
	if err != nil {
		return nil, doc.includeError(field, "open include %q: %v", path, err)
	}
	defer func() { _ = file.Close() }()

	// The path may have changed since the preflight check.
	info, err := file.Stat()
	if err != nil {
		return nil, doc.includeError(field, "stat include %q: %v", path, err)
	}
	if !info.Mode().IsRegular() {
		return nil, doc.includeError(field, "include %q must be a regular file", path)
	}
	data, err := io.ReadAll(file)
	if err != nil {
		return nil, doc.includeError(field, "read include %q: %v", path, err)
	}
	return data, nil
}

func isWindowsNamespacePath(path string) bool {
	return strings.HasPrefix(strings.ReplaceAll(path, `\`, "/"), "//")
}

func (doc document) includeError(field, format string, args ...any) error {
	p := validator{positions: doc.positions, rootSource: doc.source}
	p.reportValuef(field, format, args...)
	return &ValidationError{issues: []error{p.issues[0]}}
}

func (doc document) merge(other document) {
	mergeTables(doc.raw, other.raw, "", doc.positions)
	maps.Copy(doc.positions, other.positions)
}

func mergeTables(target, incoming map[string]any, parent string, positions sourcePositions) {
	for key, value := range incoming {
		path := joinPath(parent, key)
		current, exists := target[key]
		if oldTable, ok := current.(map[string]any); ok {
			if newTable, ok := value.(map[string]any); ok {
				mergeTables(oldTable, newTable, path, positions)
				continue
			}
		}
		if exists {
			removePositions(positions, path)
		}
		target[key] = value
	}
}

func removePositions(positions sourcePositions, path string) {
	for key := range positions {
		if key == path || strings.HasPrefix(key, path+".") || strings.HasPrefix(key, path+"[") {
			delete(positions, key)
		}
	}
}
