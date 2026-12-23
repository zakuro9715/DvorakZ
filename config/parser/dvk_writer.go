package parser

import (
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"unicode"
)

type dvkWriter struct {
	out   strings.Builder
	depth int
}

// writeDVK writes a validated document. Nodes from TOML are converted to equivalent DVK syntax.
func (doc document) writeDVK(w io.Writer, defaultLayer string) error {
	var d dvkWriter
	if defaultLayer != "" {
		d.section(metaSection, func() { d.line("default: " + dvkToken(defaultLayer, false)) })
	}
	if doc.src != nil {
		node := doc.src.value
		if node.kind == valueTable {
			node = node.entries[defField].value
		}
		d.section(srcSection, func() { d.definition(node) })
	}
	if doc.global != nil {
		d.section(globalSection, func() { d.layer(doc.global.value.entries) })
	}
	for _, name := range slices.Sorted(maps.Keys(doc.layers)) {
		d.section(dvkLayerName(name), func() { d.layer(doc.layers[name].value.entries) })
	}
	if _, err := io.WriteString(w, d.out.String()); err != nil {
		return fmt.Errorf("write resolved config: %w", err)
	}
	return nil
}

func (d *dvkWriter) line(text string) {
	d.out.WriteString(strings.Repeat("  ", d.depth) + text + "\n")
}

func (d *dvkWriter) section(name string, body func()) {
	if d.out.Len() > 0 {
		d.out.WriteByte('\n')
	}
	d.block(name, body)
}

func (d *dvkWriter) block(name string, body func()) {
	d.line(name + " {")
	d.depth++
	body()
	d.depth--
	d.line("}")
}

func (d *dvkWriter) layer(fields map[string]*entryNode) {
	for _, name := range slices.Sorted(maps.Keys(fields)) {
		if name != defField && !isShiftingDefinitionField(name) {
			continue
		}
		header := name
		if cond, ok := strings.CutPrefix(name, "def:"); ok {
			header = "def-" + cond
		}
		d.block(dvkToken(header, false), func() { d.definition(fields[name].value) })
	}
	for _, name := range layerFields {
		if entry := fields[name]; entry != nil && name != defField {
			d.block(name, func() { d.bindings(name, entry.value.entries) })
		}
	}
}

// definition keeps the line breaks of the source.
func (d *dvkWriter) definition(node *valueNode) {
	var row []string
	line := 0
	add := func(text string, sp span) {
		if at := sp.location().Line; at != line && len(row) > 0 {
			d.line(strings.Join(row, " "))
			row = nil
		}
		line = sp.location().Line
		row = append(row, text)
	}
	if node.kind == valueScalar {
		for _, token := range new(validator).splitTOMLDefinition(node, "") {
			add(dvkKey(token), token.span)
		}
	}
	for _, item := range node.items {
		add(dvkValue(item), item.span)
	}
	d.line(strings.Join(row, " "))
}

func (d *dvkWriter) bindings(section string, entries map[string]*entryNode) {
	for _, name := range slices.Sorted(maps.Keys(entries)) {
		entry := entries[name]
		key := dvkToken(name, entry.keyQuoted)
		value := dvkValue
		switch section {
		case tapsField:
			key = dvkSequence(entry)
		case tapDanceLabel:
			key = dvkSequence(entry)
			value = dvkTargets
		}
		node := entry.value
		if node.kind != valueTable || !isTapOptionsTable(node.entries) {
			d.line(key + ": " + value(node))
			continue
		}
		options := "to: " + value(node.entries[tapOptionTo].value)
		if timeout := node.entries[tapOptionTimeout]; timeout != nil {
			options += ", timeout: " + dvkToken(timeout.value.scalar, false)
		}
		d.line(key + " { " + options + " }")
	}
}

func dvkSequence(entry *entryNode) string {
	if len(entry.keyTokens) > 0 {
		return dvkTokens(entry.keyTokens)
	}
	return dvkWords(strings.Fields(entry.key))
}

// dvkTargets separates targets with spaces, so command-style steps need parentheses.
func dvkTargets(node *valueNode) string {
	targets := make([]string, len(node.items))
	for i, item := range node.items {
		targets[i] = dvkValue(item)
		if item.kind == valueScalar && len(item.cmdTokens) > 1 {
			targets[i] = "(" + targets[i] + ")"
		}
	}
	return strings.Join(targets, " ")
}

func dvkValue(node *valueNode) string {
	switch node.kind {
	case valueCall:
		return "(" + dvkTokens(node.cmdTokens) + ")"
	case valueArray:
		steps := make([]string, len(node.items))
		for i, item := range node.items {
			steps[i] = dvkValue(item)
		}
		if len(steps) == 1 {
			return "(" + steps[0] + ",)"
		}
		return "(" + strings.Join(steps, ", ") + ")"
	case valueTable:
		return dvkActionTable(node)
	case valueScalar, valueDefBlock, valueOther:
	}
	switch {
	case node.escaped:
		return dvkKey(defToken{value: node.scalar, escaped: true})
	case len(node.cmdTokens) > 0:
		return dvkTokens(node.cmdTokens)
	case node.fromTOML && !strings.HasPrefix(node.scalar, "@"):
		words := strings.Fields(node.scalar)
		if len(words) > 1 {
			return "(" + keysActionName + " " + dvkWords(words) + ")"
		}
		// TOML reads a padded action name such as " pause " as a key.
		if words[0] != node.scalar && isActionWord(words[0]) {
			return "{" + words[0] + "}"
		}
		return dvkWords(words)
	default:
		return dvkToken(node.scalar, node.quoted && !node.fromTOML)
	}
}

func dvkActionTable(node *valueNode) string {
	var words []string
	for kind, entry := range node.entries {
		words = append(words, kind)
		args := normalizeTableActionArgs(entry.value, "")
		if len(args) == 1 && (kind == keysActionName || kind == sendKeysActionName) {
			words = append(words, strings.Fields(args[0].node.scalar)...)
			continue
		}
		for _, arg := range args {
			words = append(words, arg.node.scalar)
		}
	}
	return "(" + dvkWords(words) + ")"
}

func dvkWords(words []string) string {
	tokens := make([]commandToken, len(words))
	for i, word := range words {
		tokens[i].value = word
	}
	return dvkTokens(tokens)
}

func dvkTokens(tokens []commandToken) string {
	parts := make([]string, len(tokens))
	for i, token := range tokens {
		parts[i] = dvkToken(token.value, token.quoted)
	}
	return strings.Join(parts, " ")
}

func dvkKey(token defToken) string {
	if token.escaped {
		return "{" + token.value + "}"
	}
	return dvkToken(token.value, false)
}

// dvkToken quotes value unless it is an "{x}" key literal or has no character special in any context.
func dvkToken(value string, quoted bool) string {
	if quoted || value == "" {
		return quoteDVK(value)
	}
	if (&dvkParser{src: value}).escapedKeyLen() == len(value) || isBareDVK(value) {
		return value
	}
	return quoteDVK(value)
}

func dvkLayerName(name string) string {
	reserved := []string{metaSection, srcSection, globalSection, includeSection, layerKeyword}
	if name == "" || !isBareDVK(name) || slices.Contains(reserved, name) {
		return quoteDVK(name)
	}
	return name
}

func isBareDVK(value string) bool {
	return !strings.ContainsFunc(value, unicode.IsSpace) && !strings.ContainsAny(value, "{}(),:|\"") && !strings.Contains(value, "//") && !strings.Contains(value, "/*")
}

func quoteDVK(value string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`, "\t", `\t`, "\r", `\r`).Replace(value) + `"`
}
