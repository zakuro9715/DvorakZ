// Package cli implements the DvorakZ command-line interface.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/mattn/go-isatty"
	urfavecli "github.com/urfave/cli/v3"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/config/diag"
	"github.com/zakuro9715/DvorakZ/config/formats"
	"github.com/zakuro9715/DvorakZ/config/parser"
	"github.com/zakuro9715/DvorakZ/internal/logging"
)

// Runner starts the platform-specific remapping backend.
type Runner func(ctx context.Context, cfg config.Config, updates <-chan config.Config, logOptions logging.Options) error

const debugTrace = "trace"

const (
	stdinArgument = "-"
	// stdinPath identifies standard input in messages. Includes are relative to the working directory.
	stdinPath = "<stdin>"
)

var defaultConfigNames = [...]string{"config.toml", "config.dvk", "config.dvorakz"}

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

type simulatorRunner func(ctx context.Context, args []string) error

func runCLI(ctx context.Context, args []string, runner Runner) error {
	return newCommand(runner).Run(ctx, args)
}

func newCommand(runner Runner) *urfavecli.Command {
	return newCommandWithSimulator(runner, runSimulatorProcess)
}

func newCommandWithSimulator(runner Runner, simRunner simulatorRunner) *urfavecli.Command {
	var printing printFlag
	return &urfavecli.Command{
		Name:      "dvorakz",
		Usage:     "remap keyboard keys",
		ArgsUsage: "[config-file]",
		Flags: []urfavecli.Flag{
			&urfavecli.StringFlag{
				Name:  "config",
				Usage: "path to configuration file, or - for standard input",
			},
			&urfavecli.BoolFlag{
				Name:  "no-config",
				Usage: "run with an empty configuration",
			},
			&urfavecli.StringFlag{
				Name:  "format",
				Usage: "configuration file format (dvk, dvorakz, or toml), ignoring its extension",
			},
			&urfavecli.GenericFlag{
				Name:  "debug",
				Value: new(debugMode),
				Usage: "write remapping diagnostics to standard error; use --debug=trace to include all key input and output",
			},
			&urfavecli.GenericFlag{
				Name:  "print-config",
				Usage: "print the resolved configuration and exit; use --print-config=<format> to convert it (dvk, dvorakz, or toml)",
				Value: &printing,
			},
		},
		Commands: []*urfavecli.Command{
			{
				Name:            "simulator",
				Usage:           "launch interactive keyboard simulator",
				SkipFlagParsing: true,
				Action: func(ctx context.Context, command *urfavecli.Command) error {
					return runSimulator(ctx, command, simRunner)
				},
			},
		},
		Action: func(ctx context.Context, command *urfavecli.Command) error {
			return run(ctx, command, runner, printing)
		},
	}
}

func runSimulator(ctx context.Context, command *urfavecli.Command, simRunner simulatorRunner) error {
	var args []string
	// The simulator rejects conflicts, because only it parses the remaining arguments.
	if command.Bool("no-config") {
		args = append(args, "--no-config")
	}
	if command.IsSet("config") {
		args = append(args, "--config", command.String("config"))
	}
	if command.IsSet("format") {
		args = append(args, "--format", command.String("format"))
	}
	args = append(args, command.Args().Slice()...)
	return simRunner(ctx, args)
}

func simulatorBinaryName() string {
	if runtime.GOOS == "windows" {
		return "simulator.exe"
	}
	return "simulator"
}

func resolveSimulatorBinary(executablePath string, lookPath func(string) (string, error)) (string, error) {
	name := simulatorBinaryName()
	if executablePath != "" {
		candidate := filepath.Join(filepath.Dir(executablePath), name)
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate, nil
		}
	}
	if path, err := lookPath(name); err == nil {
		return path, nil
	}
	return "", fmt.Errorf("simulator executable %q not found next to dvorakz or in PATH", name)
}

func runSimulatorProcess(ctx context.Context, args []string) error {
	return runSimulatorProcessWith(ctx, args, os.Executable, exec.LookPath)
}

func runSimulatorProcessWith(
	ctx context.Context,
	args []string,
	executable func() (string, error),
	lookPath func(string) (string, error),
) error {
	exePath, err := executable()
	if err != nil {
		return fmt.Errorf("resolve executable path: %w", err)
	}
	binPath, err := resolveSimulatorBinary(exePath, lookPath)
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, binPath, args...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

// checkNoConfig rejects --no-config when any of the conflicting flags is set.
func checkNoConfig(command *urfavecli.Command, conflicts ...string) error {
	if !command.Bool("no-config") {
		return nil
	}
	for _, name := range conflicts {
		if command.IsSet(name) {
			return fmt.Errorf("cannot combine --no-config with --%s", name)
		}
	}
	return nil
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

func run(ctx context.Context, command *urfavecli.Command, runner Runner, printing printFlag) error {
	if err := checkNoConfig(command, "config", "format", "print-config"); err != nil {
		return err
	}
	if command.Bool("no-config") {
		return runWithoutConfig(ctx, command, runner)
	}
	if _, err := formats.Parse(command.Args().First()); printing.enabled && err == nil {
		return fmt.Errorf("unexpected argument %q; use --print-config=<format> to select the output format", command.Args().First())
	}
	configPath, err := configArgument(command)
	if err != nil {
		return err
	}
	useDefaultPath := configPath == ""
	var opts []parser.Option
	if configPath == stdinArgument {
		data, err := io.ReadAll(command.Reader)
		if err != nil {
			return fmt.Errorf("read config from standard input: %w", err)
		}
		configPath = stdinPath
		opts = append(opts, parser.WithData(data))
	}
	executablePath, err := os.Executable()
	if err != nil {
		return fmt.Errorf("resolve executable path: %w", err)
	}
	var input io.Reader
	if isConsole(command.Reader) && isConsole(command.ErrWriter) {
		input = command.Reader
	}
	configPath, err = resolveConfigPath(ctx, configPath, executablePath, input, command.ErrWriter)
	if err != nil {
		return err
	}
	displayPath := ""
	if useDefaultPath {
		displayPath = filepath.Base(configPath)
	}
	warnings := &warningReporter{output: command.ErrWriter}
	opts = append(opts, parser.WithWarningCheck(&warnings.check))
	format := formats.Format(command.String("format")).Canonical()
	if printing.enabled {
		if err := printConfig(command.Writer, configPath, format, printing.format, opts...); err != nil {
			return diag.WithDisplayPath(err, configPath, displayPath)
		}
		check := warnings.check.Next()
		warnings.print(diag.WithDisplayPath(check(), configPath, displayPath))
		return nil
	}
	load := func() (config.Config, error) { return loadConfig(configPath, displayPath, format, opts...) }
	loaded, err := load()
	if err != nil {
		return err
	}
	logOptions, err := startLog(command, "loaded config from "+configPath)
	if err != nil {
		return err
	}
	updates := make(chan config.Config)
	ctx, cancel := notifyStop(ctx)
	ticker := time.NewTicker(time.Second)
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer close(updates)
		watchConfig(ctx, configPath, displayPath, load, loaded, updates, ticker.C, logOptions.Output, warnings)
	}()
	defer func() { cancel(); ticker.Stop(); <-done }()
	//nolint:forbidigo
	fmt.Printf("DvorakZ remapping configured keys; press Ctrl+C to stop.\n")
	return runner(ctx, loaded, updates, logOptions)
}

func runWithoutConfig(ctx context.Context, command *urfavecli.Command, runner Runner) error {
	if command.Args().Present() {
		return errors.New("cannot combine --no-config with a configuration file")
	}
	logOptions, err := startLog(command, "using empty config")
	if err != nil {
		return err
	}
	ctx, cancel := notifyStop(ctx)
	defer cancel()
	//nolint:forbidigo
	fmt.Printf("DvorakZ running with an empty configuration; press Ctrl+C to stop.\n")
	return runner(ctx, config.NewConfig("", config.Layer{}, nil), nil, logOptions)
}

func notifyStop(ctx context.Context) (context.Context, context.CancelFunc) {
	return signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
}

// startLog returns the logging options selected by --debug and logs message when logging is enabled.
func startLog(command *urfavecli.Command, message string) (logging.Options, error) {
	var options logging.Options
	debug := command.String("debug")
	if debug == debugTrace {
		options.Level = logging.Trace
	}
	if debug == debugTrace || debug == "true" {
		options.Output = os.Stderr
		if _, err := fmt.Fprintf(options.Output, "dvorakz: debug: %s\n", message); err != nil {
			return options, fmt.Errorf("write debug log: %w", err)
		}
	}
	return options, nil
}

func watchConfig(ctx context.Context, path, displayPath string, load func() (config.Config, error), previous config.Config, updates chan<- config.Config, ticks <-chan time.Time, log io.Writer, warnings *warningReporter) {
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
		cfg, err := load()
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

func loadConfig(path, displayPath string, format formats.Format, opts ...parser.Option) (config.Config, error) {
	loaded, err := parser.LoadFileAs(path, format, opts...)
	return loaded, diag.WithDisplayPath(err, path, displayPath)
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

// isTerminal reports whether stream is a console or a Cygwin terminal, which is enough for output.
func isTerminal(stream any) bool {
	file, ok := stream.(*os.File)
	return ok && (isatty.IsTerminal(file.Fd()) || isatty.IsCygwinTerminal(file.Fd()))
}

// isConsole reports whether stream supports interactive input. Cygwin terminals without a
// pseudo console do not, because they are pipes that cannot be switched to raw mode.
func isConsole(stream any) bool {
	file, ok := stream.(*os.File)
	return ok && isatty.IsTerminal(file.Fd())
}

func resolveConfigPath(ctx context.Context, explicitPath, executablePath string, input io.Reader, prompt io.Writer) (string, error) {
	if explicitPath != "" {
		return filepath.Clean(explicitPath), nil
	}
	if executablePath == "" {
		return "", errors.New("resolve default config path: executable path is empty")
	}
	dir := filepath.Dir(executablePath)
	var paths []string
	for _, name := range defaultConfigNames {
		path := filepath.Join(dir, name)
		if info, err := os.Stat(path); err == nil {
			if !info.IsDir() {
				paths = append(paths, path)
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
	}
	switch len(paths) {
	case 0:
		return filepath.Join(dir, defaultConfigNames[0]), nil
	case 1:
		return paths[0], nil
	default:
		return chooseConfigPath(ctx, input, prompt, paths)
	}
}
