//go:build !windows

package main

import (
	"context"
	"errors"
	"io"

	"github.com/zakuro9715/DvorakZ/internal/config"
)

func run(_ context.Context, _ config.Config, _ <-chan config.Config, _ io.Writer) error {
	return errors.New("dvorakz is supported on Windows")
}
