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

	"github.com/zakuro9715/DvorakZ/config/diag"
	"github.com/zakuro9715/DvorakZ/keys"
)

const maxIncludeReads = 256

type includeTraversal struct {
	active map[string]bool
	reads  int
}

func loadDocument(path string, data []byte, format Format, traversal *includeTraversal) (document, error) {
	source := &configSource{path: path, data: bytes.TrimPrefix(data, []byte("\uFEFF"))}
	var local document
	var err error
	if format == FormatTOML {
		local, err = parseTOMLDocument(source)
	} else {
		local, err = parseDVKDocument(source)
	}
	if err != nil {
		return document{}, err
	}
	if local.include == nil {
		return local, nil
	}

	paths, pathSpans, err := extractIncludePaths(local.include.value)
	if err != nil {
		return document{}, err
	}
	if len(paths) > 0 && path == "" {
		return document{}, includeValidationError(local.include.value.span, "include requires a configuration file path")
	}
	if len(traversal.active) == 0 && len(paths) > 0 {
		if canonical, err := canonicalPath(path); err == nil {
			traversal.active[canonical] = true
			defer delete(traversal.active, canonical)
		}
	}

	merged := newDocument(source)
	for i, incPath := range paths {
		child, err := resolveAndLoadInclude(source.path, incPath, pathSpans[i], traversal)
		if err != nil {
			return document{}, err
		}
		mergeDocument(&merged, child)
	}
	local.include = nil
	mergeDocument(&merged, local)
	return merged, nil
}

func extractIncludePaths(node *valueNode) ([]string, []span, error) {
	switch node.kind {
	case valueScalar:
		if node.scalar == "" {
			return nil, nil, includeValidationError(node.span, "include path must be a non-empty string")
		}
		return []string{node.scalar}, []span{node.span}, nil
	case valueArray:
		paths := make([]string, len(node.items))
		spans := make([]span, len(node.items))
		for i, item := range node.items {
			if item.kind != valueScalar || item.scalar == "" {
				return nil, nil, includeValidationError(item.span, "include path must be a non-empty string")
			}
			paths[i] = item.scalar
			spans[i] = item.span
		}
		return paths, spans, nil
	case valueTable, valueDefBlock, valueCall, valueOther:
	}
	return nil, nil, includeValidationError(node.span, "include must be a string or an array of strings")
}

func resolveAndLoadInclude(basePath, name string, sp span, traversal *includeTraversal) (document, error) {
	return resolveAndLoadIncludeWithOS(runtime.GOOS, basePath, name, sp, traversal, io.ReadAll)
}

func resolveAndLoadIncludeWithOS(goos, basePath, name string, sp span, traversal *includeTraversal, readAll func(io.Reader) ([]byte, error)) (document, error) {
	if traversal.reads >= maxIncludeReads {
		return document{}, includeValidationError(sp, fmt.Sprintf("configuration exceeds the limit of %d includes", maxIncludeReads))
	}
	traversal.reads++
	target := name
	if !filepath.IsAbs(target) {
		target = filepath.Join(filepath.Dir(basePath), target)
	}
	if err := checkWindowsNamespacePath(goos, name, target, sp); err != nil {
		return document{}, err
	}
	format, err := formatForPath(target)
	if err != nil {
		return document{}, includeValidationError(sp, fmt.Sprintf("include %q: %v", name, err))
	}
	canonical, err := canonicalPath(target)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return document{}, includeValidationError(sp, fmt.Sprintf("include %q does not exist", name))
		}
		return document{}, includeValidationError(sp, fmt.Sprintf("resolve include %q: %v", target, err))
	}
	if traversal.active[canonical] {
		return document{}, includeValidationError(sp, fmt.Sprintf("include cycle through %q", target))
	}
	if err := checkRegularIncludeFile(target, sp, func() (os.FileInfo, error) { return os.Stat(canonical) }); err != nil {
		return document{}, err
	}
	data, err := readRegularIncludeFile(target, canonical, sp, readAll)
	if err != nil {
		return document{}, err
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

func checkWindowsNamespacePath(goos, name, target string, sp span) error {
	if goos == "windows" {
		for _, candidate := range []string{name, target} {
			if strings.HasPrefix(strings.ReplaceAll(candidate, `\`, "/"), "//") {
				return includeValidationError(sp, fmt.Sprintf("include %q must use a local path without a Windows namespace prefix", candidate))
			}
		}
	}
	return nil
}

func checkRegularIncludeFile(path string, sp span, stat func() (os.FileInfo, error)) error {
	info, err := stat()
	if err != nil {
		return includeValidationError(sp, fmt.Sprintf("stat include %q: %v", path, err))
	}
	if !info.Mode().IsRegular() {
		return includeValidationError(sp, fmt.Sprintf("include %q must be a regular file", path))
	}
	return nil
}

func readRegularIncludeFile(path, canonical string, sp span, readAll func(io.Reader) ([]byte, error)) ([]byte, error) {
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

func includeValidationError(sp span, message string) error {
	return diag.NewValidationError([]error{
		diag.NewFieldError(sp.location(), "include", message),
	})
}

func mergeDocument(target *document, incoming document) {
	if incoming.startup != nil {
		target.startup = cloneEntry(incoming.startup)
		delete(target.layers, defaultName)
	}
	if incoming.layers[defaultName] != nil {
		target.startup = nil
	}
	mergeOptionalEntry(&target.src, incoming.src)
	alignLayerKeys(target.global, incoming.global)
	mergeOptionalEntry(&target.global, incoming.global)
	for name, layer := range incoming.layers {
		if existing, ok := target.layers[name]; ok {
			alignLayerKeys(existing, layer)
			mergeEntry(existing, layer)
		} else {
			target.layers[name] = cloneEntry(layer)
		}
	}
}

// alignLayerKeys makes entries that incoming overrides under another spelling mergeable by name.
func alignLayerKeys(target, incoming *entryNode) {
	if target == nil || incoming == nil {
		return
	}
	dropOverriddenShifts(target, incoming)
	for _, section := range []string{remapsField, tapsField, tapDanceLabel} {
		alignKeySpellings(section, target.value.entries[section], incoming.value.entries[section])
	}
}

// alignKeySpellings renames target entries to the spelling that incoming uses for the same keys,
// such as "comma" and "{,}".
func alignKeySpellings(section string, target, incoming *entryNode) {
	if target == nil || incoming == nil {
		return
	}
	overriding := make(map[string]*entryNode, len(incoming.value.entries))
	for _, entry := range incoming.value.entries {
		if id, ok := keyIdentity(section, entry); ok {
			overriding[id] = entry
		}
	}
	for _, name := range slices.Sorted(maps.Keys(target.value.entries)) {
		entry := target.value.entries[name]
		id, ok := keyIdentity(section, entry)
		override := overriding[id]
		if !ok || override == nil || target.value.entries[override.key] != nil {
			continue
		}
		delete(target.value.entries, name)
		// The key is read according to the format of its value.
		value := *entry.value
		value.fromTOML = override.value.fromTOML
		renamed := *override
		renamed.value = &value
		target.value.entries[override.key] = &renamed
	}
}

// keyIdentity returns a value shared by all spellings of the same keys. Invalid keys are reported by validation.
func keyIdentity(section string, entry *entryNode) (string, bool) {
	v := validator{rootSource: entry.keySpan.source}
	if section == remapsField {
		chord, ok := v.remapSource(entry, "")
		return tapSequenceKey([]keys.Chord{chord}), ok
	}
	sequence, ok := v.parseChordSequence(entry, "", "", 1)
	return tapSequenceKey(sequence), ok
}

// dropOverriddenShifts removes shifting definitions from target that incoming redefines
// under another spelling, such as "def:ctrl" in TOML and "def-ctrl".
func dropOverriddenShifts(target, incoming *entryNode) {
	overridden := make(map[keys.Chord]bool)
	for field := range incoming.value.entries {
		if cond, ok := shiftCondition(field); ok {
			overridden[cond] = true
		}
	}
	maps.DeleteFunc(target.value.entries, func(field string, _ *entryNode) bool {
		cond, ok := shiftCondition(field)
		return ok && overridden[cond]
	})
}

func shiftCondition(field string) (keys.Chord, bool) {
	if !isShiftingDefinitionField(field) {
		return keys.Chord{}, false
	}
	cond, err := keys.ParseShift(field[4:])
	return cond, err == nil
}

func mergeOptionalEntry(target **entryNode, incoming *entryNode) {
	if incoming == nil {
		return
	}
	if *target == nil {
		*target = cloneEntry(incoming)
		return
	}
	mergeEntry(*target, incoming)
}

func mergeEntry(target, incoming *entryNode) {
	if target.value.kind == valueTable && incoming.value.kind == valueTable {
		mergeTableEntries(target.value.entries, incoming.value.entries)
		return
	}
	target.keySpan = incoming.keySpan
	target.keyQuoted = incoming.keyQuoted
	target.keyTokens = incoming.keyTokens
	target.value = cloneValue(incoming.value)
}

func mergeTableEntries(target, incoming map[string]*entryNode) {
	for key, entry := range incoming {
		if existing, ok := target[key]; ok {
			mergeEntry(existing, entry)
		} else {
			target[key] = cloneEntry(entry)
		}
	}
}

func cloneEntry(entry *entryNode) *entryNode {
	var keyTokens []commandToken
	if entry.keyTokens != nil {
		keyTokens = append([]commandToken(nil), entry.keyTokens...)
	}
	return &entryNode{
		key:       entry.key,
		keySpan:   entry.keySpan,
		keyQuoted: entry.keyQuoted,
		keyTokens: keyTokens,
		value:     cloneValue(entry.value),
	}
}

func cloneValue(node *valueNode) *valueNode {
	cloned := *node
	if node.entries != nil {
		cloned.entries = make(map[string]*entryNode, len(node.entries))
		for k, v := range node.entries {
			cloned.entries[k] = cloneEntry(v)
		}
	}
	if node.items != nil {
		cloned.items = make([]*valueNode, len(node.items))
		for i, item := range node.items {
			cloned.items[i] = cloneValue(item)
		}
	}
	if node.cmdTokens != nil {
		cloned.cmdTokens = append([]commandToken(nil), node.cmdTokens...)
	}
	return &cloned
}
