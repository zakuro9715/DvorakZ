package parser

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/config/ast"
	"github.com/zakuro9715/DvorakZ/config/diag"
	"github.com/zakuro9715/DvorakZ/config/ext"
	"github.com/zakuro9715/DvorakZ/config/parser/dvk"
	"github.com/zakuro9715/DvorakZ/config/parser/toml"
	"github.com/zakuro9715/DvorakZ/keys"
)

func loadFile(path string, format Format) (config.Config, error) {
	_, loaded, _, err := loadConfig(path, format)
	return loaded, err
}

func parse(data []byte, format Format) (config.Config, error) {
	if format != FormatDVK && format != FormatTOML {
		return config.Config{}, fmt.Errorf("unsupported config format %q", format)
	}
	_, loaded, err := parseConfig("", data, format)
	return loaded, err
}

func parseFile(path string, data []byte) (config.Config, error) {
	format, err := formatForPath(path)
	if err != nil {
		return config.Config{}, fmt.Errorf("load config %q: %w", path, err)
	}
	_, loaded, err := parseConfig(path, data, format)
	return loaded, err
}

func writeResolvedFile(w io.Writer, path string, input, output Format) error {
	doc, loaded, input, err := loadConfig(path, input)
	if err != nil {
		return err
	}
	if output == FormatAuto {
		output = input
	}
	if output == FormatTOML {
		return toml.Write(w, doc, loaded.DefaultLayer)
	}
	if output == FormatDVK {
		return dvk.Write(w, doc, loaded.DefaultLayer)
	}
	return fmt.Errorf("unsupported config format %q", output)
}

func formatForPath(path string) (Format, error) {
	extension := filepath.Ext(path)
	switch {
	case ext.IsTOML(extension):
		return FormatTOML, nil
	case ext.IsUnsupported(extension):
		return "", fmt.Errorf("unsupported config format %q; use .dvk or .toml", strings.ToLower(extension))
	default:
		return FormatDVK, nil
	}
}

// loadConfig also returns the format that was used, which differs from format for FormatAuto.
func loadConfig(path string, format Format) (ast.Document, config.Config, Format, error) {
	var err error
	switch format {
	case FormatAuto:
		format, err = formatForPath(path)
	case FormatDVK, FormatTOML:
	default:
		err = fmt.Errorf("unsupported config format %q", format)
	}
	if err != nil {
		return ast.Document{}, config.Config{}, "", fmt.Errorf("load config %q: %w", path, err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return ast.Document{}, config.Config{}, "", fmt.Errorf("read config %q: %w", path, err)
	}
	doc, loaded, err := parseConfig(path, data, format)
	return doc, loaded, format, err
}

func parseConfig(path string, data []byte, format Format) (ast.Document, config.Config, error) {
	doc, err := loadDocument(path, data, format, &includeTraversal{active: make(map[string]bool)})
	if err != nil {
		return ast.Document{}, config.Config{}, err
	}
	v := validator{rootSource: doc.Source}
	loaded, err := v.validate(doc)
	return doc, loaded, err
}

func (v *validator) validate(doc ast.Document) (config.Config, error) {
	loaded := v.resolve(doc)
	if len(v.issues) != 0 {
		return config.Config{}, ast.NewValidationError(v.issues)
	}
	return loaded, nil
}

type validator struct {
	rootSource    *ast.Source
	issues        []*diag.FieldError
	referenceCost int
	layers        map[string]bool
	source        []keys.Key
	scope         config.ActionScope
}
