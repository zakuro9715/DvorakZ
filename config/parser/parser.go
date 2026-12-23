package parser

import (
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
}

func withLookupEnv(fn func(string) (string, bool)) Option {
	return func(o *parseOptions) {
		o.lookupEnv = fn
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
	if loaded.DefaultLayer != "" {
		meta, ok := doc.raw["meta"].(map[string]any)
		if !ok {
			meta = make(map[string]any)
			doc.raw["meta"] = meta
		}
		meta["default"] = loaded.DefaultLayer
	}
	if err := toml.NewEncoder(w).Encode(doc.raw); err != nil {
		return fmt.Errorf("write resolved config: %w", err)
	}
	return nil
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
	doc, err := loadDocument(path, data, &includeTraversal{active: make(map[string]bool)}, cfg.lookupEnv)
	if err != nil {
		return document{}, config.Config{}, err
	}
	allLayers, allActions, inactiveActions, hasSkippedInclude := collectKnownSymbols(doc.raw, doc.inactive)
	p := validator{
		positions:         doc.positions,
		rootSource:        doc.source,
		issues:            doc.issues,
		allLayers:         allLayers,
		allActions:        allActions,
		inactiveActions:   inactiveActions,
		hasSkippedInclude: hasSkippedInclude,
	}
	loaded, err := p.validate(doc.raw, doc.inactive)
	return doc, loaded, err
}

func (p *validator) validate(raw map[string]any, inactive []inactiveBranch) (config.Config, error) {
	loaded := p.resolve(raw)
	p.resolveUniqueInactiveActions(raw, loaded)
	for _, branch := range inactive {
		p.validateInactive(branch)
	}
	if len(p.issues) != 0 {
		slices.SortStableFunc(p.issues, func(a, b *diag.FieldError) int {
			first, second := a.Location(), b.Location()
			return cmp.Or(
				cmp.Compare(first.Path, second.Path),
				cmp.Compare(first.Line, second.Line),
				cmp.Compare(first.Column, second.Column),
			)
		})
		issues := make([]error, len(p.issues))
		for i, issue := range p.issues {
			issues[i] = issue
		}
		return config.Config{}, diag.NewValidationError(issues)
	}
	return loaded, nil
}

type validator struct {
	positions               sourcePositions
	rootSource              *configSource
	issues                  []*diag.FieldError
	referenceCost           int
	layers                  map[string]bool
	source                  []keys.Key
	scope                   config.ActionScope
	inactive                bool
	partialTapOptions       bool
	currentSection          string
	allLayers               map[string]bool
	allActions              map[string]map[string]int
	inactiveActions         map[string]map[string]inactiveActionDef
	uniqueActions           map[string]config.Actions
	validatedUniqueInactive map[string]map[string]bool
	skipUniqueActions       bool
	hasSkippedInclude       bool
}
