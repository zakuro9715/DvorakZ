package parser

import (
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/config/parser/dvk"
)

func loadFile(path string) (config.Config, error) {
	if formatForPath(path) == FormatTOML {
		return dvk.LoadTOMLFile(path)
	}
	return dvk.LoadFile(path)
}

func parse(data []byte, format Format) (config.Config, error) {
	switch format {
	case FormatDVK:
		return dvk.Parse(data)
	case FormatTOML:
		return dvk.ParseTOMLFile("", data)
	default:
		return config.Config{}, fmt.Errorf("unsupported config format %q", format)
	}
}

func parseFile(path string, data []byte) (config.Config, error) {
	if formatForPath(path) == FormatTOML {
		return dvk.ParseTOMLFile(path, data)
	}
	return dvk.ParseFile(path, data)
}

func writeResolvedFile(w io.Writer, path string) error {
	if formatForPath(path) != FormatTOML {
		return fmt.Errorf("write resolved config: unsupported format for %q (only .toml is supported)", path)
	}
	return dvk.WriteResolvedTOMLFile(w, path)
}

func formatForPath(path string) Format {
	if strings.EqualFold(filepath.Ext(path), ".toml") {
		return FormatTOML
	}
	return FormatDVK
}
