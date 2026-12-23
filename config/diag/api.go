package diag

import (
	"github.com/zakuro9715/DvorakZ/config"
)

// FormatConfig formats cfg into a deterministic, lossless text representation.
func FormatConfig(cfg config.Config) string {
	return formatConfig(cfg)
}

// NewSyntaxError creates a syntax error with its original decoder error.
func NewSyntaxError(at Location, cause error, message string) *SyntaxError {
	return newSyntaxError(at, cause, message)
}

// NewFieldError creates a validation error for one setting.
func NewFieldError(at Location, field, message string) *FieldError {
	return newFieldError(at, field, message)
}

// NewValidationError groups a copy of the supplied issues in their existing order.
func NewValidationError(issues []error) *ValidationError {
	return newValidationError(issues)
}

// WithDisplayPath overrides the rendered path for diagnostics from the given file.
func WithDisplayPath(err error, path, displayPath string) error {
	return withDisplayPath(err, path, displayPath)
}

// Issues extracts the located configuration errors from err.
// It supports *ValidationError, *SyntaxError, and standalone *FieldError.
func Issues(err error) []error {
	return issues(err)
}

// FormatError renders located configuration errors.
// If err contains no located configuration errors, it returns err.Error().
func FormatError(err error, color bool) string {
	return formatError(err, color)
}

// FormatLocated renders located configuration errors and reports whether err
// contained any located configuration errors.
func FormatLocated(err error, color bool) (string, bool) {
	return formatLocated(err, color)
}

// FormatLocation renders one diagnostic message with its source line and caret marker.
func FormatLocation(at Location, message string, color bool) string {
	return formatLocation(at, message, color)
}
