//go:build windows

package main

import (
	"context"
	"io"

	"github.com/zakuro9715/DvorakZ/internal/config"
	"github.com/zakuro9715/DvorakZ/internal/windows"
)

func run(ctx context.Context, cfg config.Config, updates <-chan config.Config, debug io.Writer) error {
	return windows.Run(ctx, cfg, updates, debug)
}
