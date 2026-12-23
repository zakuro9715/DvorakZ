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

func loadFile(path string, isTOML bool) (document, config.Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return document{}, config.Config{}, fmt.Errorf("read config %q: %w", path, err)
	}
	return parseFile(path, data, isTOML)
}

func parseFile(path string, data []byte, isTOML bool) (document, config.Config, error) {
	doc, err := loadDocument(path, data, isTOML, &includeTraversal{active: make(map[string]bool), tomlOnly: isTOML})
	if err != nil {
		return document{}, config.Config{}, err
	}
	v := validator{rootSource: doc.source}
	loaded, err := v.validate(doc)
	return doc, loaded, err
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
