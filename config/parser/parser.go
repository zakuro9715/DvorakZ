package parser

import (
	"cmp"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/config/diag"
	"github.com/zakuro9715/DvorakZ/keys"
)

// unsupportedExtensions lists well-known formats that would otherwise be misread as DVK.
var unsupportedExtensions = []string{
	".yaml", ".yml", ".json", ".jsonc", ".json5", ".xml",
	".hjson", ".jsonl", ".ndjson", ".csv", ".tsv",
	".ini", ".properties", ".plist", ".env",
	".hcl", ".kdl", ".ron", ".cue", ".dhall", ".jsonnet", ".pkl", ".nix",
	".libsonnet", ".tf", ".tfvars", ".ncl", ".bcl", ".edn", ".hocon",
	".ahk", ".ahk1", ".ahk2", ".au3", ".reg", ".klc", ".vil", ".dts", ".dtsi", ".overlay",
}

func loadFile(path string) (config.Config, error) {
	_, loaded, err := loadConfig(path)
	return loaded, err
}

func parse(data []byte, format Format) (config.Config, error) {
	switch format {
	case FormatDVK, FormatTOML:
		_, loaded, err := parseConfig("", data, format)
		return loaded, err
	default:
		return config.Config{}, fmt.Errorf("unsupported config format %q", format)
	}
}

func parseFile(path string, data []byte) (config.Config, error) {
	format, err := formatForPath(path)
	if err != nil {
		return config.Config{}, fmt.Errorf("load config %q: %w", path, err)
	}
	_, loaded, err := parseConfig(path, data, format)
	return loaded, err
}

func writeResolvedFile(w io.Writer, path string) error {
	if format, err := formatForPath(path); err != nil || format != FormatTOML {
		return fmt.Errorf("write resolved config: unsupported format for %q (only .toml is supported)", path)
	}
	doc, loaded, err := loadConfig(path)
	if err != nil {
		return err
	}
	return doc.writeTOML(w, loaded.DefaultLayer)
}

func formatForPath(path string) (Format, error) {
	ext := strings.ToLower(filepath.Ext(path))
	if ext == ".toml" {
		return FormatTOML, nil
	}
	if slices.Contains(unsupportedExtensions, ext) {
		return "", fmt.Errorf("unsupported config format %q; use .dvk or .toml", ext)
	}
	return FormatDVK, nil
}

func loadConfig(path string) (document, config.Config, error) {
	format, err := formatForPath(path)
	if err != nil {
		return document{}, config.Config{}, fmt.Errorf("load config %q: %w", path, err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return document{}, config.Config{}, fmt.Errorf("read config %q: %w", path, err)
	}
	return parseConfig(path, data, format)
}

func parseConfig(path string, data []byte, format Format) (document, config.Config, error) {
	doc, err := loadDocument(path, data, format, &includeTraversal{active: make(map[string]bool)})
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
