//go:build !js

package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/zakuro9715/DvorakZ/internal/simulator/gui"
	"github.com/zakuro9715/DvorakZ/internal/simulator/tui"
)

func TestRunSimulatorModes(t *testing.T) {
	var gotTUI []tui.Option
	var gotGUI []gui.Option
	var tuiCalls, guiCalls int
	tuiRun := func(_ context.Context, opts ...tui.Option) error {
		tuiCalls++
		gotTUI = opts
		return nil
	}
	guiRun := func(_ context.Context, opts ...gui.Option) error {
		guiCalls++
		gotGUI = opts
		return nil
	}

	// Default launches GUI.
	require.NoError(t, run(t.Context(), []string{"simulator"}, tuiRun, guiRun))
	assert.Equal(t, 1, guiCalls)
	assert.Zero(t, tuiCalls)
	assert.Empty(t, gotGUI)
	assert.Nil(t, gotTUI)

	require.NoError(t, run(t.Context(), []string{"simulator", "--keyboard=jis"}, tuiRun, guiRun))
	assert.Equal(t, 2, guiCalls)
	assert.Zero(t, tuiCalls)
	assert.Len(t, gotGUI, 1)
	assert.Nil(t, gotTUI)

	// --tui launches TUI.
	gotGUI = nil
	require.NoError(t, run(t.Context(), []string{"simulator", "--tui"}, tuiRun, guiRun))
	assert.Equal(t, 2, guiCalls)
	assert.Equal(t, 1, tuiCalls)
	assert.Nil(t, gotGUI)
	assert.Empty(t, gotTUI)

	require.NoError(t, run(t.Context(), []string{"simulator", "--tui", "--keyboard=jis"}, tuiRun, guiRun))
	assert.Equal(t, 2, guiCalls)
	assert.Equal(t, 2, tuiCalls)
	assert.Nil(t, gotGUI)
	assert.Len(t, gotTUI, 1)

	err := run(t.Context(), []string{"simulator", "--keyboard=unknown"}, tuiRun, guiRun)
	require.ErrorContains(t, err, "unknown keyboard layout")

	err = run(t.Context(), []string{"simulator", "--tui", "--keyboard=unknown"}, tuiRun, guiRun)
	require.ErrorContains(t, err, "unknown keyboard layout")

	require.NoError(t, run(t.Context(), []string{"simulator", "--format=dvk"}, tuiRun, guiRun))
	assert.Len(t, gotGUI, 1)

	err = run(t.Context(), []string{"simulator", "--format=yaml"}, tuiRun, guiRun)
	require.ErrorContains(t, err, "unsupported config format")

	cfgPath := filepath.Join(t.TempDir(), "custom.toml")
	require.NoError(t, os.WriteFile(cfgPath, []byte("[global.remaps]\na = 'b'\n"), 0o600))
	require.NoError(t, run(t.Context(), []string{"simulator", "--config", cfgPath}, tuiRun, guiRun))
	assert.Len(t, gotGUI, 1)

	missingPath := filepath.Join(t.TempDir(), "missing.toml")
	require.NoError(t, run(t.Context(), []string{"simulator", "--tui", missingPath}, tuiRun, guiRun))
	assert.Len(t, gotTUI, 1)

	dirPath := t.TempDir()
	err = run(t.Context(), []string{"simulator", "--config", dirPath}, tuiRun, guiRun)
	require.ErrorContains(t, err, dirPath)
}

func TestConfigFromStdin(t *testing.T) {
	var calls int
	command := newCommand(nil, func(_ context.Context, opts ...gui.Option) error {
		calls++
		assert.Len(t, opts, 2)
		return nil
	})
	command.Reader = strings.NewReader("[global.remaps]\na = 'b'\n")
	require.NoError(t, command.Run(t.Context(), []string{"simulator", "--format=toml", "-"}))
	assert.Equal(t, 1, calls)

	command = newCommand(nil, nil)
	command.Reader = iotest.ErrReader(errors.New("broken"))
	require.ErrorContains(t, command.Run(t.Context(), []string{"simulator", "--config", "-"}), "read config from standard input: broken")
}

func TestNoConfigStartsWithoutOptions(t *testing.T) {
	calls := 0
	guiRun := func(_ context.Context, opts ...gui.Option) error {
		calls++
		assert.Empty(t, opts)
		return nil
	}
	require.NoError(t, run(t.Context(), []string{"simulator", "--no-config"}, nil, guiRun))
	assert.Equal(t, 1, calls)
}

func TestConfigArgumentErrors(t *testing.T) {
	tuiRun := func(context.Context, ...tui.Option) error { return nil }
	guiRun := func(context.Context, ...gui.Option) error { return nil }
	for _, tt := range []struct {
		name string
		args []string
		want string
	}{
		{"both forms", []string{"--config", "a.toml", "b.toml"}, "cannot combine"},
		{"too many", []string{"a.toml", "b.toml"}, "at most one"},
		{"empty", []string{""}, "cannot be empty"},
		{"no config with flag", []string{"--no-config", "--config", "a.toml"}, "cannot combine --no-config with --config"},
		{"no config with format", []string{"--no-config", "--format=dvk"}, "cannot combine --no-config with --format"},
		{"no config with path", []string{"--no-config", "a.toml"}, "cannot combine --no-config with a configuration file"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			err := run(t.Context(), append([]string{"simulator"}, tt.args...), tuiRun, guiRun)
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
