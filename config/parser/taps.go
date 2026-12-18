package parser

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/keys"
)

const (
	tapOptionTo      = "to"
	tapOptionMute    = "mute"
	tapOptionTimeout = "timeout"
)

func (p *validator) taps(value any, path string, scope config.ActionScope, layers map[string]bool) (config.Taps, map[string]string) {
	if value == nil {
		return nil, nil
	}
	table, ok := value.(map[string]any)
	if !ok {
		p.reportValuef(path, "[%s].taps must be a TOML table", strings.TrimSuffix(path, ".taps"))
		return nil, nil
	}
	var entries config.Taps
	seen := make(map[string]bool, len(table))
	prefixes := make(map[string]string, len(table))
	for _, name := range slices.Sorted(maps.Keys(table)) {
		entry := joinPath(path, name)
		seq, ok := p.parseTapSequence(name, entry)
		if !ok {
			continue
		}
		key := tapSequenceKey(seq)
		if seen[key] {
			p.reportf(entry, "duplicate tap sequence %q", name)
			continue
		}
		seen[key] = true
		tb, ok := p.tapEntry(seq, table[name], entry, name, scope, layers)
		if !ok {
			continue
		}
		firstKey := tapChordKey(seq[0])
		if _, exists := prefixes[firstKey]; !exists {
			prefixes[firstKey] = name
		}
		entries = append(entries, tb)
	}
	return entries, prefixes
}

func (p *validator) parseTapSequence(name, entry string) ([]keys.Chord, bool) {
	fields := strings.Fields(name)
	if len(fields) < 2 {
		p.reportf(entry, "tap sequence %q must contain at least 2 keys", name)
		return nil, false
	}
	seq := make([]keys.Chord, len(fields))
	for i, field := range fields {
		token, ok := p.literal(field, entry)
		if !ok {
			return nil, false
		}
		chord, ok := p.parseChordToken(token, entry, "tap sequence", true, false)
		if !ok {
			return nil, false
		}
		seq[i] = chord
	}
	return seq, true
}

func tapChordKey(chord keys.Chord) string {
	return fmt.Sprintf("%x:%x:%x:%t", chord.Modifiers, chord.Key.ScanCode, chord.Key.VirtualKeyCode, chord.Key.Extended)
}

func tapSequenceKey(seq []keys.Chord) string {
	var b strings.Builder
	for i, chord := range seq {
		if i > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(tapChordKey(chord))
	}
	return b.String()
}

func (p *validator) tapEntry(
	seq []keys.Chord,
	raw any,
	entry, name string,
	scope config.ActionScope,
	layers map[string]bool,
) (config.TapBinding, bool) {
	switch dest := raw.(type) {
	case map[string]any:
		if isTapOptionsTable(dest) {
			return p.parseTapOptions(seq, dest, entry, name, scope, layers)
		}
		act, ok := p.parseActionTable(dest, entry, name, layers)
		if !ok {
			return config.TapBinding{}, false
		}
		return config.NewTapBinding(seq, config.NewInlineActionBinding(act), true, config.DefaultTapTimeout), true
	case []any:
		act, ok := p.resolveInlineMultiAction(dest, entry, name, layers, scope)
		if !ok {
			return config.TapBinding{}, false
		}
		return config.NewTapBinding(seq, config.NewInlineActionBinding(act), true, config.DefaultTapTimeout), true
	case string:
		binding, ok := p.stringRemapBinding(dest, entry, scope)
		if !ok {
			return config.TapBinding{}, false
		}
		return config.NewTapBinding(seq, binding, true, config.DefaultTapTimeout), true
	default:
		p.reportValuef(entry, "invalid tap entry: expected string, table, or array, got %s", tomlValueType(raw))
		return config.TapBinding{}, false
	}
}

func isTapOptionsTable(table map[string]any) bool {
	for _, key := range []string{tapOptionTo, tapOptionMute, tapOptionTimeout} {
		if _, ok := table[key]; ok {
			return true
		}
	}
	return false
}

func (p *validator) parseTapOptions(
	seq []keys.Chord,
	table map[string]any,
	entry, name string,
	scope config.ActionScope,
	layers map[string]bool,
) (config.TapBinding, bool) {
	valid := true
	for _, field := range slices.Sorted(maps.Keys(table)) {
		switch field {
		case tapOptionTo, tapOptionMute, tapOptionTimeout:
		default:
			p.reportf(joinPath(entry, field), "unsupported tap option %q", field)
			valid = false
		}
	}

	rawTo, hasTo := table[tapOptionTo]
	var target config.Binding
	if !hasTo {
		p.reportValuef(entry, "tap entry %q requires a \"to\" field", name)
		valid = false
	} else {
		var ok bool
		target, ok = p.remapDestination(rawTo, joinPath(entry, tapOptionTo), name, scope, layers)
		if !ok {
			valid = false
		}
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

	timeout := config.DefaultTapTimeout
	if rawTimeout, hasTimeout := table[tapOptionTimeout]; hasTimeout {
		timeoutPath := joinPath(entry, tapOptionTimeout)
		s, ok := rawTimeout.(string)
		if !ok {
			p.reportValuef(timeoutPath, "tap timeout must be a string, got %s", tomlValueType(rawTimeout))
			valid = false
		} else if d, ok := p.parsePositiveDuration(s, timeoutPath, "tap timeout"); !ok {
			valid = false
		} else {
			timeout = d
		}
	}

	if !valid {
		return config.TapBinding{}, false
	}
	return config.NewTapBinding(seq, target, mute, timeout), true
}
