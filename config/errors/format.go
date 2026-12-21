package errors

import (
	stderrors "errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

// WithDisplayPath overrides the rendered path for diagnostics from the given file.
func WithDisplayPath(err error, path, displayPath string) error {
	if err != nil && displayPath != "" {
		return &configDisplayError{error: err, path: path, displayPath: displayPath}
	}
	return err
}

type configDisplayError struct {
	error
	path        string
	displayPath string
}

func (e *configDisplayError) Unwrap() error { return e.error }

// Format renders a DvorakZ command failure.
func Format(err error, color bool) string {
	if message, ok := formatLocatedErrors(err, color); ok {
		return message
	}
	return fmt.Sprintf("dvorakz: %s", err)
}

type locatedError interface {
	error
	Location() Location
}

func formatLocatedErrors(err error, color bool) (string, bool) {
	var issues []error
	if validation, ok := stderrors.AsType[*ValidationError](err); ok {
		issues = validation.Unwrap()
	} else if syntax, ok := stderrors.AsType[*SyntaxError](err); ok {
		issues = []error{syntax}
	}
	if len(issues) == 0 {
		return "", false
	}
	display, hasDisplay := stderrors.AsType[*configDisplayError](err)
	var output strings.Builder
	for _, issue := range issues {
		located, ok := stderrors.AsType[locatedError](issue)
		if !ok {
			continue
		}
		at := located.Location()
		if hasDisplay && at.Path == display.path {
			at.Path = display.displayPath
		}
		if output.Len() > 0 {
			output.WriteString("\n")
		}
		writeLocatedError(&output, at, located.Error(), color)
	}
	return output.String(), true
}

func writeLocatedError(output *strings.Builder, at Location, message string, color bool) {
	heading := fmt.Sprintf("[%s:%d, %d]: %s", at.Path, at.Line, at.Column, message)
	offset := min(max(0, at.Column-1), len(at.Text))
	prefix := strings.Map(func(r rune) rune {
		if r == '\t' {
			return r
		}
		return ' '
	}, at.Text[:offset])
	end := offset + min(max(0, at.Length), len(at.Text)-offset)
	marker := prefix + strings.Repeat("^", max(1, utf8.RuneCountInString(at.Text[offset:end])))
	if color {
		heading = "\x1b[31m" + heading + "\x1b[0m"
		marker = "\x1b[31m" + marker + "\x1b[0m"
	}
	fmt.Fprintf(output, "%s\n%4d | %s\n     | %s", heading, at.Line, at.Text, marker)
}

// FormatReload renders a configuration reload failure.
func FormatReload(path string, err error, color bool) string {
	if message, ok := formatLocatedErrors(err, color); ok {
		return fmt.Sprintf("dvorakz: reload config %q:\n%s", path, message)
	}
	prefix := fmt.Sprintf("dvorakz: reload config %q", path)
	lines := strings.Split(err.Error(), "\n")
	for index, line := range lines {
		lines[index] = prefix + ": " + line
	}
	return strings.Join(lines, "\n")
}
