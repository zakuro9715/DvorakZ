package formats

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
)

var tomlExtensions = []string{".toml"}

// .kbd and .keymap are intentionally not listed, so they are read as DVK.
var unsupportedExtensions = slices.Concat(dataFormats, settingsFiles, configLanguages, keyboardTools)

var dataFormats = []string{
	".yaml", ".yml",
	".json", ".jsonc", ".json5", ".hjson",
	".jsonl", ".ndjson", // JSON Lines
	".xml",
	".csv", ".tsv",
}

var settingsFiles = []string{
	".ini",
	".properties", // Java
	".plist",      // macOS property list
	".env",
}

var configLanguages = []string{
	".hcl", ".tf", ".tfvars", // HCL and Terraform
	".kdl",
	".ron", // Rusty Object Notation
	".cue",
	".dhall",
	".jsonnet", ".libsonnet",
	".pkl",
	".nix",
	".ncl", // Nickel
	".bcl",
	".edn", // Clojure
	".hocon",
}

var keyboardTools = []string{
	".ahk", ".ahk1", ".ahk2", // AutoHotkey
	".au3",                      // AutoIt
	".reg",                      // Windows Registry
	".klc",                      // Microsoft Keyboard Layout Creator
	".vil",                      // Vial
	".dts", ".dtsi", ".overlay", // Devicetree (ZMK)
}

func parse(name string) (Format, error) {
	format := Format(name).Canonical()
	if format != DVK && format != TOML {
		return "", fmt.Errorf("unsupported config format %q", name)
	}
	return format, nil
}

func fromPath(path string) (Format, error) {
	extension := strings.ToLower(filepath.Ext(path))
	switch {
	case slices.Contains(tomlExtensions, extension):
		return TOML, nil
	case slices.Contains(unsupportedExtensions, extension):
		return "", fmt.Errorf("unsupported config format %q; use .dvk or .toml", extension)
	default:
		return DVK, nil
	}
}

func resolve(path string, format Format) (Format, error) {
	if format == Auto {
		return fromPath(path)
	}
	return parse(string(format))
}
