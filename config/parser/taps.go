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
	tapOptionMute    = "mute"
	tapOptionTimeout = "timeout"
	tapLabel         = "tap"
	tapDanceLabel    = "tap-dance"
)

func (p *validator) taps(value any, path string) (config.Taps, map[keys.Chord]string) {
	table := p.sectionTable(value, path, "taps")
	if table == nil {
		return nil, nil
	}
	var entries config.Taps
	seen := make(map[string]bool, len(table))
	prefixes := make(map[keys.Chord]string, len(table))
	for _, name := range slices.Sorted(maps.Keys(table)) {
		entry := joinPath(path, name)
		seq, ok := p.parseChordSequence(name, entry, "tap sequence", 2)
		if !ok {
			continue
		}
		key := tapSequenceKey(seq)
		if seen[key] {
			p.reportf(entry, "duplicate tap sequence %q", name)
			continue
		}
		seen[key] = true
		tb, ok := p.tapEntry(seq, table[name], entry, name)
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

func (p *validator) tapDances(value any, path string, tapPrefixes map[keys.Chord]string) config.TapDances {
	table := p.sectionTable(value, path, tapDanceLabel)
	if table == nil {
		return nil
	}
	var entries config.TapDances
	seenFirst := make(map[keys.Chord]string, len(table))
	seenSeq := make(map[string]bool, len(table))
	for _, name := range slices.Sorted(maps.Keys(table)) {
		entry := joinPath(path, name)
		rawSeq, ok := p.parseChordSequence(name, entry, "tap-dance sequence", 1)
		if !ok {
			continue
		}
		targets, timeout, targetsPath, ok := p.parseTapDanceEntry(table[name], entry, name)
		if !ok {
			continue
		}
		seq, ok := p.expandTapDanceSequence(rawSeq, len(targets), targetsPath)
		if !ok {
			continue
		}
		if tapName, conflict := tapPrefixes[seq[0]]; conflict {
			p.reportf(entry, "tap-dance sequence %q conflicts with tap sequence %q", name, tapName)
			continue
		}
		fullKey := tapSequenceKey(seq)
		if prevName, conflict := seenFirst[seq[0]]; conflict {
			if seenSeq[fullKey] {
				p.reportf(entry, "duplicate tap-dance sequence %q", name)
			} else {
				p.reportf(entry, "tap-dance sequence %q conflicts with tap-dance sequence %q", name, prevName)
			}
			continue
		}
		seenFirst[seq[0]] = name
		seenSeq[fullKey] = true
		entries = append(entries, config.NewTapDanceBinding(seq, targets, timeout))
	}
	return entries
}

func (p *validator) parseChordSequence(name, entry, label string, minLen int) ([]keys.Chord, bool) {
	fields := strings.Fields(name)
	if len(fields) < minLen {
		unit := "keys"
		if minLen == 1 {
			unit = "key"
		}
		p.reportf(entry, "%s %q must contain at least %d %s", label, name, minLen, unit)
		return nil, false
	}
	seq := make([]keys.Chord, len(fields))
	for i, field := range fields {
		token, ok := p.literal(field, entry)
		if !ok {
			return nil, false
		}
		chord, ok := p.parseChordToken(token, entry, label, true, false)
		if !ok {
			return nil, false
		}
		seq[i] = chord
	}
	return seq, true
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

func (p *validator) tapEntry(seq []keys.Chord, raw any, entry, name string) (config.TapBinding, bool) {
	if table, ok := raw.(map[string]any); ok && isTapOptionsTable(table) {
		return p.parseTapOptions(seq, table, entry, name)
	}
	target, ok := p.parseTargetBinding(raw, entry, name, "invalid tap entry")
	if !ok {
		return config.TapBinding{}, false
	}
	return config.NewTapBinding(seq, target, true, config.DefaultTapTimeout), true
}

func isTapOptionsTable(table map[string]any) bool {
	_, hasTo := table[tapOptionTo]
	_, hasMute := table[tapOptionMute]
	_, hasTimeout := table[tapOptionTimeout]
	return hasTo || hasMute || hasTimeout
}

func (p *validator) parseTapOptions(seq []keys.Chord, table map[string]any, entry, name string) (config.TapBinding, bool) {
	rawTo, timeout, valid := p.parseTapOptionHeader(table, entry, name, tapLabel, tapOptionTo, tapOptionMute, tapOptionTimeout)
	var target config.Binding
	if rawTo != nil {
		var ok bool
		target, ok = p.parseTargetBinding(rawTo, joinPath(entry, tapOptionTo), name, "invalid remap destination")
		valid = valid && ok
	}

	mute := true
	if rawMute, hasMute := table[tapOptionMute]; hasMute {
		mutePath := joinPath(entry, tapOptionMute)
		b, ok := rawMute.(bool)
		if !ok {
			p.reportValuef(mutePath, "tap mute must be a boolean, got %s", tomlValueType(rawMute))
			valid = false
		} else {
			mute = b
		}
	}

	if !valid {
		return config.TapBinding{}, false
	}
	return config.NewTapBinding(seq, target, mute, timeout), true
}

func (p *validator) expandTapDanceSequence(rawSeq []keys.Chord, targetLen int, targetsPath string) ([]keys.Chord, bool) {
	if len(rawSeq) == 1 {
		return slices.Repeat(rawSeq, targetLen), true
	}
	if len(rawSeq) != targetLen {
		p.reportValuef(targetsPath, "tap-dance sequence and target array have different lengths: %d and %d", len(rawSeq), targetLen)
		return nil, false
	}
	return rawSeq, true
}

func (p *validator) parseTapDanceEntry(raw any, entry, name string) ([]config.Binding, time.Duration, string, bool) {
	switch dest := raw.(type) {
	case []any:
		targets, ok := p.parseTapDanceTargets(dest, entry, name)
		if !ok {
			return nil, 0, "", false
		}
		return targets, config.DefaultTapTimeout, entry, true
	case map[string]any:
		return p.parseTapDanceOptions(dest, entry, name)
	default:
		p.reportValuef(entry, "invalid tap-dance entry: expected array or table, got %s", tomlValueType(raw))
		return nil, 0, "", false
	}
}

func (p *validator) parseTapDanceOptions(table map[string]any, entry, name string) ([]config.Binding, time.Duration, string, bool) {
	rawTo, timeout, valid := p.parseTapOptionHeader(table, entry, name, tapDanceLabel, tapOptionTo, tapOptionTimeout)
	toPath := joinPath(entry, tapOptionTo)
	var targets []config.Binding
	if rawTo != nil {
		if items, ok := rawTo.([]any); !ok {
			p.reportValuef(toPath, "tap-dance \"to\" must be an array, got %s", tomlValueType(rawTo))
			valid = false
		} else {
			targets, ok = p.parseTapDanceTargets(items, toPath, name)
			valid = valid && ok
		}
	}
	if !valid {
		return nil, 0, "", false
	}
	return targets, timeout, toPath, true
}

func (p *validator) parseTapDanceTargets(items []any, targetsPath, name string) ([]config.Binding, bool) {
	if len(items) < 2 {
		p.reportValuef(targetsPath, "tap-dance target array must contain at least 2 elements")
		return nil, false
	}
	targets := make([]config.Binding, len(items))
	valid := true
	for i, item := range items {
		target, ok := p.parseTargetBinding(item, indexPath(targetsPath, i), name, "invalid remap destination")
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

func (p *validator) parseTapOptionHeader(table map[string]any, entry, name, label string, allowed ...string) (any, time.Duration, bool) {
	valid := true
	for _, field := range slices.Sorted(maps.Keys(table)) {
		if !slices.Contains(allowed, field) {
			p.reportf(joinPath(entry, field), "unsupported %s option %q", label, field)
			valid = false
		}
	}
	rawTo, hasTo := table[tapOptionTo]
	if !hasTo {
		p.reportValuef(entry, "%s entry %q requires a \"to\" field", label, name)
		valid = false
	}
	timeout := config.DefaultTapTimeout
	if rawTimeout, hasTimeout := table[tapOptionTimeout]; hasTimeout {
		timeoutPath := joinPath(entry, tapOptionTimeout)
		s, ok := rawTimeout.(string)
		if !ok {
			p.reportValuef(timeoutPath, "%s timeout must be a string, got %s", label, tomlValueType(rawTimeout))
			valid = false
		} else if d, ok := p.parsePositiveDuration(s, timeoutPath, label+" timeout"); !ok {
			valid = false
		} else {
			timeout = d
		}
	}
	return rawTo, timeout, valid
}
