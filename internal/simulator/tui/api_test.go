package tui_test

import (
	"context"
	"io"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/require"

	"github.com/zakuro9715/DvorakZ/internal/simulator/tui"
)

func TestRunExitsOnQuitKey(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	err := tui.Run(
		ctx,
		nil,
		tui.WithInitialConfig("custom.toml", "[global.remaps]\na = 'b'\n"),
		tui.WithProgramOptions(
			tea.WithInput(strings.NewReader("\x11")),
			tea.WithOutput(io.Discard),
			tea.WithoutRenderer(),
		),
	)
	require.NoError(t, err)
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
