package gui_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/zakuro9715/DvorakZ/config/formats"
	"github.com/zakuro9715/DvorakZ/internal/simulator/gui"
)

func TestRunSuccessAndOptions(t *testing.T) {
	restore := gui.SetRunWindowForTest(func(ctx context.Context) error {
		return ctx.Err()
	})
	defer restore()

	layout, err := gui.WithKeyboardLayout("jis")
	require.NoError(t, err)

	err = gui.Run(
		t.Context(),
		nil,
		layout,
		gui.WithInitialConfig("custom.toml", "[global.remaps]\na = 'b'\n"),
	)
	require.NoError(t, err)
}

func TestRunWithConfigFormatAndErrors(t *testing.T) {
	err := gui.Run(
		t.Context(),
		gui.WithInitialConfig("config.txt", "[global]\nunknown = true\n"),
		gui.WithConfigFormat(formats.TOML),
	)
	require.ErrorContains(t, err, "unknown")
	require.ErrorContains(t, err, "config.txt")

	err = gui.Run(
		t.Context(),
		gui.WithInitialConfig("bad.toml", "[global]\nunknown = true\n"),
	)
	require.ErrorContains(t, err, "bad.toml")
}

func TestWithKeyboardLayoutRejectsUnknown(t *testing.T) {
	opt, err := gui.WithKeyboardLayout("unknown")
	require.ErrorContains(t, err, "unknown keyboard layout")
	require.Nil(t, opt)
}
