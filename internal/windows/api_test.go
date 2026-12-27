//go:build windows && e2e

package windows_test

import (
	"context"
	"testing"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/internal/logging"
	"github.com/zakuro9715/DvorakZ/internal/windows"
)

func TestRunExitsWhenContextIsCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := windows.Run(ctx, config.Config{}, nil, logging.Options{}); err != nil {
		t.Fatalf("Run() error = %v", err)
	}
}
