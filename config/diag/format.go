package diag

import (
	"errors"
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

// Issues extracts the located configuration errors from err.
// It supports *ValidationError, *SyntaxError, and standalone *FieldError.
func Issues(err error) []error {
	if validation, ok := errors.AsType[*ValidationError](err); ok {
		return validation.Unwrap()
	}
	if syntax, ok := errors.AsType[*SyntaxError](err); ok {
		return []error{syntax}
	}
	if field, ok := errors.AsType[*FieldError](err); ok {
		return []error{field}
	}
	return nil
}

// FormatError renders located configuration errors.
// If err contains no located configuration errors, it returns err.Error().
func FormatError(err error, color bool) string {
	if message, ok := FormatLocated(err, color); ok {
		return message
	}
	return err.Error()
}

type locatedError interface {
	error
	Location() Location
}

// FormatLocated renders located configuration errors and reports whether err
// contained any located configuration errors.
func FormatLocated(err error, color bool) (string, bool) {
	issues := Issues(err)
	if len(issues) == 0 {
		return "", false
	}
	display, hasDisplay := errors.AsType[*configDisplayError](err)
	var output strings.Builder
	for _, issue := range issues {
		located, ok := errors.AsType[locatedError](issue)
		if !ok {
			continue
		}
		at := located.Location()
		if hasDisplay && at.Path == display.path {
			at.Path = display.displayPath
		}
		if output.Len() > 0 {
			output.WriteByte('\n')
		}
		writeLocatedError(&output, at, located.Error(), color)
	}
	if output.Len() == 0 {
		return "", false
	}
	return output.String(), true
}

// FormatLocation renders one diagnostic message with its source line and caret marker.
func FormatLocation(at Location, message string, color bool) string {
	var output strings.Builder
	writeLocatedError(&output, at, message, color)
	return output.String()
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
