package parser

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/pelletier/go-toml/v2"
	"github.com/zakuro9715/DvorakZ/config/diag"
)

const maxIncludeReads = 256

type includeTraversal struct {
	active     map[string]bool
	reads      int
	unreadable bool
	// files records the contents of every include, or nil if it could not be read.
	files map[string][]byte
	// envConditions is kept outside the document so that it survives include errors.
	envConditions envConditionSets
}

func newIncludeTraversal(files map[string][]byte) *includeTraversal {
	return &includeTraversal{active: make(map[string]bool), files: files, envConditions: make(envConditionSets)}
}

type configSource struct {
	path  string
	data  []byte
	lines []string
}

type document struct {
	raw       map[string]any
	positions sourcePositions
	source    *configSource
	issues    []*diag.FieldError
}

func loadDocument(path string, data []byte, traversal *includeTraversal, lookup func(string) (string, bool)) (document, error) {
	var raw map[string]any
	if err := toml.Unmarshal(data, &raw); err != nil {
		return document{}, syntaxError(data, path, err)
	}
	source := &configSource{path: path, data: data}
	positions, explicitTables, err := collectSourcePositions(data, source)
	if err != nil {
		return document{}, fmt.Errorf("index config %q: %w", path, err)
	}
	local, conditions := resolveEnvDocument(document{raw: raw, positions: positions, source: source}, explicitTables, lookup)
	traversal.envConditions[path] = conditions
	value, exists := local.raw["include"]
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
		traversal.unreadable = true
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
		child, err := local.loadInclude(field, name, traversal, lookup)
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

func (doc document) loadInclude(field, name string, traversal *includeTraversal, lookup func(string) (string, bool)) (document, error) {
	if traversal.reads >= maxIncludeReads {
		return document{}, doc.includeError(field, "configuration exceeds the limit of %d includes", maxIncludeReads)
	}
	traversal.reads++
	if err := doc.checkWindowsPath(field, name); err != nil {
		return document{}, err
	}
	path := name
	if !filepath.IsAbs(path) {
		path = filepath.Join(filepath.Dir(doc.source.path), path)
	}
	if err := doc.checkWindowsPath(field, path); err != nil {
		return document{}, err
	}
	canonical, err := canonicalPath(path)
	if err != nil {
		traversal.files[path] = nil
		traversal.unreadable = true
		if errors.Is(err, os.ErrNotExist) {
			return document{}, doc.includeError(field, "include %q does not exist", name)
		}
		return document{}, doc.includeError(field, "resolve include %q: %v", path, err)
	}
	if traversal.active[canonical] {
		return document{}, doc.includeError(field, "include cycle through %q", path)
	}
	traversal.files[path] = nil
	if err := doc.checkRegularFile(field, path, func() (os.FileInfo, error) { return os.Stat(canonical) }); err != nil {
		traversal.unreadable = true
		return document{}, err
	}
	data, err := doc.readInclude(field, path, canonical)
	traversal.unreadable = err != nil
	if err != nil {
		return document{}, err
	}
	traversal.files[path] = data
	traversal.active[canonical] = true
	defer delete(traversal.active, canonical)
	return loadDocument(path, data, traversal, lookup)
}

func (doc document) readInclude(field, path, canonical string) ([]byte, error) {
	file, err := os.Open(canonical)
	if err != nil {
		return nil, doc.includeError(field, "open include %q: %v", path, err)
	}
	defer func() { _ = file.Close() }()

	// The path may have changed since the preflight check.
	if err := doc.checkRegularFile(field, path, file.Stat); err != nil {
		return nil, err
	}
	data, err := io.ReadAll(file)
	if err != nil {
		return nil, doc.includeError(field, "read include %q: %v", path, err)
	}
	return data, nil
}

func (doc document) checkWindowsPath(field, path string) error {
	if runtime.GOOS == "windows" && isWindowsNamespacePath(path) {
		return doc.includeError(field, "include %q must use a local path without a Windows namespace prefix", path)
	}
	return nil
}

func (doc document) checkRegularFile(field, path string, stat func() (os.FileInfo, error)) error {
	info, err := stat()
	if err != nil {
		return doc.includeError(field, "stat include %q: %v", path, err)
	}
	if !info.Mode().IsRegular() {
		return doc.includeError(field, "include %q must be a regular file", path)
	}
	return nil
}

func isWindowsNamespacePath(path string) bool {
	return strings.HasPrefix(strings.ReplaceAll(path, `\`, "/"), "//")
}

func (doc document) includeError(field, format string, args ...any) error {
	p := validator{positions: doc.positions, rootSource: doc.source}
	p.reportValuef(field, format, args...)
	return diag.NewValidationError([]error{p.issues[0]})
}

func (doc *document) merge(other document) {
	mergeTables(doc.raw, other.raw, "", doc.positions)
	maps.Copy(doc.positions, other.positions)
	doc.issues = append(doc.issues, other.issues...)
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
