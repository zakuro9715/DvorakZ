//go:build !js

package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/zakuro9715/DvorakZ/internal/simulator/gui"
)

func TestRunSimulator(t *testing.T) {
	var gotOpts []gui.Option
	runner := func(_ context.Context, opts ...gui.Option) error {
		gotOpts = opts
		return nil
	}

	require.NoError(t, run(t.Context(), []string{"simulator"}, runner))
	assert.Empty(t, gotOpts)

	require.NoError(t, run(t.Context(), []string{"simulator", "--keyboard=jis"}, runner))
	assert.Len(t, gotOpts, 1)

	err := run(t.Context(), []string{"simulator", "--keyboard=unknown"}, runner)
	require.ErrorContains(t, err, "unknown keyboard layout")

	require.NoError(t, run(t.Context(), []string{"simulator", "--format=dvk"}, runner))
	assert.Len(t, gotOpts, 1)

	err = run(t.Context(), []string{"simulator", "--format=yaml"}, runner)
	require.ErrorContains(t, err, "unsupported config format")

	cfgPath := filepath.Join(t.TempDir(), "custom.toml")
	require.NoError(t, os.WriteFile(cfgPath, []byte("[global.remaps]\na = 'b'\n"), 0o600))
	require.NoError(t, run(t.Context(), []string{"simulator", "--config", cfgPath}, runner))
	assert.Len(t, gotOpts, 1)

	missingPath := filepath.Join(t.TempDir(), "missing.toml")
	require.NoError(t, run(t.Context(), []string{"simulator", missingPath}, runner))
	assert.Len(t, gotOpts, 1)

	dirPath := t.TempDir()
	err = run(t.Context(), []string{"simulator", "--config", dirPath}, runner)
	require.ErrorContains(t, err, dirPath)
}

func TestConfigArgumentErrors(t *testing.T) {
	runner := func(context.Context, ...gui.Option) error { return nil }
	for _, tt := range []struct {
		name string
		args []string
		want string
	}{
		{"both forms", []string{"--config", "a.toml", "b.toml"}, "cannot combine"},
		{"too many", []string{"a.toml", "b.toml"}, "at most one"},
		{"empty", []string{""}, "cannot be empty"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			err := run(t.Context(), append([]string{"simulator"}, tt.args...), runner)
			require.ErrorContains(t, err, tt.want)
		})
	}
}

func TestColorOutput(t *testing.T) {
	f, err := os.CreateTemp(t.TempDir(), "out")
	require.NoError(t, err)
	defer func() { _ = f.Close() }()

	t.Setenv("NO_COLOR", "")
	assert.False(t, colorOutput(f))

	t.Setenv("NO_COLOR", "1")
	assert.False(t, colorOutput(f))
}
