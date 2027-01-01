//go:build !js

// Command simulator launches the standalone native GUI DvorakZ simulator.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	urfavecli "github.com/urfave/cli/v3"

	"github.com/zakuro9715/DvorakZ/config/formats"
	"github.com/zakuro9715/DvorakZ/internal/cli"
	"github.com/zakuro9715/DvorakZ/internal/simulator/gui"
)

type guiRunner func(ctx context.Context, opts ...gui.Option) error

func main() {
	if err := run(context.Background(), os.Args, gui.Run); err != nil {
		fmt.Fprintln(os.Stderr, cli.FormatError(err, colorOutput(os.Stderr)))
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, runner guiRunner) error {
	return newCommand(runner).Run(ctx, args)
}

func newCommand(runner guiRunner) *urfavecli.Command {
	return &urfavecli.Command{
		Name:      "simulator",
		Usage:     "launch interactive GUI keyboard simulator",
		ArgsUsage: "[config-file]",
		Flags: []urfavecli.Flag{
			&urfavecli.StringFlag{
				Name:  "config",
				Usage: "path to configuration file",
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
		},
		Action: func(ctx context.Context, command *urfavecli.Command) error {
			return launchSimulator(ctx, command, runner)
		},
	}
}

func launchSimulator(ctx context.Context, command *urfavecli.Command, runner guiRunner) error {
	configPath, err := configArgument(command)
	if err != nil {
		return err
	}
	var opts []gui.Option
	if command.IsSet("keyboard") {
		opt, err := gui.WithKeyboardLayout(command.String("keyboard"))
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
		opts = append(opts, gui.WithConfigFormat(format))
	}
	if configPath == "" {
		return runner(ctx, opts...)
	}
	cleanPath := filepath.Clean(configPath)
	data, err := os.ReadFile(cleanPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return runner(ctx, append(opts, gui.WithInitialConfig(cleanPath, ""))...)
		}
		return fmt.Errorf("read config %q: %w", cleanPath, err)
	}
	return runner(ctx, append(opts, gui.WithInitialConfig(cleanPath, string(data)))...)
}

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

func colorOutput(file *os.File) bool {
	if os.Getenv("NO_COLOR") != "" {
		return false
	}
	info, err := file.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}
