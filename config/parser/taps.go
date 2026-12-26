package parser

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/config/ast"
	"github.com/zakuro9715/DvorakZ/keys"
)

const tapLabel = "tap"

func (v *validator) taps(entry *ast.EntryNode, path string) (config.Taps, map[keys.Chord]string) {
	table := v.sectionTable(entry, path)
	if table == nil {
		return nil, nil
	}
	var entries config.Taps
	seen := make(map[string]bool, len(table))
	prefixes := make(map[keys.Chord]string, len(table))
	for _, name := range slices.Sorted(maps.Keys(table)) {
		item := table[name]
		itemPath := ast.JoinPath(path, name)
		seq, ok := v.parseChordSequence(item, itemPath, "tap sequence", 2)
		if !ok {
			continue
		}
		key := tapSequenceKey(seq)
		if !v.standalone && seen[key] {
			v.addError(itemPath, item.KeySpan, fmt.Sprintf("duplicate tap sequence %q", name))
			continue
		}
		seen[key] = true
		tb, ok := v.tapEntry(seq, item.Value, itemPath, name)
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

func (v *validator) tapDances(entry *ast.EntryNode, path string, tapPrefixes map[keys.Chord]string) config.TapDances {
	table := v.sectionTable(entry, path)
	if table == nil {
		return nil
	}
	var entries config.TapDances
	seenFirst := make(map[keys.Chord]string, len(table))
	seenSeq := make(map[string]bool, len(table))
	for _, name := range slices.Sorted(maps.Keys(table)) {
		item := table[name]
		itemPath := ast.JoinPath(path, name)
		rawSeq, ok := v.parseChordSequence(item, itemPath, "tap-dance sequence", 1)
		if !ok {
			continue
		}
		targets, timeout, targetsPath, targetsSpan, ok := v.parseTapDanceEntry(item.Value, itemPath, name)
		if !ok {
			continue
		}
		seq, ok := v.expandTapDanceSequence(rawSeq, len(targets), targetsPath, targetsSpan)
		if !ok {
			continue
		}
		if v.standalone {
			continue
		}
		if tapName, conflict := tapPrefixes[seq[0]]; conflict {
			v.addError(itemPath, item.KeySpan, fmt.Sprintf("tap-dance sequence %q conflicts with tap sequence %q", name, tapName))
			continue
		}
		fullKey := tapSequenceKey(seq)
		if prevName, conflict := seenFirst[seq[0]]; conflict {
			if seenSeq[fullKey] {
				v.addError(itemPath, item.KeySpan, fmt.Sprintf("duplicate tap-dance sequence %q", name))
			} else {
				v.addError(itemPath, item.KeySpan, fmt.Sprintf("tap-dance sequence %q conflicts with tap-dance sequence %q", name, prevName))
			}
			continue
		}
		seenFirst[seq[0]] = name
		seenSeq[fullKey] = true
		entries = append(entries, config.NewTapDanceBinding(seq, targets, timeout))
	}
	return entries
}

func (v *validator) parseChordSequence(item *ast.EntryNode, entryPath, label string, minLen int) ([]keys.Chord, bool) {
	if len(item.KeyTokens) > 1 || (len(item.KeyTokens) == 1 && !item.KeyTokens[0].Quoted) {
		return v.parseSequenceTokens(item, entryPath, label, minLen)
	}
	return v.parseSequenceString(item, entryPath, label, minLen)
}

func (v *validator) parseSequenceTokens(item *ast.EntryNode, entryPath, label string, minLen int) ([]keys.Chord, bool) {
	if !v.checkSequenceLength(len(item.KeyTokens), minLen, item.Key, item.KeySpan, entryPath, label) {
		return nil, false
	}
	seq := make([]keys.Chord, len(item.KeyTokens))
	for i, kt := range item.KeyTokens {
		tok := ast.DefToken{Value: kt.Value, Span: kt.Span}
		if !kt.Quoted {
			var ok bool
			if tok, ok = v.literalToken(kt.Value, kt.Span, entryPath); !ok {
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

func (v *validator) parseSequenceString(item *ast.EntryNode, entryPath, label string, minLen int) ([]keys.Chord, bool) {
	fields := strings.Fields(item.Key)
	if !v.checkSequenceLength(len(fields), minLen, item.Key, item.KeySpan, entryPath, label) {
		return nil, false
	}
	seq := make([]keys.Chord, len(fields))
	for i, field := range fields {
		tok := ast.DefToken{Value: field, Span: item.KeySpan}
		if item.Value.FromTOML {
			keyName, err := ast.UnescapeRemapKey(field)
			if err != nil {
				v.addError(entryPath, item.KeySpan, err.Error())
				return nil, false
			}
			tok = ast.DefToken{Value: keyName, Escaped: keyName != field, Span: item.KeySpan}
		}
		chord, ok := v.parseChordToken(tok, entryPath, label, true)
		if !ok {
			return nil, false
		}
		seq[i] = chord
	}
	return seq, true
}

func (v *validator) checkSequenceLength(length, minLen int, name string, sp ast.Span, entryPath, label string) bool {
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

func (v *validator) tapEntry(seq []keys.Chord, node *ast.ValueNode, entryPath, name string) (config.TapBinding, bool) {
	if node.Kind == ast.ValueTable && ast.IsTapOptionsTable(node.Entries) {
		return v.parseTapOptions(seq, node, entryPath, name)
	}
	target, ok := v.parseTargetBinding(node, entryPath, name, "invalid tap entry")
	if !ok {
		return config.TapBinding{}, false
	}
	return config.NewTapBinding(seq, target, config.DefaultTapTimeout), true
}

func (v *validator) parseTapOptions(seq []keys.Chord, node *ast.ValueNode, entryPath, name string) (config.TapBinding, bool) {
	toEntry, timeout, valid := v.parseTapOptionHeader(node, entryPath, name, tapLabel)
	var target config.Binding
	if toEntry != nil {
		var ok bool
		target, ok = v.parseTargetBinding(toEntry.Value, ast.JoinPath(entryPath, ast.TapOptionTo), name, "invalid remap destination")
		valid = valid && ok
	}
	if !valid {
		return config.TapBinding{}, false
	}
	return config.NewTapBinding(seq, target, timeout), true
}

func (v *validator) expandTapDanceSequence(rawSeq []keys.Chord, targetLen int, targetsPath string, targetsSpan ast.Span) ([]keys.Chord, bool) {
	if len(rawSeq) == 1 {
		return slices.Repeat(rawSeq, targetLen), true
	}
	if len(rawSeq) != targetLen {
		v.addError(targetsPath, targetsSpan, fmt.Sprintf("tap-dance sequence and target list have different lengths: %d and %d", len(rawSeq), targetLen))
		return nil, false
	}
	return rawSeq, true
}

func (v *validator) parseTapDanceEntry(node *ast.ValueNode, entryPath, name string) ([]config.Binding, time.Duration, string, ast.Span, bool) {
	switch node.Kind {
	case ast.ValueArray:
		targets, ok := v.parseTapDanceTargets(node, entryPath, name)
		if !ok {
			return nil, 0, "", ast.Span{}, false
		}
		return targets, config.DefaultTapTimeout, entryPath, node.Span, true
	case ast.ValueTable:
		return v.parseTapDanceOptions(node, entryPath, name)
	case ast.ValueScalar, ast.ValueDefBlock, ast.ValueCall, ast.ValueOther:
	}
	v.addError(entryPath, node.Span, fmt.Sprintf("invalid tap-dance entry: expected %s, got %s", node.SyntaxTerm("array or table", "target list or option block"), node.DescribeType()))
	return nil, 0, "", ast.Span{}, false
}

func (v *validator) parseTapDanceOptions(node *ast.ValueNode, entryPath, name string) ([]config.Binding, time.Duration, string, ast.Span, bool) {
	toEntry, timeout, valid := v.parseTapOptionHeader(node, entryPath, name, ast.TapDanceField)
	toPath := ast.JoinPath(entryPath, ast.TapOptionTo)
	var targets []config.Binding
	var toSpan ast.Span
	if toEntry != nil {
		toSpan = toEntry.Value.Span
		if toEntry.Value.Kind == ast.ValueArray {
			var ok bool
			targets, ok = v.parseTapDanceTargets(toEntry.Value, toPath, name)
			valid = valid && ok
		} else {
			v.addError(toPath, toSpan, fmt.Sprintf("tap-dance %q must be %s, got %s", ast.TapOptionTo, toEntry.Value.SyntaxTerm("an array", "a target list"), toEntry.Value.DescribeType()))
			valid = false
		}
	}
	if !valid {
		return nil, 0, "", ast.Span{}, false
	}
	return targets, timeout, toPath, toSpan, true
}

func (v *validator) parseTapDanceTargets(node *ast.ValueNode, targetsPath, name string) ([]config.Binding, bool) {
	items := node.Items
	if len(items) < 2 {
		message := `tap-dance requires at least 2 targets; separate targets with spaces, e.g. "x y"`
		if node.FromTOML {
			message = "tap-dance target array must contain at least 2 elements"
		}
		v.addError(targetsPath, node.Span, message)
		return nil, false
	}
	targets := make([]config.Binding, len(items))
	valid := true
	for i, item := range items {
		target, ok := v.parseTargetBinding(item, ast.IndexPath(targetsPath, i), name, "invalid remap destination")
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

func (v *validator) parseTapOptionHeader(node *ast.ValueNode, entryPath, name, label string) (*ast.EntryNode, time.Duration, bool) {
	valid := true
	for _, field := range slices.Sorted(maps.Keys(node.Entries)) {
		if field != ast.TapOptionTo && field != ast.TapOptionTimeout {
			v.addError(ast.JoinPath(entryPath, field), node.Entries[field].KeySpan, fmt.Sprintf("unsupported %s option %q", label, field))
			valid = false
		}
	}
	toEntry, hasTo := node.Entries[ast.TapOptionTo]
	if !hasTo {
		v.addRequiredError(entryPath, node.Span, fmt.Sprintf("%s entry %q requires a %q field", label, name, ast.TapOptionTo))
		valid = false
	}
	timeout := config.DefaultTapTimeout
	if timeoutEntry, hasTimeout := node.Entries[ast.TapOptionTimeout]; hasTimeout {
		timeoutPath := ast.JoinPath(entryPath, ast.TapOptionTimeout)
		if timeoutEntry.Value.Kind != ast.ValueScalar {
			v.addError(timeoutPath, timeoutEntry.Value.Span, fmt.Sprintf("%s timeout must be a string, got %s", label, timeoutEntry.Value.DescribeType()))
			valid = false
		} else if d, ok := v.parsePositiveDuration(timeoutEntry.Value.Scalar, timeoutEntry.Value.ContentSpan(), timeoutPath, label+" timeout"); !ok {
			valid = false
		} else {
			timeout = d
		}
	}
	return toEntry, timeout, valid
}
