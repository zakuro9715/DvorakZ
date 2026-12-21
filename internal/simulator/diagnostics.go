package simulator

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	configerrors "github.com/zakuro9715/DvorakZ/config/errors"
)

// Diagnostic describes one configuration parse or validation error.
type Diagnostic struct {
	Path     string `json:"path,omitempty"`
	Line     int    `json:"line"`
	Column   int    `json:"column"`
	Length   int    `json:"length"`
	LineText string `json:"lineText,omitempty"`
	Message  string `json:"message"`
	Field    string `json:"field,omitempty"`
}

type locatedIssue interface {
	error
	Location() configerrors.Location
}

func formatConfigError(err error) (string, []Diagnostic) {
	issues := extractIssues(err)
	if len(issues) == 0 {
		return err.Error(), nil
	}
	return formatLocatedIssues(issues)
}

func formatLocatedIssues(issues []error) (string, []Diagnostic) {
	var output strings.Builder
	diagnostics := make([]Diagnostic, 0, len(issues))
	for _, issue := range issues {
		diag, at, ok := buildDiagnostic(issue)
		if !ok {
			continue
		}
		diagnostics = append(diagnostics, diag)

		if output.Len() > 0 {
			output.WriteByte('\n')
		}
		writeLocatedIssue(&output, at, diag.Message)
	}
	return output.String(), diagnostics
}

func buildDiagnostic(issue error) (Diagnostic, configerrors.Location, bool) {
	located, ok := errors.AsType[locatedIssue](issue)
	if !ok {
		return Diagnostic{}, configerrors.Location{}, false
	}
	at := located.Location()
	diag := Diagnostic{
		Path:     at.Path,
		Line:     at.Line,
		Column:   at.Column,
		Length:   at.Length,
		LineText: at.Text,
		Message:  located.Error(),
	}
	if fieldErr, ok := errors.AsType[*configerrors.FieldError](issue); ok {
		diag.Field = fieldErr.Field()
	}
	return diag, at, true
}

func extractIssues(err error) []error {
	if validation, ok := errors.AsType[*configerrors.ValidationError](err); ok {
		return validation.Unwrap()
	}
	if syntax, ok := errors.AsType[*configerrors.SyntaxError](err); ok {
		return []error{syntax}
	}
	return nil
}

func writeLocatedIssue(output *strings.Builder, at configerrors.Location, message string) {
	offset := min(max(0, at.Column-1), len(at.Text))
	prefix := strings.Map(func(r rune) rune {
		if r == '\t' {
			return r
		}
		return ' '
	}, at.Text[:offset])
	end := offset + min(max(0, at.Length), len(at.Text)-offset)
	marker := prefix + strings.Repeat("^", max(1, utf8.RuneCountInString(at.Text[offset:end])))
	fmt.Fprintf(output, "[%s:%d, %d]: %s\n%4d | %s\n     | %s",
		at.Path, at.Line, at.Column, message, at.Line, at.Text, marker)
}
