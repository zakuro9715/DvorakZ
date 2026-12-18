package parser

import (
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/keys"
)

func (p *validator) tapDances(
	value any,
	path string,
	scope config.ActionScope,
	layers map[string]bool,
	tapPrefixes map[string]string,
) config.TapDances {
	if value == nil {
		return nil
	}
	table, ok := value.(map[string]any)
	if !ok {
		p.reportValuef(path, "[%s].tap-dance must be a TOML table", strings.TrimSuffix(path, ".tap-dance"))
		return nil
	}
	var entries config.TapDances
	seenFirst := make(map[string]string, len(table))
	seenSeq := make(map[string]bool, len(table))
	for _, name := range slices.Sorted(maps.Keys(table)) {
		entry := joinPath(path, name)
		rawSeq, ok := p.parseTapDanceSequence(name, entry)
		if !ok {
			continue
		}
		targets, timeout, targetsPath, ok := p.parseTapDanceEntry(table[name], entry, name, scope, layers)
		if !ok {
			continue
		}
		seq, ok := p.expandTapDanceSequence(rawSeq, len(targets), targetsPath)
		if !ok {
			continue
		}
		firstKey := tapChordKey(seq[0])
		fullKey := tapSequenceKey(seq)
		if tapName, conflict := tapPrefixes[firstKey]; conflict {
			p.reportf(entry, "tap-dance sequence %q conflicts with tap sequence %q", name, tapName)
			continue
		}
		if prevName, conflict := seenFirst[firstKey]; conflict {
			if seenSeq[fullKey] {
				p.reportf(entry, "duplicate tap-dance sequence %q", name)
			} else {
				p.reportf(entry, "tap-dance sequence %q conflicts with tap-dance sequence %q", name, prevName)
			}
			continue
		}
		seenFirst[firstKey] = name
		seenSeq[fullKey] = true
		entries = append(entries, config.NewTapDanceBinding(seq, targets, timeout))
	}
	return entries
}

func (p *validator) parseTapDanceSequence(name, entry string) ([]keys.Chord, bool) {
	fields := strings.Fields(name)
	if len(fields) == 0 {
		p.reportf(entry, "tap-dance sequence %q must contain at least 1 key", name)
		return nil, false
	}
	seq := make([]keys.Chord, len(fields))
	for i, field := range fields {
		token, ok := p.literal(field, entry)
		if !ok {
			return nil, false
		}
		chord, ok := p.parseChordToken(token, entry, "tap-dance sequence", true, false)
		if !ok {
			return nil, false
		}
		seq[i] = chord
	}
	return seq, true
}

func (p *validator) expandTapDanceSequence(rawSeq []keys.Chord, targetLen int, targetsPath string) ([]keys.Chord, bool) {
	if len(rawSeq) == 1 {
		seq := make([]keys.Chord, targetLen)
		for i := range seq {
			seq[i] = rawSeq[0]
		}
		return seq, true
	}
	if len(rawSeq) != targetLen {
		p.reportValuef(targetsPath, "tap-dance sequence and target array have different lengths: %d and %d", len(rawSeq), targetLen)
		return nil, false
	}
	return rawSeq, true
}

func (p *validator) parseTapDanceEntry(
	raw any,
	entry, name string,
	scope config.ActionScope,
	layers map[string]bool,
) ([]config.Binding, time.Duration, string, bool) {
	switch dest := raw.(type) {
	case []any:
		targets, ok := p.parseTapDanceTargets(dest, entry, name, scope, layers)
		if !ok {
			return nil, 0, "", false
		}
		return targets, config.DefaultTapTimeout, entry, true
	case map[string]any:
		return p.parseTapDanceOptions(dest, entry, name, scope, layers)
	default:
		p.reportValuef(entry, "invalid tap-dance entry: expected array or table, got %s", tomlValueType(raw))
		return nil, 0, "", false
	}
}

func (p *validator) parseTapDanceOptions(
	table map[string]any,
	entry, name string,
	scope config.ActionScope,
	layers map[string]bool,
) ([]config.Binding, time.Duration, string, bool) {
	valid := true
	for _, field := range slices.Sorted(maps.Keys(table)) {
		switch field {
		case tapOptionTo, tapOptionTimeout:
		default:
			p.reportf(joinPath(entry, field), "unsupported tap-dance option %q", field)
			valid = false
		}
	}

	toPath := joinPath(entry, tapOptionTo)
	rawTo, hasTo := table[tapOptionTo]
	var targets []config.Binding
	if !hasTo {
		p.reportValuef(entry, "tap-dance entry %q requires a \"to\" field", name)
		valid = false
	} else if items, ok := rawTo.([]any); !ok {
		p.reportValuef(toPath, "tap-dance \"to\" must be an array, got %s", tomlValueType(rawTo))
		valid = false
	} else {
		var ok bool
		targets, ok = p.parseTapDanceTargets(items, toPath, name, scope, layers)
		if !ok {
			valid = false
		}
	}

	timeout := config.DefaultTapTimeout
	if rawTimeout, hasTimeout := table[tapOptionTimeout]; hasTimeout {
		timeoutPath := joinPath(entry, tapOptionTimeout)
		s, ok := rawTimeout.(string)
		if !ok {
			p.reportValuef(timeoutPath, "tap-dance timeout must be a string, got %s", tomlValueType(rawTimeout))
			valid = false
		} else if d, ok := p.parsePositiveDuration(s, timeoutPath, "tap-dance timeout"); !ok {
			valid = false
		} else {
			timeout = d
		}
	}

	if !valid {
		return nil, 0, "", false
	}
	return targets, timeout, toPath, true
}

func (p *validator) parseTapDanceTargets(
	items []any,
	targetsPath, name string,
	scope config.ActionScope,
	layers map[string]bool,
) ([]config.Binding, bool) {
	if len(items) < 2 {
		p.reportValuef(targetsPath, "tap-dance target array must contain at least 2 elements")
		return nil, false
	}
	targets := make([]config.Binding, len(items))
	valid := true
	for i, item := range items {
		target, ok := p.remapDestination(item, indexPath(targetsPath, i), name, scope, layers)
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
