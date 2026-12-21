package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/zakuro9715/DvorakZ/config"
	configerrors "github.com/zakuro9715/DvorakZ/config/errors"
	"github.com/zakuro9715/DvorakZ/config/parser"
	"github.com/zakuro9715/DvorakZ/keys"
)

func TestRunPassesConfigurationAndDebugFlagToRunner(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(configPath, []byte("[global]\nremaps = { a = \"b\" }\n"), 0o600); err != nil {
		t.Fatalf("write configuration: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	err := Run(ctx, []string{"dvorakz", "--config", configPath, "--debug"}, func(ctx context.Context, cfg config.Config, _ <-chan config.Config, debug io.Writer) error {
		if debug != os.Stderr {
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

func TestLoadConfigUsesSeparateDisplayPath(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(configPath, []byte("[global]\nunknown = true\n"), 0o600); err != nil {
		t.Fatalf("write configuration: %v", err)
	}

	_, err := parser.ParseFile(configPath, []byte("[global]\nunknown = true\n"))
	err = withDisplayPath(err, configPath, "config.toml")
	validation, ok := errors.AsType[*configerrors.ValidationError](err)
	if !ok || len(validation.Unwrap()) != 1 {
		t.Fatalf("loadConfig() error = %v, want one diagnostic", err)
	}
	field, ok := errors.AsType[*configerrors.FieldError](err)
	if !ok || field.Location().Path != configPath {
		t.Fatalf("field error = %#v, want actual path %q", field, configPath)
	}
	want := `[config.toml:2, 1]: unsupported [global] field "unknown"
   2 | unknown = true
     | ^^^^^^^`
	assertErrorOutput(t, FormatError(err, false), want)
}

func TestFormatReloadErrorPrefixesEachLine(t *testing.T) {
	err := errors.New(`read failed
file unavailable`)
	want := `dvorakz: reload config "config.toml": read failed
dvorakz: reload config "config.toml": file unavailable`
	assertErrorOutput(t, formatReloadError("config.toml", err), want)
}

func TestFormatReloadErrorRendersValidationError(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(configPath, []byte("[global]\nunknown = true\n"), 0o600); err != nil {
		t.Fatalf("write configuration: %v", err)
	}
	_, err := parser.LoadFile(configPath)
	if err == nil {
		t.Fatal("Parse() error = nil, want diagnostic")
	}

	want := fmt.Sprintf(`dvorakz: reload config %q:
[%s:2, 1]: unsupported [global] field "unknown"
   2 | unknown = true
     | ^^^^^^^`, configPath, configPath)
	assertErrorOutput(t, formatReloadError(configPath, err), want)
}

func TestReloadConfigKeepsActiveMappingWhenInvalid(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "config.toml")
		included := filepath.Join(filepath.Dir(path), "base.toml")
		if err := os.WriteFile(path, []byte(`include = "base.toml"`), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(included, []byte("[global.remaps]\na='a'"), 0o600); err != nil {
			t.Fatal(err)
		}
		initial, err := loadConfig(path, "")
		if err != nil {
			t.Fatal(err)
		}
		ticks := make(chan time.Time)
		updates := make(chan config.Config, 2)
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() { defer close(done); watchConfig(ctx, path, "", initial, updates, ticks, nil) }()
		defer func() { cancel(); <-done }()
		stamp := time.Now().Add(-time.Hour)
		write := func(destination string) {
			t.Helper()
			if err := os.WriteFile(included, fmt.Appendf(nil, "[global.remaps]\na='%s'", destination), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Chtimes(included, stamp, stamp); err != nil {
				t.Fatal(err)
			}
		}
		tick := func() {
			t.Helper()
			select {
			case ticks <- time.Now():
			case <-time.After(time.Second):
				t.Fatal("watcher stopped")
			}
		}
		expect := func(name string) {
			t.Helper()
			select {
			case cfg := <-updates:
				a, _ := keys.Lookup("a")
				want, _ := keys.Lookup(name)
				if cfg.Global.Remaps[keys.NewChord(a)].Destination != keys.NewChord(want) {
					t.Fatalf("unexpected configuration: %v", cfg)
				}
			case <-time.After(time.Second):
				t.Fatal("missing configuration update")
			}
		}
		// The first poll sees an edit made since the initial load.
		write("b")
		tick()
		expect("b")
		write("c")
		tick()
		expect("c")
		write("invalid")
		tick()
		tick()
		synctest.Wait()
		select {
		case <-updates:
			t.Fatal("invalid update published")
		default:
		}
		write("d")
		tick()
		expect("d")
	})
}

func TestFormatErrorPreservesReadErrorAndPath(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing.toml")
	_, err := loadConfig(path, "")
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("loadConfig() = %v, want missing file error", err)
	}
	if got := FormatError(err, false); !strings.Contains(got, path) {
		t.Errorf("FormatError() = %q, want actual path %q", got, path)
	}
}

func TestFormatReloadErrorRendersSyntaxLocation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte("[global]\nremaps = ]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := parser.ParseFile(path, []byte("[global]\nremaps = ]\n"))
	err = withDisplayPath(err, path, "config.toml")
	syntax, ok := errors.AsType[*configerrors.SyntaxError](err)
	if !ok || syntax.Location().Path != path {
		t.Fatalf("loadConfig() = %v, want syntax error with actual path", err)
	}
	want := fmt.Sprintf(`dvorakz: reload config %q:
[config.toml:2, 10]: unexpected character U+005D ']' at start of value
   2 | remaps = ]
     |          ^`, path)
	rendered := formatReloadError(path, err, true)
	const red, reset = "\x1b[31m", "\x1b[0m"
	if strings.Count(rendered, red) != 2 || strings.Count(rendered, reset) != 2 {
		t.Errorf("expected ANSI color around heading and caret, got %q", rendered)
	}
	assertErrorOutput(t, strings.NewReplacer(red, "", reset, "").Replace(rendered), want)
}

func assertErrorOutput(t *testing.T, got, want string) {
	t.Helper()
	if got != want {
		t.Errorf("unexpected error output\n--- want ---\n%s\n--- got ---\n%s\n--- end ---", want, got)
	}
}
