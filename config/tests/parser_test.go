package configtests

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zakuro9715/DvorakZ/config/parser"
)

func TestParseCRLFDefinition(t *testing.T) {
	input, err := os.ReadFile("testdata/parser/invalid-crlf-definition.toml")
	if err != nil {
		t.Fatal(err)
	}
	normalized := strings.ReplaceAll(string(input), "\r\n", "\n")
	_, err = parser.Parse([]byte(strings.ReplaceAll(normalized, "\n", "\r\n")))
	field, ok := errors.AsType[*parser.FieldError](err)
	if !ok {
		t.Fatalf("Parse() = %v, want field error", err)
	}
	want := parser.Location{Line: 8, Column: 2, Length: 11, Text: " invalid-key"}
	if got := field.Location(); got != want {
		t.Errorf("Location() = %#v, want %#v", got, want)
	}
}

func TestLoadFileMissingConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing.toml")
	if _, err := parser.LoadFile(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("LoadFile() = %v, want missing file error", err)
	}
}

func TestValidationErrorSummary(t *testing.T) {
	input, err := os.ReadFile("testdata/parser/multiple-validation-issues.toml")
	if err != nil {
		t.Fatal(err)
	}
	_, err = parser.Parse(input)
	validation, ok := errors.AsType[*parser.ValidationError](err)
	if !ok || len(validation.Unwrap()) != 2 {
		t.Fatalf("Parse() = %v, want two validation errors", err)
	}
	want := `invalid configuration (2 issues): unsupported [global] field "hotkeys"`
	if got := validation.Error(); got != want {
		t.Errorf("Error() = %q, want %q", got, want)
	}
}
