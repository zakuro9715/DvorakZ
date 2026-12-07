package parser

import (
	"fmt"
	"os"
	"sort"

	"github.com/zakuro9715/DvorakZ/internal/config"
)

// LoadFile reads, parses, and validates a configuration file.
func LoadFile(path string) (config.Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return config.Config{}, fmt.Errorf("read config %q: %w", path, err)
	}
	return ParseFile(path, data)
}

// Parse decodes TOML and validates action references and configured bindings.
func Parse(data []byte) (config.Config, error) {
	return ParseFile("", data)
}

// ParseFile validates configuration bytes and attaches path to diagnostics.
func ParseFile(path string, data []byte) (config.Config, error) {
	document, err := loadDocument(path, data, &includeTraversal{active: make(map[string]bool)})
	if err != nil {
		return config.Config{}, err
	}
	p := validator{positions: document.positions, rootSource: document.source}
	return p.validate(document.raw)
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
