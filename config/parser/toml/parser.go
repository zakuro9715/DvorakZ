// Package toml parses DvorakZ TOML configuration files.
package toml

import (
	"cmp"
	"fmt"
	"io"
	"os"
	"slices"

	gotoml "github.com/pelletier/go-toml/v2"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/config/diag"
	"github.com/zakuro9715/DvorakZ/keys"
)

// LoadFile reads, parses, and validates a configuration file.
func LoadFile(path string) (config.Config, error) {
	_, loaded, err := loadValidatedFile(path)
	return loaded, err
}

// WriteResolvedFile writes the validated configuration with includes expanded.
func WriteResolvedFile(w io.Writer, path string) error {
	doc, loaded, err := loadValidatedFile(path)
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
	if err := gotoml.NewEncoder(w).Encode(doc.raw); err != nil {
		return fmt.Errorf("write resolved config: %w", err)
	}
	return nil
}

func loadValidatedFile(path string) (document, config.Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return document{}, config.Config{}, fmt.Errorf("read config %q: %w", path, err)
	}
	return parseDocument(path, data)
}

// Parse decodes TOML and validates action references and configured bindings.
func Parse(data []byte) (config.Config, error) {
	return ParseFile("", data)
}

// ParseFile validates configuration bytes and attaches path to diagnostics.
func ParseFile(path string, data []byte) (config.Config, error) {
	_, loaded, err := parseDocument(path, data)
	return loaded, err
}

func parseDocument(path string, data []byte) (document, config.Config, error) {
	doc, err := loadDocument(path, data, &includeTraversal{active: make(map[string]bool)})
	if err != nil {
		return document{}, config.Config{}, err
	}
	p := validator{positions: doc.positions, rootSource: doc.source}
	loaded, err := p.validate(doc.raw)
	return doc, loaded, err
}

func (p *validator) validate(raw map[string]any) (config.Config, error) {
	loaded := p.resolve(raw)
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
	positions     sourcePositions
	rootSource    *configSource
	issues        []*diag.FieldError
	referenceCost int
	layers        map[string]bool
	source        []keys.Key
	scope         config.ActionScope
}
