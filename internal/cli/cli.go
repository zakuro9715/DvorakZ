// Package cli implements the DvorakZ command-line interface.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"syscall"
	"time"

	urfavecli "github.com/urfave/cli/v3"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/config/diag"
	"github.com/zakuro9715/DvorakZ/config/parser"
	"github.com/zakuro9715/DvorakZ/internal/logging"
	"github.com/zakuro9715/DvorakZ/internal/simulator/tui"
)

// Runner starts the platform-specific remapping backend.
type Runner func(ctx context.Context, cfg config.Config, updates <-chan config.Config, logOptions logging.Options) error

const debugTrace = "trace"

type debugMode string

func (m *debugMode) Set(value string) error {
	if value == debugTrace {
		*m = debugTrace
		return nil
	}
	enabled, err := strconv.ParseBool(value)
	if err != nil {
		return fmt.Errorf("invalid debug mode %q (expected true, false, or trace)", value)
	}
	*m = debugMode(strconv.FormatBool(enabled))
	return nil
}

func (m *debugMode) String() string { return string(*m) }
func (m *debugMode) Get() any       { return m.String() }
func (*debugMode) IsBoolFlag() bool { return true }

type simulatorRunner func(ctx context.Context, opts ...tui.Option) error

func runCLI(ctx context.Context, args []string, runner Runner) error {
	return newCommand(runner).Run(ctx, args)
}

func newCommand(runner Runner) *urfavecli.Command {
	return newCommandWithSimulator(runner, tui.Run)
}

func newCommandWithSimulator(runner Runner, simRunner simulatorRunner) *urfavecli.Command {
	return &urfavecli.Command{
		Name:      "dvorakz",
		Usage:     "remap keyboard keys",
		ArgsUsage: "[config-file]",
		Flags: []urfavecli.Flag{
			&urfavecli.StringFlag{
				Name:  "config",
				Usage: "path to TOML configuration file",
			},
			&urfavecli.GenericFlag{
				Name:  "debug",
				Value: new(debugMode),
				Usage: "write remapping diagnostics to standard error; use --debug=trace to include all key input and output",
			},
			&urfavecli.BoolFlag{
				Name:  "print-config",
				Usage: "print the resolved TOML configuration and exit",
			},
		},
		Commands: []*urfavecli.Command{
			{
				Name:  "simulator",
				Usage: "launch interactive terminal keyboard simulator",
				Flags: []urfavecli.Flag{
					&urfavecli.StringFlag{
						Name:  "keyboard",
						Value: "us",
						Usage: "keyboard layout for terminal input and output preview (us, jis, de, fr)",
					},
				},
				Action: func(ctx context.Context, command *urfavecli.Command) error {
					return runSimulator(ctx, command, simRunner)
				},
			},
		},
		Action: func(ctx context.Context, command *urfavecli.Command) error {
			return run(ctx, command, runner)
		},
	}
}

func runSimulator(ctx context.Context, command *urfavecli.Command, simRunner simulatorRunner) error {
	configPath, err := configArgument(command)
	if err != nil {
		return err
	}
	var opts []tui.Option
	if command.IsSet("keyboard") {
		opt, err := tui.WithKeyboardLayout(command.String("keyboard"))
		if err != nil {
			return err
		}
		opts = append(opts, opt)
	}
	if configPath == "" {
		return simRunner(ctx, opts...)
	}
	cleanPath := filepath.Clean(configPath)
	data, err := os.ReadFile(cleanPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return simRunner(ctx, append(opts, tui.WithInitialConfig(cleanPath, ""))...)
		}
		return fmt.Errorf("read config %q: %w", cleanPath, err)
	}
	return simRunner(ctx, append(opts, tui.WithInitialConfig(cleanPath, string(data)))...)
}

// configArgument returns the configuration path given as --config or as a
// positional argument, or an empty string when there is none.
func configArgument(command *urfavecli.Command) (string, error) {
	args := command.Args()
	if args.Len() > 1 {
		return "", errors.New("expected at most one configuration file")
	}
	if args.Len() == 0 {
		return command.String("config"), nil
	}
	if command.IsSet("config") {
		return "", errors.New("cannot combine a positional configuration file with --config")
	}
	if args.First() == "" {
		return "", errors.New("configuration file path cannot be empty")
	}
	return args.First(), nil
}

func run(ctx context.Context, command *urfavecli.Command, runner Runner) error {
	configPath, err := configArgument(command)
	if err != nil {
		return err
	}
	displayPath := ""
	if configPath == "" {
		displayPath = "config.toml"
	}
	executablePath, err := os.Executable()
	if err != nil {
		return fmt.Errorf("resolve executable path: %w", err)
	}
	configPath, err = resolveConfigPath(configPath, executablePath)
	if err != nil {
		return err
	}
	warnings := &warningReporter{output: command.ErrWriter}
	if command.Bool("print-config") {
		if err := printConfig(command.Writer, configPath, parser.WithWarningCheck(&warnings.check)); err != nil {
			return diag.WithDisplayPath(err, configPath, displayPath)
		}
		check := warnings.check.Next()
		warnings.print(diag.WithDisplayPath(check(), configPath, displayPath))
		return nil
	}
	loaded, err := loadConfig(configPath, displayPath, warnings)
	if err != nil {
		return err
	}
	updates := make(chan config.Config)
	var logOptions logging.Options
	debug := command.String("debug")
	if debug == debugTrace {
		logOptions.Level = logging.Trace
	}
	if debug == debugTrace || debug == "true" {
		logOptions.Output = os.Stderr
		if _, err := fmt.Fprintf(logOptions.Output, "dvorakz: debug: loaded config from %s\n", configPath); err != nil {
			return fmt.Errorf("write debug log: %w", err)
		}
	}
	ctx, cancel := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	ticker := time.NewTicker(time.Second)
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer close(updates)
		watchConfig(ctx, configPath, displayPath, loaded, updates, ticker.C, logOptions.Output, warnings)
	}()
	defer func() { cancel(); ticker.Stop(); <-done }()
	//nolint:forbidigo
	fmt.Printf("DvorakZ remapping configured keys; press Ctrl+C to stop.\n")
	return runner(ctx, loaded, updates, logOptions)
}

func watchConfig(ctx context.Context, path, displayPath string, previous config.Config, updates chan<- config.Config, ticks <-chan time.Time, log io.Writer, warnings *warningReporter) {
	lastFailure := ""
	warnings.startCheck()
	for {
		select {
		case <-ctx.Done():
			return
		case found := <-warnings.results:
			warnings.finishCheck(diag.WithDisplayPath(found, path, displayPath))
			continue
		case <-ticks:
		}
		cfg, err := loadConfig(path, displayPath, warnings)
		if err != nil {
			reportReloadFailure(path, err, &lastFailure)
			continue
		}
		lastFailure = ""
		if reflect.DeepEqual(previous, cfg) {
			warnings.startCheck()
			continue
		}
		previous = cfg
		select {
		case <-ctx.Done():
			return
		case updates <- cfg:
		}
		if log != nil {
			if _, err := fmt.Fprintf(log, "dvorakz: debug: reloaded config from %s\n", path); err != nil {
				fmt.Fprintln(os.Stderr, "dvorakz: debug:", err)
				return
			}
		}
		warnings.startCheck()
	}
}

func reportReloadFailure(path string, err error, lastFailure *string) {
	if msg := formatReloadError(path, err, colorOutput(os.Stderr)); msg != *lastFailure {
		fmt.Fprintln(os.Stderr, msg)
		*lastFailure = msg
	}
}

func loadConfig(path, displayPath string, warnings *warningReporter) (config.Config, error) {
	loaded, err := parser.LoadFile(path, parser.WithWarningCheck(&warnings.check))
	if err != nil {
		return config.Config{}, diag.WithDisplayPath(err, path, displayPath)
	}
	return loaded, nil
}

// warningReporter prints configuration warnings, skipping ones it has just printed.
type warningReporter struct {
	output io.Writer
	last   string
	check  parser.WarningCheck
	// results receives the result of the running check. It is nil while none is running.
	results chan error
}

// startCheck checks other environments in the background, because it can be slow. Only one
// check runs at a time.
func (r *warningReporter) startCheck() {
	if r.results != nil {
		return
	}
	if check := r.check.Next(); check != nil {
		// The buffer lets the check end after the watcher has stopped.
		results := make(chan error, 1)
		r.results = results
		go func() { results <- check() }()
	}
}

// finishCheck prints the result, unless the configuration has changed since the check started.
func (r *warningReporter) finishCheck(found error) {
	r.results = nil
	if r.startCheck(); r.results == nil {
		r.print(found)
	}
}

func (r *warningReporter) print(warnings error) {
	message := ""
	if warnings != nil {
		message = "dvorakz: warning: problems in other environments:\n" + diag.FormatError(warnings, false)
	}
	if message != "" && message != r.last {
		_, _ = fmt.Fprintln(r.output, message)
	}
	r.last = message
}

func formatError(err error, color bool) string {
	if message, ok := diag.FormatLocated(err, color); ok {
		return message
	}
	return fmt.Sprintf("dvorakz: %s", err)
}

func formatReloadError(path string, err error, color bool) string {
	if message, ok := diag.FormatLocated(err, color); ok {
		return fmt.Sprintf("dvorakz: reload config %q:\n%s", path, message)
	}
	prefix := fmt.Sprintf("dvorakz: reload config %q", path)
	lines := strings.Split(err.Error(), "\n")
	for index, line := range lines {
		lines[index] = prefix + ": " + line
	}
	return strings.Join(lines, "\n")
}

func colorOutput(file *os.File) bool {
	if os.Getenv("NO_COLOR") != "" {
		return false
	}
	info, err := file.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

func resolveConfigPath(explicitPath, executablePath string) (string, error) {
	if explicitPath != "" {
		return filepath.Clean(explicitPath), nil
	}
	if executablePath == "" {
		return "", errors.New("resolve default config path: executable path is empty")
	}
	return filepath.Join(filepath.Dir(executablePath), "config.toml"), nil
}
