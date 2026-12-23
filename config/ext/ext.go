package ext

import (
	"slices"
	"strings"
)

var toml = []string{".toml"}

// .kbd and .keymap are intentionally not listed, so they are read as DVK.
var unsupported = slices.Concat(dataFormats, settingsFiles, configLanguages, keyboardTools)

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

func contains(extensions []string, extension string) bool {
	return slices.Contains(extensions, strings.ToLower(extension))
}
