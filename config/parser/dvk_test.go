package parser_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/zakuro9715/DvorakZ/config/diag"
	"github.com/zakuro9715/DvorakZ/config/formats"
	"github.com/zakuro9715/DvorakZ/config/parser"
)

func TestLoadFileErrorsAndCRLF(t *testing.T) {
	t.Parallel()

	_, err := parser.LoadFile(filepath.Join(t.TempDir(), "missing.dvk"))
	require.Error(t, err)

	dir := t.TempDir()
	crlfPath := filepath.Join(dir, "crlf.dvk")
	require.NoError(t, os.WriteFile(crlfPath, []byte("default: missing\r\nbase {}\r\n"), 0o600))
	_, err = parser.LoadFile(crlfPath)
	require.Error(t, err)
	assert.Contains(t, diag.FormatError(err, false), "undefined layer")
}

func TestParseIncludes(t *testing.T) {
	t.Parallel()

	t.Run("parse without path rejects include", func(t *testing.T) {
		t.Parallel()
		_, err := parser.Parse([]byte("include { base.dvk }\n"), formats.DVK)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "include requires a configuration file path")
	})

	t.Run("invalid include values", func(t *testing.T) {
		t.Parallel()
		for _, input := range []string{
			"include { \"\" }\n",
			"include: base.dvk\n",
			"include: [base.dvk]\n",
		} {
			_, err := parser.ParseFile("root.dvk", []byte(input))
			require.Error(t, err, input)
		}
	})
}
