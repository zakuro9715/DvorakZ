//go:build windows

package windows

import (
	"context"
	"io"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/internal/tray"
)

// Run intercepts and remaps key events until the context is canceled or exit is requested.
func Run(ctx context.Context, cfg config.Config, updates <-chan config.Config, debugOutput io.Writer) error {
	return run(ctx, cfg, updates, debugOutput, tray.Start)
}
