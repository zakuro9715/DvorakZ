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
	"github.com/zakuro9715/DvorakZ/config/formats"
	"github.com/zakuro9715/DvorakZ/config/parser/internal/ast"
	"github.com/zakuro9715/DvorakZ/config/parser/internal/dvk"
	"github.com/zakuro9715/DvorakZ/config/parser/internal/toml"
	"github.com/zakuro9715/DvorakZ/keys"
)

const maxIncludeReads = 256

type loadedInclude struct {
	canonical string
	data      []byte
}

type includeTraversal struct {
	lookup        func(string) (string, bool)
	active        map[string]bool
	reads         int
	canonicalRoot string
	// includes holds the files read during the initial load. Warning checks only read this map.
	includes map[string]loadedInclude
	// skipUnreadable continues without includes that cannot be read and sets unreadable.
	skipUnreadable bool
	unreadable     bool
	// envFiles holds the files loaded so far, even if a later include fails.
	envFiles map[string]envFile
	// issues lists the malformed conditions in envFiles.
	issues []*diag.FieldError
	// decoded is shared by the traversals of all environment states.
	decoded map[string]envFile
}

func newIncludeTraversal(lookup func(string) (string, bool), decoded map[string]envFile) *includeTraversal {
	return &includeTraversal{lookup: lookup, active: make(map[string]bool), envFiles: make(map[string]envFile), decoded: decoded}
}

var errSkipInclude = errors.New("skip unreadable include")

func (t *includeTraversal) unreadableInclude(err error) error {
	if !t.skipUnreadable {
		return err
	}
	t.unreadable = true
	return errSkipInclude
}

// decode reuses the result for a file that was already decoded with the same contents.
func (t *includeTraversal) decode(path string, data []byte, format formats.Format) (envFile, error) {
	data = bytes.TrimPrefix(data, []byte("\uFEFF"))
	file, ok := t.decoded[path]
	if !ok || !bytes.Equal(file.source.Data, data) {
		var err error
		if file, err = decodeFile(&ast.Source{Path: path, Data: data}, format); err != nil {
			return envFile{}, err
		}
		t.decoded[path] = file
	}
	// A file included more than once must not report its issues again.
	if _, loaded := t.envFiles[path]; !loaded {
		t.issues = append(t.issues, file.issues...)
	}
	t.envFiles[path] = file
	return file, nil
}

func decodeFile(source *ast.Source, format formats.Format) (envFile, error) {
	var table *ast.ValueNode
	var issues []*diag.FieldError
	var err error
	if format == formats.TOML {
		table, issues, err = toml.Parse(source)
	} else {
		table, err = dvk.Parse(source)
	}
	if err != nil {
		return envFile{}, err
	}
	var scanner envScanner
	scanner.scan(table, envScope{})
	// Only one of them could be used, and the other would disappear silently.
	if scanner.includeLayer != nil && scanner.includeSetting != nil {
		issues = append(issues, diag.NewFieldError(scanner.includeLayer.KeySpan.Location(), ast.IncludeSection, "a layer named \"include\" cannot be defined in a file that uses the include setting"))
	}
	return envFile{source: source, table: table, issues: issues, definitions: scanner.definitions}, nil
}

func loadDocument(path string, data []byte, format formats.Format, traversal *includeTraversal) (ast.Document, error) {
	file, err := traversal.decode(path, data, format)
	if err != nil {
		return ast.Document{}, err
	}
	local := file.resolve(traversal.lookup)
	if local.Include == nil {
		return local, nil
	}

	v := validator{rootSource: file.source}
	paths, pathSpans := v.includePaths(local.Include.Value)
	if len(v.issues) != 0 {
		return ast.Document{}, ast.NewValidationError(v.issues)
	}
	if len(paths) > 0 && path == "" {
		return ast.Document{}, includeValidationError(local.Include.Value.Span, "include requires a configuration file path")
	}
	if len(traversal.active) == 0 && len(paths) > 0 {
		canonical := traversal.canonicalRoot
		if canonical == "" && !traversal.skipUnreadable {
			canonical, _ = canonicalPath(path)
		}
		if canonical != "" {
			traversal.active[canonical] = true
			defer delete(traversal.active, canonical)
		}
	}

	merged := ast.NewDocument(file.source)
	for i, incPath := range paths {
		child, err := resolveAndLoadInclude(path, incPath, pathSpans[i], traversal)
		if errors.Is(err, errSkipInclude) {
			continue
		}
		if err != nil {
			return ast.Document{}, err
		}
		mergeDocument(&merged, child)
	}
	local.Include = nil
	mergeDocument(&merged, local)
	return merged, nil
}

func (v *validator) includePaths(node *ast.ValueNode) ([]string, []ast.Span) {
	items := []*ast.ValueNode{node}
	switch node.Kind {
	case ast.ValueScalar:
	case ast.ValueArray:
		items = node.Items
	case ast.ValueTable, ast.ValueDefBlock, ast.ValueCall, ast.ValueOther:
		v.addError(ast.IncludeSection, node.Span, "include must be a string or an array of strings")
		return nil, nil
	}
	paths := make([]string, len(items))
	spans := make([]ast.Span, len(items))
	for i, item := range items {
		if item.Kind != ast.ValueScalar || item.Scalar == "" {
			v.addError(ast.IncludeSection, item.Span, "include path must be a non-empty string")
		}
		paths[i], spans[i] = item.Scalar, item.Span
	}
	return paths, spans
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
	format, err := formats.FromPath(target)
	if err != nil {
		return ast.Document{}, includeValidationError(sp, fmt.Sprintf("include %q: %v", name, err))
	}
	include, captured := traversal.includes[target]
	if !captured {
		include.canonical, err = canonicalPath(target)
		if errors.Is(err, os.ErrNotExist) {
			return ast.Document{}, traversal.unreadableInclude(includeValidationError(sp, fmt.Sprintf("include %q does not exist", name)))
		}
		if err != nil {
			return ast.Document{}, traversal.unreadableInclude(includeValidationError(sp, fmt.Sprintf("resolve include %q: %v", target, err)))
		}
	}
	if traversal.active[include.canonical] {
		return ast.Document{}, includeValidationError(sp, fmt.Sprintf("include cycle through \"%s\"", target))
	}
	if !captured {
		if err := checkRegularIncludeFile(target, sp, func() (os.FileInfo, error) { return os.Stat(include.canonical) }); err != nil {
			return ast.Document{}, traversal.unreadableInclude(err)
		}
		include.data, err = readRegularIncludeFile(target, include.canonical, sp, readAll)
		if err != nil {
			return ast.Document{}, traversal.unreadableInclude(err)
		}
		if !traversal.skipUnreadable && traversal.includes != nil {
			traversal.includes[target] = include
		}
	}
	traversal.active[include.canonical] = true
	defer delete(traversal.active, include.canonical)
	return loadDocument(target, include.data, format, traversal)
}

// canonicalPath makes path absolute first, because a relative link target with ".." cannot be
// resolved correctly from a working directory that is itself a link.
func canonicalPath(path string) (string, error) {
	absolute, err := filepath.Abs(path)
	if err == nil {
		absolute, err = filepath.EvalSymlinks(absolute)
	}
	return absolute, err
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
	mergeOptionalEntry(&target.App, incoming.App)
	alignLayerKeys(target.Global, incoming.Global)
	mergeOptionalEntry(&target.Global, incoming.Global)
	for name, layer := range incoming.Layers {
		if existing, ok := target.Layers[name]; ok {
			alignLayerKeys(existing, layer)
			mergeEntry(existing, layer, 0)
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
		if section == ast.TapDanceField && inheritsTapDanceTargets(override) {
			// The number of keys must keep matching the inherited targets.
			if incoming.Value.Entries[name] == nil {
				respell(incoming.Value.Entries, override, entry)
			}
			continue
		}
		respell(target.Value.Entries, entry, override)
	}
}

func inheritsTapDanceTargets(override *ast.EntryNode) bool {
	return overridesTapOptions(override.Value) && override.Value.Entries[ast.TapOptionTo] == nil
}

// overridesTapOptions reports whether node can override tap options by key. An empty table
// keeps all of them.
func overridesTapOptions(node *ast.ValueNode) bool {
	return ast.IsTapOptionsTable(node.Entries) || node.IsEmptyTable()
}

// respell moves entry to the key of spelling.
func respell(entries map[string]*ast.EntryNode, entry, spelling *ast.EntryNode) {
	delete(entries, entry.Key)
	// The key is read according to the format of its value.
	value := *entry.Value
	value.FromTOML = spelling.Value.FromTOML
	renamed := *spelling
	renamed.Value = &value
	entries[spelling.Key] = &renamed
}

// keyIdentity returns a value shared by all spellings of the same keys. Invalid keys are reported by validation.
func keyIdentity(section string, entry *ast.EntryNode) (string, bool) {
	if section == ast.TapDanceField {
		return tapDanceIdentity(entry)
	}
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
	mergeEntry(*target, incoming, 0)
}

// bindingDepth is the depth of remaps, taps, and actions entries below a section such as [global].
const bindingDepth = 2

// mergeEntry overrides target with incoming. Sections and tap options merge by key, while
// other values, including action tables, are replaced as a whole.
func mergeEntry(target, incoming *ast.EntryNode, depth int) {
	target.KeySpan = incoming.KeySpan
	target.KeyQuoted = incoming.KeyQuoted
	target.KeyTokens = incoming.KeyTokens
	if !mergesByKey(target.Value, incoming.Value, depth) {
		target.Value = cloneValue(incoming.Value)
		return
	}
	target.Value.Span = incoming.Value.Span
	target.Value.FromTOML = incoming.Value.FromTOML
	for key, entry := range incoming.Value.Entries {
		if existing, ok := target.Value.Entries[key]; ok {
			mergeEntry(existing, entry, depth+1)
		} else {
			target.Value.Entries[key] = cloneEntry(entry)
		}
	}
}

func mergesByKey(target, incoming *ast.ValueNode, depth int) bool {
	if target.Kind != ast.ValueTable || incoming.Kind != ast.ValueTable {
		return false
	}
	return depth < bindingDepth || (ast.IsTapOptionsTable(target.Entries) && overridesTapOptions(incoming))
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
	return &cloned
}
