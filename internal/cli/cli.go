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
	"unicode/utf8"

	urfavecli "github.com/urfave/cli/v3"

	"github.com/zakuro9715/DvorakZ/config"
	configerrors "github.com/zakuro9715/DvorakZ/config/errors"
	"github.com/zakuro9715/DvorakZ/config/parser"
)

// Runner starts the platform-specific remapping backend.
type Runner func(ctx context.Context, cfg config.Config, updates <-chan config.Config, debug io.Writer) error

// Run parses command-line arguments and runs the remapper.
func Run(ctx context.Context, args []string, runner Runner) error {
	return newCommand(runner).Run(ctx, args)
}

func newCommand(runner Runner) *urfavecli.Command {
	return &urfavecli.Command{
		Name:  "dvorakz",
		Usage: "remap keyboard keys",
		Flags: []urfavecli.Flag{
			&urfavecli.StringFlag{
				Name:  "config",
				Usage: "path to TOML configuration file",
			},
			&urfavecli.BoolFlag{
				Name:  "debug",
				Usage: "write remapping diagnostics to standard error",
			},
			&urfavecli.BoolFlag{
				Name:  "print-config",
				Usage: "print the resolved TOML configuration and exit",
			},
		},
		Action: func(ctx context.Context, command *urfavecli.Command) error {
			return run(ctx, command, runner)
		},
	}
}

func run(ctx context.Context, command *urfavecli.Command, runner Runner) error {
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
	if command.Bool("print-config") {
		return withDisplayPath(printConfig(command.Writer, configPath), configPath, displayPath)
	}
	loaded, err := loadConfig(configPath, displayPath)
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
		watchConfig(ctx, configPath, displayPath, loaded, updates, ticker.C, log)
	}()
	defer func() { cancel(); ticker.Stop(); <-done }()
	//nolint:forbidigo
	fmt.Printf("DvorakZ remapping configured keys; press Ctrl+C to stop.\n")
	return runner(ctx, loaded, updates, log)
}

func watchConfig(ctx context.Context, path, displayPath string, previous config.Config, updates chan<- config.Config, ticks <-chan time.Time, log io.Writer) {
	lastFailure := ""
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticks:
		}
		cfg, err := loadConfig(path, displayPath)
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

func loadConfig(path, displayPath string) (config.Config, error) {
	loaded, err := parser.LoadFile(path)
	return loaded, withDisplayPath(err, path, displayPath)
}

func withDisplayPath(err error, path, displayPath string) error {
	if err != nil && displayPath != "" {
		return &configDisplayError{error: err, path: path, displayPath: displayPath}
	}
	return err
}

type configDisplayError struct {
	error
	path        string
	displayPath string
}

func (e *configDisplayError) Unwrap() error { return e.error }

// FormatError renders a command failure for display on standard error.
func FormatError(err error, color bool) string {
	if message, ok := formatLocatedErrors(err, color); ok {
		return message
	}
	return fmt.Sprintf("dvorakz: %s", err)
}

type locatedError interface {
	error
	Location() configerrors.Location
}

func formatLocatedErrors(err error, color bool) (string, bool) {
	var issues []error
	if validation, ok := errors.AsType[*configerrors.ValidationError](err); ok {
		issues = validation.Unwrap()
	} else if syntax, ok := errors.AsType[*configerrors.SyntaxError](err); ok {
		issues = []error{syntax}
	}
	if len(issues) == 0 {
		return "", false
	}
	display, hasDisplay := errors.AsType[*configDisplayError](err)
	var output strings.Builder
	for _, issue := range issues {
		located, ok := errors.AsType[locatedError](issue)
		if !ok {
			continue
		}
		at := located.Location()
		if hasDisplay && at.Path == display.path {
			at.Path = display.displayPath
		}
		if output.Len() > 0 {
			output.WriteString("\n")
		}
		writeLocatedError(&output, at, located.Error(), color)
	}
	return output.String(), true
}

func writeLocatedError(output *strings.Builder, at configerrors.Location, message string, color bool) {
	heading := fmt.Sprintf("[%s:%d, %d]: %s", at.Path, at.Line, at.Column, message)
	offset := min(max(0, at.Column-1), len(at.Text))
	prefix := strings.Map(func(r rune) rune {
		if r == '\t' {
			return r
		}
		return ' '
	}, at.Text[:offset])
	end := offset + min(max(0, at.Length), len(at.Text)-offset)
	marker := prefix + strings.Repeat("^", max(1, utf8.RuneCountInString(at.Text[offset:end])))
	if color {
		heading = "\x1b[31m" + heading + "\x1b[0m"
		marker = "\x1b[31m" + marker + "\x1b[0m"
	}
	fmt.Fprintf(output, "%s\n%4d | %s\n     | %s", heading, at.Line, at.Text, marker)
}

func formatReloadError(path string, err error, colors ...bool) string {
	color := len(colors) > 0 && colors[0]
	if message, ok := formatLocatedErrors(err, color); ok {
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
