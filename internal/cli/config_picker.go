package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"
)

func chooseConfigPath(ctx context.Context, input io.Reader, output io.Writer, tomlPath, dvkPath string) (string, error) {
	if input == nil {
		return "", fmt.Errorf("both %q and %q exist; select one with --config", tomlPath, dvkPath)
	}
	picker := &configPicker{paths: []string{tomlPath, dvkPath}}
	program := tea.NewProgram(picker, tea.WithContext(ctx), tea.WithInput(input), tea.WithOutput(output))
	if _, err := program.Run(); err != nil {
		return "", fmt.Errorf("select configuration file: %w", err)
	}
	if !picker.confirmed {
		return "", errors.New("no configuration file selected")
	}
	return picker.paths[picker.cursor], nil
}

type configPicker struct {
	paths     []string
	cursor    int
	confirmed bool
}

func (*configPicker) Init() tea.Cmd { return nil }

//nolint:ireturn // Bubble Tea requires Update to return a tea.Model.
func (p *configPicker) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	key, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return p, nil
	}
	switch key.String() {
	case "up":
		p.cursor = max(0, p.cursor-1)
	case "down":
		p.cursor = min(len(p.paths)-1, p.cursor+1)
	case "enter":
		p.confirmed = true
		return p, tea.Quit
	case "esc", "ctrl+c":
		return p, tea.Quit
	}
	return p, nil
}

func (p *configPicker) View() tea.View {
	var text strings.Builder
	text.WriteString("Select a configuration file\n\n")
	for i, path := range p.paths {
		marker := "  "
		if i == p.cursor {
			marker = "› "
		}
		fmt.Fprintln(&text, marker+filepath.Base(path))
	}
	text.WriteString("\n↑/↓ Move · Enter Select · Esc Cancel")
	return tea.NewView(text.String())
}
