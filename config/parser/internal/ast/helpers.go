package ast

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/zakuro9715/DvorakZ/config/diag"
	"github.com/zakuro9715/DvorakZ/keys"
)

// Configuration section, field, option, and action names shared across parsers and validators.
const (
	DefaultName      = "default"
	SrcSection       = "src"
	GlobalSection    = "global"
	IncludeSection   = "include"
	AppSection       = "app"
	AppNotField      = "not"
	DefField         = "def"
	ActionsField     = "actions"
	RemapsField      = "remaps"
	TapsField        = "taps"
	TapDanceField    = "tap-dance"
	TapOptionTo      = "to"
	TapOptionTimeout = "timeout"
	LayerKeyword     = "layer"

	KeysActionName             = "keys"
	SendKeysActionName         = "send-keys"
	UnicodeActionName          = "unicode"
	WheelActionName            = "wheel"
	DelayActionName            = "delay"
	LayerSwitchActionName      = "layer-switch"
	LayerToggleActionName      = "layer-toggle"
	NoopActionName             = "noop"
	ExitActionName             = "exit"
	PauseActionName            = "pause"
	ResumeActionName           = "resume"
	PassthroughActionName      = "passthrough"
	PassthroughShorthand       = "_"
	ClipboardActionName        = "clipboard"
	ClipboardClearActionName   = "clipboard-clear"
	ClipboardSaveActionName    = "clipboard-save"
	ClipboardRestoreActionName = "clipboard-restore"
	ClipboardSwapActionName    = "clipboard-swap"
)

// LayerFields lists the supported field names within a layer or global section.
var LayerFields = []string{DefField, ActionsField, RemapsField, TapsField, TapDanceField}

// NoArgActions lists the built-in actions that take no arguments.
var NoArgActions = []string{
	NoopActionName,
	ExitActionName,
	PauseActionName,
	ResumeActionName,
	PassthroughActionName,
	PassthroughShorthand,
	ClipboardClearActionName,
}

// ClipboardSlotActions lists the built-in actions that take optional clipboard IDs.
var ClipboardSlotActions = []string{
	ClipboardSaveActionName,
	ClipboardRestoreActionName,
	ClipboardSwapActionName,
}

func isShiftingDefinitionField(name string) bool {
	return strings.HasPrefix(name, "def-") || strings.HasPrefix(name, "def:")
}

func isTapOptionsTable(entries map[string]*EntryNode) bool {
	_, hasTo := entries[TapOptionTo]
	_, hasTimeout := entries[TapOptionTimeout]
	return hasTo || hasTimeout
}

func isNoArgAction(name string) bool {
	return slices.Contains(NoArgActions, name)
}

func isDelayShorthand(s string) bool {
	if len(s) < 2 || strings.ContainsAny(s, " \t\r\n") {
		return false
	}
	last := s[len(s)-1]
	if last != 's' && last != 'm' && last != 'h' {
		return false
	}
	rest := strings.TrimLeft(s, "+-")
	if len(rest) < 2 || len(s)-len(rest) > 1 {
		return false
	}
	if rest[0] == '.' {
		return len(rest) >= 3 && rest[1] >= '0' && rest[1] <= '9'
	}
	return rest[0] >= '0' && rest[0] <= '9'
}

func isActionWord(word string) bool {
	return isNoArgAction(word) ||
		slices.Contains(ClipboardSlotActions, word) ||
		isDelayShorthand(word) ||
		(strings.HasPrefix(word, "@") && word != "@")
}

func unescapeKeyName(name string) (string, error) {
	if !strings.ContainsAny(name, "{}") {
		return name, nil
	}
	if len(name) < 3 || name[0] != '{' || name[len(name)-1] != '}' {
		return "", fmt.Errorf("%q must be enclosed by one pair of braces", name)
	}
	inner := name[1 : len(name)-1]
	if inner == "" || strings.ContainsAny(inner, "{}") {
		return "", fmt.Errorf("%q contains invalid braces", name)
	}
	return inner, nil
}

func unescapeRemapKey(name string) (string, error) {
	if name != "" && strings.IndexAny(name, "{}") == len(name)-1 {
		if len(name) == 1 || strings.ContainsRune("-+", rune(name[len(name)-2])) {
			return name, nil
		}
		if _, err := keys.ParseChord(name); err == nil {
			return name, nil
		}
	}
	return unescapeKeyName(name)
}

func newValidationError(fields []*diag.FieldError) error {
	slices.SortStableFunc(fields, func(a, b *diag.FieldError) int {
		first, second := a.Location(), b.Location()
		return cmp.Or(
			cmp.Compare(first.Path, second.Path),
			cmp.Compare(first.Line, second.Line),
			cmp.Compare(first.Column, second.Column),
		)
	})
	issues := make([]error, len(fields))
	for i, field := range fields {
		issues[i] = field
	}
	return diag.NewValidationError(issues)
}
