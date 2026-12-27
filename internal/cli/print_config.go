package cli

import (
	"bytes"
	"cmp"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/fatih/color"
	"github.com/mattn/go-colorable"
	"github.com/mattn/go-isatty"
	"github.com/zyedidia/highlight"

	"github.com/zakuro9715/DvorakZ/config/ext"
	"github.com/zakuro9715/DvorakZ/config/parser"
)

// printFlag is the --print-config flag, whose format is optional.
type printFlag struct {
	enabled bool
	format  parser.Format
}

// Set accepts a format or a boolean, and receives "true" when the flag has no value.
func (f *printFlag) Set(value string) error {
	if enabled, err := strconv.ParseBool(value); err == nil {
		*f = printFlag{enabled: enabled}
		return nil
	}
	format := parser.Format(value).Canonical()
	if format != parser.FormatDVK && format != parser.FormatTOML {
		return fmt.Errorf("unsupported config format %q", value)
	}
	*f = printFlag{enabled: true, format: format}
	return nil
}

func (f *printFlag) Get() any { return *f }

func (f *printFlag) String() string { return string(f.format) }

// IsBoolFlag makes the value optional.
func (f *printFlag) IsBoolFlag() bool { return true }

func printConfig(w io.Writer, path string, input, output parser.Format, opts ...parser.Option) error {
	file, ok := w.(*os.File)
	if !ok || os.Getenv("NO_COLOR") != "" || os.Getenv("TERM") == "dumb" {
		return parser.WriteResolvedFileAs(w, path, input, output, opts...)
	}
	fd := file.Fd()
	if !isatty.IsTerminal(fd) && !isatty.IsCygwinTerminal(fd) {
		return parser.WriteResolvedFileAs(w, path, input, output, opts...)
	}
	return printHighlightedConfig(colorable.NewColorable(file), path, input, output, opts...)
}

func printHighlightedConfig(w io.Writer, path string, input, output parser.Format, opts ...parser.Option) error {
	var plain bytes.Buffer
	if err := parser.WriteResolvedFileAs(&plain, path, input, output, opts...); err != nil {
		return err
	}
	syntax := dvkHighlight
	format := cmp.Or(output, input)
	if format == parser.FormatTOML || (format == parser.FormatAuto && ext.IsTOML(filepath.Ext(path))) {
		syntax = tomlHighlight
	}
	if _, err := io.WriteString(w, highlightConfig(plain.String(), syntax)); err != nil {
		return fmt.Errorf("write resolved config: %w", err)
	}
	return nil
}

const tomlSyntax = `filetype: toml
rules:
  - key: '[A-Za-z0-9_-]+'
  - table: '^\s*\[\[?[A-Za-z0-9_.-]+\]\]?\s*$'
  - string:
      start: '"""'
      end: '"{3,5}'
      skip: '\\.'
      rules: []
  - string:
      start: '"'
      end: '"'
      skip: '\\.'
      rules: []
  - string:
      start: "'''"
      end: "'{3,5}"
      rules: []
  - string:
      start: "'"
      end: "'"
      rules: []
`

const dvkSyntax = `filetype: dvk
rules:
  - key: '^\s*[^\s:{}][^:{}]*:'
  - table: '^\s*[^\s:{}][^:{}]*\{$'
  - string:
      start: '"'
      end: '"'
      skip: '\\.'
      rules: []
`

var (
	tomlHighlight = sync.OnceValues(func() (*highlight.Def, error) { return highlight.ParseDef([]byte(tomlSyntax)) })
	dvkHighlight  = sync.OnceValues(func() (*highlight.Def, error) { return highlight.ParseDef([]byte(dvkSyntax)) })
)

func highlightConfig(input string, syntax func() (*highlight.Def, error)) string {
	definition, err := syntax()
	if err != nil {
		return input
	}
	colors := map[highlight.Group]*color.Color{
		highlight.Groups["table"]:  color.New(color.FgCyan),
		highlight.Groups["key"]:    color.New(color.FgYellow),
		highlight.Groups["string"]: color.New(color.FgGreen),
	}
	for _, style := range colors {
		style.EnableColor()
	}
	matches := highlight.NewHighlighter(definition).HighlightString(input)
	var output strings.Builder
	for lineNumber, line := range strings.Split(input, "\n") {
		if lineNumber > 0 {
			output.WriteByte('\n')
		}
		var currentColor *color.Color
		column := 0
		for _, character := range line {
			if group, ok := matches[lineNumber][column]; ok && colors[group] != currentColor {
				if currentColor != nil {
					currentColor.UnsetWriter(&output)
				}
				currentColor = colors[group]
				if currentColor != nil {
					currentColor.SetWriter(&output)
				}
			}
			output.WriteRune(character)
			column++
		}
		if currentColor != nil {
			currentColor.UnsetWriter(&output)
		}
	}
	return output.String()
}
