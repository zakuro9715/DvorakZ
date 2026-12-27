package tui_test

import (
	"context"
	"io"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/require"

	"github.com/zakuro9715/DvorakZ/config/formats"
	"github.com/zakuro9715/DvorakZ/internal/simulator/tui"
)

func TestRunExitsOnQuitKey(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	layout, err := tui.WithKeyboardLayout("jis")
	require.NoError(t, err)
	err = tui.Run(
		ctx,
		nil,
		layout,
		tui.WithInitialConfig("custom.toml", "[global.remaps]\na = 'b'\n"),
		tui.WithProgramOptions(
			tea.WithInput(strings.NewReader("\x11")),
			tea.WithOutput(io.Discard),
			tea.WithoutRenderer(),
		),
	)
	require.NoError(t, err)
	require.NoError(t, ctx.Err())
}

func TestRunWithConfigFormat(t *testing.T) {
	err := tui.Run(
		t.Context(),
		tui.WithInitialConfig("config.txt", "[global]\nunknown = true\n"),
		tui.WithConfigFormat(formats.TOML),
	)
	require.ErrorContains(t, err, "unknown")
	require.ErrorContains(t, err, "config.txt")
}

func TestRunExitsOnContextCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	go func() {
		time.Sleep(30 * time.Millisecond)
		cancel()
	}()

	err := tui.Run(
		ctx,
		tui.WithProgramOptions(
			tea.WithInput(nil),
			tea.WithOutput(io.Discard),
			tea.WithoutRenderer(),
		),
	)
	require.NoError(t, err)
}

func TestRunReturnsErrorOnInvalidConfig(t *testing.T) {
	err := tui.Run(
		t.Context(),
		tui.WithInitialConfig("bad.toml", "[global]\nunknown = true\n"),
		tui.WithProgramOptions(
			tea.WithInput(nil),
			tea.WithOutput(io.Discard),
			tea.WithoutRenderer(),
		),
	)
	require.Error(t, err)
	require.Contains(t, err.Error(), "bad.toml")
}

func TestWithKeyboardLayoutRejectsUnknownLayout(t *testing.T) {
	layout, err := tui.WithKeyboardLayout("unknown")
	require.ErrorContains(t, err, "unknown keyboard layout")
	require.Nil(t, layout)
}
