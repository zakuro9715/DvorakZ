//go:build !windows

package main

import (
	"context"
	"errors"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/internal/logging"
)

func run(_ context.Context, _ config.Config, _ <-chan config.Config, _ logging.Options) error {
	return errors.New("dvorakz is supported on Windows")
}
