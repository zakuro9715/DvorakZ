// Package cli implements the DvorakZ command-line interface.
package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	urfavecli "github.com/urfave/cli/v3"

	"github.com/zakuro9715/DvorakZ/internal/config"
	"github.com/zakuro9715/DvorakZ/internal/config/parser"
)

// Runner starts the platform-specific remapping backend.
type Runner func(ctx context.Context, cfg config.Config, updates <-chan config.Config, debug io.Writer) error

// Run parses command-line arguments and runs the remapper.
func Run(ctx context.Context, args []string, runner Runner) error {
	command := &urfavecli.Command{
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
		},
		Action: func(ctx context.Context, command *urfavecli.Command) error {
			return run(ctx, command.String("config"), command.Bool("debug"), runner)
		},
	}
	return command.Run(ctx, args)
}

func run(ctx context.Context, configPath string, debug bool, runner Runner) error {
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
	data, err := readConfig(configPath)
	if err != nil {
		return err
	}
	loaded, err := parseConfig(configPath, displayPath, data)
	if err != nil {
		return err
	}
	updates := make(chan config.Config)
	var log io.Writer
	if debug {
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
		watchConfig(ctx, configPath, displayPath, data, updates, ticker.C, log)
	}()
	defer func() { cancel(); ticker.Stop(); <-done }()
	//nolint:forbidigo
	fmt.Printf("DvorakZ remapping configured keys; press Ctrl+C to stop.\n")
	return runner(ctx, loaded, updates, log)
}

func watchConfig(ctx context.Context, path, displayPath string, previous []byte, updates chan<- config.Config, ticks <-chan time.Time, log io.Writer) {
	lastFailure := ""
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticks:
		}
		data, err := readConfig(path)
		if err != nil {
			reportReloadFailure(path, err, &lastFailure)
			continue
		}
		if bytes.Equal(previous, data) {
			lastFailure = ""
			continue
		}
		previous = data
		cfg, err := parseConfig(path, displayPath, data)
		if err != nil {
			reportReloadFailure(path, err, &lastFailure)
			continue
		}
		select {
		case <-ctx.Done():
			return
		case updates <- cfg:
		}
		lastFailure = ""
		if log != nil {
			if _, err := fmt.Fprintf(log, "dvorakz: debug: reloaded config from %s\n", path); err != nil {
				fmt.Fprintln(os.Stderr, "dvorakz: debug:", err)
				return
			}
		}
	}
}

func reportReloadFailure(path string, err error, lastFailure *string) {
	if msg := err.Error(); msg != *lastFailure {
		fmt.Fprintln(os.Stderr, formatReloadError(path, err, colorOutput(os.Stderr)))
		*lastFailure = msg
	}
}

func readConfig(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config %q: %w", path, err)
	}
	return data, nil
}

func parseConfig(path, displayPath string, data []byte) (config.Config, error) {
	loaded, err := parser.ParseFile(path, data)
	if err != nil && displayPath != "" {
		return loaded, &configDisplayError{error: err, path: displayPath}
	}
	return loaded, err
}

type configDisplayError struct {
	error
	path string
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
	Location() parser.Location
}

func formatLocatedErrors(err error, color bool) (string, bool) {
	var issues []error
	if validation, ok := errors.AsType[*parser.ValidationError](err); ok {
		issues = validation.Unwrap()
	} else if syntax, ok := errors.AsType[*parser.SyntaxError](err); ok {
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
		if hasDisplay {
			at.Path = display.path
		}
		if output.Len() > 0 {
			output.WriteString("\n")
		}
		writeLocatedError(&output, at, located.Error(), color)
	}
	return output.String(), true
}

func writeLocatedError(output *strings.Builder, at parser.Location, message string, color bool) {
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
