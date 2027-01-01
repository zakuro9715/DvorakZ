//go:build unix

package ui_test

import (
	"path/filepath"
	"syscall"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/zakuro9715/DvorakZ/internal/simulator/ui"
)

func TestPickerRejectsNonRegularFiles(t *testing.T) {
	dir := t.TempDir()
	pipePath := filepath.Join(dir, "01-pipe.toml")
	require.NoError(t, syscall.Mkfifo(pipePath, 0o600))

	p, err := ui.NewConfigPicker(pipePath)
	require.NoError(t, err)
	_, err = p.OpenSelected(true)
	require.ErrorContains(t, err, "not a regular file")
}
