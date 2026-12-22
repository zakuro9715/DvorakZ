// Package dvk parses DvorakZ .dvk configuration files.
package dvk

import (
	"cmp"
	"fmt"
	"os"
	"slices"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/config/diag"
	"github.com/zakuro9715/DvorakZ/keys"
)

// LoadFile reads, parses, and validates a .dvk configuration file.
func LoadFile(path string) (config.Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return config.Config{}, fmt.Errorf("read config %q: %w", path, err)
	}
	return ParseFile(path, data)
}

// Parse parses and validates .dvk configuration bytes.
func Parse(data []byte) (config.Config, error) {
	return ParseFile("", data)
}

// ParseFile parses and validates .dvk configuration bytes and attaches path to diagnostics.
func ParseFile(path string, data []byte) (config.Config, error) {
	doc, err := loadDocument(path, data, false, &includeTraversal{active: make(map[string]bool)})
	if err != nil {
		return config.Config{}, err
	}
	v := validator{rootSource: doc.source}
	return v.validate(doc)
}

func (v *validator) validate(doc document) (config.Config, error) {
	loaded := v.resolve(doc)
	if len(v.issues) != 0 {
		slices.SortStableFunc(v.issues, func(a, b *diag.FieldError) int {
			first, second := a.Location(), b.Location()
			return cmp.Or(
				cmp.Compare(first.Path, second.Path),
				cmp.Compare(first.Line, second.Line),
				cmp.Compare(first.Column, second.Column),
			)
		})
		issues := make([]error, len(v.issues))
		for i, issue := range v.issues {
			issues[i] = issue
		}
		return config.Config{}, diag.NewValidationError(issues)
	}
	return loaded, nil
}

type validator struct {
	rootSource    *configSource
	issues        []*diag.FieldError
	referenceCost int
	layers        map[string]bool
	source        []keys.Key
	scope         config.ActionScope
}
