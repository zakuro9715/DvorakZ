package diag

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/keys"
)

var modifierTokens = [...]struct {
	bit  keys.Modifiers
	name string
}{
	{keys.ModCtrl, "C"},
	{keys.ModLeftCtrl, "LC"},
	{keys.ModRightCtrl, "RC"},
	{keys.ModShift, "S"},
	{keys.ModLeftShift, "LS"},
	{keys.ModRightShift, "RS"},
	{keys.ModAlt, "M"},
	{keys.ModLeftAlt, "LM"},
	{keys.ModRightAlt, "RM"},
	{keys.ModWin, "W"},
	{keys.ModLeftWin, "LW"},
	{keys.ModRightWin, "RW"},
}

func formatConfig(cfg config.Config) string {
	if cfg.DefaultLayer == "" && isEmptyLayer(cfg.Global) && len(cfg.Layers) == 0 && len(cfg.Apps) == 0 {
		return "(empty)"
	}

	var b strings.Builder
	if cfg.DefaultLayer != "" {
		b.WriteString("default: ")
		b.WriteString(cfg.DefaultLayer)
		b.WriteByte('\n')
	}
	if !isEmptyLayer(cfg.Global) {
		b.WriteString("global:\n")
		writeLayer(&b, "  ", cfg.Global)
	}
	if len(cfg.Layers) > 0 {
		b.WriteString("layers:\n")
		for _, name := range slices.Sorted(maps.Keys(cfg.Layers)) {
			layer := cfg.Layers[name]
			if isEmptyLayer(layer) {
				b.WriteString("  ")
				b.WriteString(name)
				b.WriteString(": {}\n")
				continue
			}
			b.WriteString("  ")
			b.WriteString(name)
			b.WriteString(":\n")
			writeLayer(&b, "    ", layer)
		}
	}
	if len(cfg.Apps) > 0 {
		b.WriteString("apps:\n")
		for _, app := range cfg.Apps {
			b.WriteString("  ")
			var parts []string
			if len(app.Any) == 1 {
				parts = formatConditions(app.Any[0])
			} else {
				parts = formatConditionsList("any", app.Any)
			}
			parts = append(parts, formatConditionsList("not", app.Not)...)
			b.WriteString(strings.Join(parts, " "))
			b.WriteString(" -> ")
			b.WriteString(app.Layer)
			b.WriteByte('\n')
		}
	}
	return strings.TrimSuffix(b.String(), "\n")
}

func formatConditionsList(name string, list []config.Conditions) []string {
	parts := make([]string, len(list))
	for i, conditions := range list {
		parts[i] = name + "(" + strings.Join(formatConditions(conditions), " ") + ")"
	}
	return parts
}

func formatConditions(conditions config.Conditions) []string {
	var parts []string
	for _, field := range [...]struct {
		name      string
		condition config.Condition
	}{{"exe", conditions.Exe}, {"class", conditions.Class}, {"title", conditions.Title}} {
		if field.condition.Pattern == "" {
			continue
		}
		var flags []string
		if field.condition.Regex {
			flags = append(flags, "regex")
		}
		if field.condition.IgnoreCase {
			flags = append(flags, "ignore-case")
		}
		name := field.name
		if len(flags) > 0 {
			name += "[" + strings.Join(flags, ",") + "]"
		}
		parts = append(parts, name+"("+field.condition.Pattern+")")
	}
	return parts
}

func isEmptyLayer(layer config.Layer) bool {
	return len(layer.Actions) == 0 &&
		len(layer.Definition) == 0 &&
		len(layer.ShiftedDefinitions) == 0 &&
		len(layer.Remaps) == 0 &&
		len(layer.Taps) == 0 &&
		len(layer.TapDances) == 0
}

func writeLayer(b *strings.Builder, indent string, layer config.Layer) {
	writeActions(b, indent, layer.Actions)
	writeBindingsSection(b, indent, "def", layer.Definition)
	writeShiftedDefinitions(b, indent, layer.ShiftedDefinitions)
	writeRemaps(b, indent, layer.Remaps)
	writeTaps(b, indent, layer.Taps)
	writeTapDances(b, indent, layer.TapDances)
}

func writeActions(b *strings.Builder, indent string, actions config.Actions) {
	if len(actions) == 0 {
		return
	}
	b.WriteString(indent)
	b.WriteString("actions:\n")
	for _, name := range slices.Sorted(maps.Keys(actions)) {
		b.WriteString(indent)
		b.WriteString("  ")
		b.WriteString(name)
		b.WriteString(": ")
		b.WriteString(formatAction(actions[name]))
		b.WriteByte('\n')
	}
}

func writeBindingsSection(b *strings.Builder, indent, title string, bindings config.Bindings) {
	if len(bindings) == 0 {
		return
	}
	b.WriteString(indent)
	b.WriteString(title)
	b.WriteString(":\n")
	writeBindings(b, indent+"  ", bindings)
}

func writeBindings(b *strings.Builder, indent string, bindings config.Bindings) {
	entries := sortedEntries(bindings, keys.Name)
	for _, entry := range entries {
		b.WriteString(indent)
		b.WriteString(entry.name)
		b.WriteString(" -> ")
		b.WriteString(formatBinding(entry.value))
		b.WriteByte('\n')
	}
}

func writeShiftedDefinitions(b *strings.Builder, indent string, shifted config.ShiftedDefinitions) {
	if len(shifted) == 0 {
		return
	}
	b.WriteString(indent)
	b.WriteString("shifted-def:\n")
	for _, entry := range sortedEntries(shifted, formatChord) {
		b.WriteString(indent)
		b.WriteString("  ")
		b.WriteString(entry.name)
		if len(entry.value) == 0 {
			b.WriteString(": {}\n")
			continue
		}
		b.WriteString(":\n")
		writeBindings(b, indent+"    ", entry.value)
	}
}

func writeRemaps(b *strings.Builder, indent string, remaps config.Remaps) {
	if len(remaps) == 0 {
		return
	}
	b.WriteString(indent)
	b.WriteString("remaps:\n")
	for _, entry := range sortedEntries(remaps, formatChord) {
		b.WriteString(indent)
		b.WriteString("  ")
		b.WriteString(entry.name)
		b.WriteString(" -> ")
		b.WriteString(formatBinding(entry.value))
		b.WriteByte('\n')
	}
}

func writeTaps(b *strings.Builder, indent string, taps config.Taps) {
	if len(taps) == 0 {
		return
	}
	b.WriteString(indent)
	b.WriteString("taps:\n")
	for _, tb := range taps {
		b.WriteString(indent)
		b.WriteString("  [")
		b.WriteString(formatChords(tb.Sequence))
		b.WriteString("] (")
		b.WriteString(tb.Timeout.String())
		b.WriteString(") -> ")
		b.WriteString(formatBinding(tb.Target))
		b.WriteByte('\n')
	}
}

func writeTapDances(b *strings.Builder, indent string, dances config.TapDances) {
	if len(dances) == 0 {
		return
	}
	b.WriteString(indent)
	b.WriteString("tap-dance:\n")
	for _, td := range dances {
		targets := make([]string, len(td.Targets))
		for i, target := range td.Targets {
			targets[i] = formatBinding(target)
		}
		b.WriteString(indent)
		b.WriteString("  [")
		b.WriteString(formatChords(td.Sequence))
		b.WriteString("] (")
		b.WriteString(td.Timeout.String())
		b.WriteString(") -> [")
		b.WriteString(strings.Join(targets, ", "))
		b.WriteString("]\n")
	}
}

type namedEntry[V any] struct {
	name  string
	value V
}

func sortedEntries[K comparable, V any](m map[K]V, keyName func(K) string) []namedEntry[V] {
	entries := make([]namedEntry[V], 0, len(m))
	for k, v := range m {
		entries = append(entries, namedEntry[V]{name: keyName(k), value: v})
	}
	slices.SortFunc(entries, func(a, b namedEntry[V]) int {
		return strings.Compare(a.name, b.name)
	})
	return entries
}

func formatChord(c keys.Chord) string {
	parts := make([]string, 0, 5)
	for _, mod := range modifierTokens {
		if c.Modifiers&mod.bit != 0 {
			parts = append(parts, mod.name)
		}
	}
	if c.Key != (keys.Key{}) {
		parts = append(parts, keys.Name(c.Key))
	}
	return strings.Join(parts, "-")
}

func formatChords(chords []keys.Chord) string {
	parts := make([]string, len(chords))
	for i, c := range chords {
		parts[i] = formatChord(c)
	}
	return strings.Join(parts, ", ")
}

func formatBinding(binding config.Binding) string {
	switch binding.Kind {
	case config.RemapKey:
		return formatChord(binding.Destination)
	case config.ActionReference:
		return "@" + binding.ActionName
	case config.InlineAction:
		return "inline(" + formatAction(binding.Action) + ")"
	default:
		return fmt.Sprintf("unknown-binding(%s)", strconv.Itoa(int(binding.Kind)))
	}
}

func formatAction(action config.Action) string {
	switch action.Kind {
	case config.NoopAction:
		return "noop"
	case config.KeysAction:
		return "keys(" + formatChords(action.Keys) + ")"
	case config.SendKeysAction:
		return "send-keys(" + formatChords(action.Keys) + ")"
	case config.UnicodeAction:
		return "unicode(" + strconv.Quote(action.Text) + ")"
	case config.WheelAction:
		return fmt.Sprintf("wheel(%s, %d)", keys.Name(action.Wheel), action.WheelDelta)
	case config.LayerSwitchAction:
		return "layer-switch(" + action.Layer + ")"
	case config.LayerToggleAction:
		return "layer-toggle(" + action.Layer + ")"
	case config.MultiAction:
		steps := make([]string, len(action.Actions))
		for i, step := range action.Actions {
			steps[i] = formatAction(step)
		}
		return "multi(" + strings.Join(steps, ", ") + ")"
	case config.PassthroughAction:
		return "passthrough"
	case config.DelayAction:
		return "delay(" + action.Delay.String() + ")"
	case config.ExitAction:
		return "exit"
	case config.PauseAction:
		return "pause"
	case config.ResumeAction:
		return "resume"
	case config.ClipboardAction:
		return "clipboard(" + strconv.Quote(action.Text) + ")"
	case config.ClipboardClearAction:
		return "clipboard-clear"
	case config.ClipboardSaveAction:
		return formatNamedAction("clipboard-save", action.ClipboardIDs)
	case config.ClipboardRestoreAction:
		return formatNamedAction("clipboard-restore", action.ClipboardIDs)
	case config.ClipboardSwapAction:
		return formatNamedAction("clipboard-swap", action.ClipboardIDs)
	default:
		return fmt.Sprintf("unknown-action(%s)", strconv.Itoa(int(action.Kind)))
	}
}

func formatNamedAction(name string, args []string) string {
	if len(args) == 0 {
		return name
	}
	quoted := make([]string, len(args))
	for i, arg := range args {
		quoted[i] = strconv.Quote(arg)
	}
	return name + "(" + strings.Join(quoted, ", ") + ")"
}
