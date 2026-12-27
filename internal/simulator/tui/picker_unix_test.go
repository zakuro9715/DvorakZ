//go:build unix

package tui

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPickerRejectsNonRegularFiles(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, syscall.Mkfifo(filepath.Join(dir, "01-pipe.toml"), 0o600))
	require.NoError(t, os.Symlink("missing.toml", filepath.Join(dir, "02-broken.toml")))

	p, err := newConfigPicker(filepath.Join(dir, "01-pipe.toml"))
	require.NoError(t, err)

	selected, err := p.openSelected(true)
	assert.Empty(t, selected)
	require.ErrorContains(t, err, "not a regular file")

	p.move(1)
	selected, err = p.openSelected(true)
	assert.Empty(t, selected)
	require.Error(t, err)
}
