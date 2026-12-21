package errors_test

import (
	"errors"
	"testing"

	configerrors "github.com/zakuro9715/DvorakZ/config/errors"
)

func TestFormatValidationWithUnlocatedIssue(t *testing.T) {
	issue := configerrors.NewFieldError(configerrors.Location{
		Path: "config.toml", Line: 1, Column: 2, Length: 1, Text: "\tx = true",
	}, "x", "unsupported field")
	err := configerrors.NewValidationError([]error{errors.New("unlocated issue"), issue})
	want := "[config.toml:1, 2]: unsupported field\n   1 | \tx = true\n     | \t^"
	if got := configerrors.Format(err, false); got != want {
		t.Errorf("configerrors.Format() = %q, want %q", got, want)
	}
}
