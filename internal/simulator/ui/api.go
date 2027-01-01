// Package ui provides shared desktop simulator state and helpers for TUI and GUI frontends.
package ui

import (
	"os/exec"

	"github.com/zakuro9715/DvorakZ/config/formats"
	"github.com/zakuro9715/DvorakZ/internal/simulator"
)

// LookupKeyboardLayout returns the keyboard layout for name (us, jis, de, or fr).
func LookupKeyboardLayout(name string) (KeyboardLayout, error) {
	return lookupKeyboardLayout(name)
}

// USKeyboardLayout returns the base US QWERTY punctuation mapping.
func USKeyboardLayout() KeyboardLayout {
	return usKeyboardLayout
}

// MainKeyboardRows returns the row layout of the main ANSI keyboard cluster.
func MainKeyboardRows() [][]KeySpec {
	return mainKeyboardRows()
}

// NavKeyboardRows returns the row layout of the navigation and arrow key cluster.
func NavKeyboardRows() [][]KeySpec {
	return navKeyboardRows()
}

// AllPreviewKeys returns the canonical names of all keys shown on the virtual keyboard.
func AllPreviewKeys() []string {
	return allPreviewKeys()
}

// IsModifierKeyName reports whether name is a canonical modifier key name.
func IsModifierKeyName(name string) bool {
	return isModifierKeyName(name)
}

// RuneToKeyName converts a rune to a canonical key name and whether it implies Shift.
func RuneToKeyName(r rune) (string, bool, bool) {
	return runeToKeyName(r)
}

// ResolvePrintableChar maps an output key name and shift/caps state to a printable character.
func ResolvePrintableChar(keyName string, shifted, capsLock bool) (string, bool) {
	return resolvePrintableChar(keyName, shifted, capsLock)
}

// NewConfigPicker creates a configuration file picker starting near configPath.
func NewConfigPicker(configPath string) (ConfigPicker, error) {
	return newConfigPicker(configPath)
}

// IsConfigFileName reports whether name has a supported configuration file extension.
func IsConfigFileName(name string) bool {
	return isConfigFileName(name)
}

// DisplayConfigPath formats path relative to the working directory when shorter.
func DisplayConfigPath(path string) string {
	return displayConfigPath(path)
}

// SplitCommand splits a command line string into executable and argument tokens.
func SplitCommand(command string) []string {
	return splitCommand(command)
}

// ResolveEditorCommand resolves the external editor command and base arguments.
func ResolveEditorCommand(getenv func(string) string, lookPath func(string) (string, error)) (string, []string) {
	return resolveEditorCommand(getenv, lookPath)
}

// DefaultEditorCmd builds an exec.Cmd for editing path with the user's preferred editor.
func DefaultEditorCmd(path string) *exec.Cmd {
	return defaultEditorCmd(path)
}

// IsGUIEditor reports whether cmd launches a known GUI editor executable.
func IsGUIEditor(cmd *exec.Cmd) bool {
	return isGUIEditor(cmd)
}

// WriteConfigFile writes source to path, creating parent directories and atomically replacing existing files.
func WriteConfigFile(path, source string) error {
	return writeConfigFile(path, source)
}

// SameFile reports whether paths a and b refer to the same existing file.
func SameFile(a, b string) bool {
	return sameFile(a, b)
}

// ExpandHome expands a leading "~" path component to the user's home directory.
func ExpandHome(path string) (string, error) {
	return expandHome(path)
}

// FormatLabel returns the uppercase display name for format.
func FormatLabel(format formats.Format) string {
	return formatLabel(format)
}

// ToggleFormat returns the other configuration format between DVK and TOML.
func ToggleFormat(format formats.Format) formats.Format {
	return toggleFormat(format)
}

// FilterLogEvents returns either all events or only non-input events when outputOnly is true.
func FilterLogEvents(events []simulator.LogEvent, outputOnly bool) []simulator.LogEvent {
	return filterLogEvents(events, outputOnly)
}

// AppendLogEvents appends added events to events and trims the oldest entries past MaxLogEntries.
func AppendLogEvents(events, added []simulator.LogEvent) []simulator.LogEvent {
	return appendLogEvents(events, added)
}
