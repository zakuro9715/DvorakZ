package parser

import (
	"bytes"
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
	var cfg parseOptions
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

func loadFile(path string, format Format, opts ...Option) (config.Config, error) {
	_, loaded, _, err := loadConfig(path, format, opts...)
	return loaded, err
}

func parse(data []byte, format Format, opts ...Option) (config.Config, error) {
	format = format.Canonical()
	if format != FormatDVK && format != FormatTOML {
		return config.Config{}, fmt.Errorf("unsupported config format %q", format)
	}
	_, loaded, err := parseConfig("", data, format, opts...)
	return loaded, err
}

func parseFile(path string, data []byte, opts ...Option) (config.Config, error) {
	format, err := formatForPath(path)
	if err != nil {
		return config.Config{}, fmt.Errorf("load config %q: %w", path, err)
	}
	_, loaded, err := parseConfig(path, data, format, opts...)
	return loaded, err
}

func writeResolvedFile(w io.Writer, path string, input, output Format, opts ...Option) error {
	doc, loaded, input, err := loadConfig(path, input, opts...)
	if err != nil {
		return err
	}
	if output == FormatAuto {
		output = input
	}
	if output == FormatTOML {
		return toml.Write(w, doc, loaded.DefaultLayer)
	}
	if output.Canonical() == FormatDVK {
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
func loadConfig(path string, format Format, opts ...Option) (ast.Document, config.Config, Format, error) {
	var err error
	switch format {
	case FormatAuto:
		format, err = formatForPath(path)
	case FormatDVK, FormatDvorakZ, FormatTOML:
		format = format.Canonical()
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
	doc, loaded, err := parseConfig(path, data, format, opts...)
	return doc, loaded, format, err
}

func parseConfig(path string, data []byte, format Format, opts ...Option) (ast.Document, config.Config, error) {
	cfg := buildParseOptions(opts)
	if cfg.check != nil {
		// The check may run after the caller has reused the buffer.
		data = bytes.Clone(data)
	}
	traversal := newIncludeTraversal(cfg.lookupEnv, make(map[string]envFile))
	if cfg.check != nil || cfg.warn != nil {
		traversal.includes = make(map[string]loadedInclude)
		if path != "" {
			traversal.canonicalRoot, _ = canonicalPath(path)
		}
	}
	doc, err := loadDocument(path, data, format, traversal)
	if err != nil {
		return ast.Document{}, config.Config{}, err
	}
	v := validator{rootSource: doc.Source, issues: traversal.issues}
	loaded, err := v.validate(doc)
	if err != nil {
		return ast.Document{}, config.Config{}, err
	}
	check := WarningCheck{
		path:          path,
		format:        format,
		canonicalRoot: traversal.canonicalRoot,
		data:          data,
		includes:      traversal.includes,
		next:          func() error { return validateEnvStates(path, data, format, traversal) },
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

func (v *validator) validate(doc ast.Document) (config.Config, error) {
	loaded := v.resolve(doc)
	if len(v.issues) != 0 {
		return config.Config{}, ast.NewValidationError(v.issues)
	}
	return loaded, nil
}

// check validates doc without using the resulting configuration.
func (v *validator) check(doc ast.Document) error {
	_, err := v.validate(doc)
	return err
}

type validator struct {
	rootSource    *ast.Source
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
