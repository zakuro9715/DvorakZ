package cli

import (
	"context"
)

// Run parses command-line arguments and runs the remapper.
func Run(ctx context.Context, args []string, runner Runner) error {
	return runCLI(ctx, args, runner)
}

// FormatError renders a command failure for display on standard error.
func FormatError(err error, color bool) string {
	return formatError(err, color)
}
