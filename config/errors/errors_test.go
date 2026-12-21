package errors_test

import (
	"errors"
	"testing"

	configerrors "github.com/zakuro9715/DvorakZ/config/errors"
)

func TestSyntaxError(t *testing.T) {
	at := configerrors.Location{Path: "config.toml", Line: 2, Column: 4, Length: 1, Text: "a ="}
	cause := errors.New("decoder failure")
	err := configerrors.NewSyntaxError(at, cause, "missing value")

	if got := err.Error(); got != "missing value" {
		t.Errorf("Error() = %q, want missing value", got)
	}
	if got := err.Location(); got != at {
		t.Errorf("Location() = %#v, want %#v", got, at)
	}
	if !errors.Is(err, cause) {
		t.Errorf("errors.Is(%v, %v) = false", err, cause)
	}
}

func TestFieldError(t *testing.T) {
	at := configerrors.Location{Path: "config.toml", Line: 3, Column: 1, Length: 7, Text: "unknown = true"}
	err := configerrors.NewFieldError(at, "global.unknown", "unsupported field")

	if got := err.Error(); got != "unsupported field" {
		t.Errorf("Error() = %q, want unsupported field", got)
	}
	if got := err.Field(); got != "global.unknown" {
		t.Errorf("Field() = %q, want global.unknown", got)
	}
	if got := err.Location(); got != at {
		t.Errorf("Location() = %#v, want %#v", got, at)
	}
}

func TestValidationError(t *testing.T) {
	first := errors.New("invalid setting")
	second := errors.New("another invalid setting")
	issues := []error{first, second}
	validation := configerrors.NewValidationError(issues)
	issues[0] = nil

	children := validation.Unwrap()
	if len(children) != 2 || !errors.Is(children[0], first) || !errors.Is(children[1], second) {
		t.Fatalf("Unwrap() = %v, want [%v %v]", children, first, second)
	}
	children[1] = nil
	if !errors.Is(validation, second) {
		t.Error("modifying Unwrap() changed the validation error")
	}
	if got := validation.Error(); got != "invalid configuration (2 issues): invalid setting" {
		t.Errorf("Error() = %q, want summary with count and first issue", got)
	}
}

func TestEmptyValidationError(t *testing.T) {
	validation := configerrors.NewValidationError(nil)
	if got := validation.Error(); got != "invalid configuration" {
		t.Errorf("Error() = %q, want invalid configuration", got)
	}
	if got := validation.Unwrap(); len(got) != 0 {
		t.Errorf("Unwrap() = %v, want no issues", got)
	}
}
