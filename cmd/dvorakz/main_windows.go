//go:build windows

package main

import (
	"context"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/internal/logging"
	"github.com/zakuro9715/DvorakZ/internal/windows"
)

func run(ctx context.Context, cfg config.Config, updates <-chan config.Config, logOptions logging.Options) error {
	return windows.Run(ctx, cfg, updates, logOptions)
}
