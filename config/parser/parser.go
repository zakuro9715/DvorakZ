package parser

import (
	"bytes"
	"cmp"
	"fmt"
	"io"
	"os"
	"slices"

	"github.com/pelletier/go-toml/v2"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/config/diag"
	"github.com/zakuro9715/DvorakZ/keys"
)

type parseOptions struct {
	lookupEnv func(string) (string, bool)
	warn      func(error)
	check     *WarningCheck
}

func withLookupEnv(fn func(string) (string, bool)) Option {
	return func(o *parseOptions) {
		o.lookupEnv = fn
	}
}

func withWarnings(fn func(error)) Option {
	return func(o *parseOptions) {
		o.warn = fn
	}
}

func withWarningCheck(check *WarningCheck) Option {
	return func(o *parseOptions) {
		o.check = check
	}
}

func buildParseOptions(opts []Option) parseOptions {
	cfg := parseOptions{lookupEnv: os.LookupEnv}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	if cfg.lookupEnv == nil {
		cfg.lookupEnv = os.LookupEnv
	}
	return cfg
}

func loadFile(path string, opts ...Option) (config.Config, error) {
	_, loaded, err := loadValidatedFile(path, opts...)
	return loaded, err
}

func writeResolvedFile(w io.Writer, path string, opts ...Option) error {
	doc, loaded, err := loadValidatedFile(path, opts...)
	if err != nil {
		return err
	}
	if loaded.DefaultLayer != "" && loaded.DefaultLayer != defaultField {
		doc.raw[defaultField] = loaded.DefaultLayer
	}
	dropEmptyApps(doc.raw)
	if err := toml.NewEncoder(w).Encode(doc.raw); err != nil {
		return fmt.Errorf("write resolved config: %w", err)
	}
	return nil
}

// dropEmptyApps removes the entries that validation ignored because none of their env conditions
// match. Without the conditions, they would be invalid.
func dropEmptyApps(raw map[string]any) {
	entries, ok := raw[appSection].([]any)
	if !ok {
		return
	}
	isEmpty := func(entry any) bool { return len(entry.(map[string]any)) == 0 }
	entries = slices.DeleteFunc(entries, isEmpty)
	for _, entry := range entries {
		table := entry.(map[string]any)
		if not, ok := table["not"].([]any); ok {
			table["not"] = slices.DeleteFunc(not, isEmpty)
		}
	}
	raw[appSection] = entries
}

func loadValidatedFile(path string, opts ...Option) (document, config.Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return document{}, config.Config{}, fmt.Errorf("read config %q: %w", path, err)
	}
	return parseDocument(path, data, opts...)
}

func parseFile(path string, data []byte, opts ...Option) (config.Config, error) {
	_, loaded, err := parseDocument(path, data, opts...)
	return loaded, err
}

func parseDocument(path string, data []byte, opts ...Option) (document, config.Config, error) {
	cfg := buildParseOptions(opts)
	if cfg.check != nil {
		// The check may run after the caller has reused the buffer.
		data = bytes.Clone(data)
	}
	traversal := newIncludeTraversal(make(map[string]envFile))
	if cfg.check != nil || cfg.warn != nil {
		traversal.includes = make(map[string]loadedInclude)
		if path != "" {
			traversal.canonicalRoot, _ = canonicalPath(path)
		}
	}
	doc, err := loadDocument(path, data, traversal, cfg.lookupEnv)
	if err != nil {
		return document{}, config.Config{}, err
	}
	p := validator{positions: doc.positions, rootSource: doc.source, issues: doc.issues}
	loaded := p.resolve(doc.raw)
	if len(p.issues) != 0 {
		return document{}, config.Config{}, newSortedValidationError(p.issueErrors())
	}
	check := WarningCheck{
		path:          path,
		canonicalRoot: traversal.canonicalRoot,
		data:          data,
		includes:      traversal.includes,
		next: func() error {
			issues := validateEnvStates(path, data, traversal, cfg.lookupEnv)
			if len(issues) == 0 {
				return nil
			}
			return newSortedValidationError(issues)
		},
	}
	if cfg.check != nil && !cfg.check.sameInput(check) {
		*cfg.check = check
	}
	if cfg.warn != nil {
		if warnings := check.next(); warnings != nil {
			cfg.warn(warnings)
		}
	}
	return doc, loaded, nil
}

func (p *validator) issueErrors() []error {
	issues := make([]error, len(p.issues))
	for i, issue := range p.issues {
		issues[i] = issue
	}
	return issues
}

func issueLocation(err error) diag.Location {
	var at diag.Location
	if located, ok := err.(interface{ Location() diag.Location }); ok {
		at = located.Location()
	}
	return at
}

func newSortedValidationError(issues []error) error {
	slices.SortStableFunc(issues, func(a, b error) int {
		first, second := issueLocation(a), issueLocation(b)
		return cmp.Or(
			cmp.Compare(first.Path, second.Path),
			cmp.Compare(first.Line, second.Line),
			cmp.Compare(first.Column, second.Column),
		)
	})
	return diag.NewValidationError(issues)
}

type validator struct {
	positions     sourcePositions
	rootSource    *configSource
	issues        []*diag.FieldError
	referenceCost int
	layers        map[string]bool
	source        []keys.Key
	scope         config.ActionScope
	// otherEnv is set when validating a state other than the current environment.
	otherEnv bool
	// standalone is set when validating a definition without the rest of the configuration.
	// Problems that depend on other definitions are then ignored.
	standalone bool
}
