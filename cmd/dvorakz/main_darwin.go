//go:build darwin && cgo

package main

import (
	"context"
	"io"

	"github.com/zakuro9715/DvorakZ/internal/config"
	"github.com/zakuro9715/DvorakZ/internal/macos"
)

func run(ctx context.Context, cfg config.Config, updates <-chan config.Config, debug io.Writer) error {
	return macos.Run(ctx, cfg, updates, debug)
}
