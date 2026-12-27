package dvk

import (
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/zakuro9715/DvorakZ/config/parser/internal/ast"
)

type dvkWriter struct {
	out   strings.Builder
	depth int
}

// writeDocument writes a validated document. Nodes from TOML are converted to equivalent DVK syntax.
func writeDocument(w io.Writer, doc ast.Document, defaultLayer string) error {
	var d dvkWriter
	if defaultLayer != "" && defaultLayer != ast.DefaultName {
		d.line(ast.DefaultName + ": " + dvkLayerName(defaultLayer))
	}
	if doc.Src != nil {
		node := doc.Src.Value
		if node.Kind == ast.ValueTable {
			node = node.Entries[ast.DefField].Value
		}
		d.section(ast.SrcSection, func() { d.definition(node) })
	}
	if doc.Global != nil {
		d.section(ast.GlobalSection, func() { d.layer(doc.Global.Value.Entries) })
	}
	for _, name := range slices.Sorted(maps.Keys(doc.Layers)) {
		d.section(dvkLayerName(name), func() { d.layer(doc.Layers[name].Value.Entries) })
	}
	if doc.App != nil {
		d.apps(doc.App.Value.Items)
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

func (d *dvkWriter) layer(fields map[string]*ast.EntryNode) {
	for _, name := range slices.Sorted(maps.Keys(fields)) {
		if name != ast.DefField && !ast.IsShiftingDefinitionField(name) {
			continue
		}
		header := name
		if cond, ok := strings.CutPrefix(name, "def:"); ok {
			header = "def-" + cond
		}
		d.block(dvkToken(header, false), func() { d.definition(fields[name].Value) })
	}
	for _, name := range ast.LayerFields {
		if entry := fields[name]; entry != nil && name != ast.DefField {
			d.block(name, func() { d.bindings(name, entry.Value.Entries) })
		}
	}
}

// definition keeps the line breaks of the source.
func (d *dvkWriter) definition(node *ast.ValueNode) {
	var row []string
	line := 0
	add := func(text string, sp ast.Span) {
		if at := sp.Location().Line; at != line && len(row) > 0 {
			d.line(strings.Join(row, " "))
			row = nil
		}
		line = sp.Location().Line
		row = append(row, text)
	}
	if node.Kind == ast.ValueScalar {
		for _, token := range node.DefTokens {
			add(dvkKey(token), token.Span)
		}
	}
	for _, item := range node.Items {
		add(dvkValue(item), item.Span)
	}
	d.line(strings.Join(row, " "))
}

func (d *dvkWriter) bindings(section string, entries map[string]*ast.EntryNode) {
	for _, name := range slices.Sorted(maps.Keys(entries)) {
		entry := entries[name]
		key := dvkToken(name, entry.KeyQuoted)
		value := dvkValue
		switch section {
		case ast.TapsField:
			key = dvkSequence(entry)
		case ast.TapDanceField:
			key = dvkSequence(entry)
			value = dvkTargets
		}
		node := entry.Value
		if node.Kind != ast.ValueTable || !ast.IsTapOptionsTable(node.Entries) {
			d.line(key + ": " + value(node))
			continue
		}
		options := "to: " + value(node.Entries[ast.TapOptionTo].Value)
		if timeout := node.Entries[ast.TapOptionTimeout]; timeout != nil {
			options += ", timeout: " + dvkToken(timeout.Value.Scalar, false)
		}
		d.line(key + " { " + options + " }")
	}
}

func (d *dvkWriter) apps(items []*ast.ValueNode) {
	for _, item := range items {
		// Without its conditions, an unmatched element would be invalid.
		if item.Unmatched {
			continue
		}
		d.section(ast.AppSection, func() {
			for _, field := range dvkAppFields(item) {
				d.line(field)
			}
			not := item.Entries[ast.AppNotField]
			if not == nil {
				return
			}
			nots := []*ast.ValueNode{not.Value}
			if not.Value.Kind == ast.ValueArray {
				nots = not.Value.Items
			}
			for _, not := range nots {
				if !not.Unmatched {
					d.line(ast.AppNotField + " { " + strings.Join(dvkAppFields(not), ", ") + " }")
				}
			}
		})
	}
}

// dvkAppFields formats the fields of an app or not block, except for not.
func dvkAppFields(table *ast.ValueNode) []string {
	var fields []string
	for _, name := range slices.Sorted(maps.Keys(table.Entries)) {
		node := table.Entries[name].Value
		switch {
		case name == ast.AppNotField:
		case node.Kind == ast.ValueArray:
			texts := make([]string, len(node.Items))
			for i, item := range node.Items {
				texts[i] = dvkAppText(item)
			}
			fields = append(fields, name+" { "+strings.Join(texts, ", ")+" }")
		case node.Bool != nil:
			fields = append(fields, name+": "+strconv.FormatBool(*node.Bool))
		default:
			fields = append(fields, name+": "+dvkAppText(node))
		}
	}
	return fields
}

func dvkAppText(node *ast.ValueNode) string {
	if isBareDVK(node.Scalar) {
		return node.Scalar
	}
	return quoteDVK(node.Scalar)
}

func dvkSequence(entry *ast.EntryNode) string {
	if len(entry.KeyTokens) > 0 {
		return dvkTokens(entry.KeyTokens)
	}
	return dvkWords(strings.Fields(entry.Key))
}

// dvkTargets separates targets with spaces, so command-style steps need parentheses.
func dvkTargets(node *ast.ValueNode) string {
	targets := make([]string, len(node.Items))
	for i, item := range node.Items {
		targets[i] = dvkValue(item)
		if item.Kind == ast.ValueScalar && len(item.CmdTokens) > 1 {
			targets[i] = "(" + targets[i] + ")"
		}
	}
	return strings.Join(targets, " ")
}

func dvkValue(node *ast.ValueNode) string {
	switch node.Kind {
	case ast.ValueCall:
		return "(" + dvkTokens(node.CmdTokens) + ")"
	case ast.ValueArray:
		steps := make([]string, len(node.Items))
		for i, item := range node.Items {
			steps[i] = dvkValue(item)
		}
		if len(steps) == 1 {
			return "(" + steps[0] + ",)"
		}
		return "(" + strings.Join(steps, ", ") + ")"
	case ast.ValueTable:
		return dvkActionTable(node)
	case ast.ValueScalar, ast.ValueDefBlock, ast.ValueOther:
	}
	switch {
	case node.Escaped:
		return dvkKey(ast.DefToken{Value: node.Scalar, Escaped: true})
	case len(node.CmdTokens) > 0:
		return dvkTokens(node.CmdTokens)
	case node.FromTOML && !strings.HasPrefix(node.Scalar, "@"):
		words := strings.Fields(node.Scalar)
		if len(words) > 1 {
			return "(" + ast.KeysActionName + " " + dvkWords(words) + ")"
		}
		// TOML reads a padded action name such as " pause " as a key.
		if words[0] != node.Scalar && (words[0] == "@" || ast.IsActionWord(words[0])) {
			return "{" + words[0] + "}"
		}
		return dvkWords(words)
	default:
		return dvkToken(node.Scalar, node.Quoted && !node.FromTOML)
	}
}

func dvkActionTable(node *ast.ValueNode) string {
	var words []string
	for kind, entry := range node.Entries {
		words = append(words, kind)
		args := []*ast.ValueNode{entry.Value}
		if entry.Value.Kind == ast.ValueArray {
			args = entry.Value.Items
		}
		if len(args) == 1 && (kind == ast.KeysActionName || kind == ast.SendKeysActionName || kind == ast.WheelActionName) {
			words = append(words, strings.Fields(args[0].Scalar)...)
			continue
		}
		for _, arg := range args {
			words = append(words, arg.Scalar)
		}
	}
	return "(" + dvkWords(words) + ")"
}

func dvkWords(words []string) string {
	tokens := make([]ast.CommandToken, len(words))
	for i, word := range words {
		tokens[i].Value = word
	}
	return dvkTokens(tokens)
}

func dvkTokens(tokens []ast.CommandToken) string {
	parts := make([]string, len(tokens))
	for i, token := range tokens {
		parts[i] = dvkToken(token.Value, token.Quoted)
	}
	return strings.Join(parts, " ")
}

func dvkKey(token ast.DefToken) string {
	if token.Escaped {
		return "{" + token.Value + "}"
	}
	return dvkToken(token.Value, false)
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
	reserved := []string{ast.SrcSection, ast.GlobalSection, ast.IncludeSection, ast.AppSection, ast.LayerKeyword}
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
