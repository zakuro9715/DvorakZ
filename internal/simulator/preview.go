package simulator

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/keyboard"
	"github.com/zakuro9715/DvorakZ/keys"
)

const (
	bindingKindPassthrough = "passthrough"
	bindingKindRemap       = "remap"
	bindingKindLayerToggle = "layer-toggle"
	bindingKindLayerSwitch = "layer-switch"
	bindingKindAction      = "action"
	bindingKindControl     = "control"
	bindingKindNoop        = "noop"
)

// BindingInfo summarizes a key's effective binding for UI display.
type BindingInfo struct {
	Kind   string `json:"kind"`
	Label  string `json:"label"`
	Detail string `json:"detail,omitempty"`
}

func formatBindingPreview(preview keyboard.BindingPreview) BindingInfo {
	if preview.Passthrough {
		return BindingInfo{Kind: bindingKindPassthrough, Label: ""}
	}

	if isSingleHoldRemap(preview) {
		label := formatHoldKeys(preview.Steps[0].Keys)
		return BindingInfo{Kind: bindingKindRemap, Label: label, Detail: "remap: " + label}
	}
	if len(preview.Steps) == 0 && preview.ToggleLayer != "" && preview.SwitchLayer == "" {
		return BindingInfo{
			Kind:   bindingKindLayerToggle,
			Label:  "⇅ " + preview.ToggleLayer,
			Detail: "layer-toggle: " + preview.ToggleLayer,
		}
	}
	if len(preview.Steps) == 0 && preview.SwitchLayer != "" && preview.ToggleLayer == "" {
		return BindingInfo{
			Kind:   bindingKindLayerSwitch,
			Label:  "→ " + preview.SwitchLayer,
			Detail: "layer-switch: " + preview.SwitchLayer,
		}
	}
	if isSingleControlStep(preview) {
		label := formatControlAction(preview.Steps[0].Control)
		return BindingInfo{Kind: bindingKindControl, Label: label, Detail: label}
	}
	if len(preview.Steps) == 0 && preview.SwitchLayer == "" && preview.ToggleLayer == "" {
		return BindingInfo{Kind: bindingKindNoop, Label: "∅", Detail: "noop"}
	}

	return formatActionPreview(preview)
}

func isSingleHoldRemap(preview keyboard.BindingPreview) bool {
	if preview.SwitchLayer != "" || preview.ToggleLayer != "" || len(preview.Steps) != 1 {
		return false
	}
	step := preview.Steps[0]
	return len(step.Taps) == 0 && step.Text == "" && step.Wheel == (keys.Key{}) && step.Delay == 0 && step.Control == 0 && step.Clipboard == 0
}

func isSingleControlStep(preview keyboard.BindingPreview) bool {
	return preview.SwitchLayer == "" &&
		preview.ToggleLayer == "" &&
		len(preview.Steps) == 1 &&
		preview.Steps[0].Control != 0
}

func formatActionPreview(preview keyboard.BindingPreview) BindingInfo {
	details := make([]string, 0, len(preview.Steps)+2)
	var firstLabel string
	for _, step := range preview.Steps {
		short, full := describeStep(step)
		if firstLabel == "" {
			firstLabel = short
		}
		details = append(details, full)
	}
	if preview.SwitchLayer != "" {
		if firstLabel == "" {
			firstLabel = "→ " + preview.SwitchLayer
		}
		details = append(details, "switch: "+preview.SwitchLayer)
	}
	if preview.ToggleLayer != "" {
		details = append(details, "toggle: "+preview.ToggleLayer)
	}
	return BindingInfo{
		Kind:   bindingKindAction,
		Label:  firstLabel,
		Detail: strings.Join(details, " → "),
	}
}

func describeStep(step keyboard.StepPreview) (string, string) {
	if step.Control != 0 {
		label := formatControlAction(step.Control)
		return label, label
	}
	if step.Clipboard != 0 {
		return describeClipboardStep(step)
	}
	if step.Delay > 0 {
		label := step.Delay.String()
		return "⏱ " + label, "delay " + label
	}
	if len(step.Taps) > 0 {
		chords := make([]string, len(step.Taps))
		for i, chord := range step.Taps {
			chords[i] = formatHoldKeys(append(chord.Modifiers.Keys(), chord.Key))
		}
		joined := strings.Join(chords, " ")
		return "» " + joined, "send-keys: " + joined
	}
	if step.Text != "" {
		return step.Text, "unicode: " + step.Text
	}
	if step.Wheel != (keys.Key{}) {
		label := formatWheel(step.Wheel, step.WheelDelta)
		return label, "wheel: " + strings.TrimPrefix(label, "wheel")
	}
	label := formatHoldKeys(step.Keys)
	return label, "keys: " + formatKeyList(step.Keys)
}

var clipboardActionLabels = map[config.ActionKind]string{
	config.ClipboardSaveAction:    "clipboard-save",
	config.ClipboardRestoreAction: "clipboard-restore",
	config.ClipboardSwapAction:    "clipboard-swap",
}

func describeClipboardStep(step keyboard.StepPreview) (string, string) {
	if step.Clipboard == config.ClipboardAction {
		quoted := strconv.Quote(step.ClipboardText)
		return "📋 " + quoted, "clipboard: " + quoted
	}
	if step.Clipboard == config.ClipboardClearAction {
		return "📋 clear", "clipboard-clear"
	}
	name := clipboardActionLabels[step.Clipboard]
	if len(step.ClipboardIDs) == 0 {
		return "📋 " + name, name
	}
	quoted := make([]string, len(step.ClipboardIDs))
	for i, id := range step.ClipboardIDs {
		quoted[i] = strconv.Quote(id)
	}
	detail := name + "(" + strings.Join(quoted, ", ") + ")"
	return "📋 " + detail, detail
}

func formatWheel(key keys.Key, delta int32) string {
	notches := float64(delta) / float64(config.DefaultWheelDelta)
	return keys.Name(key) + " " + strconv.FormatFloat(math.Round(notches*100)/100, 'f', -1, 64)
}

var controlActionLabels = map[config.ActionKind]string{
	config.PauseAction:  "pause",
	config.ResumeAction: "resume",
	config.ExitAction:   "exit",
}

func formatControlAction(kind config.ActionKind) string {
	if label, ok := controlActionLabels[kind]; ok {
		return label
	}
	return fmt.Sprintf("control(%d)", kind)
}

func formatKeyList(list []keys.Key) string {
	names := make([]string, len(list))
	for i, key := range list {
		names[i] = keys.Name(key)
	}
	return strings.Join(names, " ")
}

func formatHoldKeys(list []keys.Key) string {
	if len(list) == 1 {
		return keys.Name(list[0])
	}
	var prefixes []string
	var rest []string
	for i, key := range list {
		if i < len(list)-1 {
			if prefix, ok := modifierPrefix(key); ok {
				prefixes = append(prefixes, prefix)
				continue
			}
		}
		rest = append(rest, keys.Name(key))
	}
	if len(prefixes) > 0 && len(rest) == 1 {
		return strings.Join(prefixes, "") + rest[0]
	}
	return formatKeyList(list)
}

var modifierPrefixes = map[keys.Modifiers]string{
	keys.ModLeftCtrl:   "C-",
	keys.ModRightCtrl:  "RC-",
	keys.ModLeftShift:  "S-",
	keys.ModRightShift: "RS-",
	keys.ModLeftAlt:    "M-",
	keys.ModRightAlt:   "RM-",
	keys.ModLeftWin:    "W-",
	keys.ModRightWin:   "RW-",
}

func modifierPrefix(key keys.Key) (string, bool) {
	mod, ok := keys.ModifierOf(key)
	if !ok {
		return "", false
	}
	prefix, ok := modifierPrefixes[mod]
	return prefix, ok
}
