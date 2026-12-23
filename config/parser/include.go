package parser

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/pelletier/go-toml/v2"
	"github.com/zakuro9715/DvorakZ/config/diag"
)

const maxIncludeReads = 256

type loadedInclude struct {
	canonical string
	data      []byte
}

type includeTraversal struct {
	active        map[string]bool
	reads         int
	canonicalRoot string
	// includes holds the files read during the initial load. Warning checks only read this map.
	includes map[string]loadedInclude
	// skipUnreadable continues without includes that cannot be read and sets unreadable.
	skipUnreadable bool
	unreadable     bool
	// envFiles is kept outside the document so that it survives include errors.
	envFiles map[string]envFile
	// decoded is shared by the traversals of all environment states.
	decoded map[string]envFile
}

func newIncludeTraversal(decoded map[string]envFile) *includeTraversal {
	return &includeTraversal{active: make(map[string]bool), envFiles: make(map[string]envFile), decoded: decoded}
}

var errSkipInclude = errors.New("skip unreadable include")

func (t *includeTraversal) unreadableInclude(err error) error {
	if !t.skipUnreadable {
		return err
	}
	t.unreadable = true
	return errSkipInclude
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

// decode reuses the result for a file that was already decoded with the same contents.
func (t *includeTraversal) decode(path string, data []byte) (envFile, error) {
	file, ok := t.decoded[path]
	if !ok || !bytes.Equal(file.source.data, data) {
		var err error
		if file, err = decodeFile(path, data); err != nil {
			return envFile{}, err
		}
		t.decoded[path] = file
	}
	t.envFiles[path] = file
	return file, nil
}

func decodeFile(path string, data []byte) (envFile, error) {
	var raw map[string]any
	if err := toml.Unmarshal(data, &raw); err != nil {
		return envFile{}, syntaxError(data, path, err)
	}
	source := &configSource{path: path, data: data}
	positions, explicitTables, err := collectSourcePositions(data, source)
	if err != nil {
		return envFile{}, fmt.Errorf("index config %q: %w", path, err)
	}
	scanner := envKeyScanner{positions: positions, rootSource: source}
	scanner.scanTable(raw, "", envScope{})
	// Only one of them could be used, and the other would disappear silently.
	if scanner.includeLayer != "" && scanner.includeSetting != "" {
		scanner.reportf(scanner.includeLayer, "a layer named \"include\" cannot be defined in a file that uses the include setting")
	}
	return envFile{
		raw:            raw,
		positions:      positions,
		source:         source,
		issues:         scanner.issues,
		explicitTables: explicitTables,
		definitions:    scanner.definitions,
	}, nil
}

func loadDocument(path string, data []byte, traversal *includeTraversal, lookup func(string) (string, bool)) (document, error) {
	file, err := traversal.decode(path, data)
	if err != nil {
		return document{}, err
	}
	local := file.resolve(lookup)
	value, exists := local.raw["include"]
	if _, layer := value.(map[string]any); !exists || layer {
		return local, nil
	}

	p := validator{positions: local.positions, rootSource: local.source}
	entries, array := p.includeEntries(value)
	if len(p.issues) != 0 {
		return document{}, diag.NewValidationError(p.issueErrors())
	}
	if len(entries) > 0 && path == "" {
		if err := traversal.unreadableInclude(local.includeError("include", "include requires a configuration file path")); !errors.Is(err, errSkipInclude) {
			return document{}, err
		}
		entries = nil
	}
	// ParseFile can receive bytes for a root path that does not exist on disk.
	if len(traversal.active) == 0 && len(entries) > 0 {
		canonical := traversal.canonicalRoot
		if canonical == "" && !traversal.skipUnreadable {
			canonical, _ = canonicalPath(path)
		}
		if canonical != "" {
			traversal.active[canonical] = true
			defer delete(traversal.active, canonical)
		}
	}

	merged := document{raw: make(map[string]any), positions: make(sourcePositions), source: file.source}
	for index, entry := range entries {
		field := includeEntryPath(index, array)
		name := p.includeName(field, entry)
		if len(p.issues) != 0 {
			return document{}, diag.NewValidationError(p.issueErrors())
		}
		child, err := local.loadInclude(field, name, traversal, lookup)
		if errors.Is(err, errSkipInclude) {
			continue
		}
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

func (p *validator) includeEntries(value any) ([]any, bool) {
	switch entries := value.(type) {
	case string:
		return []any{entries}, false
	case []any:
		return entries, true
	default:
		p.reportValuef("include", "include must be a string or an array of strings")
		return nil, false
	}
}

func includeEntryPath(index int, array bool) string {
	if array {
		return indexPath("include", index)
	}
	return "include"
}

func (p *validator) includeName(field string, value any) string {
	name, _ := value.(string)
	if name == "" {
		p.reportValuef(field, "include path must be a non-empty string")
	}
	return name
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
	include, captured := traversal.includes[path]
	if !captured {
		canonical, err := canonicalPath(path)
		if errors.Is(err, os.ErrNotExist) {
			return document{}, traversal.unreadableInclude(doc.includeError(field, "include %q does not exist", name))
		}
		if err != nil {
			return document{}, traversal.unreadableInclude(doc.includeError(field, "resolve include %q: %v", path, err))
		}
		include.canonical = canonical
	}
	if traversal.active[include.canonical] {
		return document{}, doc.includeError(field, "include cycle through %q", path)
	}
	if !captured {
		if err := doc.checkRegularFile(field, path, func() (os.FileInfo, error) { return os.Stat(include.canonical) }); err != nil {
			return document{}, traversal.unreadableInclude(err)
		}
		data, err := doc.readInclude(field, path, include.canonical)
		if err != nil {
			return document{}, traversal.unreadableInclude(err)
		}
		include.data = data
		if !traversal.skipUnreadable && traversal.includes != nil {
			traversal.includes[path] = include
		}
	}
	traversal.active[include.canonical] = true
	defer delete(traversal.active, include.canonical)
	return loadDocument(path, include.data, traversal, lookup)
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
	for _, issue := range other.issues {
		// A file included more than once is decoded once, so its issues are identical.
		if !slices.Contains(doc.issues, issue) {
			doc.issues = append(doc.issues, issue)
		}
	}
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
