package parser

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/keys"
)

const (
	tapOptionTo      = "to"
	tapOptionTimeout = "timeout"
	tapLabel         = "tap"
	tapDanceLabel    = "tap-dance"
)

func (v *validator) taps(entry *entryNode, path string) (config.Taps, map[keys.Chord]string) {
	table := v.sectionTable(entry, path)
	if table == nil {
		return nil, nil
	}
	var entries config.Taps
	seen := make(map[string]bool, len(table))
	prefixes := make(map[keys.Chord]string, len(table))
	for _, name := range slices.Sorted(maps.Keys(table)) {
		item := table[name]
		itemPath := joinPath(path, name)
		seq, ok := v.parseChordSequence(item, itemPath, "tap sequence", 2)
		if !ok {
			continue
		}
		key := tapSequenceKey(seq)
		if seen[key] {
			v.addError(itemPath, item.keySpan, fmt.Sprintf("duplicate tap sequence %q", name))
			continue
		}
		seen[key] = true
		tb, ok := v.tapEntry(seq, item.value, itemPath, name)
		if !ok {
			continue
		}
		if _, exists := prefixes[seq[0]]; !exists {
			prefixes[seq[0]] = name
		}
		entries = append(entries, tb)
	}
	return entries, prefixes
}

func (v *validator) tapDances(entry *entryNode, path string, tapPrefixes map[keys.Chord]string) config.TapDances {
	table := v.sectionTable(entry, path)
	if table == nil {
		return nil
	}
	var entries config.TapDances
	seenFirst := make(map[keys.Chord]string, len(table))
	seenSeq := make(map[string]bool, len(table))
	for _, name := range slices.Sorted(maps.Keys(table)) {
		item := table[name]
		itemPath := joinPath(path, name)
		rawSeq, ok := v.parseChordSequence(item, itemPath, "tap-dance sequence", 1)
		if !ok {
			continue
		}
		targets, timeout, targetsPath, targetsSpan, ok := v.parseTapDanceEntry(item.value, itemPath, name)
		if !ok {
			continue
		}
		seq, ok := v.expandTapDanceSequence(rawSeq, len(targets), targetsPath, targetsSpan)
		if !ok {
			continue
		}
		if tapName, conflict := tapPrefixes[seq[0]]; conflict {
			v.addError(itemPath, item.keySpan, fmt.Sprintf("tap-dance sequence %q conflicts with tap sequence %q", name, tapName))
			continue
		}
		fullKey := tapSequenceKey(seq)
		if prevName, conflict := seenFirst[seq[0]]; conflict {
			if seenSeq[fullKey] {
				v.addError(itemPath, item.keySpan, fmt.Sprintf("duplicate tap-dance sequence %q", name))
			} else {
				v.addError(itemPath, item.keySpan, fmt.Sprintf("tap-dance sequence %q conflicts with tap-dance sequence %q", name, prevName))
			}
			continue
		}
		seenFirst[seq[0]] = name
		seenSeq[fullKey] = true
		entries = append(entries, config.NewTapDanceBinding(seq, targets, timeout))
	}
	return entries
}

func (v *validator) parseChordSequence(item *entryNode, entryPath, label string, minLen int) ([]keys.Chord, bool) {
	if len(item.keyTokens) > 1 || (len(item.keyTokens) == 1 && !item.keyTokens[0].quoted) {
		return v.parseSequenceTokens(item, entryPath, label, minLen)
	}
	return v.parseSequenceString(item, entryPath, label, minLen)
}

func (v *validator) parseSequenceTokens(item *entryNode, entryPath, label string, minLen int) ([]keys.Chord, bool) {
	if !v.checkSequenceLength(len(item.keyTokens), minLen, item.key, item.keySpan, entryPath, label) {
		return nil, false
	}
	seq := make([]keys.Chord, len(item.keyTokens))
	for i, kt := range item.keyTokens {
		tok := defToken{value: kt.value, span: kt.span}
		if !kt.quoted {
			var ok bool
			if tok, ok = v.literalToken(kt.value, kt.span, entryPath); !ok {
				return nil, false
			}
		}
		chord, ok := v.parseChordToken(tok, entryPath, label, true)
		if !ok {
			return nil, false
		}
		seq[i] = chord
	}
	return seq, true
}

func (v *validator) parseSequenceString(item *entryNode, entryPath, label string, minLen int) ([]keys.Chord, bool) {
	fields := strings.Fields(item.key)
	if !v.checkSequenceLength(len(fields), minLen, item.key, item.keySpan, entryPath, label) {
		return nil, false
	}
	seq := make([]keys.Chord, len(fields))
	for i, field := range fields {
		tok := defToken{value: field, span: item.keySpan}
		if item.value.fromTOML {
			keyName, err := unescapeRemapKey(field)
			if err != nil {
				v.addError(entryPath, item.keySpan, err.Error())
				return nil, false
			}
			tok = defToken{value: keyName, escaped: keyName != field, span: item.keySpan}
		}
		chord, ok := v.parseChordToken(tok, entryPath, label, true)
		if !ok {
			return nil, false
		}
		seq[i] = chord
	}
	return seq, true
}

func (v *validator) checkSequenceLength(length, minLen int, name string, sp span, entryPath, label string) bool {
	if length >= minLen {
		return true
	}
	unit := "keys"
	if minLen == 1 {
		unit = keyWord
	}
	v.addError(entryPath, sp, fmt.Sprintf("%s %q must contain at least %d %s", label, name, minLen, unit))
	return false
}

func tapSequenceKey(seq []keys.Chord) string {
	var b strings.Builder
	for i, chord := range seq {
		if i > 0 {
			b.WriteByte(' ')
		}
		fmt.Fprintf(&b, "%x:%x:%x:%t", chord.Modifiers, chord.Key.ScanCode, chord.Key.VirtualKeyCode, chord.Key.Extended)
	}
	return b.String()
}

func (v *validator) tapEntry(seq []keys.Chord, node *valueNode, entryPath, name string) (config.TapBinding, bool) {
	if node.kind == valueTable && isTapOptionsTable(node.entries) {
		return v.parseTapOptions(seq, node, entryPath, name)
	}
	target, ok := v.parseTargetBinding(node, entryPath, name, "invalid tap entry")
	if !ok {
		return config.TapBinding{}, false
	}
	return config.NewTapBinding(seq, target, config.DefaultTapTimeout), true
}

func isTapOptionsTable(entries map[string]*entryNode) bool {
	_, hasTo := entries[tapOptionTo]
	_, hasTimeout := entries[tapOptionTimeout]
	return hasTo || hasTimeout
}

func (v *validator) parseTapOptions(seq []keys.Chord, node *valueNode, entryPath, name string) (config.TapBinding, bool) {
	toEntry, timeout, valid := v.parseTapOptionHeader(node, entryPath, name, tapLabel)
	var target config.Binding
	if toEntry != nil {
		var ok bool
		target, ok = v.parseTargetBinding(toEntry.value, joinPath(entryPath, tapOptionTo), name, "invalid remap destination")
		valid = valid && ok
	}
	if !valid {
		return config.TapBinding{}, false
	}
	return config.NewTapBinding(seq, target, timeout), true
}

func (v *validator) expandTapDanceSequence(rawSeq []keys.Chord, targetLen int, targetsPath string, targetsSpan span) ([]keys.Chord, bool) {
	if len(rawSeq) == 1 {
		return slices.Repeat(rawSeq, targetLen), true
	}
	if len(rawSeq) != targetLen {
		v.addError(targetsPath, targetsSpan, fmt.Sprintf("tap-dance sequence and target list have different lengths: %d and %d", len(rawSeq), targetLen))
		return nil, false
	}
	return rawSeq, true
}

func (v *validator) parseTapDanceEntry(node *valueNode, entryPath, name string) ([]config.Binding, time.Duration, string, span, bool) {
	switch node.kind {
	case valueArray:
		targets, ok := v.parseTapDanceTargets(node, entryPath, name)
		if !ok {
			return nil, 0, "", span{}, false
		}
		return targets, config.DefaultTapTimeout, entryPath, node.span, true
	case valueTable:
		return v.parseTapDanceOptions(node, entryPath, name)
	case valueScalar, valueDefBlock, valueCall, valueOther:
	}
	v.addError(entryPath, node.span, fmt.Sprintf("invalid tap-dance entry: expected %s, got %s", node.syntaxTerm("array or table", "target list or option block"), node.describeType()))
	return nil, 0, "", span{}, false
}

func (v *validator) parseTapDanceOptions(node *valueNode, entryPath, name string) ([]config.Binding, time.Duration, string, span, bool) {
	toEntry, timeout, valid := v.parseTapOptionHeader(node, entryPath, name, tapDanceLabel)
	toPath := joinPath(entryPath, tapOptionTo)
	var targets []config.Binding
	var toSpan span
	if toEntry != nil {
		toSpan = toEntry.value.span
		if toEntry.value.kind == valueArray {
			var ok bool
			targets, ok = v.parseTapDanceTargets(toEntry.value, toPath, name)
			valid = valid && ok
		} else {
			v.addError(toPath, toSpan, fmt.Sprintf("tap-dance %q must be %s, got %s", tapOptionTo, toEntry.value.syntaxTerm("an array", "a target list"), toEntry.value.describeType()))
			valid = false
		}
	}
	if !valid {
		return nil, 0, "", span{}, false
	}
	return targets, timeout, toPath, toSpan, true
}

func (v *validator) parseTapDanceTargets(node *valueNode, targetsPath, name string) ([]config.Binding, bool) {
	items := node.items
	if len(items) < 2 {
		message := `tap-dance requires at least 2 targets; separate targets with spaces, e.g. "x y"`
		if node.fromTOML {
			message = "tap-dance target array must contain at least 2 elements"
		}
		v.addError(targetsPath, node.span, message)
		return nil, false
	}
	targets := make([]config.Binding, len(items))
	valid := true
	for i, item := range items {
		target, ok := v.parseTargetBinding(item, indexPath(targetsPath, i), name, "invalid remap destination")
		if !ok {
			valid = false
			continue
		}
		targets[i] = target
	}
	if !valid {
		return nil, false
	}
	return targets, true
}

func (v *validator) parseTapOptionHeader(node *valueNode, entryPath, name, label string) (*entryNode, time.Duration, bool) {
	valid := true
	for _, field := range slices.Sorted(maps.Keys(node.entries)) {
		if field != tapOptionTo && field != tapOptionTimeout {
			v.addError(joinPath(entryPath, field), node.entries[field].keySpan, fmt.Sprintf("unsupported %s option %q", label, field))
			valid = false
		}
	}
	toEntry, hasTo := node.entries[tapOptionTo]
	if !hasTo {
		v.addError(entryPath, node.span, fmt.Sprintf("%s entry %q requires a %q field", label, name, tapOptionTo))
		valid = false
	}
	timeout := config.DefaultTapTimeout
	if timeoutEntry, hasTimeout := node.entries[tapOptionTimeout]; hasTimeout {
		timeoutPath := joinPath(entryPath, tapOptionTimeout)
		if timeoutEntry.value.kind != valueScalar {
			v.addError(timeoutPath, timeoutEntry.value.span, fmt.Sprintf("%s timeout must be a string, got %s", label, timeoutEntry.value.describeType()))
			valid = false
		} else if d, ok := v.parsePositiveDuration(timeoutEntry.value.scalar, timeoutEntry.value.contentSpan(), timeoutPath, label+" timeout"); !ok {
			valid = false
		} else {
			timeout = d
		}
	}
	return toEntry, timeout, valid
}
