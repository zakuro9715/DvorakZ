//go:build amd64 || arm64

package main

import (
	"context"
	"io"

	"github.com/zakuro9715/DvorakZ/internal/config"
	"github.com/zakuro9715/DvorakZ/internal/linux"
)

func run(ctx context.Context, cfg config.Config, updates <-chan config.Config, debug io.Writer) error {
	return linux.Run(ctx, cfg, updates, debug)
}
