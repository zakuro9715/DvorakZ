package simulator

import (
	"errors"
	"strings"

	"github.com/zakuro9715/DvorakZ/config/diag"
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
	Location() diag.Location
}

func formatConfigError(err error) (string, []Diagnostic) {
	issues := diag.Issues(err)
	if len(issues) == 0 {
		return err.Error(), nil
	}
	return formatLocatedIssues(issues)
}

func formatLocatedIssues(issues []error) (string, []Diagnostic) {
	var output strings.Builder
	diagnostics := make([]Diagnostic, 0, len(issues))
	for _, issue := range issues {
		item, at, ok := buildDiagnostic(issue)
		if !ok {
			continue
		}
		diagnostics = append(diagnostics, item)

		if output.Len() > 0 {
			output.WriteByte('\n')
		}
		output.WriteString(diag.FormatLocation(at, item.Message, false))
	}
	return output.String(), diagnostics
}

func buildDiagnostic(issue error) (Diagnostic, diag.Location, bool) {
	located, ok := errors.AsType[locatedIssue](issue)
	if !ok {
		return Diagnostic{}, diag.Location{}, false
	}
	at := located.Location()
	item := Diagnostic{
		Path:     at.Path,
		Line:     at.Line,
		Column:   at.Column,
		Length:   at.Length,
		LineText: at.Text,
		Message:  located.Error(),
	}
	if fieldErr, ok := errors.AsType[*diag.FieldError](issue); ok {
		item.Field = fieldErr.Field()
	}
	return item, at, true
}
