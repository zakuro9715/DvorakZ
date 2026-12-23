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
	"strings"
	"syscall"
	"time"

	urfavecli "github.com/urfave/cli/v3"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/config/diag"
	"github.com/zakuro9715/DvorakZ/config/parser"
)

// Runner starts the platform-specific remapping backend.
type Runner func(ctx context.Context, cfg config.Config, updates <-chan config.Config, debug io.Writer) error

func runCLI(ctx context.Context, args []string, runner Runner) error {
	return newCommand(runner).Run(ctx, args)
}

func newCommand(runner Runner) *urfavecli.Command {
	var printing printFlag
	return &urfavecli.Command{
		Name:  "dvorakz",
		Usage: "remap keyboard keys",
		Flags: []urfavecli.Flag{
			&urfavecli.StringFlag{
				Name:  "config",
				Usage: "path to configuration file",
			},
			&urfavecli.StringFlag{
				Name:  "format",
				Usage: "configuration file format (dvk or toml), ignoring its extension",
			},
			&urfavecli.BoolFlag{
				Name:  "debug",
				Usage: "write remapping diagnostics to standard error",
			},
			&urfavecli.GenericFlag{
				Name:  "print-config",
				Usage: "print the resolved configuration and exit; use --print-config=dvk or --print-config=toml to convert it",
				Value: &printing,
			},
		},
		Action: func(ctx context.Context, command *urfavecli.Command) error {
			return run(ctx, command, runner, printing)
		},
	}
}

func run(ctx context.Context, command *urfavecli.Command, runner Runner, printing printFlag) error {
	configPath := command.String("config")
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
	format := parser.Format(command.String("format"))
	if printing.enabled {
		if command.Args().Present() {
			return fmt.Errorf("unexpected argument %q; use --print-config=<format> to select the output format", command.Args().First())
		}
		return diag.WithDisplayPath(printConfig(command.Writer, configPath, format, printing.format), configPath, displayPath)
	}
	load := func() (config.Config, error) { return loadConfig(configPath, displayPath, format) }
	loaded, err := load()
	if err != nil {
		return err
	}
	updates := make(chan config.Config)
	var log io.Writer
	if command.Bool("debug") {
		log = os.Stderr
		if _, err := fmt.Fprintf(log, "dvorakz: debug: loaded config from %s\n", configPath); err != nil {
			return fmt.Errorf("write debug log: %w", err)
		}
	}
	ctx, cancel := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	ticker := time.NewTicker(time.Second)
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer close(updates)
		watchConfig(ctx, configPath, load, loaded, updates, ticker.C, log)
	}()
	defer func() { cancel(); ticker.Stop(); <-done }()
	//nolint:forbidigo
	fmt.Printf("DvorakZ remapping configured keys; press Ctrl+C to stop.\n")
	return runner(ctx, loaded, updates, log)
}

func watchConfig(ctx context.Context, path string, load func() (config.Config, error), previous config.Config, updates chan<- config.Config, ticks <-chan time.Time, log io.Writer) {
	lastFailure := ""
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticks:
		}
		cfg, err := load()
		if err != nil {
			reportReloadFailure(path, err, &lastFailure)
			continue
		}
		lastFailure = ""
		if reflect.DeepEqual(previous, cfg) {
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
	}
}

func reportReloadFailure(path string, err error, lastFailure *string) {
	if msg := formatReloadError(path, err, colorOutput(os.Stderr)); msg != *lastFailure {
		fmt.Fprintln(os.Stderr, msg)
		*lastFailure = msg
	}
}

func loadConfig(path, displayPath string, format parser.Format) (config.Config, error) {
	loaded, err := parser.LoadFileAs(path, format)
	return loaded, diag.WithDisplayPath(err, path, displayPath)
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
