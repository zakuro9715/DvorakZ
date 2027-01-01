//go:build !js

// Command simulator launches the standalone DvorakZ keyboard simulator in terminal or GUI mode.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	urfavecli "github.com/urfave/cli/v3"

	"github.com/zakuro9715/DvorakZ/config/formats"
	"github.com/zakuro9715/DvorakZ/internal/cli"
	"github.com/zakuro9715/DvorakZ/internal/simulator/gui"
	"github.com/zakuro9715/DvorakZ/internal/simulator/tui"
)

type (
	tuiRunner func(ctx context.Context, opts ...tui.Option) error
	guiRunner func(ctx context.Context, opts ...gui.Option) error
)

func main() {
	if err := run(context.Background(), os.Args, tui.Run, gui.Run); err != nil {
		fmt.Fprintln(os.Stderr, cli.FormatError(err, colorOutput(os.Stderr)))
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, tr tuiRunner, gr guiRunner) error {
	return newCommand(tr, gr).Run(ctx, args)
}

func newCommand(tr tuiRunner, gr guiRunner) *urfavecli.Command {
	return &urfavecli.Command{
		Name:      "simulator",
		Usage:     "launch interactive keyboard simulator",
		ArgsUsage: "[config-file]",
		Flags: []urfavecli.Flag{
			&urfavecli.StringFlag{
				Name:  "config",
				Usage: "path to configuration file, or - for standard input",
			},
			&urfavecli.BoolFlag{
				Name:  "no-config",
				Usage: "start with an empty configuration",
			},
			&urfavecli.StringFlag{
				Name:  "format",
				Usage: "configuration file format (dvk, dvorakz, or toml), ignoring its extension",
			},
			&urfavecli.StringFlag{
				Name:  "keyboard",
				Value: "us",
				Usage: "keyboard layout for input and output preview (us, jis, de, fr)",
			},
			&urfavecli.BoolFlag{
				Name:  "tui",
				Usage: "launch terminal UI simulator instead of native GUI",
			},
		},
		Action: func(ctx context.Context, command *urfavecli.Command) error {
			return launchSimulator(ctx, command, tr, gr)
		},
	}
}

func launchSimulator(ctx context.Context, command *urfavecli.Command, tr tuiRunner, gr guiRunner) error {
	if command.Bool("tui") {
		return launchWithOptions(ctx, command, tui.WithKeyboardLayout, tui.WithConfigFormat, tui.WithInitialConfig, tr)
	}
	return launchWithOptions(ctx, command, gui.WithKeyboardLayout, gui.WithConfigFormat, gui.WithInitialConfig, gr)
}

func launchWithOptions[Opt any](
	ctx context.Context,
	command *urfavecli.Command,
	withLayout func(string) (Opt, error),
	withFormat func(formats.Format) Opt,
	withConfig func(string, string) Opt,
	runner func(context.Context, ...Opt) error,
) error {
	configPath, err := configArgument(command)
	if err != nil {
		return err
	}
	var opts []Opt
	if command.IsSet("keyboard") {
		opt, err := withLayout(command.String("keyboard"))
		if err != nil {
			return err
		}
		opts = append(opts, opt)
	}
	if name := command.String("format"); name != "" {
		format, err := formats.Parse(name)
		if err != nil {
			return err
		}
		opts = append(opts, withFormat(format))
	}
	if configPath == "" {
		return runner(ctx, opts...)
	}
	if configPath == "-" {
		data, err := io.ReadAll(command.Reader)
		if err != nil {
			return fmt.Errorf("read config from standard input: %w", err)
		}
		return runner(ctx, append(opts, withConfig("", string(data)))...)
	}
	cleanPath := filepath.Clean(configPath)
	data, err := os.ReadFile(cleanPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return runner(ctx, append(opts, withConfig(cleanPath, ""))...)
		}
		return fmt.Errorf("read config %q: %w", cleanPath, err)
	}
	return runner(ctx, append(opts, withConfig(cleanPath, string(data)))...)
}

func configArgument(command *urfavecli.Command) (string, error) {
	args := command.Args()
	if command.Bool("no-config") {
		for _, name := range []string{"config", "format"} {
			if command.IsSet(name) {
				return "", fmt.Errorf("cannot combine --no-config with --%s", name)
			}
		}
		if args.Present() {
			return "", errors.New("cannot combine --no-config with a configuration file")
		}
		return "", nil
	}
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

func colorOutput(file *os.File) bool {
	if os.Getenv("NO_COLOR") != "" {
		return false
	}
	info, err := file.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}
