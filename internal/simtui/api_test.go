package simtui_test

import (
	"context"
	"io"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/require"

	"github.com/zakuro9715/DvorakZ/internal/simtui"
)

func TestRunExitsOnQuitKey(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	err := simtui.Run(
		ctx,
		nil,
		simtui.WithInitialConfig("custom.toml", "[global.remaps]\na = 'b'\n"),
		simtui.WithProgramOptions(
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

	err := simtui.Run(
		ctx,
		simtui.WithProgramOptions(
			tea.WithInput(nil),
			tea.WithOutput(io.Discard),
			tea.WithoutRenderer(),
		),
	)
	require.NoError(t, err)
}

func TestRunReturnsErrorOnInvalidConfig(t *testing.T) {
	err := simtui.Run(
		t.Context(),
		simtui.WithInitialConfig("bad.toml", "[global]\nunknown = true\n"),
		simtui.WithProgramOptions(
			tea.WithInput(nil),
			tea.WithOutput(io.Discard),
			tea.WithoutRenderer(),
		),
	)
	require.Error(t, err)
	require.Contains(t, err.Error(), "bad.toml")
}
