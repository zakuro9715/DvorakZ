package cli_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/internal/cli"
	"github.com/zakuro9715/DvorakZ/internal/logging"
)

func TestRunPassesConfigurationAndDebugFlagToRunner(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(configPath, []byte("[global]\nremaps = { a = \"b\" }\n"), 0o600); err != nil {
		t.Fatalf("write configuration: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	err := cli.Run(ctx, []string{"dvorakz", "--config", configPath, "--debug"}, func(ctx context.Context, cfg config.Config, _ <-chan config.Config, logOptions logging.Options) error {
		if logOptions.Output != os.Stderr {
			t.Error("debug = false, want true")
		}
		if got := len(cfg.Global.Remaps); got != 1 {
			t.Errorf("len(cfg.Global.Remaps) = %d, want 1", got)
		}
		cancel()
		select {
		case <-ctx.Done():
		case <-time.After(time.Second):
			t.Fatal("stop channel was not closed after context cancellation")
		}
		return nil
	})
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
}

func TestFormatErrorPreservesReadErrorAndPath(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing.toml")
	_, err := os.ReadFile(path)
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("ReadFile() = %v, want missing file error", err)
	}
	if got := cli.FormatError(err, false); !strings.Contains(got, path) {
		t.Errorf("FormatError() = %q, want actual path %q", got, path)
	}
}
