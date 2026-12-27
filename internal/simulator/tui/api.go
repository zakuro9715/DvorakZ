// Package tui implements the interactive terminal UI for the DvorakZ simulator.
package tui

import (
	"context"
	"errors"
	"fmt"

	tea "charm.land/bubbletea/v2"

	"github.com/zakuro9715/DvorakZ/config/formats"
)

// Option configures the terminal simulator program.
type Option func(*runConfig)

type runConfig struct {
	customPath     string
	customSource   string
	configFormat   formats.Format
	keyboardLayout keyboardLayout
	programOpts    []tea.ProgramOption
}

// WithInitialConfig sets the initial configuration loaded from path.
func WithInitialConfig(path, source string) Option {
	return func(c *runConfig) {
		c.customPath = path
		c.customSource = source
	}
}

// WithConfigFormat reads the initial configuration as format regardless of its extension.
func WithConfigFormat(format formats.Format) Option {
	return func(c *runConfig) {
		c.configFormat = format
	}
}

// WithKeyboardLayout interprets terminal input using the named physical keyboard layout.
func WithKeyboardLayout(name string) (Option, error) {
	layout, ok := keyboardLayouts[name]
	if !ok {
		return nil, fmt.Errorf("unknown keyboard layout %q (expected us, jis, de, or fr)", name)
	}
	return func(c *runConfig) {
		c.keyboardLayout = layout
	}, nil
}

// WithProgramOptions appends Bubble Tea program options used when running the TUI.
func WithProgramOptions(opts ...tea.ProgramOption) Option {
	return func(c *runConfig) {
		c.programOpts = append(c.programOpts, opts...)
	}
}

// Run starts the interactive Bubble Tea simulator and blocks until exit or cancellation.
func Run(ctx context.Context, opts ...Option) error {
	return run(ctx, opts...)
}

func run(ctx context.Context, opts ...Option) error {
	var cfg runConfig
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}

	m, err := newModel(cfg.customPath, cfg.customSource, cfg.configFormat)
	if err != nil {
		return err
	}
	m.keyboardLayout = cfg.keyboardLayout
	programOpts := make([]tea.ProgramOption, 0, len(cfg.programOpts)+1)
	programOpts = append(programOpts, tea.WithContext(ctx))
	programOpts = append(programOpts, cfg.programOpts...)

	program := tea.NewProgram(m, programOpts...)
	m.session.SetOnUpdate(func() {
		program.Send(asyncUpdateMsg{})
	})
	defer func() {
		m.session.SetOnUpdate(nil)
		m.session.ReleaseAll()
	}()

	finalModel, err := program.Run()
	if fm, ok := finalModel.(model); ok {
		fm.cleanupTempFile()
	}
	if errors.Is(err, tea.ErrProgramKilled) && ctx.Err() != nil {
		return nil
	}
	return err
}
