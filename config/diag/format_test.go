package diag_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/zakuro9715/DvorakZ/config/diag"
)

func TestFormatError(t *testing.T) {
	t.Parallel()

	t.Run("plain error", func(t *testing.T) {
		t.Parallel()
		err := errors.New("read failed")
		if got := diag.FormatError(err, false); got != "read failed" {
			t.Errorf("FormatError() = %q, want %q", got, "read failed")
		}
	})

	t.Run("validation with unlocated and located issues", func(t *testing.T) {
		t.Parallel()
		issue := diag.NewFieldError(diag.Location{
			Path: "config.toml", Line: 1, Column: 2, Length: 1, Text: "\tx = true",
		}, "x", "unsupported field")
		err := diag.NewValidationError([]error{errors.New("unlocated issue"), issue})
		want := "[config.toml:1, 2]: unsupported field\n   1 | \tx = true\n     | \t^"
		if got := diag.FormatError(err, false); got != want {
			t.Errorf("FormatError() = %q, want %q", got, want)
		}
	})

	t.Run("validation with only unlocated issues falls back to Error", func(t *testing.T) {
		t.Parallel()
		err := diag.NewValidationError([]error{errors.New("unlocated issue")})
		if got := diag.FormatError(err, false); got != err.Error() {
			t.Errorf("FormatError() = %q, want %q", got, err.Error())
		}
	})

	t.Run("syntax error", func(t *testing.T) {
		t.Parallel()
		err := diag.NewSyntaxError(diag.Location{
			Path: "config.toml", Line: 2, Column: 4, Length: 1, Text: "a =",
		}, errors.New("decoder"), "missing value")
		want := "[config.toml:2, 4]: missing value\n   2 | a =\n     |    ^"
		if got := diag.FormatError(err, false); got != want {
			t.Errorf("FormatError() = %q, want %q", got, want)
		}
	})

	t.Run("standalone field error", func(t *testing.T) {
		t.Parallel()
		err := diag.NewFieldError(diag.Location{
			Path: "config.toml", Line: 3, Column: 1, Length: 7, Text: "unknown = true",
		}, "unknown", "unsupported field")
		want := "[config.toml:3, 1]: unsupported field\n   3 | unknown = true\n     | ^^^^^^^"
		if got := diag.FormatError(err, false); got != want {
			t.Errorf("FormatError() = %q, want %q", got, want)
		}
	})
}

func TestFormatLocatedMultipleAndDisplayPath(t *testing.T) {
	t.Parallel()

	first := diag.NewFieldError(diag.Location{
		Path: "/abs/config.toml", Line: 1, Column: 1, Length: 1, Text: "a = 1",
	}, "a", "bad a")
	second := diag.NewFieldError(diag.Location{
		Path: "/abs/other.toml", Line: 2, Column: 1, Length: 1, Text: "b = 2",
	}, "b", "bad b")
	wrapped := diag.WithDisplayPath(diag.NewValidationError([]error{first, second}), "/abs/config.toml", "config.toml")

	got, ok := diag.FormatLocated(wrapped, false)
	if !ok {
		t.Fatal("FormatLocated() = false, want true")
	}
	want := "[config.toml:1, 1]: bad a\n   1 | a = 1\n     | ^\n[/abs/other.toml:2, 1]: bad b\n   2 | b = 2\n     | ^"
	if got != want {
		t.Errorf("FormatLocated() mismatch\n--- want ---\n%s\n--- got ---\n%s", want, got)
	}

	if diag.WithDisplayPath(nil, "/abs/config.toml", "config.toml") != nil {
		t.Error("WithDisplayPath(nil, ...) != nil")
	}
	plain := errors.New("plain")
	if gotErr := diag.WithDisplayPath(plain, "/abs/config.toml", ""); !errors.Is(gotErr, plain) || errors.Unwrap(gotErr) != nil {
		t.Errorf("WithDisplayPath(..., empty) = %v, want original error", gotErr)
	}
}

func TestFormatLocationColor(t *testing.T) {
	t.Parallel()

	at := diag.Location{Path: "config.toml", Line: 1, Column: 1, Length: 3, Text: "abc = 1"}
	plain := diag.FormatLocation(at, "bad key", false)
	want := "[config.toml:1, 1]: bad key\n   1 | abc = 1\n     | ^^^"
	if plain != want {
		t.Errorf("FormatLocation(color=false) = %q, want %q", plain, want)
	}

	colored := diag.FormatLocation(at, "bad key", true)
	const red, reset = "\x1b[31m", "\x1b[0m"
	if strings.Count(colored, red) != 2 || strings.Count(colored, reset) != 2 {
		t.Errorf("FormatLocation(color=true) = %q, want red heading and caret", colored)
	}
	if stripped := strings.NewReplacer(red, "", reset, "").Replace(colored); stripped != want {
		t.Errorf("stripped colored output = %q, want %q", stripped, want)
	}
}
