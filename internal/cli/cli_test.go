package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/config/diag"
	"github.com/zakuro9715/DvorakZ/config/formats"
	"github.com/zakuro9715/DvorakZ/config/parser"
	"github.com/zakuro9715/DvorakZ/internal/logging"
	"github.com/zakuro9715/DvorakZ/keys"
)

func TestLoadConfigUsesSeparateDisplayPath(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(configPath, []byte("[global]\nunknown = true\n"), 0o600); err != nil {
		t.Fatalf("write configuration: %v", err)
	}

	_, err := loadConfig(configPath, "config.toml", formats.Auto, &warningReporter{output: io.Discard})
	validation, ok := errors.AsType[*diag.ValidationError](err)
	if !ok || len(validation.Unwrap()) != 1 {
		t.Fatalf("loadConfig() error = %v, want one diagnostic", err)
	}
	field, ok := errors.AsType[*diag.FieldError](err)
	if !ok || field.Location().Path != configPath {
		t.Fatalf("field error = %#v, want actual path %q", field, configPath)
	}
	want := `[config.toml:2, 1]: unsupported global field "unknown"
   2 | unknown = true
     | ^^^^^^^`
	assertErrorOutput(t, FormatError(err, false), want)
}

func TestConfigWarningsDoNotStopLoading(t *testing.T) {
	t.Setenv("DVORAKZ_TEST_UNSET", "")
	path := filepath.Join(t.TempDir(), "config.toml")
	write := func(destination string) {
		t.Helper()
		content := "[global.remaps]\na = 'b'\n'a:env:DVORAKZ_TEST_UNSET=1' = '" + destination + "'\n"
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	const warning = `dvorakz: warning: problems in other environments:
[config.toml:3, 33]: unsupported remap destination key "badkey" (when DVORAKZ_TEST_UNSET=1)
   3 | 'a:env:DVORAKZ_TEST_UNSET=1' = 'badkey'
     |                                 ^^^^^^
`
	var output strings.Builder
	warnings := &warningReporter{output: &output}
	load := func(want string) {
		t.Helper()
		output.Reset()
		cfg, err := loadConfig(path, "config.toml", formats.Auto, warnings)
		if err != nil || len(cfg.Global.Remaps) != 1 {
			t.Fatalf("loadConfig() = %v, %v, want one remap", cfg, err)
		}
		if warnings.startCheck(); warnings.results != nil {
			warnings.finishCheck(diag.WithDisplayPath(<-warnings.results, path, "config.toml"))
		}
		assertErrorOutput(t, output.String(), want)
	}
	write("badkey")
	load(warning)
	load("")
	write("c")
	load("")
	write("badkey")
	load(warning)

	output.Reset()
	var printed strings.Builder
	command := newCommand(nil)
	command.Writer, command.ErrWriter = &printed, &output
	if err := command.Run(t.Context(), []string{"dvorakz", "--config", path, "--print-config"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(printed.String(), "a = 'b'") || strings.Contains(printed.String(), "warning") {
		t.Errorf("unexpected stdout: %q", printed.String())
	}
	assertErrorOutput(t, output.String(), strings.Replace(warning, "[config.toml:", "["+path+":", 1))

	var combined strings.Builder
	command = newCommand(nil)
	command.Writer, command.ErrWriter = &combined, &combined
	if err := command.Run(t.Context(), []string{"dvorakz", "--config", path, "--print-config"}); err != nil {
		t.Fatal(err)
	}
	if got := combined.String(); !strings.HasPrefix(got, printed.String()) || !strings.HasSuffix(got, output.String()) {
		t.Errorf("the configuration must be printed before the warnings: %q", got)
	}
}

func TestWatchConfigAppliesMappingBeforeWarnings(t *testing.T) {
	t.Setenv("DVORAKZ_TEST_UNSET", "")
	synctest.Test(t, func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "config.toml")
		write := func(destination, inactive string) {
			t.Helper()
			content := fmt.Sprintf("[global.remaps]\na = '%s'\n'a:env:DVORAKZ_TEST_UNSET=1' = '%s'\n", destination, inactive)
			if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		var output strings.Builder
		warnings := &warningReporter{output: &output}
		write("b", "bad1")
		load := func() (config.Config, error) { return loadConfig(path, "", formats.Auto, warnings) }
		initial, err := load()
		if err != nil {
			t.Fatal(err)
		}
		ticks := make(chan time.Time)
		updates := make(chan config.Config)
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() {
			defer close(done)
			watchConfig(ctx, path, "", load, initial, updates, ticks, nil, warnings)
		}()
		defer func() { cancel(); <-done }()
		expect := func(step, want string) {
			t.Helper()
			synctest.Wait()
			if got := output.String(); (want == "" && got != "") || !strings.Contains(got, want) {
				t.Errorf("%s: output = %q, want %q", step, got, want)
			}
			output.Reset()
		}
		expect("start", `"bad1"`)
		write("c", "bad2")
		ticks <- time.Now()
		expect("before the update is applied", "")
		<-updates
		expect("after the update is applied", `"bad2"`)
		write("c", "bad3")
		ticks <- time.Now()
		expect("only an inactive setting changed", `"bad3"`)
	})
}

func TestWatchConfigDoesNotWaitForSlowCheck(t *testing.T) {
	t.Setenv("DVORAKZ_TEST_UNSET", "")
	synctest.Test(t, func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "config.toml")
		if err := os.WriteFile(path, []byte("[global.remaps]\na = 'b'\n'a:env:DVORAKZ_TEST_UNSET=1' = 'badkey'\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		for _, finish := range []bool{true, false} {
			var output strings.Builder
			slow := make(chan error, 1)
			warnings := &warningReporter{output: &output, results: slow}
			ticks := make(chan time.Time)
			updates := make(chan config.Config)
			ctx, cancel := context.WithCancel(t.Context())
			done := make(chan struct{})
			go func() {
				defer close(done)
				load := func() (config.Config, error) { return loadConfig(path, "", formats.Auto, warnings) }
				watchConfig(ctx, path, "", load, config.Config{}, updates, ticks, nil, warnings)
			}()
			ticks <- time.Now()
			<-updates
			want := ""
			if finish {
				slow <- errors.New("outdated warning")
				want = `"badkey"`
			}
			synctest.Wait()
			cancel()
			<-done
			if got := output.String(); !strings.Contains(got, want) || strings.Contains(got, "outdated") || (want == "" && got != "") {
				t.Errorf("finish = %v: output = %q, want %q", finish, got, want)
			}
		}
	})
}

func TestFormatReloadErrorPrefixesEachLine(t *testing.T) {
	err := errors.New(`read failed
file unavailable`)
	want := `dvorakz: reload config "config.toml": read failed
dvorakz: reload config "config.toml": file unavailable`
	assertErrorOutput(t, formatReloadError("config.toml", err, false), want)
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
[%s:2, 1]: unsupported global field "unknown"
   2 | unknown = true
     | ^^^^^^^`, configPath, configPath)
	assertErrorOutput(t, formatReloadError(configPath, err, false), want)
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
		warnings := &warningReporter{output: io.Discard}
		load := func() (config.Config, error) { return loadConfig(path, "", formats.Auto, warnings) }
		initial, err := load()
		if err != nil {
			t.Fatal(err)
		}
		ticks := make(chan time.Time)
		updates := make(chan config.Config, 2)
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() {
			defer close(done)
			watchConfig(ctx, path, "", load, initial, updates, ticks, nil, warnings)
		}()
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

func TestFormatReloadErrorRendersSyntaxLocation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte("[global]\nremaps = ]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := loadConfig(path, "config.toml", formats.Auto, &warningReporter{output: io.Discard})
	syntax, ok := errors.AsType[*diag.SyntaxError](err)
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

func TestSimulatorSubcommand(t *testing.T) {
	for _, tt := range []struct {
		name string
		args []string
		want []string
	}{
		{"no args", []string{"simulator"}, nil},
		{"tui and keyboard", []string{"simulator", "--tui", "--keyboard=jis"}, []string{"--tui", "--keyboard=jis"}},
		{"root config and format", []string{"--config", "a.toml", "--format=dvk", "simulator", "--tui"}, []string{"--config", "a.toml", "--format", "dvk", "--tui"}},
		{"no config", []string{"--no-config", "simulator", "--tui"}, []string{"--tui"}},
		{"positional path", []string{"simulator", "custom.toml"}, []string{"custom.toml"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var gotArgs []string
			calls := 0
			command := newCommandWithSimulator(nil, func(_ context.Context, args []string) error {
				calls++
				gotArgs = args
				return nil
			})
			if err := command.Run(t.Context(), append([]string{"dvorakz"}, tt.args...)); err != nil {
				t.Fatalf("simulator failed: %v", err)
			}
			if calls != 1 {
				t.Fatalf("got %d runner calls, want 1", calls)
			}
			if !reflect.DeepEqual(gotArgs, tt.want) {
				t.Fatalf("got args %v, want %v", gotArgs, tt.want)
			}
		})
	}
}

func TestSimulatorRejectsNoConfigConflict(t *testing.T) {
	command := newCommandWithSimulator(nil, func(context.Context, []string) error {
		t.Error("simulator must not start")
		return nil
	})
	err := command.Run(t.Context(), []string{"dvorakz", "--no-config", "--config", "a.toml", "simulator"})
	if want := "cannot combine --no-config with --config"; err == nil || err.Error() != want {
		t.Errorf("got error %v, want %q", err, want)
	}
}

func TestColorOutputDisabled(t *testing.T) {
	device, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = device.Close() }()
	t.Setenv("NO_COLOR", "")
	if !colorOutput(device) {
		t.Error("a character device must use colors")
	}
	t.Setenv("NO_COLOR", "1")
	if colorOutput(device) {
		t.Error("NO_COLOR must disable colors")
	}
}

func TestRunDoesNotStartWithoutConfigOrLog(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	run := func(content string) error {
		t.Helper()
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		return Run(t.Context(), []string{"dvorakz", "--config", path, "--debug"}, func(context.Context, config.Config, <-chan config.Config, logging.Options) error {
			t.Error("runner must not start")
			return nil
		})
	}
	if err := run("[global.remaps]\na = 'badkey'\n"); err == nil || !strings.Contains(err.Error(), "badkey") {
		t.Errorf("Run() error = %v, want an invalid configuration error", err)
	}
	closeStderr(t)
	if err := run(""); !errors.Is(err, os.ErrClosed) {
		t.Errorf("Run() error = %v, want %v", err, os.ErrClosed)
	}
	err := Run(t.Context(), []string{"dvorakz", "--no-config", "--debug"}, func(context.Context, config.Config, <-chan config.Config, logging.Options) error {
		t.Error("runner must not start")
		return nil
	})
	if !errors.Is(err, os.ErrClosed) {
		t.Errorf("Run() error = %v, want %v", err, os.ErrClosed)
	}
}

// closeStderr replaces os.Stderr with a closed file until the test ends.
func closeStderr(t *testing.T) {
	t.Helper()
	file, err := os.Create(filepath.Join(t.TempDir(), "stderr"))
	if err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	original := os.Stderr
	os.Stderr = file
	t.Cleanup(func() { os.Stderr = original })
}

func TestWatchConfigStops(t *testing.T) {
	changed := config.Config{DefaultLayer: "changed"}

	t.Run("canceled before the update is received", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			ticks := make(chan time.Time)
			done := make(chan struct{})
			go func() {
				defer close(done)
				watchConfig(ctx, "config.toml", "", func() (config.Config, error) { return changed, nil }, config.Config{}, make(chan config.Config), ticks, nil, &warningReporter{output: io.Discard})
			}()
			ticks <- time.Now()
			synctest.Wait()
			cancel()
			<-done
		})
	})

	t.Run("log write failure", func(t *testing.T) {
		closeStderr(t)
		ticks := make(chan time.Time, 1)
		ticks <- time.Now()
		updates := make(chan config.Config, 1)
		watchConfig(t.Context(), "config.toml", "", func() (config.Config, error) { return changed, nil }, config.Config{}, updates, ticks, os.Stderr, &warningReporter{output: io.Discard})
		if got := <-updates; got.DefaultLayer != changed.DefaultLayer {
			t.Errorf("update = %#v, want %#v", got, changed)
		}
	})
}

func TestResolveSimulatorBinary(t *testing.T) {
	dir := t.TempDir()
	name := simulatorBinaryName()
	sibling := filepath.Join(dir, name)
	exePath := filepath.Join(dir, "dvorakz")

	// Falls back to PATH when sibling does not exist.
	got, err := resolveSimulatorBinary(exePath, func(bin string) (string, error) {
		if bin != name {
			t.Fatalf("lookPath got %q, want %q", bin, name)
		}
		return "/usr/local/bin/" + name, nil
	})
	if err != nil || got != "/usr/local/bin/"+name {
		t.Fatalf("got (%q, %v), want PATH match", got, err)
	}

	// Skips a directory with the simulator binary name.
	if err := os.Mkdir(sibling, 0o700); err != nil {
		t.Fatal(err)
	}
	_, err = resolveSimulatorBinary(exePath, func(string) (string, error) {
		return "", exec.ErrNotFound
	})
	if err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("got %v, want not found error", err)
	}
	if err := os.Remove(sibling); err != nil {
		t.Fatal(err)
	}

	// Prefers sibling file next to dvorakz over PATH.
	if err := os.WriteFile(sibling, []byte("bin"), 0o700); err != nil {
		t.Fatal(err)
	}
	got, err = resolveSimulatorBinary(exePath, func(string) (string, error) {
		t.Fatal("lookPath should not be called when sibling exists")
		return "", nil
	})
	if err != nil || got != sibling {
		t.Fatalf("got (%q, %v), want %q", got, err, sibling)
	}
}

func TestHelperSimulatorProcess(_ *testing.T) {
	if os.Getenv("DVORAKZ_TEST_SIMULATOR_HELPER") == "1" {
		os.Exit(0)
	}
}

func TestRunSimulatorProcessWith(t *testing.T) {
	dir := t.TempDir()
	testBin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(testBin)
	if err != nil {
		t.Fatal(err)
	}
	simBin := filepath.Join(dir, simulatorBinaryName())
	if err := os.WriteFile(simBin, data, 0o700); err != nil {
		t.Fatal(err)
	}
	exePath := filepath.Join(dir, "dvorakz")
	t.Setenv("DVORAKZ_TEST_SIMULATOR_HELPER", "1")

	err = runSimulatorProcessWith(
		t.Context(),
		[]string{"-test.run=^TestHelperSimulatorProcess$"},
		func() (string, error) { return exePath, nil },
		exec.LookPath,
	)
	if err != nil {
		t.Fatalf("runSimulatorProcessWith failed: %v", err)
	}

	err = runSimulatorProcessWith(
		t.Context(),
		nil,
		func() (string, error) { return "", errors.New("boom") },
		exec.LookPath,
	)
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("got %v, want executable error", err)
	}

	err = runSimulatorProcessWith(
		t.Context(),
		nil,
		func() (string, error) { return filepath.Join(t.TempDir(), "dvorakz"), nil },
		func(string) (string, error) { return "", exec.ErrNotFound },
	)
	if err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("got %v, want not found error", err)
	}
}
