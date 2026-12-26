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

	"github.com/zakuro9715/DvorakZ/config/ast"
	"github.com/zakuro9715/DvorakZ/config/diag"
	"github.com/zakuro9715/DvorakZ/config/parser/dvk"
	"github.com/zakuro9715/DvorakZ/config/parser/toml"
	"github.com/zakuro9715/DvorakZ/keys"
)

const maxIncludeReads = 256

type includeTraversal struct {
	active map[string]bool
	reads  int
}

func loadDocument(path string, data []byte, format Format, traversal *includeTraversal) (ast.Document, error) {
	source := &ast.Source{Path: path, Data: bytes.TrimPrefix(data, []byte("\uFEFF"))}
	var local ast.Document
	var err error
	if format == FormatTOML {
		local, err = toml.Parse(source)
	} else {
		local, err = dvk.Parse(source)
	}
	if err != nil {
		return ast.Document{}, err
	}
	if local.Include == nil {
		return local, nil
	}

	paths, pathSpans, err := extractIncludePaths(local.Include.Value)
	if err != nil {
		return ast.Document{}, err
	}
	if len(paths) > 0 && path == "" {
		return ast.Document{}, includeValidationError(local.Include.Value.Span, "include requires a configuration file path")
	}
	if len(traversal.active) == 0 && len(paths) > 0 {
		if canonical, err := canonicalPath(path); err == nil {
			traversal.active[canonical] = true
			defer delete(traversal.active, canonical)
		}
	}

	merged := ast.NewDocument(source)
	for i, incPath := range paths {
		child, err := resolveAndLoadInclude(source.Path, incPath, pathSpans[i], traversal)
		if err != nil {
			return ast.Document{}, err
		}
		mergeDocument(&merged, child)
	}
	local.Include = nil
	mergeDocument(&merged, local)
	return merged, nil
}

func extractIncludePaths(node *ast.ValueNode) ([]string, []ast.Span, error) {
	switch node.Kind {
	case ast.ValueScalar:
		if node.Scalar == "" {
			return nil, nil, includeValidationError(node.Span, "include path must be a non-empty string")
		}
		return []string{node.Scalar}, []ast.Span{node.Span}, nil
	case ast.ValueArray:
		paths := make([]string, len(node.Items))
		spans := make([]ast.Span, len(node.Items))
		for i, item := range node.Items {
			if item.Kind != ast.ValueScalar || item.Scalar == "" {
				return nil, nil, includeValidationError(item.Span, "include path must be a non-empty string")
			}
			paths[i] = item.Scalar
			spans[i] = item.Span
		}
		return paths, spans, nil
	case ast.ValueTable, ast.ValueDefBlock, ast.ValueCall, ast.ValueOther:
	}
	return nil, nil, includeValidationError(node.Span, "include must be a string or an array of strings")
}

func resolveAndLoadInclude(basePath, name string, sp ast.Span, traversal *includeTraversal) (ast.Document, error) {
	return resolveAndLoadIncludeWithOS(runtime.GOOS, basePath, name, sp, traversal, io.ReadAll)
}

func resolveAndLoadIncludeWithOS(goos, basePath, name string, sp ast.Span, traversal *includeTraversal, readAll func(io.Reader) ([]byte, error)) (ast.Document, error) {
	if traversal.reads >= maxIncludeReads {
		return ast.Document{}, includeValidationError(sp, fmt.Sprintf("configuration exceeds the limit of %d includes", maxIncludeReads))
	}
	traversal.reads++
	target := name
	if !filepath.IsAbs(target) {
		target = filepath.Join(filepath.Dir(basePath), target)
	}
	if err := checkWindowsNamespacePath(goos, name, target, sp); err != nil {
		return ast.Document{}, err
	}
	format, err := formatForPath(target)
	if err != nil {
		return ast.Document{}, includeValidationError(sp, fmt.Sprintf("include %q: %v", name, err))
	}
	canonical, err := canonicalPath(target)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return ast.Document{}, includeValidationError(sp, fmt.Sprintf("include %q does not exist", name))
		}
		return ast.Document{}, includeValidationError(sp, fmt.Sprintf("resolve include %q: %v", target, err))
	}
	if traversal.active[canonical] {
		return ast.Document{}, includeValidationError(sp, fmt.Sprintf("include cycle through %q", target))
	}
	if err := checkRegularIncludeFile(target, sp, func() (os.FileInfo, error) { return os.Stat(canonical) }); err != nil {
		return ast.Document{}, err
	}
	data, err := readRegularIncludeFile(target, canonical, sp, readAll)
	if err != nil {
		return ast.Document{}, err
	}
	traversal.active[canonical] = true
	defer delete(traversal.active, canonical)
	return loadDocument(target, data, format, traversal)
}

func canonicalPath(path string) (string, error) {
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	return filepath.Abs(resolved)
}

func checkWindowsNamespacePath(goos, name, target string, sp ast.Span) error {
	if goos == "windows" {
		for _, candidate := range []string{name, target} {
			if strings.HasPrefix(strings.ReplaceAll(candidate, `\`, "/"), "//") {
				return includeValidationError(sp, fmt.Sprintf("include %q must use a local path without a Windows namespace prefix", candidate))
			}
		}
	}
	return nil
}

func checkRegularIncludeFile(path string, sp ast.Span, stat func() (os.FileInfo, error)) error {
	info, err := stat()
	if err != nil {
		return includeValidationError(sp, fmt.Sprintf("stat include %q: %v", path, err))
	}
	if !info.Mode().IsRegular() {
		return includeValidationError(sp, fmt.Sprintf("include %q must be a regular file", path))
	}
	return nil
}

func readRegularIncludeFile(path, canonical string, sp ast.Span, readAll func(io.Reader) ([]byte, error)) ([]byte, error) {
	file, err := os.Open(canonical)
	if err != nil {
		return nil, includeValidationError(sp, fmt.Sprintf("open include %q: %v", path, err))
	}
	defer func() { _ = file.Close() }()

	if err := checkRegularIncludeFile(path, sp, file.Stat); err != nil {
		return nil, err
	}
	data, err := readAll(file)
	if err != nil {
		return nil, includeValidationError(sp, fmt.Sprintf("read include %q: %v", path, err))
	}
	return data, nil
}

func includeValidationError(sp ast.Span, message string) error {
	return diag.NewValidationError([]error{
		diag.NewFieldError(sp.Location(), "include", message),
	})
}

func mergeDocument(target *ast.Document, incoming ast.Document) {
	if incoming.Startup != nil {
		target.Startup = cloneEntry(incoming.Startup)
		delete(target.Layers, ast.DefaultName)
	}
	if incoming.Layers[ast.DefaultName] != nil {
		target.Startup = nil
	}
	mergeOptionalEntry(&target.Src, incoming.Src)
	alignLayerKeys(target.Global, incoming.Global)
	mergeOptionalEntry(&target.Global, incoming.Global)
	for name, layer := range incoming.Layers {
		if existing, ok := target.Layers[name]; ok {
			alignLayerKeys(existing, layer)
			mergeEntry(existing, layer)
		} else {
			target.Layers[name] = cloneEntry(layer)
		}
	}
}

// alignLayerKeys makes entries that incoming overrides under another spelling mergeable by name.
func alignLayerKeys(target, incoming *ast.EntryNode) {
	if target == nil || incoming == nil {
		return
	}
	dropOverriddenShifts(target, incoming)
	for _, section := range []string{ast.RemapsField, ast.TapsField, ast.TapDanceField} {
		alignKeySpellings(section, target.Value.Entries[section], incoming.Value.Entries[section])
	}
}

// alignKeySpellings renames target entries to the spelling that incoming uses for the same keys,
// such as "comma" and "{,}".
func alignKeySpellings(section string, target, incoming *ast.EntryNode) {
	if target == nil || incoming == nil {
		return
	}
	overriding := make(map[string]*ast.EntryNode, len(incoming.Value.Entries))
	for _, entry := range incoming.Value.Entries {
		if id, ok := keyIdentity(section, entry); ok {
			overriding[id] = entry
		}
	}
	for _, name := range slices.Sorted(maps.Keys(target.Value.Entries)) {
		entry := target.Value.Entries[name]
		id, ok := keyIdentity(section, entry)
		override := overriding[id]
		if !ok || override == nil || target.Value.Entries[override.Key] != nil {
			continue
		}
		delete(target.Value.Entries, name)
		// The key is read according to the format of its value.
		value := *entry.Value
		value.FromTOML = override.Value.FromTOML
		renamed := *override
		renamed.Value = &value
		target.Value.Entries[override.Key] = &renamed
	}
}

// keyIdentity returns a value shared by all spellings of the same keys. Invalid keys are reported by validation.
func keyIdentity(section string, entry *ast.EntryNode) (string, bool) {
	v := validator{rootSource: entry.KeySpan.Source}
	if section == ast.RemapsField {
		chord, ok := v.remapSource(entry, "")
		return tapSequenceKey([]keys.Chord{chord}), ok
	}
	sequence, ok := v.parseChordSequence(entry, "", "", 1)
	return tapSequenceKey(sequence), ok
}

// dropOverriddenShifts removes shifting definitions from target that incoming redefines
// under another spelling, such as "def:ctrl" in TOML and "def-ctrl".
func dropOverriddenShifts(target, incoming *ast.EntryNode) {
	overridden := make(map[keys.Chord]bool)
	for field := range incoming.Value.Entries {
		if cond, ok := shiftCondition(field); ok {
			overridden[cond] = true
		}
	}
	maps.DeleteFunc(target.Value.Entries, func(field string, _ *ast.EntryNode) bool {
		cond, ok := shiftCondition(field)
		return ok && overridden[cond]
	})
}

func shiftCondition(field string) (keys.Chord, bool) {
	if !ast.IsShiftingDefinitionField(field) {
		return keys.Chord{}, false
	}
	cond, err := keys.ParseShift(field[4:])
	return cond, err == nil
}

func mergeOptionalEntry(target **ast.EntryNode, incoming *ast.EntryNode) {
	if incoming == nil {
		return
	}
	if *target == nil {
		*target = cloneEntry(incoming)
		return
	}
	mergeEntry(*target, incoming)
}

func mergeEntry(target, incoming *ast.EntryNode) {
	if target.Value.Kind == ast.ValueTable && incoming.Value.Kind == ast.ValueTable {
		mergeTableEntries(target.Value.Entries, incoming.Value.Entries)
		return
	}
	target.KeySpan = incoming.KeySpan
	target.KeyQuoted = incoming.KeyQuoted
	target.KeyTokens = incoming.KeyTokens
	target.Value = cloneValue(incoming.Value)
}

func mergeTableEntries(target, incoming map[string]*ast.EntryNode) {
	for key, entry := range incoming {
		if existing, ok := target[key]; ok {
			mergeEntry(existing, entry)
		} else {
			target[key] = cloneEntry(entry)
		}
	}
}

func cloneEntry(entry *ast.EntryNode) *ast.EntryNode {
	var keyTokens []ast.CommandToken
	if entry.KeyTokens != nil {
		keyTokens = append([]ast.CommandToken(nil), entry.KeyTokens...)
	}
	return &ast.EntryNode{
		Key:       entry.Key,
		KeySpan:   entry.KeySpan,
		KeyQuoted: entry.KeyQuoted,
		KeyTokens: keyTokens,
		Value:     cloneValue(entry.Value),
	}
}

func cloneValue(node *ast.ValueNode) *ast.ValueNode {
	cloned := *node
	if node.Entries != nil {
		cloned.Entries = make(map[string]*ast.EntryNode, len(node.Entries))
		for k, v := range node.Entries {
			cloned.Entries[k] = cloneEntry(v)
		}
	}
	if node.Items != nil {
		cloned.Items = make([]*ast.ValueNode, len(node.Items))
		for i, item := range node.Items {
			cloned.Items[i] = cloneValue(item)
		}
	}
	if node.CmdTokens != nil {
		cloned.CmdTokens = append([]ast.CommandToken(nil), node.CmdTokens...)
	}
	if node.DefTokens != nil {
		cloned.DefTokens = append([]ast.DefToken(nil), node.DefTokens...)
	}
	return &cloned
}
