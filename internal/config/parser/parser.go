package parser

import (
	"fmt"
	"io"
	"os"
	"sort"

	"github.com/pelletier/go-toml/v2"

	"github.com/zakuro9715/DvorakZ/internal/config"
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
	if err := toml.NewEncoder(w).Encode(doc.raw); err != nil {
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
		sort.SliceStable(p.issues, func(i, j int) bool {
			left, right := p.issues[i].at, p.issues[j].at
			if left.Path != right.Path {
				return left.Path < right.Path
			}
			if left.Line != right.Line {
				return left.Line < right.Line
			}
			return left.Column < right.Column
		})
		issues := make([]error, len(p.issues))
		for i, issue := range p.issues {
			issues[i] = issue
		}
		return config.Config{}, &ValidationError{issues: issues}
	}
	return loaded, nil
}

type validator struct {
	positions     sourcePositions
	rootSource    *configSource
	issues        []*FieldError
	referenceCost int
}
