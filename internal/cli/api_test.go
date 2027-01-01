package cli_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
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
		if logOptions.Level != logging.Debug {
			t.Error("trace enabled with --debug alone")
		}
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

func TestRunWithoutConfig(t *testing.T) {
	started := false
	err := cli.Run(t.Context(), []string{"dvorakz", "--no-config", "--debug"}, func(_ context.Context, cfg config.Config, updates <-chan config.Config, logOptions logging.Options) error {
		started = true
		if want := config.NewConfig("", config.Layer{}, nil); !reflect.DeepEqual(cfg, want) {
			t.Errorf("config = %+v, want an empty configuration", cfg)
		}
		if updates != nil {
			t.Error("expected no configuration updates")
		}
		if logOptions.Level != logging.Debug || logOptions.Output != os.Stderr {
			t.Errorf("runner received level=%v, output=%v", logOptions.Level, logOptions.Output)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if !started {
		t.Error("runner did not start")
	}
}

func TestRunTraceKeys(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(configPath, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	err := cli.Run(t.Context(), []string{"dvorakz", "--config", configPath, "--debug=trace"}, func(_ context.Context, _ config.Config, _ <-chan config.Config, logOptions logging.Options) error {
		if logOptions.Level != logging.Trace || logOptions.Output != os.Stderr {
			t.Errorf("runner received level=%v, output=%v", logOptions.Level, logOptions.Output)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestRunRejectsInvalidDebugMode(t *testing.T) {
	err := cli.Run(t.Context(), []string{"dvorakz", "--debug=invalid"}, nil)
	if err == nil || !strings.Contains(err.Error(), "invalid debug mode") {
		t.Fatalf("Run() error = %v, want invalid debug mode", err)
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
